package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
)

// LockedError is the error of a daemon that finds the lock of its state folder held.
type LockedError struct {
	PID  int // the daemon that holds the lock, or 0 when the lock file does not name it
	Root string
}

func (e *LockedError) Error() string {
	who := "Another cue daemon"
	if e.PID > 0 {
		who = fmt.Sprintf("Another cue daemon (pid %d)", e.PID)
	}
	return who + " serves " + e.Root + ". Stop it first, or set CUE_HOME to another folder."
}

// lockWait is how long a daemon tries to take the lock of the state folder. A daemon that
// stops holds the lock until its process ends.
var lockWait = 2 * time.Second

// lockState takes the exclusive lock of the state folder (flock on paths.DaemonLock), and
// writes the pid and the start value of this process into the lock file. The lock holds
// until the returned file closes or the process ends. The file is close-on-exec, so a
// process that the daemon starts does not hold the lock.
func lockState() (*os.File, error) {
	p := paths.DaemonLock()
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", p, err)
		}
		if !time.Now().Before(deadline) {
			pid, _ := readLock(p)
			f.Close()
			return nil, &LockedError{PID: pid, Root: paths.Root()}
		}
		time.Sleep(100 * time.Millisecond)
	}
	pid := os.Getpid()
	line := fmt.Sprintf("%d %d\n", pid, proc.StartTime(pid))
	if err := f.Truncate(0); err == nil {
		f.WriteAt([]byte(line), 0)
	}
	return f, nil
}

// readLock returns the pid and the start value that a lock file names.
func readLock(p string) (pid int, start int64) {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, 0
	}
	fmt.Sscan(strings.TrimSpace(string(b)), &pid, &start)
	return pid, start
}

// LockHolder returns the daemon that holds the lock of the state folder root: the pid and
// the start value in its lock file. alive is true when that process still runs. A lock
// file that names a process that ended, or a reused pid, is not alive.
func LockHolder(root string) (pid int, start int64, alive bool) {
	pid, start = readLock(filepath.Join(root, filepath.Base(paths.DaemonLock())))
	return pid, start, pid > 0 && start != 0 && proc.Alive(pid, start)
}
