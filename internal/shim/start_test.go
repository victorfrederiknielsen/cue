package shim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// runStart runs the shim on a spec that cannot start, and returns its exit record. The run
// folder is under /tmp: a socket path has at most 104 bytes on macOS.
func runStart(t *testing.T, argv []string, dir string) protocol.Entry {
	t.Helper()
	run, err := os.MkdirTemp("/tmp", "cue-shim-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(run) })
	spec := protocol.Spec{Version: 1, RunID: "rSTART", Job: "j", Harness: "exec", Argv: argv, Dir: dir, TimeoutSec: 30}
	if err := protocol.WriteJSON(protocol.SpecFile(run), spec, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run(run, nil); code != 1 {
		t.Errorf("Run = %d, want 1", code)
	}
	entries, err := protocol.ReadJournal(run, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type == protocol.EExit {
			return e
		}
	}
	t.Fatalf("no exit record in %+v", entries)
	return protocol.Entry{}
}

// A missing cwd gives the reason cwd and names the folder, not the program.
func TestStartMissingCwd(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	e := runStart(t, []string{"/bin/sh", "-c", "true"}, gone)
	if e.Reason != protocol.ExitCwd {
		t.Errorf("reason = %q, want %q", e.Reason, protocol.ExitCwd)
	}
	if !strings.Contains(e.Stderr, "cwd "+gone+" does not exist") || strings.Contains(e.Stderr, "/bin/sh") {
		t.Errorf("stderr = %q, want the cwd and no program", e.Stderr)
	}
}

// A cwd that is a file gives the reason cwd.
func TestStartCwdIsAFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e := runStart(t, []string{"/bin/sh", "-c", "true"}, f)
	if e.Reason != protocol.ExitCwd || !strings.Contains(e.Stderr, "is not a folder") {
		t.Errorf("exit = %+v", e)
	}
}

// A program that is not found, or that cannot run, gives the reason command.
func TestStartBadCommand(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"/nonexistent/bin"}, {plain}, {"cue-no-such-program-xyz"}} {
		e := runStart(t, argv, t.TempDir())
		if e.Reason != protocol.ExitCommand {
			t.Errorf("%v: reason = %q, want %q (stderr %q)", argv, e.Reason, protocol.ExitCommand, e.Stderr)
		}
		if !strings.Contains(e.Stderr, argv[0]) {
			t.Errorf("%v: stderr %q does not name the program", argv, e.Stderr)
		}
	}
}
