package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// A run keeps the retry limits that its job had when it started. An edit of the job or of its
// lifecycle changes the limits of the next run only.
func TestRunLimitsComeFromTheSpec(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	r := store.Run{ID: "r1", Job: "x"}
	dir := paths.RunDir(r.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	started := &job.Job{Name: "x", Limit: job.Limit{MaxAttempts: 2, MaxRequeues: 4, Unreported: "failed"}}
	spec := protocol.Spec{Version: 1, RunID: r.ID, Job: "x",
		MaxAttempts: started.Limit.MaxAttempts, MaxRequeues: started.Limit.MaxRequeues, Unreported: started.Limit.Unreported}
	if err := protocol.WriteJSON(protocol.SpecFile(dir), spec, 0o600); err != nil {
		t.Fatal(err)
	}

	// The job changes to max_attempts: 5 after the run started. The run still uses 2.
	edited := &job.Job{Name: "x", Limit: job.Limit{MaxAttempts: 5, MaxRequeues: 9, Unreported: "ready"}}
	if got, want := runLimits(r, edited), (store.Limits{MaxAttempts: 2, MaxRequeues: 4, Unreported: "failed"}); got != want {
		t.Errorf("limits = %+v, want %+v", got, want)
	}

	// A spec file from before the upgrade has no limit fields: the live job gives them.
	old := protocol.Spec{Version: 1, RunID: r.ID, Job: "x"}
	if err := protocol.WriteJSON(protocol.SpecFile(dir), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := runLimits(r, edited), (store.Limits{MaxAttempts: 5, MaxRequeues: 9, Unreported: "ready"}); got != want {
		t.Errorf("old spec: limits = %+v, want %+v", got, want)
	}

	// No job and no spec fields: the fixed values.
	if got, want := runLimits(r, nil), (store.Limits{MaxAttempts: 3, MaxRequeues: 5, Unreported: "ready"}); got != want {
		t.Errorf("no job: limits = %+v, want %+v", got, want)
	}
	// No spec file at all behaves the same.
	if err := os.Remove(protocol.SpecFile(dir)); err != nil {
		t.Fatal(err)
	}
	if got, want := runLimits(r, nil), (store.Limits{MaxAttempts: 3, MaxRequeues: 5, Unreported: "ready"}); got != want {
		t.Errorf("no spec file: limits = %+v, want %+v", got, want)
	}
}

// A run's spec carries the gate files of every loaded job, so that the guard refuses a
// write to the gate of another job too.
func TestSpecHasTheGateFilesOfEveryJob(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	f := newConfigFixture(t, "max_runs: 4\n")
	gates := t.TempDir()
	check := filepath.Join(gates, "check.sh")
	os.WriteFile(check, []byte("#!/bin/sh\n"), 0o755)
	j := &job.Job{Name: "x", Harness: "exec", Command: []string{"true"}, Cwd: t.TempDir(),
		Trigger: job.Trigger{Every: job.Duration(time.Minute)},
		Limit:   job.Limit{MaxRuns: 1, MaxItems: 5, MaxQueue: 10, Timeout: job.Duration(90 * time.Second)}}
	other := &job.Job{Name: "other", Harness: "exec", Command: []string{"true"}, Cwd: gates,
		Gate: &job.Gate{Command: []string{check}}}
	f.d.CueBin = "/usr/bin/true"
	f.d.jobs["x"], f.d.jobs["other"] = j, other
	f.d.Store.EnsureJob("x")
	if _, err := f.d.Store.CommitGate("x", 0, nil, []store.GateItem{{ID: "a", Key: "k"}}, nil, "k"); err != nil {
		t.Fatal(err)
	}
	id, err := f.d.launch(j, "k", harness.ModeRun, nil, "")
	if err != nil || id == "" {
		t.Fatalf("launch = %q, %v", id, err)
	}
	var spec protocol.Spec
	if err := protocol.ReadJSON(protocol.SpecFile(paths.RunDir(id)), &spec); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(spec.GateFiles, check) {
		t.Errorf("GateFiles = %v, want %s", spec.GateFiles, check)
	}
}
