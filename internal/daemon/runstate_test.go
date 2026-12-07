package daemon

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// A change of a job over a run in flight (what cue update does: it writes the new files and asks
// for a reload) leaves the run alone. A change of the gate protocol waits until the run ends:
// the old gate stays, the job has the condition invalid with the run ID, and the next reload
// after the run ends loads the new job (docs/specs/cue-37.2.md, "Effect on runs").
func TestReloadOverARunInFlight(t *testing.T) {
	f := flowFixture(t)
	if j, ok := f.d.Job("a"); !ok || j.Gate.ProtocolVersion() != 2 {
		t.Fatalf("job a: %+v, %v", j, ok)
	}
	err := f.d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "rrun1", Job: "a", Key: "k", Kind: store.KindAttach})
	})
	if err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(f.cwd, "gate1")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho '{}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.put("a.yaml", strings.Replace(lcJobBody, "gate: {file: g.ts}", "gate: {command: ["+script+"]}", 1))
	f.d.reloadJobs()

	// The run keeps running, the old gate stays, and the job says why.
	if run, err := f.d.Store.Run("rrun1"); err != nil || run.Status != store.RunRunning {
		t.Errorf("the run changed: %+v, %v", run, err)
	}
	if j, ok := f.d.Job("a"); !ok || j.Gate.ProtocolVersion() != 2 {
		t.Errorf("the old gate is gone: %+v, %v", j, ok)
	}
	why := f.state("a").Conditions["invalid"]
	if !strings.Contains(why, "the gate protocol changes from 2 to 1") || !strings.Contains(why, "run rrun1 ends") {
		t.Errorf("invalid = %q", why)
	}
	// Another job of the lifecycle is not held.
	if f.state("b").Conditions["invalid"] != "" {
		t.Errorf("b is held: %q", f.state("b").Conditions["invalid"])
	}

	// A reload while the run lasts changes nothing.
	f.d.reloadJobs()
	if j, _ := f.d.Job("a"); j.Gate.ProtocolVersion() != 2 {
		t.Error("the second reload changed the gate")
	}

	// When the run ends, the next reload loads the new job and clears the condition.
	err = f.d.Store.Tx(func(tx *sql.Tx) error { return store.EndRun(tx, "rrun1", store.RunDone, "", "") })
	if err != nil {
		t.Fatal(err)
	}
	f.d.reloadJobs()
	if j, _ := f.d.Job("a"); j.Gate.ProtocolVersion() != 1 {
		t.Errorf("the new gate is not loaded: protocol %d", j.Gate.ProtocolVersion())
	}
	if c := f.state("a").Conditions["invalid"]; c != "" {
		t.Errorf("invalid = %q after the run ended", c)
	}
}
