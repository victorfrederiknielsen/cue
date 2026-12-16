package gate

import (
	"os/exec"
	"syscall"
	"time"
)

// waitDelay is how long Wait waits for the output pipes to close after the gate ends.
const waitDelay = time.Second

// inGroup starts cmd in its own process group. When the context of cmd ends, Cancel
// kills the whole group, so a child of the gate stops too. WaitDelay stops Wait from
// waiting for a pipe that a child still holds open.
func inGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = waitDelay
}

// runGroup runs cmd in its own process group, and then kills what is left of the group:
// a gate leaves no process behind.
func runGroup(cmd *exec.Cmd) error {
	inGroup(cmd)
	err := cmd.Run()
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return err
}
