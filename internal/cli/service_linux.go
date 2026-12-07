package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// On Linux the service is three systemd user units: the daemon service, the watchdog
// service, and the watchdog timer.

const (
	daemonUnit   = "cue-daemon.service"
	watchdogUnit = "cue-watchdog.service"
	timerUnit    = "cue-watchdog.timer"
)

// runCmd runs a command with a 20-second timeout and returns its combined output.
func runCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// The commands that the service code runs. Tests replace them.
var (
	// systemctl runs: systemctl --user <args>
	systemctl = func(args ...string) (string, error) {
		return runCmd("systemctl", append([]string{"--user"}, args...)...)
	}
	loginctl = func(args ...string) (string, error) {
		return runCmd("loginctl", args...)
	}
	// journalctl runs: journalctl --user <args> --no-pager
	journalctl = func(args ...string) (string, error) {
		return runCmd("journalctl", append(append([]string{"--user"}, args...), "--no-pager")...)
	}
)

var errNoManager = errors.New("The systemd user service manager does not answer. " +
	"Log in as the user over SSH or on the console, then run `cue daemon install` again. " +
	"Run `cue doctor` for more.")

// unitDir returns the folder that systemd reads user units from.
func unitDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "systemd", "user")
}

// serviceSupported returns an error when the systemd user service manager does not answer.
func serviceSupported() error {
	if _, err := systemctl("show-environment"); err != nil {
		return errNoManager
	}
	return nil
}

// writeUnit writes a unit file with mode 0600. It writes a temp file in the same folder and
// renames it over the unit file, so a reader never sees half a file.
func writeUnit(dir, name, body string) error {
	tmp, err := os.CreateTemp(dir, "."+name+".tmp-")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp.Name())
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	ok = true
	return nil
}

// currentUser returns the login name for the lingering command.
func currentUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "$USER"
}

// lingerOn reports whether lingering is on for the user. A failed read counts as off.
func lingerOn() bool {
	out, err := loginctl("show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	return err == nil && strings.TrimSpace(out) == "Linger=yes"
}

// lingerFix is the command that turns lingering on.
func lingerFix() string { return "sudo loginctl enable-linger " + currentUser() }

// serviceInstall writes the three units, loads them, and starts the daemon and the timer.
// It returns errNoLinger, after every other step, when lingering is off.
func serviceInstall(bin string, env map[string]string) error {
	dir := unitDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	daemonBody, watchdogBody, timerBody, err := systemdUnits(bin, env, filepath.Join(paths.ConfigDir(), "daemon.env"))
	if err != nil {
		return err
	}
	for name, body := range map[string]string{daemonUnit: daemonBody, watchdogUnit: watchdogBody, timerUnit: timerBody} {
		if err := writeUnit(dir, name, body); err != nil {
			return err
		}
	}
	if out, err := systemctl("daemon-reload"); err != nil {
		return fmt.Errorf("systemctl --user daemon-reload: %v %s", err, strings.TrimSpace(out))
	}
	if out, _ := systemctl("show", "-p", "LoadState", daemonUnit); strings.TrimSpace(out) != "LoadState=loaded" {
		return fmt.Errorf("systemd did not load %s from %s. systemd reads user units from $XDG_CONFIG_HOME/systemd/user when XDG_CONFIG_HOME is set. "+
			"Unset XDG_CONFIG_HOME, or link that folder to %s, then run cue daemon install again", daemonUnit, dir, dir)
	}
	// A service in the start-limit state refuses restart until reset-failed runs.
	systemctl("reset-failed", daemonUnit, watchdogUnit)
	if out, err := systemctl("enable", daemonUnit, timerUnit); err != nil {
		return fmt.Errorf("systemctl --user enable: %v %s", err, strings.TrimSpace(out))
	}
	// restart also starts a daemon that does not run.
	if out, err := systemctl("restart", daemonUnit); err != nil {
		return fmt.Errorf("systemctl --user restart %s: %v %s", daemonUnit, err, strings.TrimSpace(out))
	}
	if out, err := systemctl("start", timerUnit); err != nil {
		return fmt.Errorf("systemctl --user start %s: %v %s", timerUnit, err, strings.TrimSpace(out))
	}
	fmt.Printf("Installed the daemon (%s) and the watchdog (every 5 minutes).\n", bin)
	if !lingerOn() {
		fmt.Println("Lingering is off, so the daemon and its runs stop when your last login session ends.")
		fmt.Println("Run: " + lingerFix())
		return errNoLinger
	}
	return nil
}

// serviceUninstall stops and removes the three units. It keeps state, the binary, and
// lingering.
func serviceUninstall() error {
	// With no answer from systemd, a removed unit file would leave the services running
	// with no unit.
	if err := serviceSupported(); err != nil {
		return err
	}
	// The error is ignored: a second uninstall finds no units.
	systemctl("disable", "--now", daemonUnit, timerUnit)
	dir := unitDir()
	for _, name := range []string{daemonUnit, watchdogUnit, timerUnit} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	systemctl("daemon-reload")
	systemctl("reset-failed", daemonUnit, watchdogUnit)
	return nil
}

// parseShow parses the output of systemctl show: one Key=value pair on each line.
func parseShow(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			m[k] = v
		}
	}
	return m
}

// daemonShow returns the properties of the daemon service.
func daemonShow() map[string]string {
	out, _ := systemctl("show", daemonUnit, "-p", "LoadState", "-p", "ActiveState", "-p", "SubState", "-p", "Result")
	return parseShow(out)
}

// servicePID is the process ID of the running daemon, or 0.
func servicePID() int {
	out, _ := systemctl("show", daemonUnit, "-p", "MainPID")
	n, _ := strconv.Atoi(parseShow(out)["MainPID"])
	return n
}

// stackLogHint is where the daemon's stacks go when it gets SIGQUIT.
func stackLogHint() string { return "journalctl --user -u " + daemonUnit }

// serviceState reports the daemon service.
func serviceState() (loaded, running, failed bool, detail string) {
	p := daemonShow()
	loaded = p["LoadState"] == "loaded"
	running = p["ActiveState"] == "active" && p["SubState"] == "running"
	failed = p["ActiveState"] == "failed"
	wd, _ := watchdogState()
	linger := "no"
	if lingerOn() {
		linger = "yes"
	}
	detail = fmt.Sprintf("systemd    daemon loaded: %v, running: %v, failed: %v · watchdog loaded: %v · lingering: %s",
		loaded, running, failed, wd, linger)
	return loaded, running, failed, detail
}

// serviceLogHint returns where to look when the daemon does not answer.
func serviceLogHint() string {
	return "journalctl --user -u " + daemonUnit + " -u " + watchdogUnit
}

// serviceRestartHint returns the command that restarts the daemon.
func serviceRestartHint() string { return "systemctl --user restart " + daemonUnit }

// uninstallText is what cue daemon uninstall prints.
func uninstallText() string {
	return "Removed the daemon service, the watchdog service, and the watchdog timer. " +
		"Runs that are in progress keep running. State stays in " + paths.Root() +
		", and so do the binary under ~/.local/share/cue/bin and lingering."
}

// watchdogState reports the watchdog timer.
func watchdogState() (loaded bool, detail string) {
	out, _ := systemctl("show", timerUnit, "-p", "ActiveState", "-p", "NextElapseUSecRealtime")
	p := parseShow(out)
	if p["ActiveState"] != "active" {
		state := p["ActiveState"]
		if state == "" {
			state = "not loaded"
		}
		return false, timerUnit + " " + state
	}
	detail = timerUnit + " active"
	if next := p["NextElapseUSecRealtime"]; next != "" {
		detail += ", next run " + next
	}
	return true, detail
}

// signBinary does nothing: Linux has no code-signing step.
func signBinary(bin string) (note string, err error) { return "", nil }
