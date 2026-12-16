package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

const testJob = `# my job
version: 1
skill: review # the skill
trigger:
  every: 10m
policy:
  commands: [ls]
limit:
  max_runs: 2
  daily_cost: 5 # a day
model: sonnet
`

const testConfig = "# cue config\nmax_runs: 4 # slots\ndaily_cost: 20\n"

// fixture is a store on a config folder with one job and a config.yaml.
type fixture struct {
	t     *testing.T
	s     *Store
	dir   string
	cfg   string
	jobs  string
	calls []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, dir: dir, cfg: filepath.Join(dir, "config.yaml"), jobs: filepath.Join(dir, "jobs")}
	if err := os.MkdirAll(f.jobs, 0o755); err != nil {
		t.Fatal(err)
	}
	f.write(f.cfg, testConfig)
	f.write(filepath.Join(f.jobs, "board.yaml"), testJob)
	f.s = &Store{ConfigFile: f.cfg, JobsDir: f.jobs}
	f.s.Announce = func(file, hash string) { f.calls = append(f.calls, "announce "+file+" "+hash) }
	f.s.Reload = func() error { f.calls = append(f.calls, "reload"); return nil }
	return f
}

func (f *fixture) write(path, body string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(path string) string {
	f.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) jobFile(name string) string { return filepath.Join(f.jobs, name+".yaml") }

func (f *fixture) jobChange(key, in string) Change {
	f.t.Helper()
	v, err := f.s.Job("board")
	if err != nil {
		f.t.Fatal(err)
	}
	r, _ := Lookup(LevelJob, key)
	val, err := Parse(r, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return Change{Level: LevelJob, Job: "board", Key: key, Value: val, Clear: val.Clear, Hash: v.Hash}
}

func (f *fixture) globalChange(key, in string) Change {
	f.t.Helper()
	v, err := f.s.Global()
	if err != nil {
		f.t.Fatal(err)
	}
	r, _ := Lookup(LevelGlobal, key)
	val, err := Parse(r, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return Change{Level: LevelGlobal, Key: key, Value: val, Clear: val.Clear, Hash: v.Hash}
}

func TestSaveJobWritesOnlyTheValue(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.jobChange("limit.daily_cost", "10"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(testJob, "daily_cost: 5 # a day", "daily_cost: 10 # a day", 1)
	if got := f.read(f.jobFile("board")); got != want {
		t.Errorf("job file:\n%s\nwant:\n%s", got, want)
	}
	if res.File != "board.yaml" || res.Old != "$5" || res.New != "$10" || res.Key != "limit.daily_cost" {
		t.Errorf("result = %+v", res)
	}
	if res.Hash != lifecycleinstall.HashHex([]byte(want)) {
		t.Errorf("result hash %s is not the hash of the new bytes", res.Hash)
	}
	if f.read(f.cfg) != testConfig {
		t.Error("config.yaml changed after a job save")
	}
	// The announce comes first, with the hash of the new bytes, and then the reload.
	if len(f.calls) != 2 || f.calls[0] != "announce board.yaml "+res.Hash || f.calls[1] != "reload" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestSaveGlobalWritesOnlyTheValue(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.globalChange("max_runs", "6"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.read(f.cfg), strings.Replace(testConfig, "max_runs: 4 # slots", "max_runs: 6 # slots", 1); got != want {
		t.Errorf("config.yaml:\n%s\nwant:\n%s", got, want)
	}
	if res.File != "config.yaml" || res.Old != "4" || res.New != "6" {
		t.Errorf("result = %+v", res)
	}
}

func TestSaveCreatesConfigFile(t *testing.T) {
	f := newFixture(t)
	os.Remove(f.cfg)
	if _, err := f.s.Save(f.globalChange("max_runs", "6")); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.cfg); got != "max_runs: 6\n" {
		t.Errorf("config.yaml = %q", got)
	}
}

func TestSaveClearShowsTheDefault(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.jobChange("limit.daily_cost", "none"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := f.read(f.jobFile("board")), strings.Replace(testJob, "  daily_cost: 5 # a day\n", "", 1); got != want {
		t.Errorf("job file:\n%s\nwant:\n%s", got, want)
	}
	if res.Old != "$5" || res.New != "none" {
		t.Errorf("result = %+v", res)
	}
	v, _ := f.s.Job("board")
	for _, r := range v.Rows {
		if r.Key == "limit.daily_cost" && (r.From != "default" || r.Set) {
			t.Errorf("row after a clear = %+v", r)
		}
	}
}

func TestSaveDaemonDown(t *testing.T) {
	f := newFixture(t)
	f.s.Reload = func() error { return errors.New("no daemon") }
	res, err := f.s.Save(f.globalChange("max_runs", "6"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.DaemonDown {
		t.Error("DaemonDown is false")
	}
	if !strings.Contains(f.read(f.cfg), "max_runs: 6") {
		t.Error("the file is not saved")
	}
}

func TestJobViewShowsValuesAndSources(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Job("board")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly != "" || v.LoadErr != "" || v.File != "board.yaml" {
		t.Fatalf("view = %+v", v)
	}
	got := map[string]RowState{}
	for _, r := range v.Rows {
		got[r.Key] = r
	}
	check := func(key, value, from string, set bool) {
		t.Helper()
		r := got[key]
		if r.Value != value || r.From != from || r.Set != set || !r.Editable {
			t.Errorf("%s = %+v, want %s from %s (set %v)", key, r, value, from, set)
		}
	}
	check("limit.daily_cost", "$5", "job", true)
	check("limit.max_runs", "2", "job", true)
	check("limit.max_cost", "none", "default", false)
	check("limit.timeout", "20m", "default", false)
	check("model", "sonnet", "job", true)
	check("trigger.every", "10m", "job", true)
	check("gate.model", "none", "default", false)
	if len(v.Widens) != 5 {
		t.Fatalf("%d widening rows, want 5", len(v.Widens))
	}
	want := map[string]string{"permission": "auto", "policy": "1 entry", "cwd": "none", "gate.env": "none", "mcp_servers": "none"}
	for _, r := range v.Widens {
		if !r.Editable || r.Why != "" || !r.Row.Widens || r.Value != want[r.Key] {
			t.Errorf("widening row %+v, want it editable with the value %q", r, want[r.Key])
		}
	}
}

func TestGlobalViewShowsValuesAndSources(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Global()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]RowState{}
	for _, r := range v.Rows {
		got[r.Key] = r
	}
	if r := got["max_runs"]; r.Value != "4" || r.From != "global" || !r.Set {
		t.Errorf("max_runs = %+v", r)
	}
	if r := got["max_gates"]; r.Value != "2" || r.From != "default" || r.Set {
		t.Errorf("max_gates = %+v", r)
	}
	if r := got["max_runs_per_hour"]; r.Value != "none" {
		t.Errorf("max_runs_per_hour = %+v", r)
	}
	if r := got["keep_runs"]; r.Value != "30d" {
		t.Errorf("keep_runs = %+v", r)
	}
}

func TestGlobalViewOfABrokenFile(t *testing.T) {
	f := newFixture(t)
	f.write(f.cfg, "max_runs: [x\n")
	v, err := f.s.Global()
	if err != nil {
		t.Fatal(err)
	}
	if v.LoadErr == "" {
		t.Error("no load error")
	}
	for _, r := range v.Rows {
		if r.Editable {
			t.Errorf("%s is editable in a broken file", r.Key)
		}
	}
}

func TestRowsOfAFlowMappingParentSayEditInFile(t *testing.T) {
	f := newFixture(t)
	f.write(f.jobFile("flow"), "version: 1\nskill: s\ntrigger: {every: 10m}\nlimit: {daily_cost: 5}\npolicy: {commands: [ls]}\n")
	v, err := f.s.Job("flow")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Rows {
		if r.Key == "limit.daily_cost" || r.Key == "trigger.every" {
			if r.Editable || !strings.HasPrefix(r.Why, EditInFile+": ") {
				t.Errorf("%s = %+v", r.Key, r)
			}
		}
		if r.Key == "model" && !r.Editable {
			t.Errorf("model is not editable: %+v", r)
		}
	}
}

// A job file that names a source other than its own <job>.job.ts is not a job that a render of
// its own source wrote, so the app does not write it.
func TestRenderedFromAnotherSourceIsReadOnly(t *testing.T) {
	f := newFixture(t)
	body := "# source other.job.ts sha256:abc\n" + testJob
	f.write(f.jobFile("gen"), body)
	v, err := f.s.Job("gen")
	if err != nil {
		t.Fatal(err)
	}
	if want := "gen.yaml is rendered from other.job.ts, not from gen.job.ts. Edit it in the file."; v.ReadOnly != want {
		t.Errorf("ReadOnly = %q", v.ReadOnly)
	}
	for _, r := range v.Rows {
		if r.Editable || r.Why != EditInFile {
			t.Errorf("%s = %+v", r.Key, r)
		}
	}
	_, err = f.s.Save(Change{Level: LevelJob, Job: "gen", Key: "model", Value: Value{Scalar: mustScalar(t, "opus")}, Hash: lifecycleinstall.HashHex([]byte(body))})
	if !errors.Is(err, ErrReadOnly) {
		t.Errorf("Save of a rendered job: %v", err)
	}
}

// A lifecycle that was installed before cue recorded its folder gets the refusal text, on the
// Job tab and on the Lifecycle tab. Nothing is written.
func TestLifecycleWithNoRecordIsReadOnly(t *testing.T) {
	f := newFixture(t)
	f.s.InstallsDir = filepath.Join(f.dir, "installs")
	lc := "version: 1\nname: flow\nstages:\n  - {job: board, approve: none}\n"
	f.write(filepath.Join(f.jobs, "flow.lifecycle.yaml"), lc)
	want := "flow was installed before cue recorded its folder. Run cue install lifecycle:flow --from <dir> once, then try again."
	v, err := f.s.Job("board")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly != want {
		t.Errorf("ReadOnly = %q, want %q", v.ReadOnly, want)
	}
	for _, r := range v.Rows {
		if r.Editable || r.Why != EditInFile {
			t.Errorf("%s is editable in a lifecycle job with no record: %+v", r.Key, r)
		}
	}
	lv, err := f.s.Lifecycle("flow")
	if err != nil {
		t.Fatal(err)
	}
	if lv.ReadOnly != want {
		t.Errorf("Lifecycle ReadOnly = %q", lv.ReadOnly)
	}
	_, err = f.s.Save(Change{Level: LevelJob, Job: "board", Key: "model", Value: Value{Scalar: mustScalar(t, "opus")}, Hash: v.Hash})
	if !errors.Is(err, ErrReadOnly) || !strings.Contains(err.Error(), want) {
		t.Errorf("Save: %v", err)
	}
	if f.read(f.jobFile("board")) != testJob || f.read(filepath.Join(f.jobs, "flow.lifecycle.yaml")) != lc {
		t.Error("a file changed")
	}
}

func TestSaveRefusesAStaleHash(t *testing.T) {
	f := newFixture(t)
	c := f.jobChange("limit.daily_cost", "10")
	f.write(f.jobFile("board"), testJob+"# edited by hand\n")
	_, err := f.s.Save(c)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if got := f.read(f.jobFile("board")); got != testJob+"# edited by hand\n" {
		t.Errorf("the file changed: %q", got)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want none", f.calls)
	}
}

func TestSaveRefusesAFileThatFailsTheLoader(t *testing.T) {
	f := newFixture(t)
	// trigger.every must be at least 30s: the loader of cue job load refuses the new file.
	c := f.jobChange("trigger.every", "5s")
	_, err := f.s.Save(c)
	if err == nil || !strings.Contains(err.Error(), "trigger.every") {
		t.Fatalf("error = %v", err)
	}
	if f.read(f.jobFile("board")) != testJob {
		t.Error("the file changed")
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v, want none", f.calls)
	}
}

func TestSaveRefusesABadConfigValue(t *testing.T) {
	f := newFixture(t)
	sc, _ := StringScalar("many")
	v, _ := f.s.Global()
	_, err := f.s.Save(Change{Level: LevelGlobal, Key: "max_runs", Value: Value{Scalar: sc}, Hash: v.Hash})
	if err == nil {
		t.Fatal("a text value for max_runs was saved")
	}
	if f.read(f.cfg) != testConfig {
		t.Error("config.yaml changed")
	}
}

func TestSaveUnknownRow(t *testing.T) {
	f := newFixture(t)
	v, _ := f.s.Global()
	if _, err := f.s.Save(Change{Level: LevelGlobal, Key: "path", Value: Value{Scalar: mustScalar(t, "/bin")}, Hash: v.Hash}); err == nil {
		t.Error("a row that stays in the file was saved")
	}
	if _, err := f.s.Save(Change{Level: LevelJob, Job: "board", Key: "permission", Value: Value{Scalar: mustScalar(t, "auto")}, Hash: v.Hash}); err == nil {
		t.Error("a widening row was saved")
	}
}

// An undo puts the file back byte for byte: a cleared key returns to its line, with its
// comment.
func TestUndoPutsTheFileBack(t *testing.T) {
	f := newFixture(t)
	clear := f.globalChange("max_runs", "6")
	clear.Clear = true
	res, err := f.s.Save(clear)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.read(f.cfg), "max_runs") || res.Undo == nil {
		t.Fatalf("the clear did not clear, or has no undo:\n%s", f.read(f.cfg))
	}
	if _, err := f.s.Save(*res.Undo); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.cfg); got != testConfig {
		t.Errorf("config.yaml after the undo:\n%s\nwant:\n%s", got, testConfig)
	}
	clearJob := f.jobChange("limit.daily_cost", "6")
	clearJob.Clear = true
	res, err = f.s.Save(clearJob)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Save(*res.Undo); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); got != testJob {
		t.Errorf("the job file after the undo:\n%s\nwant:\n%s", got, testJob)
	}
	// A hand edit after the save makes the undo fail and changes nothing.
	res, err = f.s.Save(f.globalChange("max_runs", "6"))
	if err != nil {
		t.Fatal(err)
	}
	edited := f.read(f.cfg) + "# hand edit\n"
	f.write(f.cfg, edited)
	if _, err := f.s.Save(*res.Undo); !errors.Is(err, ErrConflict) || f.read(f.cfg) != edited {
		t.Errorf("an undo over a hand edit: %v", err)
	}
}
