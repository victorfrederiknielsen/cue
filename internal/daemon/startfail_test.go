package daemon

import (
	"bytes"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// An exec job whose command or cwd cannot start holds only itself. The other jobs of the
// harness go on, and the harness has no hold. The item goes back to ready with a requeue.
func TestJobStartFailureHoldsOnlyThatJob(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	t.Setenv("CUE_HOME", t.TempDir())
	for _, reason := range []string{protocol.ExitCommand, protocol.ExitCwd} {
		t.Run(reason, func(t *testing.T) {
			bad, good := testJob("bad", 1, 50, "normal"), testJob("good", 1, 50, "normal")
			bad.Harness, good.Harness = "exec", "exec"
			bad.Limit.MaxAttempts, bad.Limit.MaxRequeues = 3, 5
			d := testDaemon(t, config.Config{}, bad, good)
			if _, err := d.Store.CommitGate("bad", 0, nil, []store.GateItem{{ID: "x", Key: "k"}}, nil, "a"); err != nil {
				t.Fatal(err)
			}
			err := d.Store.Tx(func(tx *sql.Tx) error {
				if err := store.InsertRun(tx, store.Run{ID: "r1", Job: "bad", Key: "k", Kind: store.KindRun}); err != nil {
					return err
				}
				_, err := store.ClaimItems(tx, "bad", "k", "r1", 20)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			r, _ := d.Store.Run("r1")
			exit := protocol.Entry{Type: protocol.EExit, Status: -1, Reason: reason, Stderr: "start: command /nonexistent/bin: no such file or directory"}
			if err := d.finish(r, exit, nil); err != nil {
				t.Fatal(err)
			}
			if len(d.HarnessHolds()) != 0 {
				t.Errorf("harness holds = %v", d.HarnessHolds())
			}
			js, _ := d.Store.Job("bad")
			if h := js.Holds["failures"]; !strings.Contains(h, "the job did not start") {
				t.Errorf("holds of bad = %v", js.Holds)
			}
			if _, held := js.Holds["harness"]; held {
				t.Errorf("bad has a harness hold: %v", js.Holds)
			}
			if gs, _ := d.Store.Job("good"); len(gs.Holds) != 0 {
				t.Errorf("holds of good = %v", gs.Holds)
			}
			items, _ := d.Store.Items("bad", nil, 10)
			if len(items) != 1 || items[0].Status != store.Ready || items[0].Attempts != 0 || items[0].Requeues != 1 {
				t.Errorf("items = %+v", items)
			}
			nr, _ := d.Store.Run("r1")
			if nr.Status != store.RunCanceled {
				t.Errorf("run status = %q", nr.Status)
			}
		})
	}
}

// A missing claude binary still holds the harness: it is not the job's own program.
func TestHarnessBinaryMissingHoldsTheHarness(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	old := lastProbe["claude-code"]
	t.Cleanup(func() { lastProbe["claude-code"] = old })
	t.Setenv("CUE_HOME", t.TempDir())
	a, b := testJob("a", 1, 50, "normal"), testJob("b", 1, 50, "normal")
	a.Harness, b.Harness = "claude-code", "claude-code"
	d := testDaemon(t, config.Config{}, a, b)
	err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "r1", Job: "a", Key: "k", Kind: store.KindRun})
	})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := d.Store.Run("r1")
	exit := protocol.Entry{Type: protocol.EExit, Status: -1, Reason: protocol.ExitCommand, Stderr: `start: exec: "claude": executable file not found in $PATH`}
	if err := d.finish(r, exit, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.HarnessHolds()["claude-code"]; !ok {
		t.Fatalf("harness holds = %v", d.HarnessHolds())
	}
	if js, _ := d.Store.Job("b"); js.Holds["harness"] == "" {
		t.Errorf("holds of b = %v", js.Holds)
	}
}

// A cron that never fires has no due check: its next check is far ahead, never in the past.
func TestNextCheckOfACronThatNeverFires(t *testing.T) {
	j := testJob("a", 1, 50, "normal")
	j.Trigger = job.Trigger{Cron: "0 0 30 2 *"}
	d := testDaemon(t, config.Config{}, j)
	now := time.Now()
	if next := d.nextCheck(j, now); !next.After(now.AddDate(1, 0, 0)) {
		t.Errorf("next check = %v, want far ahead of %v", next, now)
	}
	// A job with no schedule keeps the zero time.
	w := testJob("w", 1, 50, "normal")
	w.Trigger = job.Trigger{}
	if next := d.nextCheck(w, now); !next.IsZero() {
		t.Errorf("next check of a job with no schedule = %v", next)
	}
}

// A broken config.yaml at start goes into the log, as at a reload, and so does each
// unknown key.
func TestStartConfigLogsErrorsAndWarnings(t *testing.T) {
	cases := []struct {
		body string
		want []string
	}{
		{"max_runs: -1\n", []string{"config.yaml is not loaded", "max_runs must be 0 or more"}},
		{"max_runs: [4\n", []string{"config.yaml is not loaded"}},
		{"max_runs: 3\nmax_runz: 9\n", []string{"config.yaml: unknown key max_runz"}},
	}
	for _, c := range cases {
		dir := t.TempDir()
		t.Setenv("CUE_CONFIG", dir)
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		d := testDaemon(t, config.Config{})
		var buf bytes.Buffer
		d.Log = log.New(&buf, "", 0)
		d.loadStartConfig()
		for _, w := range c.want {
			if !strings.Contains(buf.String(), w) {
				t.Errorf("%q: log %q lacks %q", c.body, buf.String(), w)
			}
		}
	}
}
