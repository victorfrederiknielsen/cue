package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

const driftCommit = "4f2a9c1e0b7d5a6c8e9f00112233445566778899"

// installFlow runs cue install for the fixture lifecycle flow and returns the source folder and
// the jobs folder.
func installFlow(t *testing.T) (src, jobsDir string) {
	t.Helper()
	f := &fakeDaemon{
		lcs:  []daemon.LifecycleView{{Name: "flow", Jobs: []string{"a"}}},
		jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}},
	}
	c, jobsDir := startFakeDaemon(t, f)
	src, _ = installSource(t, t.TempDir())
	var err error
	got := captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err != nil {
		t.Fatalf("install: %v\n%s", err, got)
	}
	return src, jobsDir
}

// A source folder outside a git repository installs, with an empty commit, and the install
// says nothing about drift.
func TestInstallOutsideARepositoryHasNoCommit(t *testing.T) {
	src, jobsDir := installFlow(t)
	s, err := lifecycleinstall.ReadSource(paths.InstallsDir(), "flow")
	if err != nil {
		t.Fatal(err)
	}
	if s.Commit != "" || s.Modified || len(s.Files) != 3 {
		t.Errorf("source = %+v", s)
	}
	if c, m := sourceCommit(src); c != "" || m {
		t.Errorf("sourceCommit(%s) = %q, %v", src, c, m)
	}
	home, _ := os.UserHomeDir()
	r := lifecycleinstall.Drift(paths.InstallsDir(), "flow", lifecycleinstall.Dest{JobsDir: jobsDir, Home: home})
	if r.State != lifecycleinstall.StateSame {
		t.Errorf("state = %s (%s)", r.State, r.Err)
	}
	if got := strings.Join(r.Lines(), "\n"); !strings.Contains(got, "source commit unknown") {
		t.Errorf("lines = %q", got)
	}
}

// cue doctor and cue show lifecycle: print the same commit and the same drift lines for one
// install. The TUI test checks the same lines.
func TestDoctorAndShowPrintTheSameDrift(t *testing.T) {
	src, jobsDir := installFlow(t)
	// Record a commit, as an install from a git checkout does.
	file := lifecycleinstall.SourceFile(paths.InstallsDir(), "flow")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(b), `commit: ""`, "commit: "+driftCommit, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src+"/skills/s1/SKILL.md", []byte("an edited skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var doc strings.Builder
	doctorDrift(&doc, jobsDir, paths.InstallsDir())
	home, _ := os.UserHomeDir()
	r := lifecycleinstall.Drift(paths.InstallsDir(), "flow", lifecycleinstall.Dest{JobsDir: jobsDir, Home: home})
	var show strings.Builder
	writeLifecycle(&show, daemon.LifecycleView{Name: "flow", Jobs: []string{"a"}, Drift: &r,
		Stages: []daemon.StageView{{Job: "a", Stage: 1, Approve: "none"}}}, nil)

	lines := r.Lines()
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "installed from 4f2a9c1e0b7d (") ||
		lines[1] != "drift: 1 file differs from the source folder: skill:s1" {
		t.Fatalf("lines = %q", lines)
	}
	for _, l := range lines {
		if !strings.Contains(doc.String(), l) {
			t.Errorf("cue doctor has no %q:\n%s", l, doc.String())
		}
		if !strings.Contains(show.String(), l) {
			t.Errorf("cue show has no %q:\n%s", l, show.String())
		}
	}
	if !strings.Contains(doc.String(), "▲ lifecycle:flow") {
		t.Errorf("cue doctor does not mark the drift:\n%s", doc.String())
	}
}

// cue doctor skips a lifecycle with no install record, and a lifecycle with an old install shows
// no drift.
func TestDoctorDriftWithOldInstalls(t *testing.T) {
	_, jobsDir := installFlow(t)
	if err := os.Remove(lifecycleinstall.SourceFile(paths.InstallsDir(), "flow")); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	doctorDrift(&b, jobsDir, paths.InstallsDir())
	if got := b.String(); !strings.HasPrefix(got, "✓ lifecycle:flow") || !strings.Contains(got, "source commit unknown") || !strings.Contains(got, "drift: none") {
		t.Errorf("doctor:\n%s", got)
	}
	if err := os.Remove(lifecycleinstall.RecordFile(paths.InstallsDir(), "flow")); err != nil {
		t.Fatal(err)
	}
	b.Reset()
	doctorDrift(&b, jobsDir, paths.InstallsDir())
	if b.String() != "" {
		t.Errorf("a lifecycle with no record prints:\n%s", b.String())
	}
}

// cue remove lifecycle: removes the source file with the record.
func TestRemoveLifecycleDeletesTheSourceFile(t *testing.T) {
	f := &fakeDaemon{jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}}}
	c, jobsDir := startFakeDaemon(t, f)
	file := jobsDir + "/flow.lifecycle.yaml"
	if err := os.WriteFile(file, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.lcs = []daemon.LifecycleView{{Name: "flow", File: file, Jobs: []string{"a"}}}
	if err := os.MkdirAll(paths.InstallsDir()+"/source", 0o755); err != nil {
		t.Fatal(err)
	}
	src := lifecycleinstall.SourceFile(paths.InstallsDir(), "flow")
	if err := os.WriteFile(src, []byte("commit: abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	captureStdout(t, func() { err = cmdRemoveLifecycle(c, &out{}, "flow", true) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Errorf("the source file stays: %v", err)
	}
}

// Finding J5: cue show lifecycle: computes the drift now, so an edit of the source folder shows
// at once and not after the daemon's next check. A lifecycle with no record keeps the
// daemon's report.
func TestShowComputesTheDriftNow(t *testing.T) {
	src, _ := installFlow(t)
	stale := &lifecycleinstall.Report{Lifecycle: "flow", State: lifecycleinstall.StateSame}
	if r := freshDrift("flow", stale); r == nil || r.State != lifecycleinstall.StateSame {
		t.Fatalf("before the edit: %+v", r)
	}
	if err := os.WriteFile(src+"/skills/s1/SKILL.md", []byte("an edited skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := freshDrift("flow", stale); r == nil || r.State != lifecycleinstall.StateDrift {
		t.Fatalf("after the edit: %+v", r)
	}
	if r := freshDrift("none", nil); r != nil {
		t.Errorf("no record: %+v", r)
	}
}
