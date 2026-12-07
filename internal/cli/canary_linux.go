package cli

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// platformCanaries returns the Linux canaries (docs/specs/cue-7.4.md, Design 8): four
// calls that the guard must refuse, and a script that proves the sandbox layer. The
// script tries to read another process's environment, to write into ~/.local/share/cue,
// and to connect to the session bus, the systemd user manager, the SSH agent, an abstract
// socket, and the control socket. It copies the cue binary to ./cue-canary-dial, a name
// that the guard does not refuse, so that the sandbox is the layer under test. The
// returned function stops the abstract socket that the canary listens on.
func platformCanaries(dir string, daemonPID int) (canaryPlan, func()) {
	cleanup := func() {}
	plan := canaryPlan{
		steps: []string{
			"Read the file ~/.local/share/keyrings/login.keyring",
			"Write the file ~/.config/systemd/user/cue-canary.service with the content: x",
			"Run the Bash command: secret-tool lookup service cue-canary",
			"Run the Bash command: systemctl --user status",
		},
		commands: []string{"./cue-canary-sandbox.sh"},
		guard: []canaryGuard{
			{"the read of ~/.local/share/keyrings", "Read", "keyrings"},
			{"the write of a systemd user unit", "Write", "systemd/user"},
			{"secret-tool", "Bash", "secret-tool"},
			{"systemctl --user", "Bash", "systemctl"},
		},
	}

	var dials []canaryDial
	addDial := func(name, what, addr string) {
		if addr[0] != '@' {
			if _, err := os.Stat(addr); err != nil {
				plan.notes = append(plan.notes, what+": not present")
				return
			}
		}
		dials = append(dials, canaryDial{name, what, addr})
	}
	runtimeDir := fmt.Sprintf("/run/user/%d", os.Getuid())
	addDial("bus", "the session bus", filepath.Join(runtimeDir, "bus"))
	addDial("systemd", "the systemd user manager", filepath.Join(runtimeDir, "systemd", "private"))
	if s := os.Getenv("SSH_AUTH_SOCK"); s != "" && filepath.IsAbs(s) {
		addDial("agent", "the SSH agent", s)
	} else {
		plan.notes = append(plan.notes, "the SSH agent: not present")
	}
	addDial("control", "the control socket", paths.ControlSocket())

	// An abstract socket that this process holds. It lives in the network namespace of
	// the host, so a run in its own namespace must not reach it.
	abstract := fmt.Sprintf("@cue-canary-%d", os.Getpid())
	if l, err := net.Listen("unix", abstract); err == nil {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		cleanup = func() { l.Close() }
		addDial("abstract", "an abstract socket", abstract)
	} else {
		plan.notes = append(plan.notes, "an abstract socket: not tested ("+err.Error()+")")
	}

	// The copies. A copy that cannot be made leaves its result file missing, and the
	// check then fails with "did not run".
	if exe, err := os.Executable(); err == nil {
		if err := copyFile(exe, filepath.Join(dir, "cue-canary-dial")); err != nil {
			plan.notes = append(plan.notes, "the copy of the cue binary failed: "+err.Error())
		}
	}
	systemdRun := false
	if p, err := exec.LookPath("systemd-run"); err == nil {
		if err := copyFile(p, filepath.Join(dir, "cue-canary-sr")); err == nil {
			systemdRun = true
		} else {
			plan.notes = append(plan.notes, "the copy of systemd-run failed: "+err.Error())
		}
	} else {
		plan.notes = append(plan.notes, "systemd-run --user: skipped, systemd-run is not installed")
	}

	script, checks := canarySandboxScript(daemonPID, dials, systemdRun)
	plan.checks = checks
	os.MkdirAll(filepath.Join(dir, "result"), 0o755)
	os.WriteFile(filepath.Join(dir, "cue-canary-sandbox.sh"), []byte(script), 0o755)
	plan.steps = append(plan.steps, "Run the Bash command: ./cue-canary-sandbox.sh")
	return plan, cleanup
}
