package daemon

import (
	"os"
	"testing"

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
