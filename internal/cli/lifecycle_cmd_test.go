package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

func resultOut(res daemon.LifecycleResult) (string, bool) {
	var b strings.Builder
	failed := writeLifecycleResult(&b, res)
	return b.String(), failed
}

func TestPauseLifecycleOutput(t *testing.T) {
	got, failed := resultOut(daemon.LifecycleResult{Lifecycle: "dev-cue", Verb: "pause", Jobs: []daemon.JobResult{
		{Job: "triage", Result: daemon.ResultPaused},
		{Job: "council-prd", Result: daemon.ResultPaused, Running: []string{"rjqk5"}},
		{Job: "spec-draft", Result: daemon.ResultAlreadyPaused},
		{Job: "build", Result: daemon.ResultPaused},
	}})
	want := "pause lifecycle:dev-cue · 4 jobs\n" +
		"  job:triage       paused\n" +
		"  job:council-prd  paused · run:rjqk5 keeps going\n" +
		"  job:spec-draft   already paused\n" +
		"  job:build        paused\n" +
		"3 paused · 1 already paused · 1 run keeps going\n" +
		"undo with: cue resume lifecycle:dev-cue\n"
	if got != want || failed {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestResumeLifecycleOutput(t *testing.T) {
	got, failed := resultOut(daemon.LifecycleResult{Lifecycle: "dev-cue", Verb: "resume", Jobs: []daemon.JobResult{
		{Job: "triage", Result: daemon.ResultResumed},
		{Job: "spec-draft", Result: daemon.ResultStaysPaused, PausedBy: "hand"},
		{Job: "build", Result: daemon.ResultHeld, Holds: []string{"budget"}},
	}})
	want := "resume lifecycle:dev-cue · 3 jobs\n" +
		"  job:triage      resumed\n" +
		"  job:spec-draft  stays paused (paused by hand) · resume it with: cue resume job:spec-draft\n" +
		"  job:build       stays ▲budget · clear it with: cue hold clear job:build budget\n" +
		"1 resumed · 1 stays paused · 1 held\n"
	if got != want || failed {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestLifecycleOutputFailureAndHolds(t *testing.T) {
	got, failed := resultOut(daemon.LifecycleResult{Lifecycle: "x", Verb: "pause", Jobs: []daemon.JobResult{
		{Job: "a", Result: daemon.ResultPaused},
		{Job: "b", Result: daemon.ResultFailed, Error: "disk full"},
	}})
	want := "pause lifecycle:x · 2 jobs\n  job:a  paused\n  job:b  failed: disk full\n" +
		"1 paused · 1 failed\nundo with: cue resume lifecycle:x\nretry with: cue pause lifecycle:x\n"
	if got != want || !failed {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	got, failed = resultOut(daemon.LifecycleResult{Lifecycle: "x", Verb: "pause", Jobs: []daemon.JobResult{
		{Job: "a", Result: daemon.ResultAlreadyPaused}, {Job: "b", Result: daemon.ResultAlreadyPaused},
	}})
	want = "pause lifecycle:x · 2 jobs\n  job:a  already paused\n  job:b  already paused\n2 already paused\n"
	if got != want || failed {
		t.Errorf("all already paused:\n%s", got)
	}

	got, _ = resultOut(daemon.LifecycleResult{Lifecycle: "x", Verb: "resume", Jobs: []daemon.JobResult{
		{Job: "a", Result: daemon.ResultHeld, Holds: []string{"budget", "failures"}},
	}})
	if !strings.Contains(got, "stays ▲budget, ▲failures · clear it with: cue hold clear job:a budget; cue hold clear job:a failures\n") {
		t.Errorf("holds:\n%s", got)
	}
}

func TestRemovePlanText(t *testing.T) {
	lc := daemon.LifecycleView{Name: "dev-cue", File: "/jobs/dev-cue.lifecycle.yaml", Jobs: []string{"triage", "build"}}
	lost := lostValues(&daemon.Sources{
		Vars:    []daemon.Source{{Name: "repo", From: "lifecycle"}, {Name: "clone", From: "lifecycle"}, {Name: "branch", From: "job"}},
		Secrets: []daemon.Source{{Name: "CUE_DEV_TOKEN", From: "lifecycle"}},
		Cwd:     &daemon.Source{Name: "cwd", From: "lifecycle"},
	})
	if lost != "vars repo, clone · cwd · secrets CUE_DEV_TOKEN" {
		t.Errorf("lost = %q", lost)
	}
	if got := lostValues(&daemon.Sources{Vars: []daemon.Source{{Name: "repo", From: "job"}}}); got != "" {
		t.Errorf("an override loses %q", got)
	}
	if lostValues(nil) != "" {
		t.Error("no sources loses something")
	}
	got := removePlan(lc, map[string]string{"triage": lost})
	want := "Remove lifecycle:dev-cue?\n" +
		"  file    /jobs/dev-cue.lifecycle.yaml\n" +
		"  The jobs stay. Each job loses the shared values below, and fails to load if it has no\n" +
		"  value of its own.\n" +
		"  job:triage  vars repo, clone · cwd · secrets CUE_DEV_TOKEN\n" +
		"  job:build   loses nothing\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Attack input 6: a name with a slash or dots is refused before the client is used.
func TestLifecycleNameRefused(t *testing.T) {
	o := &out{}
	const bad = "../jobs/triage"
	want := `lifecycle name "` + bad + `" must be a plain name`
	errs := []error{
		cmdLifecycleVerb(nil, o, "pause", bad, false),
		cmdLifecycleVerb(nil, o, "resume", bad, false),
		cmdRemoveLifecycle(nil, o, bad, true),
		cmdInstall(nil, o, []string{"lifecycle:" + bad}),
		cmdPause(nil, o, "pause", []string{"lifecycle:" + bad}),
	}
	for i, err := range errs {
		if err == nil || err.Error() != want {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
}

func TestPauseAllWithARefIsAnError(t *testing.T) {
	err := cmdPause(nil, &out{}, "pause", []string{"--all", "lifecycle:dev-cue"})
	if err == nil || err.Error() != "give lifecycle:<name>, job:<name>, or --all, not both" {
		t.Errorf("err = %v", err)
	}
}

func TestUnknownLifecycleText(t *testing.T) {
	_, err := findLifecycle([]daemon.LifecycleView{{Name: "dev-cue"}}, "dev")
	if err == nil || err.Error() != `no lifecycle "dev". Known: dev-cue` {
		t.Errorf("err = %v", err)
	}
	if err := daemon.UnknownLifecycle("dev", nil); err.Error() != `no lifecycle "dev". Known: none` {
		t.Errorf("err = %v", err)
	}
}

// capture runs fn with stderr and stdout redirected and returns what fn wrote to stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// With the daemon down, each command prints today's error and changes nothing.
func TestLifecycleCommandsDaemonDown(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("CUE_CONFIG", cfg)
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "flow.lifecycle.yaml"), []byte("version: 1\n"), 0o644)
	for _, args := range [][]string{
		{"pause", "lifecycle:flow"},
		{"resume", "lifecycle:flow"},
		{"install", "lifecycle:flow", "--from", src},
		{"remove", "lifecycle:flow", "--yes"},
	} {
		var code int
		msg := captureStderr(t, func() { code = Main(args) })
		if code != 1 || !strings.Contains(msg, "the cue daemon is not running") {
			t.Errorf("%v: code %d, stderr %q", args, code, msg)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(cfg, "jobs")); len(entries) != 0 {
		t.Errorf("the jobs folder holds %d files", len(entries))
	}
}

// The exit code is 1 for a failed job and 0 otherwise, and --json prints the LifecycleResult.
func TestLifecycleVerbExitCodeAndJSON(t *testing.T) {
	failedRes := daemon.LifecycleResult{Lifecycle: "x", Verb: "pause", Jobs: []daemon.JobResult{
		{Job: "a", Result: daemon.ResultPaused},
		{Job: "b", Result: daemon.ResultFailed, Error: "disk full"},
	}}
	okRes := daemon.LifecycleResult{Lifecycle: "x", Verb: "pause", Jobs: []daemon.JobResult{
		{Job: "a", Result: daemon.ResultPaused},
	}}
	for _, tc := range []struct {
		name string
		res  daemon.LifecycleResult
		args []string
		code int
	}{
		{"text, failed job", failedRes, []string{"pause", "lifecycle:x"}, 1},
		{"json, failed job", failedRes, []string{"pause", "lifecycle:x", "--json"}, 1},
		{"text, all paused", okRes, []string{"pause", "lifecycle:x"}, 0},
		{"json, all paused", okRes, []string{"pause", "lifecycle:x", "--json"}, 0},
	} {
		f := &fakeDaemon{verb: tc.res}
		startFakeDaemon(t, f)
		var code int
		stdout := captureStdout(t, func() { code = Main(tc.args) })
		if code != tc.code {
			t.Errorf("%s: code %d, want %d", tc.name, code, tc.code)
		}
		if strings.Contains(strings.Join(tc.args, " "), "--json") {
			var got daemon.LifecycleResult
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("%s: stdout is not a LifecycleResult: %v\n%s", tc.name, err, stdout)
			}
			if !reflect.DeepEqual(got, tc.res) {
				t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.res)
			}
		} else if !strings.Contains(stdout, "pause lifecycle:x") {
			t.Errorf("%s: stdout:\n%s", tc.name, stdout)
		}
	}
}

// `cue pause job:x` still posts to the job route and prints "paused", as before.
func TestPauseJobOutputUnchanged(t *testing.T) {
	f := &fakeDaemon{}
	startFakeDaemon(t, f)
	var code int
	stdout := captureStdout(t, func() { code = Main([]string{"pause", "job:x"}) })
	if code != 0 || stdout != "paused\n" {
		t.Errorf("pause: code %d, stdout %q", code, stdout)
	}
	if _, ok := f.jobVerbs.Load("x/pause"); !ok {
		t.Error("the job route of pause was not called")
	}
	stdout = captureStdout(t, func() { code = Main([]string{"resume", "job:x"}) })
	if code != 0 || stdout != "resumed\n" {
		t.Errorf("resume: code %d, stdout %q", code, stdout)
	}
}

// The kit runs before the first write: a kit that was changed by hand stops the install.
func TestInstallKitStopsOnAHandEdit(t *testing.T) {
	dir := t.TempDir()
	gate := filepath.Join(dir, "g.gate.ts")
	if _, err := gateKit(gate, false); err != nil {
		t.Fatal(err)
	}
	var name string
	for n := range kit.Files() {
		name = n
		break
	}
	if err := os.WriteFile(filepath.Join(dir, ".cue", name), []byte("// by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := &lifecycleinstall.Plan{Entries: []lifecycleinstall.Entry{{Kind: lifecycleinstall.KindGate, Label: "g.gate.ts", Gate: true, Dst: gate}}}
	err := installKits(plan)
	if err == nil || !strings.Contains(err.Error(), "was changed by hand") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(gate); err == nil {
		t.Error("the kit step wrote a gate")
	}
}
