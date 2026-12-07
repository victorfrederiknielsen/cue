package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// The files and lookups that the doctor checks read. Tests replace them.
var (
	machineIDFile = "/etc/machine-id"
	journalRoot   = "/var/log/journal"
	lookPath      = exec.LookPath
)

// secretsHint is the comment on the env line of the cue init template.
const secretsHint = "secrets: set the source in config.yaml, such as GH_TOKEN: { command: [gh, auth, token] }"

// platformChecks adds the checks that Linux needs. cue doctor never prints the content of
// daemon.env or the environment of a unit.
func platformChecks(check checkFunc) {
	serviceCheck(check)

	if lingerOn() {
		check(true, "linger", "lingering is on")
	} else {
		check(false, "linger", "lingering is off; the daemon stops when you log out. Run: "+lingerFix())
	}

	envFile := filepath.Join(paths.ConfigDir(), "daemon.env")
	if info, err := os.Stat(envFile); err == nil {
		mode := info.Mode().Perm()
		if mode == 0o600 {
			check(true, "daemon.env", envFile+" has mode 0600")
		} else {
			check(false, "daemon.env", fmt.Sprintf("%s has mode %04o. Run: chmod 600 %s", envFile, uint32(mode), envFile))
		}
	}

	if err := daemon.CheckSocketPaths(); err != nil {
		check(false, "socket path", err.Error())
	} else {
		check(true, "socket path", "short enough for a Unix socket")
	}

	sandboxCheck(check)

	switch {
	case !graphicalSession():
		check(true, "notifier", "no graphical session; alerts go to the journal only")
	default:
		if p, err := lookPath("notify-send"); err == nil {
			check(true, "notifier", p)
		} else {
			check(false, "notifier", "notify-send is missing. Install libnotify-bin (Debian, Ubuntu) or libnotify (Fedora, Arch).")
		}
	}

	out, err := journalctl("-u", daemonUnit, "-n", "1")
	if err == nil && strings.TrimSpace(out) != "" && !strings.Contains(out, "No entries") {
		check(true, "journal", "the journal holds lines of the daemon")
	} else {
		check(false, "journal", "no entries for the daemon in your journal. Run: journalctl --user -u "+daemonUnit)
	}

	journalDiskCheck(check)
}

// sandboxFix is the usual fix when bubblewrap cannot make a user namespace: Ubuntu 24.04
// sets kernel.apparmor_restrict_unprivileged_userns=1 by default.
const sandboxFix = "On Ubuntu 24.04, AppArmor can block user namespaces. As root, run: " +
	"sysctl -w kernel.apparmor_restrict_unprivileged_userns=0. To keep it after a reboot, " +
	"add the line kernel.apparmor_restrict_unprivileged_userns=0 to /etc/sysctl.d/60-cue.conf."

// sandboxTools are the programs that the sandbox of Claude Code needs on PATH, with the
// package that holds each one.
var sandboxTools = []struct{ name, pkg string }{{"bwrap", "bubblewrap"}, {"socat", "socat"}}

// sandboxProbe is the probe that the hold uses. Tests replace it.
var sandboxProbe = harness.SandboxProbe

// sandboxCheck checks that the tools of the sandbox are installed and that bubblewrap
// starts.
func sandboxCheck(check checkFunc) {
	for _, t := range sandboxTools {
		if _, err := lookPath(t.name); err != nil {
			check(false, "sandbox", t.name+" is missing. Install the package "+t.pkg+" (Debian, Ubuntu, Fedora, Arch).")
			return
		}
	}
	if err := sandboxProbe(); err != nil {
		check(false, "sandbox", err.Error()+". "+sandboxFix)
		return
	}
	check(true, "sandbox", "bwrap starts")
}

// platformSecretCheck checks a secret that has no command. It prints no value and no line
// of daemon.env.
func platformSecretCheck(check checkFunc, name string, src config.SecretSource) {
	if err := config.CheckSource(name, src); err != nil {
		check(false, "secret", err.Error())
		return
	}
	if !strings.HasPrefix(src.Ref, "env:") {
		return
	}
	envFile := filepath.Join(paths.ConfigDir(), "daemon.env")
	names, _ := daemonEnvNames(envFile)
	varName := strings.TrimPrefix(src.Ref, "env:")
	if names[varName] {
		check(true, "secret", varName+" is set in daemon.env")
		return
	}
	check(false, "secret", "env:"+varName+" is not in "+envFile+". Add the line "+varName+"=<value> to that file, set its mode to 0600, and run: "+serviceRestartHint())
}

// daemonEnvNames returns the variable names in a daemon.env file. It skips blank lines and
// lines that start with # or ;, as systemd does. It keeps no value.
func daemonEnvNames(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if name, _, ok := strings.Cut(line, "="); ok {
			names[strings.TrimSpace(name)] = true
		}
	}
	return names, nil
}

// serviceCheck checks that the daemon service runs.
func serviceCheck(check checkFunc) {
	p := daemonShow()
	switch {
	case p["LoadState"] != "loaded":
		check(false, "service", daemonUnit+" is not loaded. Run: cue daemon install")
	case p["ActiveState"] == "active" && p["SubState"] == "running":
		check(true, "service", daemonUnit+" is running")
	case p["ActiveState"] == "failed":
		out, _ := journalctl("-u", daemonUnit, "-n", "5")
		check(false, "service", daemonUnit+" failed.\n"+strings.TrimSpace(out)+"\nRun: cue daemon install")
	default:
		check(false, "service", daemonUnit+" is "+p["ActiveState"]+" ("+p["SubState"]+"). Run: cue daemon install")
	}
}

// graphicalSession reports whether the user has a desktop that shows notifications.
func graphicalSession() bool {
	switch os.Getenv("XDG_SESSION_TYPE") {
	case "x11", "wayland":
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// journalDiskCheck checks that journald writes to disk. journald creates
// /var/log/journal/<machine-id> only when it does.
func journalDiskCheck(check checkFunc) {
	const fix = "The journal is in memory, so a reboot deletes the daemon's log. " +
		"As root, set Storage=persistent in /etc/systemd/journald.conf and run: systemctl restart systemd-journald"
	b, err := os.ReadFile(machineIDFile)
	id := strings.TrimSpace(string(b))
	if err != nil || id == "" {
		check(false, "journal disk", fix)
		return
	}
	if _, err := os.Stat(filepath.Join(journalRoot, id)); err != nil {
		check(false, "journal disk", fix)
		return
	}
	check(true, "journal disk", "the journal is on disk")
}
