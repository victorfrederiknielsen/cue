package shim

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"syscall"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// startError is a start failure with the reason of the exit record: protocol.ExitCwd or
// protocol.ExitCommand.
type startError struct {
	reason string
	err    error
}

func (e *startError) Error() string { return e.err.Error() }
func (e *startError) Unwrap() error { return e.err }

// checkCwd returns a startError when dir is set and is not a folder. The process start
// reports a missing folder as a missing program, because the start has a SysProcAttr.
func checkCwd(dir string) error {
	if dir == "" {
		return nil
	}
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		err = fmt.Errorf("cwd %s does not exist", dir)
	case err != nil:
		err = fmt.Errorf("cwd %s cannot be used: %v", dir, errors.Unwrap(err))
	case !fi.IsDir():
		err = fmt.Errorf("cwd %s is not a folder", dir)
	default:
		return nil
	}
	return &startError{reason: protocol.ExitCwd, err: err}
}

// commandError gives the start error of the program name a reason. A program that is not
// found or cannot run is protocol.ExitCommand; any other error keeps no reason.
func commandError(name string, err error) error {
	var pe *fs.PathError
	switch {
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, exec.ErrDot):
		return &startError{reason: protocol.ExitCommand, err: err}
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOEXEC),
		errors.Is(err, syscall.ENOTDIR):
		cause := err
		if errors.As(err, &pe) {
			cause = pe.Err
		}
		return &startError{reason: protocol.ExitCommand, err: fmt.Errorf("command %s: %v", name, cause)}
	}
	return err
}
