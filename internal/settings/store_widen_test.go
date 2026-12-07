package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// jobChangeOf makes a change of the job board with the hashes of its view.
func (f *fixture) jobChangeOf(key string, v Value, confirm string) Change {
	f.t.Helper()
	view, err := f.s.Job("board")
	if err != nil {
		f.t.Fatal(err)
	}
	return Change{Level: LevelJob, Job: "board", Key: key, Value: v, Clear: v.Clear, Hash: view.Hash, Hashes: view.Hashes, Confirm: confirm}
}

func lists(g string, entries ...string) Value { return Value{Lists: map[string][]string{g: entries}} }

func scalarOf(t *testing.T, key, in string) Value {
	t.Helper()
	r, _ := Lookup(LevelJob, key)
	v, err := Parse(r, in)
	if err != nil {
		t.Fatalf("Parse(%s, %q): %v", key, in, err)
	}
	return v
}

func (f *fixture) wantNoSideEffects(before string) {
	f.t.Helper()
	if got := f.read(f.jobFile("board")); got != before {
		f.t.Errorf("the job file changed:\n%s", got)
	}
	if len(f.calls) != 0 {
		f.t.Errorf("calls = %v, want none", f.calls)
	}
}

// A widening save needs the exact name. Check returns the same Widening and writes nothing.
func TestSaveWideningNeedsTheName(t *testing.T) {
	f := newFixture(t)
	c := f.jobChangeOf("policy", lists("commands", "ls", "git status"), "")
	w, err := f.s.Check(c)
	if err != nil || w == nil {
		t.Fatalf("Check = %v, %v", w, err)
	}
	f.wantNoSideEffects(testJob)
	if w.Expect != "board" || len(w.Items) != 1 || w.Items[0].Text != "+ policy.commands: git status" {
		t.Errorf("widening = %+v", w)
	}
	_, err = f.s.Save(c)
	var nc *NeedsConfirm
	if !errors.As(err, &nc) {
		t.Fatalf("error = %v, want NeedsConfirm", err)
	}
	if !reflect.DeepEqual(nc.W, *w) {
		t.Errorf("Check and Save gave different widenings:\n%+v\n%+v", w, nc.W)
	}
	f.wantNoSideEffects(testJob)

	c.Confirm = "board"
	res, err := f.s.Save(c)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(testJob, "commands: [ls]", "commands: [ls, git status]", 1)
	if got := f.read(f.jobFile("board")); got != want {
		t.Errorf("job file:\n%s\nwant:\n%s", got, want)
	}
	if res.Old != "1 entry" || res.New != "2 entries" || res.Key != "policy" {
		t.Errorf("result = %+v", res)
	}
	if len(f.calls) != 2 || f.calls[1] != "reload" {
		t.Errorf("calls = %v", f.calls)
	}
}

// A wrong name writes nothing, runs nothing, and tells nobody.
func TestSaveWideningRefusesEveryWrongName(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"", "Board", "BOARD", "board ", " board", "other", "global", "dev-cue", "board\n", "board\x00", "boar", "board2"} {
		c := f.jobChangeOf("policy", lists("commands", "ls", "git status"), name)
		_, err := f.s.Save(c)
		var nc *NeedsConfirm
		if !errors.As(err, &nc) {
			t.Errorf("Confirm %q: error = %v, want NeedsConfirm", name, err)
		}
		f.wantNoSideEffects(testJob)
	}
}

// A removal needs no name. The undo of a widening change is a removal.
func TestSaveRemovalAndUndoNeedNoConfirm(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.jobChangeOf("policy", lists("commands", "ls", "git status"), "board"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Undo == nil || !reflect.DeepEqual(res.Undo.Value.Lists["commands"], []string{"ls"}) || res.Undo.Clear || res.Undo.Confirm != "" {
		t.Fatalf("undo = %+v", res.Undo)
	}
	if res.Undo.Level != LevelJob || res.Undo.Job != "board" || res.Undo.Key != "policy" {
		t.Errorf("undo = %+v", res.Undo)
	}
	if want := lifecycleinstall.HashHex([]byte(f.read(f.jobFile("board")))); res.Undo.Hash != want || res.Undo.Hashes[f.jobFile("board")] != want {
		t.Errorf("undo hashes = %q %v, want %s", res.Undo.Hash, res.Undo.Hashes, want)
	}
	if _, err := f.s.Save(*res.Undo); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := f.read(f.jobFile("board")); got != testJob {
		t.Errorf("job file after the undo:\n%s", got)
	}
}

// The undo of a key that the file did not set is a clear.
func TestUndoOfAnUnsetKeyIsAClear(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.jobChangeOf("permission", scalarOf(t, "permission", "ask"), ""))
	if err != nil {
		t.Fatal(err)
	}
	if want := testJob + "permission: ask\n"; f.read(f.jobFile("board")) != want {
		t.Errorf("job file:\n%s", f.read(f.jobFile("board")))
	}
	if res.Undo == nil || !res.Undo.Clear {
		t.Fatalf("undo = %+v", res.Undo)
	}
	// The undo goes back to auto, which asks less, so it needs the name.
	if _, err := f.s.Save(*res.Undo); err == nil {
		t.Error("an undo that widens was saved with no name")
	} else {
		var nc *NeedsConfirm
		if !errors.As(err, &nc) {
			t.Errorf("error = %v", err)
		}
	}
	u := *res.Undo
	u.Confirm = "board"
	if _, err := f.s.Save(u); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); got != testJob {
		t.Errorf("job file after the undo:\n%s", got)
	}
}

// An undo whose files changed on disk writes nothing and says that the file changed.
func TestUndoAfterAHandEditConflicts(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.Save(f.jobChangeOf("model", scalarOf(t, "model", "opus"), ""))
	if err != nil {
		t.Fatal(err)
	}
	edited := f.read(f.jobFile("board")) + "# by hand\n"
	f.write(f.jobFile("board"), edited)
	f.calls = nil
	if _, err := f.s.Save(*res.Undo); !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	f.wantNoSideEffects(edited)
}

// permission: a mode that asks more needs no name, and one that asks less does.
func TestSavePermission(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.Save(f.jobChangeOf("permission", scalarOf(t, "permission", "plan"), "")); err != nil {
		t.Fatal(err)
	}
	c := f.jobChangeOf("permission", scalarOf(t, "permission", "dontAsk"), "")
	w, err := f.s.Check(c)
	if err != nil || w == nil || len(w.Items) != 1 || w.Items[0].Text != "~ permission: plan → dontAsk" {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	before := f.read(f.jobFile("board"))
	f.calls = nil
	if _, err := f.s.Save(c); err == nil {
		t.Fatal("a mode that asks less was saved with no name")
	}
	f.wantNoSideEffects(before)
	c.Confirm = "board"
	if _, err := f.s.Save(c); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); !strings.Contains(got, "permission: dontAsk\n") || strings.Contains(got, "plan") {
		t.Errorf("job file:\n%s", got)
	}
	// A clear goes to auto: it widens.
	cc := f.jobChangeOf("permission", Value{Clear: true}, "")
	if _, err := f.s.Save(cc); err == nil {
		t.Error("a clear of permission was saved with no name")
	}
}

// cwd: any change asks, and a clear asks too.
func TestSaveCwd(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	c := f.jobChangeOf("cwd", scalarOf(t, "cwd", dir), "")
	w, err := f.s.Check(c)
	if err != nil || w == nil || len(w.Items) != 1 || w.Items[0].Text != "~ cwd: none → "+dir {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	if _, err := f.s.Save(c); err == nil {
		t.Fatal("a cwd was saved with no name")
	}
	f.wantNoSideEffects(testJob)
	c.Confirm = "board"
	if _, err := f.s.Save(c); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); !strings.HasSuffix(got, "cwd: "+dir+"\n") {
		t.Errorf("job file:\n%s", got)
	}
	cc := f.jobChangeOf("cwd", Value{Clear: true}, "")
	if _, err := f.s.Save(cc); err == nil {
		t.Error("a clear of cwd was saved with no name")
	}
	cc.Confirm = "board"
	if _, err := f.s.Save(cc); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); got != testJob {
		t.Errorf("job file after the clear:\n%s", got)
	}
}

const gatedJob = `version: 1
skill: x
trigger:
  every: 10m
gate:
  command: [echo, hi]
  protocol: 2
policy:
  commands: [ls]
`

// gate.env: a name needs a source in config.yaml and a name that is an environment variable.
func TestSaveGateEnv(t *testing.T) {
	f := newFixture(t)
	f.write(filepath.Join(f.jobs, "gated.yaml"), gatedJob)
	f.write(f.cfg, testConfig+"secrets:\n  GH_TOKEN: env:GH_TOKEN\n")
	view := func() *View {
		v, err := f.s.Job("gated")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	change := func(confirm string, names ...string) Change {
		v := view()
		return Change{Level: LevelJob, Job: "gated", Key: "gate.env", Value: Value{List: names}, Hash: v.Hash, Hashes: v.Hashes, Confirm: confirm}
	}
	c := change("", "GH_TOKEN")
	w, err := f.s.Check(c)
	if err != nil || w == nil || w.Expect != "gated" || w.Items[0].Text != "+ gate.env: GH_TOKEN" {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	if _, err := f.s.Save(c); err == nil {
		t.Fatal("a secret name was saved with no confirm")
	}
	c.Confirm = "gated"
	if _, err := f.s.Save(c); err != nil {
		t.Fatal(err)
	}
	if got := f.read(filepath.Join(f.jobs, "gated.yaml")); got != strings.Replace(gatedJob, "  protocol: 2\n", "  protocol: 2\n  env:\n    - GH_TOKEN\n", 1) {
		t.Errorf("job file:\n%s", got)
	}
	// A lowercase name is not an environment variable name.
	if _, err := f.s.Check(change("", "GH_TOKEN", "lower")); err == nil || !strings.Contains(err.Error(), "is not an environment variable name") {
		t.Errorf("a lowercase name: %v", err)
	}
	// A name that has no source in config.yaml fails the check of cue validate, where the platform can tell.
	if err := config.CheckSource("NOSUCH", config.SecretSource{}); err != nil {
		_, cerr := f.s.Check(change("", "GH_TOKEN", "NOSUCH"))
		if cerr == nil || !strings.Contains(cerr.Error(), "NOSUCH") {
			t.Errorf("a name with no source: %v", cerr)
		}
		pc := Change{Level: LevelJob, Job: "gated", Key: "policy", Value: lists("env", "NOSUCH"), Hash: view().Hash, Hashes: view().Hashes, Confirm: "gated"}
		if _, serr := f.s.Save(pc); serr == nil {
			t.Error("a policy.env name with no source was saved")
		}
	}
	// A name that is already in the job is not checked again.
	f.write(f.cfg, testConfig)
	again := change("gated", "GH_TOKEN")
	if _, err := f.s.Check(again); err != nil {
		t.Errorf("a name that the job already had: %v", err)
	}
}

// The servers: a line has a name, a command, and arguments. A server that did not change keeps its
// env. A changed one loses it, and the confirm says so.
func TestSaveServers(t *testing.T) {
	f := newFixture(t)
	c := f.jobChangeOf("mcp_servers", Value{Servers: []Server{{Name: "board", Command: "node", Args: []string{"mcp.js"}}}}, "")
	w, err := f.s.Check(c)
	if err != nil || w == nil || w.Items[0].Text != "+ mcp_servers.board: node mcp.js" {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	c.Confirm = "board"
	res, err := f.s.Save(c)
	if err != nil {
		t.Fatal(err)
	}
	if want := testJob + "mcp_servers:\n  board:\n    command: node\n    args: [mcp.js]\n"; f.read(f.jobFile("board")) != want {
		t.Errorf("job file:\n%s", f.read(f.jobFile("board")))
	}
	if res.Undo == nil || !res.Undo.Clear {
		t.Errorf("undo of a new block = %+v", res.Undo)
	}

	withEnv := testJob + "mcp_servers:\n  board:\n    command: node\n    args: [mcp.js]\n    env:\n      K: v\n  other:\n    command: npx\n"
	f.write(f.jobFile("board"), withEnv)
	servers := func(more ...Server) Value {
		return Value{Servers: append([]Server{{Name: "board", Command: "node", Args: []string{"mcp.js"}}, {Name: "other", Command: "npx"}}, more...)}
	}
	res, err = f.s.Save(f.jobChangeOf("mcp_servers", servers(Server{Name: "third", Command: "cat"}), "board"))
	if err != nil {
		t.Fatal(err)
	}
	j, err := job.LoadFile(f.jobFile("board"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(j.MCPServers["board"].Env, map[string]string{"K": "v"}) || j.MCPServers["third"].Command != "cat" || len(j.MCPServers) != 3 {
		t.Errorf("servers = %+v", j.MCPServers)
	}
	// The undo carries the old servers, with their env.
	if res.Undo == nil || len(res.Undo.Value.Servers) != 2 || res.Undo.Value.Servers[0].Env["K"] != "v" {
		t.Fatalf("undo = %+v", res.Undo)
	}
	if _, err := f.s.Save(*res.Undo); err != nil {
		t.Fatal(err)
	}
	if got := f.read(f.jobFile("board")); got != withEnv {
		t.Errorf("job file after the undo:\n%s\nwant:\n%s", got, withEnv)
	}

	// A changed server loses its env, and the confirm names it.
	changed := Value{Servers: []Server{{Name: "board", Command: "node", Args: []string{"other.js"}}, {Name: "other", Command: "npx"}}}
	cc := f.jobChangeOf("mcp_servers", changed, "")
	w, err = f.s.Check(cc)
	if err != nil || w == nil || len(w.Items) != 1 || !strings.HasSuffix(w.Items[0].Text, "(its env is dropped)") {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	// Clearing the servers gives the run every server of the Claude Code setup.
	clr := f.jobChangeOf("mcp_servers", Value{Clear: true}, "")
	w, err = f.s.Check(clr)
	if err != nil || w == nil || w.Items[0].Text != "− mcp_servers: all servers" {
		t.Fatalf("Check of a clear = %+v, %v", w, err)
	}
}

// The mcp_servers row of a job that a source renders shows edit in file.
func TestServersRowOfASourceIsEditInFile(t *testing.T) {
	i := newInstalled(t, false)
	v, err := i.s.Job("g")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Widens {
		switch r.Key {
		case "mcp_servers":
			if r.Editable || !strings.HasPrefix(r.Why, EditInFile+":") {
				t.Errorf("mcp_servers = %+v", r)
			}
		case "permission", "cwd", "gate.env", "policy":
			if !r.Editable && r.Why != SetInCode && r.Key != "gate.env" {
				t.Errorf("%s = %+v", r.Key, r)
			}
		}
	}
	c := Change{Level: LevelJob, Job: "g", Key: "mcp_servers", Value: Value{Servers: []Server{{Name: "a", Command: "b"}}}, Hash: v.Hash, Hashes: v.Hashes, Confirm: "g"}
	before := i.snap()
	if _, err := i.s.Save(c); err == nil {
		t.Error("the servers of a source were saved")
	}
	i.wantNothingChanged(before)
}

// A widening save of an installed job needs the name before any file is written.
func TestSaveInstalledWideningNeedsTheName(t *testing.T) {
	i := newInstalled(t, false)
	// A block file, so that the writer can change the policy.
	block := "version: 1\nskill: x\ntrigger:\n  every: 10m\npolicy:\n  commands:\n    - ls\nmodel: sonnet\n"
	i.write(filepath.Join(i.from, "a.yaml"), block)
	i.write(i.jobFile("a"), block)
	v, _ := i.s.Job("a")
	c := Change{Level: LevelJob, Job: "a", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes}
	if w, err := i.s.Check(c); err != nil || w == nil || w.Expect != "a" {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	before := i.snap()
	for _, name := range []string{"", "flow", "g", "A"} {
		c.Confirm = name
		_, err := i.s.Save(c)
		var nc *NeedsConfirm
		if !errors.As(err, &nc) {
			t.Errorf("Confirm %q: error = %v, want NeedsConfirm", name, err)
		}
		i.wantNothingChanged(before)
	}
	c.Confirm = "a"
	if _, err := i.s.Save(c); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(block, "    - ls\n", "    - ls\n    - cat\n", 1)
	for _, p := range []string{filepath.Join(i.from, "a.yaml"), i.jobFile("a")} {
		if got := i.read(p); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", p, got, want)
		}
	}
	i.calls = nil
	// A planted entry in the install folder, with the right name: the base check refuses it.
	planted := strings.Replace(want, "    - cat\n", "    - cat\n    - sh\n", 1)
	i.write(filepath.Join(i.from, "a.yaml"), planted)
	before = i.snap()
	v, _ = i.s.Job("a")
	c2 := Change{Level: LevelJob, Job: "a", Key: "model", Value: scalarOf(t, "model", "opus"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "a"}
	if _, err := i.s.Save(c2); err == nil {
		t.Error("a save went through with a planted install folder file")
	}
	i.wantNothingChanged(before)
	if len(i.calls) != 0 {
		t.Errorf("calls = %v", i.calls)
	}
}

// A sourced job: the check and the confirm come before the source is written and rendered.
func TestSaveSourcedWideningNeedsTheNameBeforeAnyWrite(t *testing.T) {
	i := newInstalled(t, false)
	v, _ := i.s.Job("g")
	c := Change{Level: LevelJob, Job: "g", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes}
	w, err := i.s.Check(c)
	if err != nil || w == nil || w.Expect != "g" || w.Items[0].Text != "+ policy.commands: cat" {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	before := i.snap()
	if _, err := i.s.Save(c); err == nil {
		t.Fatal("a sourced job was saved with no name")
	}
	i.wantNothingChanged(before)
	if len(i.calls) != 0 {
		t.Errorf("calls = %v", i.calls)
	}
}

// A sourced job with Node: the render of the widening save equals the expected job.
func TestSaveSourcedWideningRenders(t *testing.T) {
	i := newInstalled(t, true)
	v, _ := i.s.Job("g")
	c := Change{Level: LevelJob, Job: "g", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "g"}
	res, err := i.s.Save(c)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Rendered || res.Undo == nil || !reflect.DeepEqual(res.Undo.Value.Lists["commands"], []string{"ls"}) {
		t.Errorf("result = %+v", res)
	}
	src := i.read(filepath.Join(i.from, "g.job.ts"))
	if !strings.Contains(src, `commands: ["ls","cat"]`) {
		t.Errorf("source:\n%s", src)
	}
	j, err := job.LoadFile(filepath.Join(i.jobs, "g.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(j.Policy.Commands, []string{"ls", "cat"}) {
		t.Errorf("commands = %v", j.Policy.Commands)
	}
	// The undo is a removal, so it needs no name, and its hashes are those of the files now.
	if _, err := i.s.Save(*res.Undo); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if src := i.read(filepath.Join(i.from, "g.job.ts")); !strings.Contains(src, `commands: ["ls"]`) {
		t.Errorf("source after the undo:\n%s", src)
	}
}

// The lifecycle cwd: the confirm names the jobs that change, and asks for the lifecycle name.
func TestSaveLifecycleCwdWidening(t *testing.T) {
	i := newInstalled(t, false)
	dir2 := t.TempDir()
	// Job a sets its own cwd in both folders.
	own := jobA + "cwd: " + dir2 + "\n"
	i.write(filepath.Join(i.from, "a.yaml"), own)
	i.write(i.jobFile("a"), own)
	dir := t.TempDir()
	c := i.lcChange("cwd", dir)
	w, err := i.s.Check(c)
	if err != nil || w == nil {
		t.Fatalf("Check = %+v, %v", w, err)
	}
	if w.Expect != "flow" || !reflect.DeepEqual(w.Jobs, []string{"g"}) || w.JobsLine() != "1 job changes: g" {
		t.Errorf("widening = %+v", w)
	}
	before := i.snap()
	for _, name := range []string{"", "g", "a", "global", "Flow", "flow "} {
		c.Confirm = name
		if _, err := i.s.Save(c); err == nil {
			t.Errorf("Confirm %q: saved", name)
		}
		i.wantNothingChanged(before)
	}
	c.Confirm = "flow"
	res, err := i.s.Save(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(i.from, "flow.lifecycle.yaml"), filepath.Join(i.jobs, "flow.lifecycle.yaml")} {
		if got := i.read(p); !strings.HasSuffix(got, "cwd: "+dir+"\n") {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	// The undo of a new key is a clear, and a clear of cwd widens again.
	if res.Undo == nil || !res.Undo.Clear || res.Undo.Lifecycle != "flow" || res.Undo.Level != LevelLifecycle {
		t.Fatalf("undo = %+v", res.Undo)
	}
	if _, err := i.s.Save(*res.Undo); err == nil {
		t.Error("the undo of a cwd was saved with no name")
	}
}

// With the lifecycle cwd set, a job that has its own cwd keeps it, and the job tab shows where the
// value comes from.
func TestLifecycleCwdOnTheJobTab(t *testing.T) {
	i := newInstalled(t, false)
	dir := t.TempDir()
	c := i.lcChange("cwd", dir)
	c.Confirm = "flow"
	if _, err := i.s.Save(c); err != nil {
		t.Fatal(err)
	}
	v, err := i.s.Job("a")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Widens {
		if r.Key == "cwd" && (r.Value != dir || r.From != "lifecycle" || r.Set) {
			t.Errorf("cwd = %+v", r)
		}
	}
	lv, err := i.s.Lifecycle("flow")
	if err != nil {
		t.Fatal(err)
	}
	if len(lv.Widens) != 1 || lv.Widens[0].Value != dir || !lv.Widens[0].Set || lv.Widens[0].From != "lifecycle" {
		t.Errorf("lifecycle widens = %+v", lv.Widens)
	}
}

// The policy row is editable only when the file lets the app write each of its lists. A block with a
// comment shows edit in file.
func TestPolicyRowWithACommentIsEditInFile(t *testing.T) {
	f := newFixture(t)
	body := strings.Replace(testJob, "  commands: [ls]\n", "  commands:\n    - ls\n    # why\n    - cat\n", 1)
	f.write(f.jobFile("board"), body)
	v, err := f.s.Job("board")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Widens {
		if r.Key == "policy" && (r.Editable || !strings.HasPrefix(r.Why, EditInFile+": policy.commands")) {
			t.Errorf("policy = %+v", r)
		}
	}
	c := Change{Level: LevelJob, Job: "board", Key: "policy", Value: lists("commands", "ls"), Hash: v.Hash, Hashes: v.Hashes}
	if _, err := f.s.Save(c); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("error = %v, want ErrCannotSplice", err)
	}
	if f.read(f.jobFile("board")) != body {
		t.Error("the file changed")
	}
}

// The view gives the own entries of a widening row for the form.
func TestWideningRowsCarryTheirEntries(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Job("board")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Widens {
		if r.Key == "policy" && !reflect.DeepEqual(r.Groups["commands"], []string{"ls"}) {
			t.Errorf("groups = %v", r.Groups)
		}
	}
	f.write(f.jobFile("board"), testJob+"mcp_servers:\n  b:\n    command: node\n    args: [x.js]\n")
	v, _ = f.s.Job("board")
	for _, r := range v.Widens {
		if r.Key == "mcp_servers" && (!r.Editable || len(r.Servers) != 1 || r.Servers[0].Line() != "b node x.js") {
			t.Errorf("servers = %+v", r)
		}
	}
	// An argument with a space cannot go in the form.
	f.write(f.jobFile("board"), testJob+"mcp_servers:\n  b:\n    command: node\n    args: [\"a b\"]\n")
	v, _ = f.s.Job("board")
	for _, r := range v.Widens {
		if r.Key == "mcp_servers" && (r.Editable || !strings.Contains(r.Why, "argument with a space")) {
			t.Errorf("servers = %+v", r)
		}
	}
}

// The drift test: each list of job.Policy is a list of the form or has its reason.
func TestPolicyFieldsHaveADecision(t *testing.T) {
	row, _ := Lookup(LevelJob, "policy")
	t.Run("fields", func(t *testing.T) {
		typ := reflect.TypeOf(job.Policy{})
		for i := 0; i < typ.NumField(); i++ {
			name := strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0]
			_, other := PolicyOther[name]
			in := false
			for _, g := range row.Group {
				in = in || g == name
			}
			switch {
			case in && other:
				t.Errorf("policy.%s is a group and on the other list", name)
			case !in && !other:
				t.Errorf("policy.%s is on neither list: decide whether the form edits it", name)
			}
		}
	})
	t.Run("groups are lists of text", func(t *testing.T) {
		for _, g := range row.Group {
			f, ok := reflect.TypeOf(job.Policy{}).FieldByNameFunc(func(n string) bool {
				f, _ := reflect.TypeOf(job.Policy{}).FieldByName(n)
				return strings.Split(f.Tag.Get("yaml"), ",")[0] == g
			})
			if !ok || f.Type != reflect.TypeOf([]string{}) {
				t.Errorf("policy.%s is not a list of text", g)
			}
		}
	})
}

func TestParseWideningRows(t *testing.T) {
	perm, _ := Lookup(LevelJob, "permission")
	for in, want := range map[string]string{"auto": "", "ask": "", "plan": "", "dontAsk": "",
		"bypassPermissions": "permission bypassPermissions is refused", "yolo": "type one of auto, ask, plan, dontAsk", "Auto": "type one of auto, ask, plan, dontAsk"} {
		_, err := Parse(perm, in)
		switch {
		case want == "" && err != nil:
			t.Errorf("Parse(permission, %q) = %v", in, err)
		case want != "" && (err == nil || err.Error() != want):
			t.Errorf("Parse(permission, %q) = %v, want %q", in, err, want)
		}
	}
	if _, err := Parse(perm, "auto\nx"); err == nil {
		t.Error("a newline in a permission was accepted")
	}
	cwd, _ := Lookup(LevelJob, "cwd")
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for in, ok := range map[string]bool{dir: true, dir + "/": true, "": true, "relative": false, "./x": false, dir + "/../x": false,
		"/no/such/folder/here": false, file: false, "~x": false} {
		_, err := Parse(cwd, in)
		if (err == nil) != ok {
			t.Errorf("Parse(cwd, %q) = %v, want ok %v", in, err, ok)
		}
	}
	if v, err := Parse(cwd, ""); err != nil || !v.Clear {
		t.Errorf("an empty cwd is a clear: %+v, %v", v, err)
	}
	if _, err := Parse(cwd, dir+"\nx"); err == nil {
		t.Error("a newline in a cwd was accepted")
	}
}

func TestParseServerAndList(t *testing.T) {
	s, err := ParseServer("board node mcp.js --flag")
	if err != nil || s.Name != "board" || s.Command != "node" || !reflect.DeepEqual(s.Args, []string{"mcp.js", "--flag"}) || s.Line() != "board node mcp.js --flag" {
		t.Errorf("ParseServer = %+v, %v", s, err)
	}
	for _, bad := range []string{"", "   ", "lonely"} {
		if _, err := ParseServer(bad); err == nil {
			t.Errorf("ParseServer(%q) was accepted", bad)
		}
	}
	got, err := ParseList([]string{" a ", "", "  ", "b"})
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("ParseList = %v, %v", got, err)
	}
	if _, err := ParseList([]string{"a\nb"}); err == nil {
		t.Error("a newline in an entry was accepted")
	}
}

func TestLimitRaised(t *testing.T) {
	for _, c := range []struct {
		old, new string
		want     bool
	}{{"$5", "$10", true}, {"$10", "$5", false}, {"$5", "$5", false}, {"$5", "none", true}, {"none", "$5", false}, {"none", "none", false}, {"$2.50", "$3", true}} {
		if got := LimitRaised(c.old, c.new); got != c.want {
			t.Errorf("LimitRaised(%s, %s) = %v", c.old, c.new, got)
		}
	}
}

func TestJobLogValues(t *testing.T) {
	j := &job.Job{Permission: "ask", Cwd: "/w", Gate: &job.Gate{Env: []string{"T"}},
		Policy:     job.Policy{Commands: []string{"ls", "cat"}},
		MCPServers: map[string]job.MCPServer{"b": {Command: "node", Args: []string{"secret-token"}, Env: map[string]string{"K": "v"}}}}
	v := JobLogValues(j)
	if !reflect.DeepEqual(v["policy.commands"], []string{"ls", "cat"}) || !reflect.DeepEqual(v["gate.env"], []string{"T"}) ||
		!reflect.DeepEqual(v["permission"], []string{"ask"}) || !reflect.DeepEqual(v["cwd"], []string{"/w"}) {
		t.Errorf("values = %v", v)
	}
	line := strings.Join(v["mcp_servers"], "\n")
	if !strings.HasPrefix(line, "b node args:") || strings.Contains(line, "secret-token") {
		t.Errorf("server line = %q", line)
	}
	if got := LogKeys(); got[0] != "permission" || got[len(got)-1] != "mcp_servers" || len(got) != 14 {
		t.Errorf("LogKeys = %v", got)
	}
}
