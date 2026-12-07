package harness

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// SandboxProbe checks that bubblewrap, the sandbox of Claude Code on Linux, can start. It
// runs `bwrap --unshare-user --ro-bind / / true` with a limit of 10 seconds and returns
// the error with the first line of the output. The hold of a broken sandbox and cue doctor
// both call it, so that they give one answer.
func SandboxProbe() error {
	bin, err := exec.LookPath("bwrap")
	if err != nil {
		return fmt.Errorf("the sandbox did not start: bwrap is not installed")
	}
	// Claude Code also needs socat for the sandbox's network proxy (spike Q8). Without it,
	// every run fails at start, so the hold must not clear.
	if _, err := exec.LookPath("socat"); err != nil {
		return fmt.Errorf("the sandbox did not start: socat is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--unshare-user", "--ro-bind", "/", "/", "true").CombinedOutput()
	if err == nil {
		return nil
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if ctx.Err() != nil {
		first = "timeout after 10 seconds"
	}
	if first == "" {
		first = err.Error()
	}
	return fmt.Errorf("the sandbox did not start: %s", first)
}
