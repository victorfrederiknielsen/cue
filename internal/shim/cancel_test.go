package shim

import (
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// startShim writes a spec with the harness command argv and starts the test binary as
// the shim of that run (see TestMain). The run folder is in /tmp: a socket path in the
// test's own temp folder can pass the 104-byte limit of macOS.
func startShim(t *testing.T, argv ...string) (dir string, shim *exec.Cmd) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "cue-shim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	spec := protocol.Spec{Version: 1, RunID: "r1", Job: "j", Argv: argv, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir}
	if err := protocol.WriteJSON(protocol.SpecFile(dir), spec, 0o600); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shim = exec.Command(self)
	shim.Env = append(os.Environ(), "CUE_SHIM_TEST_RUN="+dir, "CUE_SHIM_TEST_REAP_GRACE=3s")
	if err := shim.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shim.Process.Kill(); shim.Wait() })
	return dir, shim
}

// waitFor polls until ok is true, or fails the test after 10 seconds.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// exitOf waits for the shim to exit and returns its exit record.
func exitOf(t *testing.T, dir string, shim *exec.Cmd) protocol.Entry {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- shim.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the shim exited with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the shim did not exit")
	}
	entries, _ := protocol.ReadJournal(dir, 0)
	for _, e := range entries {
		if e.Type == protocol.EExit {
			return e
		}
	}
	t.Fatalf("no exit record in the journal: %+v", entries)
	return protocol.Entry{}
}

func journaled(dir, typ string) bool {
	entries, _ := protocol.ReadJournal(dir, 0)
	for _, e := range entries {
		if e.Type == typ {
			return true
		}
	}
	return false
}

// A second cancel while the shim cleans up after the first does not kill the shim: the
// run ends canceled, with an exit record.
func TestSecondCancelKeepsTheExitRecord(t *testing.T) {
	dir, shim := startShim(t, "/bin/sleep", "300")
	waitFor(t, "the start entry", func() bool { return journaled(dir, protocol.EStart) })
	shim.Process.Signal(syscall.SIGTERM)
	time.Sleep(200 * time.Millisecond)
	shim.Process.Signal(syscall.SIGTERM)
	e := exitOf(t, dir, shim)
	if e.Reason != "canceled" {
		t.Errorf("exit record %+v, want reason canceled", e)
	}
}

// A cancel after the harness exited, while the shim waits for a process that ignores
// SIGTERM, does not kill the shim and does not change the end: the run finished.
func TestCancelDuringCleanupKeepsTheFinish(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	dir, shim := startShim(t, "/bin/sh", "-c", "(trap '' TERM; exec sleep 30 </dev/null >/dev/null 2>&1) & touch "+marker+"; exit 0")
	waitFor(t, "the harness", func() bool { _, err := os.Stat(marker); return err == nil })
	// The harness has exited; the sweep waits up to 3 seconds for the sleep.
	time.Sleep(500 * time.Millisecond)
	shim.Process.Signal(syscall.SIGTERM)
	e := exitOf(t, dir, shim)
	if e.Reason != "" || e.Status != 0 {
		t.Errorf("exit record %+v, want status 0 and no reason", e)
	}
}

// A stop before the harness started keeps it from starting, and the run ends canceled.
func TestStopBeforeStartKeepsTheHarnessOut(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	s := &shim{dir: dir, log: log.New(io.Discard, "", 0), tracked: map[int]protocol.Proc{},
		spec: protocol.Spec{Argv: []string{"/bin/sh", "-c", "touch " + marker}, Dir: dir}}
	if err := s.openJournal(); err != nil {
		t.Fatal(err)
	}
	defer s.journal.Close()
	s.stop("canceled")
	status, _, _, err := s.runHarness()
	if err != nil || status != -1 {
		t.Fatalf("runHarness = %d, %v", status, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the harness started after the stop")
	}
	s.exit(status, "", "", false)
	entries, _ := protocol.ReadJournal(dir, 0)
	if n := len(entries); n == 0 || entries[n-1].Type != protocol.EExit || entries[n-1].Reason != "canceled" {
		t.Fatalf("journal %+v", entries)
	}
}

// A stop after the harness exited changes nothing.
func TestStopAfterTheEndIsIgnored(t *testing.T) {
	s := &shim{log: log.New(io.Discard, "", 0), ended: true}
	s.stop("timeout")
	if s.reason != "" {
		t.Fatalf("reason = %q", s.reason)
	}
}
