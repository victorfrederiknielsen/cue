package daemon

import (
	"database/sql"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// restarted returns a daemon on the store of d with no hold in memory, as after a start.
func restarted(d *Daemon) *Daemon {
	n := &Daemon{Store: d.Store, Log: log.New(io.Discard, "", 0), jobs: d.jobs, jobErrs: map[string]string{},
		jobMtimes: map[string]time.Time{}, gating: map[string]bool{}, watching: map[string]bool{}, harnessHold: map[string]string{},
		gateNotes: map[string]gateNote{}, events: newHub(), wake: make(chan struct{}, 1)}
	n.setCfg(d.cfg())
	return n
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A sandbox hold survives a daemon restart, and it clears only when the probe passes. A
// pause that the user set stays.
func TestSandboxHoldSurvivesRestart(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	old, oldProbe := healthFn, lastProbe["claude-code"]
	t.Cleanup(func() { healthFn = old; lastProbe["claude-code"] = oldProbe })

	j := testJob("a", 1, 50, "normal")
	j.Harness = "claude-code"
	d := testDaemon(t, config.Config{}, j)
	d.Store.SetPaused("a", true)
	const reason = "the sandbox did not start: bwrap is not installed. Run: cue doctor"
	d.holdHarness("claude-code", reason)
	if js, _ := d.Store.Job("a"); js.Holds["harness"] != reason {
		t.Fatalf("the store lacks the hold: %v", js.Holds)
	}

	d2 := restarted(d)
	if len(d2.HarnessHolds()) != 0 {
		t.Fatal("a new daemon starts with a hold")
	}
	d2.restoreHarnessHolds()
	if got := d2.HarnessHolds()["claude-code"]; got != reason {
		t.Fatalf("hold after the restart = %q", got)
	}

	// The probe fails: the hold stays.
	ran := make(chan struct{}, 4)
	healthFn = func(harness.Harness, string) error {
		ran <- struct{}{}
		return errors.New("the sandbox did not start")
	}
	delete(lastProbe, "claude-code")
	d2.probeHarnesses()
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the first tick did not probe")
	}
	time.Sleep(50 * time.Millisecond)
	if len(d2.HarnessHolds()) != 1 {
		t.Fatal("a failed probe cleared the hold")
	}

	// The probe passes: the hold clears and the pause stays.
	healthFn = func(harness.Harness, string) error { return nil }
	delete(lastProbe, "claude-code")
	d2.probeHarnesses()
	waitFor(t, "the hold to clear", func() bool { return len(d2.HarnessHolds()) == 0 })
	waitFor(t, "the store hold to clear", func() bool {
		js, _ := d2.Store.Job("a")
		return js.Holds["harness"] == ""
	})
	if js, _ := d2.Store.Job("a"); !js.Paused {
		t.Fatal("the hold cleared a pause that the user set")
	}
}

// A job without a harness hold sets nothing at start.
func TestRestoreHoldsIgnoresJobsWithoutAHold(t *testing.T) {
	j := testJob("a", 1, 50, "normal")
	j.Harness = "claude-code"
	d := testDaemon(t, config.Config{}, j)
	d.restoreHarnessHolds()
	if len(d.HarnessHolds()) != 0 {
		t.Fatalf("holds = %v", d.HarnessHolds())
	}
}

// A run that stops on the model's 5-hour limit gets class harness and holds its harness.
func TestRunThatHitsTheFiveHourLimitHoldsItsHarness(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	j := testJob("a", 1, 50, "normal")
	j.Harness = "claude-code"
	d := testDaemon(t, config.Config{}, j)
	err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "r1", Job: "a", Key: "k", Kind: store.KindRun})
	})
	if err != nil {
		t.Fatal(err)
	}
	o := harness.ClaudeCode{}.Classify(protocol.Entry{Status: 1}, &protocol.Entry{IsError: true, Result: "You've hit your 5-hour limit"})
	if o.Class != "harness" {
		t.Fatalf("class = %q", o.Class)
	}
	r, _ := d.Store.Run("r1")
	if err := d.endRun(r, o, store.EndCanceled); err != nil {
		t.Fatal(err)
	}
	got := d.HarnessHolds()["claude-code"]
	if !strings.Contains(got, "5-hour limit") {
		t.Fatalf("hold = %q", got)
	}
	if js, _ := d.Store.Job("a"); js.Holds["harness"] != got {
		t.Fatalf("store holds = %v", js.Holds)
	}
}
