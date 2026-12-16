package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// installSource writes a source folder with the lifecycle flow, one job, and its skill. The
// lifecycle cwd is a folder in dir.
func installSource(t *testing.T, dir string) (src, cwd string) {
	t.Helper()
	src, cwd = filepath.Join(dir, "src"), filepath.Join(dir, "cwd")
	for rel, body := range map[string]string{
		"flow.lifecycle.yaml":   "version: 1\nname: flow\ncwd: " + cwd + "\nstages:\n  - {job: a, approve: none}\n",
		"a.yaml":                "version: 1\nskill: s1\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\n",
		"skills/s1/SKILL.md":    "skill\n",
		"skills/s1/guides/a.md": "guide\n",
	} {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	return src, cwd
}

// recordLine returns the status word on the record line of an install output, or "".
func recordLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "record:flow" {
			return f[1]
		}
	}
	return ""
}

// cue install writes the record, prints one line for it, and leaves it out of the summary line. A
// second install from the same folder leaves it as it is.
func TestInstallWritesTheRecord(t *testing.T) {
	f := &fakeDaemon{
		lcs:  []daemon.LifecycleView{{Name: "flow", Jobs: []string{"a"}}},
		jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}},
	}
	c, jobsDir := startFakeDaemon(t, f)
	src, _ := installSource(t, t.TempDir())
	var err error
	got := captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err != nil {
		t.Fatalf("install: %v\n%s", err, got)
	}
	rec := filepath.Join(paths.InstallsDir(), "flow.yaml")
	if filepath.Dir(paths.InstallsDir()) != filepath.Dir(jobsDir) {
		t.Fatalf("installs dir %s is not beside the jobs dir %s", paths.InstallsDir(), jobsDir)
	}
	abs, _ := filepath.Abs(src)
	b, rerr := os.ReadFile(rec)
	if rerr != nil || string(b) != "from: "+abs+"\n" {
		t.Fatalf("record = %q, %v", b, rerr)
	}
	if recordLine(got) != "new" {
		t.Errorf("no record line in:\n%s", got)
	}
	if !strings.Contains(got, "install lifecycle:flow · 1 lifecycle, 1 jobs, 0 gates, 1 skills\n") {
		t.Errorf("the summary line counts the record:\n%s", got)
	}
	old, _ := os.Stat(rec)
	got = captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err != nil {
		t.Fatalf("second install: %v\n%s", err, got)
	}
	if recordLine(got) != "same" {
		t.Errorf("the second install does not say same:\n%s", got)
	}
	if now, _ := os.Stat(rec); !now.ModTime().Equal(old.ModTime()) {
		t.Error("the second install wrote the record again")
	}
}

// cue remove lifecycle: removes the record with the other files, and a lifecycle with no record
// is as it was.
func TestRemoveLifecycleDeletesTheRecord(t *testing.T) {
	f := &fakeDaemon{jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}}}
	c, jobsDir := startFakeDaemon(t, f)
	file := filepath.Join(jobsDir, "flow.lifecycle.yaml")
	if err := os.WriteFile(file, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.lcs = []daemon.LifecycleView{{Name: "flow", File: file, Jobs: []string{"a"}}}
	if err := os.MkdirAll(paths.InstallsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(paths.InstallsDir(), "flow.yaml")
	if err := os.WriteFile(rec, []byte("from: /src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(paths.InstallsDir(), "other.yaml")
	if err := os.WriteFile(other, []byte("from: /src2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	captureStdout(t, func() { err = cmdRemoveLifecycle(c, &out{}, "flow", true) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rec); !os.IsNotExist(err) {
		t.Errorf("the record stays: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the record of another lifecycle is gone: %v", err)
	}
	// With no record, the remove still works.
	if err := os.WriteFile(file, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() { err = cmdRemoveLifecycle(c, &out{}, "flow", true) })
	if err != nil {
		t.Errorf("remove with no record: %v", err)
	}
}

// cue show lifecycle: prints model and limit, and cue show job: says which value comes from the
// lifecycle.
func TestShowPrintsTheLifecycleKeys(t *testing.T) {
	var b strings.Builder
	writeLifecycle(&b, daemon.LifecycleView{Name: "flow", Jobs: []string{"a"}, Model: "opus",
		Limit:  map[string]string{"daily_cost": "$5", "timeout": "30m"},
		Stages: []daemon.StageView{{Job: "a", Stage: 1, Approve: "none"}}}, nil)
	got := b.String()
	for _, want := range []string{"model    opus\n", "limit\n", "  daily_cost  $5\n", "  timeout     30m\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("lifecycle output has no %q:\n%s", want, got)
		}
	}
	b.Reset()
	writeLifecycle(&b, daemon.LifecycleView{Name: "flow", Jobs: []string{"a"}, Stages: []daemon.StageView{{Job: "a", Stage: 1, Approve: "none"}}}, nil)
	if strings.Contains(b.String(), "model") || strings.Contains(b.String(), "limit") {
		t.Errorf("a lifecycle with no model or limit prints them:\n%s", b.String())
	}

	v, lcs := showJobFixture()
	v.Sources = &daemon.Sources{
		Model: &daemon.Source{Name: "model", Value: "opus", From: "lifecycle"},
		Limit: []daemon.Source{
			{Name: "limit.daily_cost", Value: "$5", From: "lifecycle"},
			{Name: "limit.timeout", Value: "30m", From: "job", Hides: "20m"},
		},
	}
	out := showJob(v, lcs)
	for _, want := range []string{"model", "opus", "from lifecycle:dev-cue", "limit.daily_cost", "$5", "limit.timeout", "30m", "from job (hides lifecycle:dev-cue: 20m)"} {
		if !strings.Contains(out, want) {
			t.Errorf("job output has no %q:\n%s", want, out)
		}
	}
	if got := lostValues(v.Sources); got != "model · limit.daily_cost" {
		t.Errorf("lostValues = %q", got)
	}
}
