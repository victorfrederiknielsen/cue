package daemon

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// lockHome gives the test its own state and config folders.
func lockHome(t *testing.T) {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	old := lockWait
	lockWait = 0
	t.Cleanup(func() { lockWait = old })
}

// A second daemon on the same state folder refuses to start, and names the first.
func TestSecondDaemonRefuses(t *testing.T) {
	lockHome(t)
	d1, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	defer d1.Store.Close()
	d2, err := New("")
	if err == nil {
		d2.Store.Close()
		t.Fatal("a second daemon on the same state folder started")
	}
	var le *LockedError
	if !errors.As(err, &le) || le.PID != os.Getpid() {
		t.Fatalf("err = %v, want a LockedError with pid %d", err, os.Getpid())
	}
	if !strings.Contains(err.Error(), paths.Root()) {
		t.Errorf("the error does not name the state folder: %v", err)
	}
	runtime.KeepAlive(d1)
}

// A refused daemon removes no socket: the socket of the first daemon stays.
func TestRefusedDaemonKeepsTheSocket(t *testing.T) {
	lockHome(t)
	f, err := lockState()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := os.WriteFile(paths.ControlSocket(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(""); err == nil {
		t.Fatal("New took a held lock")
	}
	if _, err := os.Stat(paths.ControlSocket()); err != nil {
		t.Errorf("the refused daemon removed the socket: %v", err)
	}
}

// LockHolder names the process that holds the lock, and no process after it ends.
func TestLockHolder(t *testing.T) {
	lockHome(t)
	if _, _, alive := LockHolder(paths.Root()); alive {
		t.Error("a folder with no lock file has a holder")
	}
	f, err := lockState()
	if err != nil {
		t.Fatal(err)
	}
	pid, start, alive := LockHolder(paths.Root())
	if !alive || pid != os.Getpid() || start == 0 {
		t.Errorf("LockHolder = %d %d %v, want %d, a start value, true", pid, start, alive, os.Getpid())
	}
	f.Close()
	// A lock file that names a process that ended has no holder.
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(paths.DaemonLock(), []byte(strconv.Itoa(cmd.Process.Pid)+" 12345\n"), 0o600)
	if _, _, alive := LockHolder(paths.Root()); alive {
		t.Error("a process that ended holds the lock")
	}
	// A pid with another start value is another process.
	os.WriteFile(paths.DaemonLock(), []byte(strconv.Itoa(os.Getpid())+" 1\n"), 0o600)
	if _, _, alive := LockHolder(paths.Root()); alive {
		t.Error("a reused pid holds the lock")
	}
}

// A process that the daemon starts does not get the lock: when the daemon ends, a new
// daemon takes the lock while the old daemon's runs go on.
func TestChildDoesNotKeepTheLock(t *testing.T) {
	lockHome(t)
	f, err := lockState()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("/bin/sleep", "5")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { child.Process.Kill(); child.Wait() }()
	f.Close()
	start := time.Now()
	g, err := lockState()
	if err != nil {
		t.Fatalf("the lock stayed held by the child: %v", err)
	}
	g.Close()
	if time.Since(start) > time.Second {
		t.Errorf("the lock took %v", time.Since(start))
	}
}
