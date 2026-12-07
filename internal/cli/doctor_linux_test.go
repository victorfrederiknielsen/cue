package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

type doctorLine struct {
	ok           bool
	what, detail string
}

// runPlatformChecks runs the Linux checks with fakes. The machine-id folder exists, the
// session is not graphical, and every command succeeds, until a test changes that.
func runPlatformChecks(t *testing.T, f *fakeCmds) []doctorLine {
	t.Helper()
	var got []doctorLine
	platformChecks(func(ok bool, what, detail string) { got = append(got, doctorLine{ok, what, detail}) })
	return got
}

func doctorEnv(t *testing.T) (f *fakeCmds, cfg string) {
	t.Helper()
	setupHome(t)
	cfg = os.Getenv("CUE_CONFIG")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	f = newFakeCmds(t)
	for _, k := range []string{"XDG_SESSION_TYPE", "DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(k, "")
	}
	root := t.TempDir()
	oldID, oldJ, oldLook, oldProbe := machineIDFile, journalRoot, lookPath, sandboxProbe
	machineIDFile = filepath.Join(root, "machine-id")
	journalRoot = filepath.Join(root, "journal")
	os.WriteFile(machineIDFile, []byte("abc123\n"), 0o644)
	os.MkdirAll(filepath.Join(journalRoot, "abc123"), 0o755)
	lookPath = func(string) (string, error) { return "/usr/bin/notify-send", nil }
	sandboxProbe = func() error { return nil }
	t.Cleanup(func() { machineIDFile, journalRoot, lookPath, sandboxProbe = oldID, oldJ, oldLook, oldProbe })
	return f, cfg
}

func find(t *testing.T, lines []doctorLine, what string) doctorLine {
	t.Helper()
	for _, l := range lines {
		if l.what == what {
			return l
		}
	}
	t.Fatalf("no check %q in %v", what, lines)
	return doctorLine{}
}

func TestDoctorLinuxAllPass(t *testing.T) {
	f, _ := doctorEnv(t)
	lines := runPlatformChecks(t, f)
	var names []string
	for _, l := range lines {
		names = append(names, l.what)
		if !l.ok {
			t.Errorf("check %s failed: %s", l.what, l.detail)
		}
		if len(l.what) > 12 {
			t.Errorf("name %q is longer than 12 characters", l.what)
		}
	}
	// daemon.env is not shown when the file is missing.
	want := "service linger socket path sandbox notifier journal journal disk"
	if strings.Join(names, " ") != want {
		t.Fatalf("checks = %q, want %q", strings.Join(names, " "), want)
	}
	if d := find(t, lines, "notifier").detail; d != "no graphical session; alerts go to the journal only" {
		t.Errorf("notifier detail = %q", d)
	}
}

func TestDoctorLinuxSandbox(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		f, _ := doctorEnv(t)
		if l := find(t, runPlatformChecks(t, f), "sandbox"); !l.ok {
			t.Errorf("sandbox check failed: %s", l.detail)
		}
	})
	t.Run("missing tool", func(t *testing.T) {
		f, _ := doctorEnv(t)
		lookPath = func(name string) (string, error) {
			if name == "socat" {
				return "", errors.New("not found")
			}
			return "/usr/bin/" + name, nil
		}
		l := find(t, runPlatformChecks(t, f), "sandbox")
		if l.ok || !strings.Contains(l.detail, "socat is missing") || !strings.Contains(l.detail, "package socat") {
			t.Errorf("sandbox = %+v", l)
		}
	})
	t.Run("failed probe", func(t *testing.T) {
		f, _ := doctorEnv(t)
		sandboxProbe = func() error {
			return errors.New("the sandbox did not start: bwrap: setting up uid map: Permission denied")
		}
		l := find(t, runPlatformChecks(t, f), "sandbox")
		for _, want := range []string{"bwrap: setting up uid map", "kernel.apparmor_restrict_unprivileged_userns=0", "/etc/sysctl.d/"} {
			if l.ok || !strings.Contains(l.detail, want) {
				t.Errorf("sandbox detail lacks %q: %+v", want, l)
			}
		}
	})
}

func TestDoctorLinuxService(t *testing.T) {
	cases := []struct {
		name, out string
		want      []string
	}{
		{"not loaded", "LoadState=not-found\nActiveState=inactive\nSubState=dead\n", []string{"not loaded", "Run: cue daemon install"}},
		{"failed", "LoadState=loaded\nActiveState=failed\nSubState=failed\n", []string{"failed", "LAST-LINE", "Run: cue daemon install"}},
		{"restarting", "LoadState=loaded\nActiveState=activating\nSubState=auto-restart\n", []string{"activating", "auto-restart", "Run: cue daemon install"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, _ := doctorEnv(t)
			f.out[keyShow] = c.out
			f.out[keyJournal5] = "line 1\nLAST-LINE\n"
			l := find(t, runPlatformChecks(t, f), "service")
			if l.ok {
				t.Fatal("the service check passed")
			}
			for _, w := range c.want {
				if !strings.Contains(l.detail, w) {
					t.Errorf("detail %q does not hold %q", l.detail, w)
				}
			}
		})
	}
}

func TestDoctorLinuxLinger(t *testing.T) {
	f, _ := doctorEnv(t)
	f.out[keyLinger()] = "Linger=no\n"
	l := find(t, runPlatformChecks(t, f), "linger")
	if l.ok || !strings.Contains(l.detail, "Run: sudo loginctl enable-linger ") {
		t.Fatalf("linger check = %+v", l)
	}
}

func TestDoctorLinuxDaemonEnvMode(t *testing.T) {
	f, cfg := doctorEnv(t)
	p := filepath.Join(cfg, "daemon.env")
	os.WriteFile(p, []byte("GH_TOKEN=SECRET-VALUE\n"), 0o644)
	os.Chmod(p, 0o644)
	l := find(t, runPlatformChecks(t, f), "daemon.env")
	if l.ok || !strings.Contains(l.detail, "0644") || !strings.Contains(l.detail, "Run: chmod 600 "+p) {
		t.Fatalf("daemon.env check = %+v", l)
	}
	os.Chmod(p, 0o600)
	lines := runPlatformChecks(t, f)
	l = find(t, lines, "daemon.env")
	if !l.ok {
		t.Fatalf("daemon.env check = %+v", l)
	}
	for _, x := range lines {
		if strings.Contains(x.detail, "SECRET-VALUE") {
			t.Errorf("check %s prints the content of daemon.env", x.what)
		}
	}
}

func TestDoctorLinuxSocketPath(t *testing.T) {
	f, _ := doctorEnv(t)
	t.Setenv("CUE_HOME", "/tmp/"+strings.Repeat("x", 120))
	l := find(t, runPlatformChecks(t, f), "socket path")
	if l.ok || !strings.Contains(l.detail, "CUE_HOME") {
		t.Fatalf("socket path check = %+v", l)
	}
}

func TestDoctorLinuxNotifier(t *testing.T) {
	f, _ := doctorEnv(t)
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	// With a graphical session and no notify-send, the check fails.
	for _, set := range []map[string]string{{"XDG_SESSION_TYPE": "wayland"}, {"XDG_SESSION_TYPE": "x11"}, {"DISPLAY": ":0"}, {"WAYLAND_DISPLAY": "wayland-0"}} {
		for k, v := range set {
			t.Setenv(k, v)
		}
		l := find(t, runPlatformChecks(t, f), "notifier")
		if l.ok || !strings.Contains(l.detail, "libnotify") {
			t.Fatalf("notifier with %v = %+v", set, l)
		}
		for k := range set {
			t.Setenv(k, "")
		}
	}
	// With no session, it passes.
	if l := find(t, runPlatformChecks(t, f), "notifier"); !l.ok {
		t.Fatalf("notifier with no session = %+v", l)
	}
	// With a session and notify-send, it passes.
	t.Setenv("DISPLAY", ":0")
	lookPath = func(string) (string, error) { return "/usr/bin/notify-send", nil }
	if l := find(t, runPlatformChecks(t, f), "notifier"); !l.ok {
		t.Fatalf("notifier with notify-send = %+v", l)
	}
}

func TestDoctorLinuxJournal(t *testing.T) {
	f, _ := doctorEnv(t)
	f.out[keyJournal1] = "-- No entries --\n"
	l := find(t, runPlatformChecks(t, f), "journal")
	if l.ok || !strings.Contains(l.detail, "Run: journalctl --user -u cue-daemon.service") {
		t.Fatalf("journal check = %+v", l)
	}
	f.out[keyJournal1] = ""
	if l := find(t, runPlatformChecks(t, f), "journal"); l.ok {
		t.Fatalf("an empty journal passed: %+v", l)
	}
	f.out[keyJournal1] = "a line\n"
	f.err[keyJournal1] = fmt.Errorf("exit status 1")
	if l := find(t, runPlatformChecks(t, f), "journal"); l.ok {
		t.Fatalf("a failed journalctl passed: %+v", l)
	}
}

func TestDoctorLinuxJournalDisk(t *testing.T) {
	f, _ := doctorEnv(t)
	os.RemoveAll(filepath.Join(journalRoot, "abc123"))
	// /var/log/journal alone is not enough: the machine-id folder must exist.
	l := find(t, runPlatformChecks(t, f), "journal disk")
	if l.ok || !strings.Contains(l.detail, "Storage=persistent") || !strings.Contains(l.detail, "systemctl restart systemd-journald") {
		t.Fatalf("journal disk check = %+v", l)
	}
	// A missing machine-id fails the check.
	os.MkdirAll(filepath.Join(journalRoot, "abc123"), 0o755)
	os.Remove(machineIDFile)
	if l := find(t, runPlatformChecks(t, f), "journal disk"); l.ok {
		t.Fatalf("a missing machine-id passed: %+v", l)
	}
}

func runSecretCheck(name string, src config.SecretSource) []doctorLine {
	var got []doctorLine
	platformSecretCheck(func(ok bool, what, detail string) { got = append(got, doctorLine{ok, what, detail}) }, name, src)
	return got
}

func TestDoctorLinuxSecretEnvSource(t *testing.T) {
	_, cfg := doctorEnv(t)
	envFile := filepath.Join(cfg, "daemon.env")
	const marker = "marker-value-9f3a"
	content := "# comment\n\n; other comment\nOTHER=" + marker + "\nX=" + marker + "\n"
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	src := config.SecretSource{Ref: "env:X"}
	got := runSecretCheck("S", src)
	if len(got) != 1 || !got[0].ok || got[0].what != "secret" || got[0].detail != "X is set in daemon.env" {
		t.Fatalf("a name in daemon.env = %+v", got)
	}

	// A name in a comment does not count.
	os.WriteFile(envFile, []byte("# X=1\n; X=2\nXY=3\n"), 0o600)
	got = runSecretCheck("S", src)
	if len(got) != 1 || got[0].ok {
		t.Fatalf("a commented name passed: %+v", got)
	}
	for _, want := range []string{"env:X is not in " + envFile, "X=<value>", "0600", "systemctl --user restart cue-daemon.service"} {
		if !strings.Contains(got[0].detail, want) {
			t.Errorf("detail %q does not hold %q", got[0].detail, want)
		}
	}

	// No file fails the check with the same steps.
	os.Remove(envFile)
	got = runSecretCheck("S", src)
	if len(got) != 1 || got[0].ok || !strings.Contains(got[0].detail, "env:X is not in") {
		t.Fatalf("no daemon.env = %+v", got)
	}
}

func TestDoctorLinuxSecretNeverPrintsDaemonEnvValues(t *testing.T) {
	_, cfg := doctorEnv(t)
	const marker = "marker-value-9f3a"
	os.WriteFile(filepath.Join(cfg, "daemon.env"), []byte("X="+marker+"\nOTHER="+marker+"\n"), 0o600)
	var all []doctorLine
	all = append(all, runSecretCheck("S", config.SecretSource{Ref: "env:X"})...)
	all = append(all, runSecretCheck("S", config.SecretSource{Ref: "env:MISSING"})...)
	all = append(all, runSecretCheck("S", config.SecretSource{})...)
	for _, l := range all {
		if strings.Contains(l.detail, marker) {
			t.Errorf("a check prints a daemon.env value: %+v", l)
		}
	}
}

func TestDoctorLinuxSecretWithNoUsableSource(t *testing.T) {
	doctorEnv(t)
	got := runSecretCheck("S", config.SecretSource{Ref: "keychain:cue/S"})
	if len(got) != 1 || got[0].ok || !strings.Contains(got[0].detail, "only on macOS") {
		t.Fatalf("keychain source = %+v", got)
	}
	got = runSecretCheck("S", config.SecretSource{})
	if len(got) != 1 || got[0].ok || !strings.Contains(got[0].detail, "has no source") {
		t.Fatalf("no source = %+v", got)
	}
}

func TestDaemonEnvNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "daemon.env")
	os.WriteFile(p, []byte("# c\n\n; c\n A=1\nB=\nNOEQUALS\nC=x=y\n"), 0o600)
	names, err := daemonEnvNames(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"A", "B", "C"} {
		if !names[n] {
			t.Errorf("missing %s in %v", n, names)
		}
	}
	if len(names) != 3 {
		t.Errorf("names = %v, want A, B, C", names)
	}
}
