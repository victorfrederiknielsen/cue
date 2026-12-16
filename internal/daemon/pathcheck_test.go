package daemon

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// A path value that is not a valid name, such as ../victim from /jobs/..%2Fvictim, gets a
// 400 on every route, and the route changes nothing.
func TestRoutesRefuseAnInvalidPathValue(t *testing.T) {
	t.Setenv("CUE_CONFIG", t.TempDir())
	d := testDaemon(t, config.Config{}, testJob("a", 1, 50, "normal"))
	victim := filepath.Join(paths.ConfigDir(), "victim.yaml")
	if err := os.WriteFile(victim, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ method, path string }{
		{"POST", "/jobs/..%2Fvictim/remove"},
		{"POST", "/jobs/..%2Fx/pause"},
		{"POST", "/jobs/..%2Fx/resume"},
		{"GET", "/jobs/..%2Fx"},
		{"GET", "/jobs/..%2Fx/cursor"},
		{"POST", "/jobs/..%2Fx/cursor/reset"},
		{"GET", "/jobs/..%2Fx/deliveries"},
		{"POST", "/jobs/a/holds/..%2Fx/clear"},
		{"POST", "/jobs/a%0Ab/pause"},
		{"POST", "/lifecycles/..%2Fx/pause"},
		{"GET", "/runs/..%2Fx"},
		{"GET", "/items/..%2Fx"},
		{"POST", "/harnesses/..%2Fx/probe"},
		{"GET", "/secrets/..%2Fx"},
	}
	for _, c := range cases {
		code, msg := call(t, d, c.method, c.path, "")
		if code != 400 {
			t.Errorf("%s %s: %d %q, want 400", c.method, c.path, code, msg)
		}
	}
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("the remove reached the file outside the jobs folder: %v", err)
	}
	if _, err := d.Store.Job("../x"); err == nil {
		t.Error("the pause of ../x made a store row")
	}
	if code, msg := call(t, d, "POST", "/jobs/a/pause", ""); code != 200 {
		t.Errorf("pause of a valid job: %d %q", code, msg)
	}
	if _, err := d.RemoveJob("../victim"); err == nil {
		t.Error("RemoveJob took ../victim")
	}
}

func TestPathWildcards(t *testing.T) {
	got := pathWildcards("POST /jobs/{job}/holds/{hold}/clear")
	if len(got) != 2 || got[0] != "job" || got[1] != "hold" {
		t.Errorf("%q", got)
	}
	if got := pathWildcards("GET /x/{rest...}"); len(got) != 1 || got[0] != "rest" {
		t.Errorf("%q", got)
	}
	if got := pathWildcards("GET /status"); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

// A process whose parent exited has parent 1, so the walk up the parents does not reach the
// shim. callerInRun still finds it by its process group or by the tracked processes.
func TestCallerInRunFindsAnOrphanedProcess(t *testing.T) {
	d := authDaemon(t)
	oldGet := procGetFn
	t.Cleanup(func() { procGetFn = oldGet })
	// PIDs above every real PID, so proc.EnvValue finds no process.
	const (
		shim    = 4190001
		harness = 4190002 // leads its own group; exited
		child   = 4190003 // tracked; its parent exited
		orphan  = 4190004 // in the harness group; parent 1
		reused  = 4190005 // a group leader with the PID of a tracked process, but a new start
		other   = 4190006
	)
	table := map[int]proc.Info{
		shim:   {PID: shim, PPID: 1, PGID: shim, Start: 1},
		child:  {PID: child, PPID: 1, PGID: child, Start: 3},
		orphan: {PID: orphan, PPID: 1, PGID: harness, Start: 4},
		reused: {PID: reused, PPID: 1, PGID: reused, Start: 99},
		other:  {PID: other, PPID: 1, PGID: other, Start: 6},
	}
	procGetFn = func(pid int) (proc.Info, error) {
		if p, ok := table[pid]; ok {
			return p, nil
		}
		return proc.Info{}, errors.New("no such process")
	}
	if err := d.Store.Tx(func(tx *sql.Tx) error {
		if err := store.InsertRun(tx, store.Run{ID: "r1", Job: "a", Key: "k", Kind: store.KindRun}); err != nil {
			return err
		}
		for _, p := range []store.Process{{Run: "r1", PID: harness, Start: 2}, {Run: "r1", PID: child, Start: 3}, {Run: "r1", PID: reused, Start: 5}} {
			if err := store.UpsertProcess(tx, p); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.Store.SetShim("r1", shim, 1, "")
	for pid, want := range map[int]bool{orphan: true, child: true, reused: false, other: false} {
		if got := d.callerInRun(pid); got != want {
			t.Errorf("callerInRun(%d) = %v, want %v", pid, got, want)
		}
	}
}
