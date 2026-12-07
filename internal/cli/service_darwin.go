package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// On macOS the service is two launchd agents: the daemon and the watchdog.

func agentPlist(label string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

// serviceSupported returns nil: macOS has the service.
func serviceSupported() error { return nil }

// serviceInstall writes the launchd agents of the daemon and the watchdog, and loads them.
func serviceInstall(bin string, env map[string]string) error {
	logPath := filepath.Join(paths.Root(), "launchd.log")
	daemonPlist, watchdogPlist := launchdPlists(bin, logPath, env)
	uid := strconv.Itoa(os.Getuid())
	for label, body := range map[string]string{daemonLabel: daemonPlist, watchdogLabel: watchdogPlist} {
		p := agentPlist(label)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
		exec.Command("launchctl", "bootout", "gui/"+uid+"/"+label).Run()
		// bootout returns before launchd has removed the job, and bootstrap fails until it has.
		for i := 0; i < 50 && launchdLoaded(label); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		var lastErr error
		for i := 0; i < 5; i++ {
			out, err := exec.Command("launchctl", "bootstrap", "gui/"+uid, p).CombinedOutput()
			if err == nil {
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("launchctl bootstrap %s: %v %s", label, err, strings.TrimSpace(string(out)))
			time.Sleep(500 * time.Millisecond)
		}
		if lastErr != nil {
			return lastErr
		}
	}
	fmt.Printf("Installed the daemon (%s) and the watchdog (every 5 minutes).\n", bin)
	fmt.Println("launchd agents cannot read ~/Documents, ~/Desktop, or ~/Downloads. Give jobs a cwd outside them,")
	fmt.Println("or give " + bin + " Full Disk Access in System Settings > Privacy & Security.")
	return nil
}

// serviceUninstall unloads and removes the launchd agents.
func serviceUninstall() error {
	uid := strconv.Itoa(os.Getuid())
	for _, l := range []string{daemonLabel, watchdogLabel} {
		exec.Command("launchctl", "bootout", "gui/"+uid+"/"+l).Run()
		os.Remove(agentPlist(l))
	}
	return nil
}

// serviceState reports the daemon agent. launchd has no failed state, so failed is false.
func serviceState() (loaded, running, failed bool, detail string) {
	loaded = launchdLoaded(daemonLabel)
	running = launchdRunning(daemonLabel)
	detail = fmt.Sprintf("launchd    daemon loaded: %v, running: %v · watchdog loaded: %v", loaded, running, launchdLoaded(watchdogLabel))
	return loaded, running, false, detail
}

// serviceLogHint returns where to look when the daemon does not answer.
func serviceLogHint() string { return paths.DaemonLog() }

// serviceRestartHint returns the command that restarts the daemon.
func serviceRestartHint() string { return "launchctl kickstart -k gui/$(id -u)/com.cue.daemon" }

// uninstallText is what cue daemon uninstall prints.
func uninstallText() string {
	return "Removed the daemon and watchdog agents. Runs that are in progress keep running; state stays in " + paths.Root()
}

// watchdogState reports the watchdog agent.
func watchdogState() (loaded bool, detail string) {
	return launchdLoaded(watchdogLabel), "launchd agent " + watchdogLabel
}

// signBinary signs bin with the local identity. The note says what that means for the
// user. A failed signature is not fatal: the binary keeps its ad-hoc signature.
func signBinary(bin string) (note string, err error) {
	if err := signStable(bin); err != nil {
		return "Signing: " + err.Error() + "\n" +
			"The daemon runs with an ad-hoc signature; macOS asks for file access again after each rebuild.", err
	}
	return "Signed with \"" + signingName + "\": macOS keeps its file-access decisions across rebuilds.", nil
}

func launchdRunning(label string) bool {
	out, err := exec.Command("launchctl", "print", "gui/"+strconv.Itoa(os.Getuid())+"/"+label).Output()
	return err == nil && strings.Contains(string(out), "state = running")
}

// servicePID is the process ID of the running daemon, or 0.
func servicePID() int {
	out, err := exec.Command("launchctl", "print", "gui/"+strconv.Itoa(os.Getuid())+"/"+daemonLabel).Output()
	if err != nil {
		return 0
	}
	return launchdPID(string(out))
}

// launchdPID reads the "pid = N" line of launchctl print.
func launchdPID(out string) int {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "pid = "); ok {
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	return 0
}

// stackLogHint is where the daemon's stacks go when it gets SIGQUIT.
func stackLogHint() string { return filepath.Join(paths.Root(), "launchd.log") }

func launchdLoaded(label string) bool {
	return exec.Command("launchctl", "print", "gui/"+strconv.Itoa(os.Getuid())+"/"+label).Run() == nil
}

// signingName is the local code-signing identity. macOS ties privacy decisions to a
// binary's designated requirement; with an ad-hoc signature that is the build's hash,
// so every rebuild asks again. A fixed identifier plus this certificate stays the same.
const signingName = "cue local signing"

// signStable signs bin with the local identity, creating the identity once if needed.
func signStable(bin string) error {
	if exec.Command("security", "find-certificate", "-c", signingName).Run() != nil {
		if err := createSigningIdentity(); err != nil {
			return fmt.Errorf("could not create the %q identity: %w", signingName, err)
		}
		fmt.Printf("Created the code-signing identity %q in your login keychain.\n", signingName)
	}
	out, err := exec.Command("codesign", "--force", "--sign", signingName, "--identifier", "com.cue.cue", bin).CombinedOutput()
	if err != nil {
		return fmt.Errorf("codesign: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// createSigningIdentity makes a self-signed code-signing certificate and imports it, with
// its key, into the login keychain. Only codesign may use the key.
func createSigningIdentity() error {
	dir, err := os.MkdirTemp("", "cue-sign-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	os.Chmod(dir, 0o700)
	cnf := `[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = ` + signingName + `
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
`
	if err := os.WriteFile(filepath.Join(dir, "req.cnf"), []byte(cnf), 0o600); err != nil {
		return err
	}
	pass := make([]byte, 18)
	if _, err := io.ReadFull(randReader(), pass); err != nil {
		return err
	}
	pw := fmt.Sprintf("%x", pass)
	// The system openssl writes PKCS#12 in the format that the keychain imports.
	steps := [][]string{
		{"/usr/bin/openssl", "req", "-x509", "-newkey", "rsa:2048", "-keyout", "key.pem", "-out", "cert.pem", "-days", "3650", "-nodes", "-config", "req.cnf"},
		{"/usr/bin/openssl", "pkcs12", "-export", "-inkey", "key.pem", "-in", "cert.pem", "-out", "id.p12", "-passout", "pass:" + pw, "-name", signingName},
		{"security", "import", "id.p12", "-k", filepath.Join(os.Getenv("HOME"), "Library", "Keychains", "login.keychain-db"), "-P", pw, "-T", "/usr/bin/codesign"},
	}
	for _, s := range steps {
		cmd := exec.Command(s[0], s[1:]...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v %s", s[1], err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func randReader() io.Reader {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		return strings.NewReader("")
	}
	return f
}
