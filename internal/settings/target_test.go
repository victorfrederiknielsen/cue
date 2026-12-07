package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// A job source that has the local job() function, so that it needs no kit. Its limit.max_runs is
// code. The render needs Node 22.13 or later, as the kit tests do.
const srcG = `function job(d) { return d; }
export default job({
  version: 1,
  skill: "x",
  trigger: { every: "10m" },
  policy: { commands: ["ls"] },
  limit: {
    daily_cost: 5,
    max_runs: 2 * 1,
  },
});
`

// bodyG is the hand-written text of g.yaml for a test that does not render.
const bodyG = `{"version":1,"skill":"x","trigger":{"every":"10m"},"policy":{"commands":["ls"]},"limit":{"daily_cost":5,"max_runs":2}}` + "\n"

const jobA = "version: 1\nskill: x\ntrigger: {every: 10m}\npolicy: {commands: [ls]}\nlimit:\n  daily_cost: 5\nmodel: sonnet\n"

const lcFlow = "version: 1\nname: flow\nstages:\n  - {job: a, approve: none}\n  - {job: g, approve: none}\n"

// needRender skips the test when this machine has no Node with a permission model.
func needRender(t *testing.T) {
	t.Helper()
	node, _, err := gate.FindNode(os.Environ())
	if err != nil {
		t.Skip(err)
	}
	if _, err := gate.PermissionFlag(node, os.Environ()); err != nil {
		t.Skip(err)
	}
}

// installFixture is a lifecycle "flow" that cue installed from a folder: the install folder, the
// jobs folder with the copies, and the install record. Job a is plain. Job g has a source.
type installFixture struct {
	*fixture
	from, installs string
}

// newInstalled builds the fixture. With render true, g.yaml is the render of g.job.ts, and the
// test needs Node. Otherwise g.yaml is a hand-written file with a valid header.
func newInstalled(t *testing.T, render bool) *installFixture {
	t.Helper()
	f := newFixture(t)
	from := t.TempDir()
	if real, err := filepath.EvalSymlinks(from); err == nil {
		from = real
	}
	i := &installFixture{fixture: f, from: from, installs: filepath.Join(f.dir, "installs")}
	f.s.InstallsDir = i.installs
	if err := os.MkdirAll(i.installs, 0o755); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(from, "flow.lifecycle.yaml"), lcFlow)
	f.write(filepath.Join(from, "a.yaml"), jobA)
	f.write(filepath.Join(from, "g.job.ts"), srcG)
	if render {
		needRender(t)
		if _, err := gate.WriteJobFile(context.Background(), filepath.Join(from, "g.job.ts"), os.Environ(), gate.RenderOptions{}); err != nil {
			t.Fatal(err)
		}
	} else {
		sum, err := job.HashFile(filepath.Join(from, "g.job.ts"))
		if err != nil {
			t.Fatal(err)
		}
		f.write(filepath.Join(from, "g.yaml"), job.Header([]job.Source{{Path: "g.job.ts", Sum: sum}})+bodyG)
	}
	for _, name := range []string{"flow.lifecycle.yaml", "a.yaml", "g.yaml"} {
		b, err := os.ReadFile(filepath.Join(from, name))
		if err != nil {
			t.Fatal(err)
		}
		f.write(filepath.Join(f.jobs, name), string(b))
	}
	f.write(filepath.Join(i.installs, "flow.yaml"), "from: "+from+"\n")
	return i
}

func (i *installFixture) change(jobName, key, in string) Change {
	i.t.Helper()
	v, err := i.s.Job(jobName)
	if err != nil {
		i.t.Fatal(err)
	}
	r, _ := Lookup(LevelJob, key)
	val, err := Parse(r, in)
	if err != nil {
		i.t.Fatal(err)
	}
	return Change{Level: LevelJob, Job: jobName, Key: key, Value: val, Clear: val.Clear, Hash: v.Hash, Hashes: v.Hashes}
}

func (i *installFixture) lcChange(key, in string) Change {
	i.t.Helper()
	v, err := i.s.Lifecycle("flow")
	if err != nil {
		i.t.Fatal(err)
	}
	r, _ := Lookup(LevelLifecycle, key)
	val, err := Parse(r, in)
	if err != nil {
		i.t.Fatal(err)
	}
	return Change{Level: LevelLifecycle, Lifecycle: "flow", Key: key, Value: val, Clear: val.Clear, Hash: v.Hash, Hashes: v.Hashes}
}

// snapshot reads each regular file of the folders, by path.
func snapshot(dirs ...string) map[string]string {
	out := map[string]string{}
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			p := filepath.Join(d, e.Name())
			if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
	}
	return out
}

func (i *installFixture) snap() map[string]string { return snapshot(i.from, i.jobs, i.installs) }

func (i *installFixture) wantNothingChanged(before map[string]string) {
	i.t.Helper()
	if after := i.snap(); !reflect.DeepEqual(before, after) {
		for p, b := range before {
			if after[p] != b {
				i.t.Errorf("%s changed:\n%s\nwas:\n%s", p, after[p], b)
			}
		}
		for p := range after {
			if _, ok := before[p]; !ok {
				i.t.Errorf("%s is new", p)
			}
		}
	}
}

// A job of an installed lifecycle with no source: the install folder gets the change, and then
// the copy in the jobs folder.
func TestSaveInstalledJobWritesBothFiles(t *testing.T) {
	i := newInstalled(t, false)
	v, err := i.s.Job("a")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly != "" || v.File != "a.yaml" || v.Path != filepath.Join(i.from, "a.yaml") || v.From != i.from || v.Lifecycle != "flow" {
		t.Fatalf("view = %+v", v)
	}
	if want := []string{"a.yaml (flow install folder)", "then updates the copy in the jobs folder"}; !reflect.DeepEqual(v.Writes, want) {
		t.Errorf("Writes = %q, want %q", v.Writes, want)
	}
	if len(v.Hashes) != 2 {
		t.Errorf("Hashes = %v, want one for each of two files", v.Hashes)
	}
	res, err := i.s.Save(i.change("a", "limit.daily_cost", "10"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(jobA, "daily_cost: 5", "daily_cost: 10", 1)
	for _, p := range []string{filepath.Join(i.from, "a.yaml"), i.jobFile("a")} {
		if got := i.read(p); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", p, got, want)
		}
	}
	if res.File != "a.yaml" || res.Old != "$5" || res.New != "$10" || res.Rendered {
		t.Errorf("result = %+v", res)
	}
	if len(i.calls) != 2 || i.calls[0] != "announce a.yaml "+lifecycleinstall.HashHex([]byte(want)) || i.calls[1] != "reload" {
		t.Errorf("calls = %v", i.calls)
	}
}

// When the copy in the jobs folder cannot be written, the install folder goes back to its old
// bytes.
func TestSaveInstalledJobUndoesTheInstallFolderWhenTheCopyFails(t *testing.T) {
	i := newInstalled(t, false)
	c := i.change("a", "limit.daily_cost", "10")
	i.s.Announce = func(file, hash string) { i.write(i.jobFile("a"), jobA+"# swapped\n") }
	_, err := i.s.Save(c)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if got := i.read(filepath.Join(i.from, "a.yaml")); got != jobA {
		t.Errorf("the install folder file is %q, want its old bytes", got)
	}
}

// A job that a source renders: the Job tab reads the source. A literal key is editable and shows
// job. A key that code computes shows set in code. A key that the source does not set shows its
// default and adds the key. gate.model is no key of a source.
func TestSourcedJobView(t *testing.T) {
	i := newInstalled(t, false)
	v, err := i.s.Job("g")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly != "" || v.Source != "g.job.ts" || v.File != "g.job.ts" || v.Path != filepath.Join(i.from, "g.job.ts") {
		t.Fatalf("view = %+v", v)
	}
	if want := []string{"g.job.ts (flow install folder)", "then renders it and updates the copy in the jobs folder"}; !reflect.DeepEqual(v.Writes, want) {
		t.Errorf("Writes = %q, want %q", v.Writes, want)
	}
	if len(v.Hashes) != 3 {
		t.Errorf("Hashes = %v, want one for each of three files", v.Hashes)
	}
	got := map[string]RowState{}
	for _, r := range v.Rows {
		got[r.Key] = r
	}
	if r := got["limit.daily_cost"]; !r.Editable || !r.Set || r.From != "job" || r.Value != "$5" {
		t.Errorf("limit.daily_cost = %+v", r)
	}
	if r := got["limit.max_runs"]; r.Editable || r.Why != SetInCode || r.From != "job" || r.Value != "2" {
		t.Errorf("limit.max_runs = %+v", r)
	}
	if r := got["limit.max_cost"]; !r.Editable || r.Set || r.From != "default" {
		t.Errorf("limit.max_cost = %+v", r)
	}
	if r := got["gate.model"]; r.Editable || !strings.Contains(r.Why, "a source has a code gate") {
		t.Errorf("gate.model = %+v", r)
	}
	if r := got["trigger.every"]; !r.Editable || r.Value != "10m" {
		t.Errorf("trigger.every = %+v", r)
	}
}

// A save on a row that code computes is refused, and no file changes.
func TestSaveRefusesAValueThatCodeComputes(t *testing.T) {
	i := newInstalled(t, false)
	before := i.snap()
	v, _ := i.s.Job("g")
	r, _ := Lookup(LevelJob, "limit.max_runs")
	val, _ := Parse(r, "3")
	_, err := i.s.Save(Change{Level: LevelJob, Job: "g", Key: "limit.max_runs", Value: val, Hash: v.Hash, Hashes: v.Hashes})
	if !errors.Is(err, ErrSetInCode) {
		t.Fatalf("error = %v, want ErrSetInCode", err)
	}
	i.wantNothingChanged(before)
	r, _ = Lookup(LevelJob, "gate.model")
	val, _ = Parse(r, "opus")
	if _, err := i.s.Save(Change{Level: LevelJob, Job: "g", Key: "gate.model", Value: val, Hash: v.Hash, Hashes: v.Hashes}); err == nil {
		t.Error("gate.model was saved for a source")
	}
	i.wantNothingChanged(before)
}

// The base checks stop a save when the install folder is not the installed copy, or the source
// is not the last render.
func TestSaveStopsOnABaseCheck(t *testing.T) {
	cases := []struct {
		name  string
		plant func(i *installFixture)
		job   string
		file  string // the file that the message names
	}{
		{"a policy planted in the install folder copy", func(i *installFixture) {
			i.write(filepath.Join(i.from, "a.yaml"), strings.Replace(jobA, "[ls]", "[ls, sh]", 1))
		}, "a", "a.yaml"},
		{"a source planted in the install folder", func(i *installFixture) {
			i.write(filepath.Join(i.from, "g.job.ts"), srcG+"// planted\n")
		}, "g", "g.job.ts"},
		{"a header line rewritten in the install folder copy", func(i *installFixture) {
			b := i.read(filepath.Join(i.from, "g.yaml"))
			i.write(filepath.Join(i.from, "g.yaml"), strings.Replace(b, "sha256:", "sha256:0", 1))
		}, "g", "g.yaml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			i := newInstalled(t, false)
			c.plant(i)
			before := i.snap()
			_, err := i.s.Save(i.change(c.job, "limit.daily_cost", "10"))
			want := "not saved: " + c.file + " changed since the last install or render. Check it, then run cue install."
			if err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
			i.wantNothingChanged(before)
			if len(i.calls) != 0 {
				t.Errorf("calls = %v, want none", i.calls)
			}
		})
	}
}

// A source of the jobs folder with no lifecycle ends its message with the render command.
func TestBaseCheckMessageOfASourcedJob(t *testing.T) {
	f := newFixture(t)
	f.write(filepath.Join(f.jobs, "h.job.ts"), srcG)
	good, _ := job.HashFile(filepath.Join(f.jobs, "h.job.ts"))
	f.write(filepath.Join(f.jobs, "h.yaml"), job.Header([]job.Source{{Path: "h.job.ts", Sum: good}})+bodyG)
	f.write(filepath.Join(f.jobs, "h.job.ts"), srcG+"// edited\n")
	v, err := f.s.Job("h")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := Lookup(LevelJob, "limit.daily_cost")
	val, _ := Parse(r, "10")
	_, err = f.s.Save(Change{Level: LevelJob, Job: "h", Key: r.Key, Value: val, Hash: v.Hash, Hashes: v.Hashes})
	want := "not saved: h.job.ts changed since the last install or render. Check it, then run cue job render h.job.ts."
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// A save of a rendered job writes the source, renders it, and writes both job files.
func TestSaveInstalledSourcedJobRendersAndWritesBoth(t *testing.T) {
	i := newInstalled(t, true)
	res, err := i.s.Save(i.change("g", "limit.daily_cost", "10"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := i.read(filepath.Join(i.from, "g.job.ts")), strings.Replace(srcG, "daily_cost: 5,", "daily_cost: 10,", 1); got != want {
		t.Errorf("g.job.ts:\n%s\nwant:\n%s", got, want)
	}
	inst, copyYAML := i.read(filepath.Join(i.from, "g.yaml")), i.read(i.jobFile("g"))
	if inst != copyYAML {
		t.Errorf("the copy differs from the install folder file:\n%s\n%s", copyYAML, inst)
	}
	j, err := job.LoadFile(i.jobFile("g"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Limit.DailyCost != 10 || j.Limit.MaxRuns != 2 {
		t.Errorf("limit = %+v", j.Limit)
	}
	if has, changed, err := job.SourceChanged(filepath.Join(i.from, "g.yaml")); !has || changed != "" || err != nil {
		t.Errorf("SourceChanged = %v %q %v: the header is not current", has, changed, err)
	}
	if res.File != "g.job.ts" || res.Old != "$5" || res.New != "$10" || !res.Rendered {
		t.Errorf("result = %+v", res)
	}
	if res.Hash != lifecycleinstall.HashHex([]byte(i.read(filepath.Join(i.from, "g.job.ts")))) {
		t.Errorf("the result hash is not the hash of the source")
	}
	// A key that the source does not set is added.
	if _, err := i.s.Save(i.change("g", "limit.max_cost", "2.5")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(i.read(filepath.Join(i.from, "g.job.ts")), "max_cost: 2.5,") {
		t.Errorf("g.job.ts has no max_cost:\n%s", i.read(filepath.Join(i.from, "g.job.ts")))
	}
	if j, _ = job.LoadFile(i.jobFile("g")); j.Limit.MaxCost != 2.5 {
		t.Errorf("max_cost = %v", j.Limit.MaxCost)
	}
	// A clear removes the key from the source.
	if _, err := i.s.Save(i.change("g", "limit.max_cost", "none")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(i.read(filepath.Join(i.from, "g.job.ts")), "max_cost") {
		t.Error("the clear left max_cost in the source")
	}
}

// A source in the jobs folder with no lifecycle: the source, then the job file.
func TestSaveSourcedJobInTheJobsFolder(t *testing.T) {
	needRender(t)
	f := newFixture(t)
	f.write(filepath.Join(f.jobs, "h.job.ts"), srcG)
	if _, err := gate.WriteJobFile(context.Background(), filepath.Join(f.jobs, "h.job.ts"), os.Environ(), gate.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	v, err := f.s.Job("h")
	if err != nil {
		t.Fatal(err)
	}
	if v.From != "" || v.File != "h.job.ts" {
		t.Fatalf("view = %+v", v)
	}
	if want := []string{"h.job.ts", "then renders it and writes h.yaml"}; !reflect.DeepEqual(v.Writes, want) {
		t.Errorf("Writes = %q", v.Writes)
	}
	r, _ := Lookup(LevelJob, "limit.daily_cost")
	val, _ := Parse(r, "7")
	if _, err := f.s.Save(Change{Level: LevelJob, Job: "h", Key: r.Key, Value: val, Hash: v.Hash, Hashes: v.Hashes}); err != nil {
		t.Fatal(err)
	}
	if got := f.read(filepath.Join(f.jobs, "h.job.ts")); !strings.Contains(got, "daily_cost: 7,") {
		t.Errorf("h.job.ts:\n%s", got)
	}
	if j, err := job.LoadFile(filepath.Join(f.jobs, "h.yaml")); err != nil || j.Limit.DailyCost != 7 {
		t.Errorf("h.yaml: %v, %+v", err, j)
	}
}

// A value that the loader refuses leaves every file as it was. A failed copy writes the old source back.
func TestSaveRenderFailureRestoresTheSource(t *testing.T) {
	i := newInstalled(t, true)
	before := i.snap()
	// trigger.every of 5s passes the form and the lexer. The loader of the expected job refuses
	// it before the source is written, so nothing changes.
	_, err := i.s.Save(i.change("g", "trigger.every", "5s"))
	if err == nil || !strings.Contains(err.Error(), "trigger.every must be at least 30s") {
		t.Fatalf("error = %v", err)
	}
	i.wantNothingChanged(before)

	// The copy in the jobs folder changes between the render and the copy.
	c := i.change("g", "limit.daily_cost", "10")
	hookAfterRender = func() { i.write(i.jobFile("g"), "# swapped\n") }
	t.Cleanup(func() { hookAfterRender = nil })
	_, err = i.s.Save(c)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	after := i.snap()
	if after[i.jobFile("g")] != "# swapped\n" {
		t.Error("the swapped file was replaced")
	}
	after[i.jobFile("g")] = before[i.jobFile("g")]
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the source or the install folder file is not as it was:\n%v", after)
	}
}

// A hand edit of the rendered YAML that adds a policy entry under a valid header: the render
// does not have it, so the job check refuses, and the source is as it was.
func TestSaveRefusesAHandEditOfTheRenderedYAML(t *testing.T) {
	i := newInstalled(t, true)
	b := i.read(filepath.Join(i.from, "g.yaml"))
	planted := strings.Replace(b, `"ls"`, `"ls", "cat"`, 1)
	if planted == b {
		t.Fatalf("no policy entry in:\n%s", b)
	}
	i.write(filepath.Join(i.from, "g.yaml"), planted)
	i.write(i.jobFile("g"), planted)
	before := i.snap()
	_, err := i.s.Save(i.change("g", "limit.daily_cost", "10"))
	if err == nil || !strings.Contains(err.Error(), "the render changes more than limit.daily_cost: policy") {
		t.Fatalf("error = %v", err)
	}
	i.wantNothingChanged(before)
}

// A module that the render loads and the header does not list stops the save: a module that
// changed after the base checks, and a package that a planted node_modules gives.
func TestSaveRefusesAModuleThatTheHeaderDoesNotMatch(t *testing.T) {
	needRender(t)
	setup := func(t *testing.T) *installFixture {
		i := newInstalled(t, false)
		src := "import { n } from \"./lib.ts\";\nfunction job(d) { return d; }\nexport default job({\n  version: 1,\n  skill: \"x\",\n  trigger: { every: \"10m\" },\n  policy: { commands: [\"ls\"] },\n  limit: {\n    daily_cost: 5,\n    max_runs: n,\n  },\n});\n"
		lib := "export const n = 2;\ntry { await import(\"pkg\"); } catch {}\n"
		i.write(filepath.Join(i.from, "g.job.ts"), src)
		i.write(filepath.Join(i.from, "lib.ts"), lib)
		if _, err := gate.WriteJobFile(context.Background(), filepath.Join(i.from, "g.job.ts"), os.Environ(), gate.RenderOptions{}); err != nil {
			t.Fatal(err)
		}
		i.write(i.jobFile("g"), i.read(filepath.Join(i.from, "g.yaml")))
		return i
	}
	t.Run("a module swapped after the base checks", func(t *testing.T) {
		i := setup(t)
		c := i.change("g", "limit.daily_cost", "10")
		before := i.snap()
		hookAfterBaseChecks = func() { i.write(filepath.Join(i.from, "lib.ts"), "export const n = 2; // swapped\n") }
		t.Cleanup(func() { hookAfterBaseChecks = nil })
		_, err := i.s.Save(c)
		if err == nil || !strings.Contains(err.Error(), "lib.ts changed during the render") {
			t.Fatalf("error = %v", err)
		}
		after := i.snap()
		if after[filepath.Join(i.from, "lib.ts")] == before[filepath.Join(i.from, "lib.ts")] {
			t.Error("the hook did not swap lib.ts")
		}
		after[filepath.Join(i.from, "lib.ts")] = before[filepath.Join(i.from, "lib.ts")]
		if !reflect.DeepEqual(before, after) {
			t.Errorf("a file changed:\n%v", after)
		}
	})
	t.Run("a package planted in node_modules", func(t *testing.T) {
		i := setup(t)
		pkg := filepath.Join(i.from, "node_modules", "pkg")
		if err := os.MkdirAll(pkg, 0o755); err != nil {
			t.Fatal(err)
		}
		i.write(filepath.Join(pkg, "package.json"), `{"name":"pkg","exports":"./index.mjs"}`)
		i.write(filepath.Join(pkg, "index.mjs"), "export const x = 1;\n")
		before := i.snap()
		_, err := i.s.Save(i.change("g", "limit.daily_cost", "10"))
		if err == nil || !strings.Contains(err.Error(), "which the header does not list") {
			t.Fatalf("error = %v", err)
		}
		i.wantNothingChanged(before)
	})
}

// RaisesCost: the model order, a model with no rank, default, and the numbers.
func TestRaisesCost(t *testing.T) {
	model, _ := Lookup(LevelLifecycle, "model")
	daily, _ := Lookup(LevelLifecycle, "limit.daily_cost")
	runs, _ := Lookup(LevelLifecycle, "limit.max_runs")
	timeout, _ := Lookup(LevelLifecycle, "limit.timeout")
	ttl, _ := Lookup(LevelLifecycle, "limit.waiting_ttl")
	cases := []struct {
		row      Row
		old, new string
		want     bool
	}{
		{model, "sonnet", "opus", true},
		{model, "haiku", "sonnet", true},
		{model, "opus", "sonnet", false},
		{model, "sonnet", "haiku", false},
		{model, "claude-opus-4", "sonnet[1m]", false},
		{model, "SONNET", "Opus", true},
		{model, "sonnet", "sonnet", false},
		{model, "opus", "my-model", true},
		{model, "my-model", "haiku", true},
		{model, "default", "haiku", true},
		{model, "opus", "default", true}, // the clear of model goes to default
		{daily, "$5", "$10", true},
		{daily, "$10", "$5", false},
		{daily, "$5", "none", true}, // a clear that leaves no limit
		{daily, "none", "$5", false},
		{daily, "none", "none", false},
		{runs, "2", "3", true},
		{runs, "3", "2", false},
		{runs, "2", "1", false}, // a clear to the default of 1
		{runs, "1", "2", true},
		{timeout, "20m", "30m", true},
		{timeout, "1h", "30m", false},
		{timeout, "10m", "20m", true}, // a clear to the default of 20m
		{ttl, "1d", "7d", false},      // not a cost row
	}
	for _, c := range cases {
		if got := RaisesCost(c.row, c.old, c.new); got != c.want {
			t.Errorf("RaisesCost(%s, %s, %s) = %v, want %v", c.row.Key, c.old, c.new, got, c.want)
		}
	}
	if r, _ := Lookup(LevelLifecycle, "limit.priority"); RaisesCost(r, "low", "high") {
		t.Error("priority is no cost row")
	}
}

// A lifecycle save writes the install folder file and the copy, sets version to 2 for the first
// model or limit key, and back to 1 for the last clear.
func TestSaveLifecycleSetsTheVersion(t *testing.T) {
	i := newInstalled(t, false)
	res, err := i.s.Save(i.lcChange("model", "opus"))
	if err != nil {
		t.Fatal(err)
	}
	if res.File != "flow.lifecycle.yaml" || res.Old != "default" || res.New != "opus" || res.Key != "model" {
		t.Errorf("result = %+v", res)
	}
	inst, copyFile := i.read(filepath.Join(i.from, "flow.lifecycle.yaml")), i.read(filepath.Join(i.jobs, "flow.lifecycle.yaml"))
	if inst != copyFile {
		t.Errorf("the copy differs:\n%s\n%s", copyFile, inst)
	}
	if !strings.HasPrefix(inst, "version: 2\n") {
		t.Errorf("the file is not version 2:\n%s", inst)
	}
	l, err := job.LoadLifecycleBytes("flow.lifecycle.yaml", []byte(inst))
	if err != nil || l.Model != "opus" || l.Version != 2 {
		t.Fatalf("lifecycle = %+v, %v", l, err)
	}
	if len(i.calls) != 2 || i.calls[0] != "announce flow.lifecycle.yaml "+lifecycleinstall.HashHex([]byte(inst)) || i.calls[1] != "reload" {
		t.Errorf("calls = %v", i.calls)
	}
	// A limit key goes into the file that is already version 2. Version stays 2.
	if _, err := i.s.Save(i.lcChange("limit.daily_cost", "5")); err != nil {
		t.Fatal(err)
	}
	if got := i.read(filepath.Join(i.from, "flow.lifecycle.yaml")); !strings.HasPrefix(got, "version: 2\n") || !strings.Contains(got, "daily_cost: 5") {
		t.Errorf("after a limit:\n%s", got)
	}
	// Each clear removes its key. The last one makes the file version 1 again, as it was.
	for _, key := range []string{"model", "limit.daily_cost"} {
		v, _ := i.s.Lifecycle("flow")
		c := Change{Level: LevelLifecycle, Lifecycle: "flow", Key: key, Clear: true, Hash: v.Hash, Hashes: v.Hashes}
		if _, err := i.s.Save(c); err != nil {
			t.Fatalf("clear %s: %v", key, err)
		}
	}
	if got := i.read(filepath.Join(i.from, "flow.lifecycle.yaml")); got != lcFlow {
		t.Errorf("after the last clear:\n%s\nwant:\n%s", got, lcFlow)
	}
	if got := i.read(filepath.Join(i.jobs, "flow.lifecycle.yaml")); got != lcFlow {
		t.Errorf("the copy after the last clear:\n%s", got)
	}
}

// The Lifecycle view lists the jobs, the jobs that keep their own value, and the shared values.
func TestLifecycleView(t *testing.T) {
	i := newInstalled(t, false)
	v, err := i.s.Lifecycle("flow")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly != "" || v.Lifecycle != "flow" || v.From != i.from || v.File != "flow.lifecycle.yaml" || v.Path != filepath.Join(i.from, "flow.lifecycle.yaml") {
		t.Fatalf("view = %+v", v)
	}
	if !reflect.DeepEqual(v.Jobs, []string{"a", "g"}) {
		t.Errorf("Jobs = %v", v.Jobs)
	}
	// Job a sets model and limit.daily_cost in its own file. Job g sets limit.daily_cost, and its
	// limit.max_runs is 2.
	if !reflect.DeepEqual(v.Own["model"], []string{"a"}) {
		t.Errorf("Own[model] = %v", v.Own["model"])
	}
	if !reflect.DeepEqual(v.Own["limit.daily_cost"], []string{"a", "g"}) {
		t.Errorf("Own[limit.daily_cost] = %v", v.Own["limit.daily_cost"])
	}
	if !reflect.DeepEqual(v.Own["limit.max_runs"], []string{"g"}) {
		t.Errorf("Own[limit.max_runs] = %v", v.Own["limit.max_runs"])
	}
	if len(v.Rows) != 11 || v.Rows[0].Key != "model" || v.Rows[1].Key != "limit.daily_cost" {
		t.Fatalf("rows = %+v", v.Rows)
	}
	for _, r := range v.Rows {
		if !r.Editable || r.Set || r.From != "default" {
			t.Errorf("row %+v", r)
		}
	}
	if len(v.Widens) != 1 || v.Widens[0].Key != "cwd" || !v.Widens[0].Editable || !v.Widens[0].Row.Widens {
		t.Errorf("widens = %+v", v.Widens)
	}
	if len(v.Shared) != 2 || v.Shared[0].Key != "vars" || v.Shared[1].Key != "secrets" {
		t.Errorf("shared = %+v", v.Shared)
	}
	for _, r := range v.Shared {
		if r.Editable || r.Why != EditInFile {
			t.Errorf("shared row %+v is editable", r)
		}
	}
	if want := []string{"flow.lifecycle.yaml (flow install folder)", "then updates the copy in the jobs folder"}; !reflect.DeepEqual(v.Writes, want) {
		t.Errorf("Writes = %q", v.Writes)
	}
}

// A model that the lifecycle gives shows on the Job tab of a job that sets none, and a job with its
// own value keeps it.
func TestJobViewShowsTheValueOfTheLifecycle(t *testing.T) {
	i := newInstalled(t, false)
	if _, err := i.s.Save(i.lcChange("model", "opus")); err != nil {
		t.Fatal(err)
	}
	row := func(name, key string) RowState {
		v, err := i.s.Job(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range v.Rows {
			if r.Key == key {
				return r
			}
		}
		t.Fatalf("no row %s", key)
		return RowState{}
	}
	if r := row("g", "model"); r.Value != "opus" || r.From != "lifecycle" || r.Set {
		t.Errorf("g model = %+v", r)
	}
	if r := row("a", "model"); r.Value != "sonnet" || r.From != "job" || !r.Set {
		t.Errorf("a model = %+v", r)
	}
	// A save on a row from the lifecycle writes the job's own value.
	if _, err := i.s.Save(i.change("a", "limit.timeout", "30m")); err != nil {
		t.Fatal(err)
	}
}

// A lifecycle model that is a flag is refused, for the lifecycle and for the job of a lifecycle.
func TestSaveRefusesAFlagAsAModel(t *testing.T) {
	i := newInstalled(t, false)
	before := i.snap()
	sc, _ := StringScalar("--dangerously-skip-permissions")
	v, _ := i.s.Lifecycle("flow")
	if _, err := i.s.Save(Change{Level: LevelLifecycle, Lifecycle: "flow", Key: "model", Value: Value{Scalar: sc}, Hash: v.Hash, Hashes: v.Hashes}); err == nil {
		t.Error("a flag was saved as the model of a lifecycle")
	}
	jv, _ := i.s.Job("a")
	if _, err := i.s.Save(Change{Level: LevelJob, Job: "a", Key: "model", Value: Value{Scalar: sc}, Hash: jv.Hash, Hashes: jv.Hashes}); err == nil {
		t.Error("a flag was saved as the model of an installed job")
	}
	i.wantNothingChanged(before)
}
