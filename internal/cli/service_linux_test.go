package cli

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// fakeCmds replaces systemctl, loginctl, and journalctl. A call that has no entry in out
// prints nothing and succeeds.
type fakeCmds struct {
	calls []string
	out   map[string]string
	err   map[string]error
}

const (
	keyLoadState = "systemctl show -p LoadState cue-daemon.service"
	keyShow      = "systemctl show cue-daemon.service -p LoadState -p ActiveState -p SubState -p Result"
	keyTimer     = "systemctl show cue-watchdog.timer -p ActiveState -p NextElapseUSecRealtime"
	keyEnv       = "systemctl show-environment"
	keyJournal1  = "journalctl -u cue-daemon.service -n 1"
	keyJournal5  = "journalctl -u cue-daemon.service -n 5"
)

func keyLinger() string {
	return "loginctl show-user " + strconv.Itoa(os.Getuid()) + " --property=Linger"
}

func newFakeCmds(t *testing.T) *fakeCmds {
	t.Helper()
	f := &fakeCmds{out: map[string]string{
		keyLoadState: "LoadState=loaded\n",
		keyLinger():  "Linger=yes\n",
		keyShow:      "LoadState=loaded\nActiveState=active\nSubState=running\nResult=success\n",
		keyTimer:     "ActiveState=active\nNextElapseUSecRealtime=Fri 2026-11-06 12:00:00 UTC\n",
		keyJournal1:  "Nov 06 11:00:00 host cue[1]: cue daemon started, pid 1\n",
	}, err: map[string]error{}}
	oldS, oldL, oldJ := systemctl, loginctl, journalctl
	systemctl = func(args ...string) (string, error) { return f.run("systemctl", args) }
	loginctl = func(args ...string) (string, error) { return f.run("loginctl", args) }
	journalctl = func(args ...string) (string, error) { return f.run("journalctl", args) }
	t.Cleanup(func() { systemctl, loginctl, journalctl = oldS, oldL, oldJ })
	return f
}

func (f *fakeCmds) run(tool string, args []string) (string, error) {
	key := tool + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	return f.out[key], f.err[key]
}

// setupHome points HOME and CUE_CONFIG at temp folders and returns the unit folder.
func setupHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CUE_CONFIG", filepath.Join(home, "cfg"))
	t.Setenv("CUE_HOME", filepath.Join(home, "st"))
	return filepath.Join(home, ".config", "systemd", "user")
}

func readUnits(t *testing.T, dir string) map[string]string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", e.Name(), info.Mode().Perm())
		}
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		got[e.Name()] = string(b)
	}
	return got
}

var installCalls = []string{
	"systemctl daemon-reload",
	keyLoadState,
	"systemctl reset-failed cue-daemon.service cue-watchdog.service",
	"systemctl enable cue-daemon.service cue-watchdog.timer",
	"systemctl restart cue-daemon.service",
	"systemctl start cue-watchdog.timer",
}

func TestServiceInstall(t *testing.T) {
	dir := setupHome(t)
	f := newFakeCmds(t)
	env := map[string]string{"PATH": "/usr/bin", "HOME": os.Getenv("HOME")}
	captureStdout(t, func() {
		if err := serviceInstall("/home/a/cue", env); err != nil {
			t.Fatal(err)
		}
	})
	want := append(append([]string{}, installCalls...), keyLinger())
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(f.calls, "\n"), strings.Join(want, "\n"))
	}
	first := readUnits(t, dir)
	var names []string
	for n := range first {
		names = append(names, n)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"cue-daemon.service", "cue-watchdog.service", "cue-watchdog.timer"}) {
		t.Fatalf("files = %v", names)
	}
	if !strings.Contains(first["cue-daemon.service"], "KillMode=process") ||
		!strings.Contains(first["cue-daemon.service"], `ExecStart="/home/a/cue" daemon`) {
		t.Errorf("daemon unit:\n%s", first["cue-daemon.service"])
	}
	// A second install gives the same files and the same commands.
	f.calls = nil
	out := captureStdout(t, func() {
		if err := serviceInstall("/home/a/cue", env); err != nil {
			t.Fatal(err)
		}
	})
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("second install commands:\n%s", strings.Join(f.calls, "\n"))
	}
	if !reflect.DeepEqual(readUnits(t, dir), first) {
		t.Error("the second install changed the files")
	}
	if !strings.Contains(out, "Installed the daemon (/home/a/cue) and the watchdog (every 5 minutes).") {
		t.Errorf("output = %q", out)
	}
}

func TestServiceInstallUnitNotLoaded(t *testing.T) {
	setupHome(t)
	f := newFakeCmds(t)
	f.out[keyLoadState] = "LoadState=not-found\n"
	err := serviceInstall("/bin/cue", map[string]string{"PATH": "/usr/bin", "HOME": "/h"})
	if err == nil || !strings.Contains(err.Error(), "XDG_CONFIG_HOME") {
		t.Fatalf("error = %v", err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "restart") {
			t.Fatalf("install went on after the load check: %v", f.calls)
		}
	}
}

func TestServiceInstallLingerOff(t *testing.T) {
	for name, set := range map[string]func(f *fakeCmds){
		"Linger=no":   func(f *fakeCmds) { f.out[keyLinger()] = "Linger=no\n" },
		"read failed": func(f *fakeCmds) { f.err[keyLinger()] = errors.New("no such user") },
	} {
		t.Run(name, func(t *testing.T) {
			setupHome(t)
			f := newFakeCmds(t)
			set(f)
			var err error
			out := captureStdout(t, func() { err = serviceInstall("/bin/cue", map[string]string{"PATH": "/usr/bin", "HOME": "/h"}) })
			if !errors.Is(err, errNoLinger) {
				t.Fatalf("error = %v", err)
			}
			if !reflect.DeepEqual(f.calls[:len(installCalls)], installCalls) {
				t.Fatalf("steps before the lingering read: %v", f.calls)
			}
			i := strings.Index(out, "Installed the daemon")
			j := strings.Index(out, "sudo loginctl enable-linger ")
			if i < 0 || j < i {
				t.Errorf("output = %q", out)
			}
		})
	}
}

func TestServiceSupportedNeedsTheUserManager(t *testing.T) {
	f := newFakeCmds(t)
	if err := serviceSupported(); err != nil {
		t.Fatal(err)
	}
	f.err[keyEnv] = errors.New("exit status 1")
	err := serviceSupported()
	if err == nil || !strings.Contains(err.Error(), "systemd user service manager does not answer") {
		t.Fatalf("error = %v", err)
	}
}

func TestServiceUninstall(t *testing.T) {
	dir := setupHome(t)
	f := newFakeCmds(t)
	captureStdout(t, func() { serviceInstall("/bin/cue", map[string]string{"PATH": "/usr/bin", "HOME": "/h"}) })
	// With no answer from the service manager, uninstall removes no file.
	f.err[keyEnv] = errors.New("exit status 1")
	if err := serviceUninstall(); err == nil {
		t.Fatal("uninstall passed with no service manager")
	}
	if got := readUnits(t, dir); len(got) != 3 {
		t.Fatalf("uninstall removed files with no service manager: %d left", len(got))
	}
	delete(f.err, keyEnv)
	f.calls = nil
	if err := serviceUninstall(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		keyEnv,
		"systemctl disable --now cue-daemon.service cue-watchdog.timer",
		"systemctl daemon-reload",
		"systemctl reset-failed cue-daemon.service cue-watchdog.service",
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("commands:\n%s", strings.Join(f.calls, "\n"))
	}
	if got := readUnits(t, dir); len(got) != 0 {
		t.Fatalf("%d unit files are left", len(got))
	}
	// A second uninstall succeeds, also when disable fails for missing units.
	f.err["systemctl disable --now cue-daemon.service cue-watchdog.timer"] = errors.New("not loaded")
	if err := serviceUninstall(); err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
}

func TestParseShow(t *testing.T) {
	got := parseShow("LoadState=loaded\nActiveState=active\n\nResult=a=b\nnoequals\n")
	want := map[string]string{"LoadState": "loaded", "ActiveState": "active", "Result": "a=b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestServiceState(t *testing.T) {
	cases := []struct {
		name                    string
		out                     string
		loaded, running, failed bool
	}{
		{"running", "LoadState=loaded\nActiveState=active\nSubState=running\n", true, true, false},
		{"waits to restart", "LoadState=loaded\nActiveState=activating\nSubState=auto-restart\n", true, false, false},
		{"failed", "LoadState=loaded\nActiveState=failed\nSubState=failed\nResult=start-limit-hit\n", true, false, true},
		{"not found", "LoadState=not-found\nActiveState=inactive\nSubState=dead\n", false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeCmds(t)
			f.out[keyShow] = c.out
			loaded, running, failed, detail := serviceState()
			if loaded != c.loaded || running != c.running || failed != c.failed {
				t.Fatalf("loaded %v, running %v, failed %v", loaded, running, failed)
			}
			want := "systemd    daemon loaded: " + strconv.FormatBool(c.loaded) + ", running: " + strconv.FormatBool(c.running) +
				", failed: " + strconv.FormatBool(c.failed) + " · watchdog loaded: true · lingering: yes"
			if detail != want {
				t.Fatalf("detail = %q, want %q", detail, want)
			}
		})
	}
}

func TestWatchdogState(t *testing.T) {
	f := newFakeCmds(t)
	loaded, detail := watchdogState()
	if !loaded || detail != "cue-watchdog.timer active, next run Fri 2026-11-06 12:00:00 UTC" {
		t.Fatalf("loaded %v, detail %q", loaded, detail)
	}
	f.out[keyTimer] = "ActiveState=active\nNextElapseUSecRealtime=\n"
	if _, detail := watchdogState(); detail != "cue-watchdog.timer active" {
		t.Fatalf("detail = %q", detail)
	}
	f.out[keyTimer] = "ActiveState=inactive\n"
	if loaded, _ := watchdogState(); loaded {
		t.Fatal("an inactive timer is loaded")
	}
}

func TestSignBinaryDoesNothingOnLinux(t *testing.T) {
	if note, err := signBinary("/bin/cue"); note != "" || err != nil {
		t.Fatalf("signBinary = %q, %v", note, err)
	}
}

func TestServiceLogHint(t *testing.T) {
	if got := serviceLogHint(); got != "journalctl --user -u cue-daemon.service -u cue-watchdog.service" {
		t.Fatalf("hint = %q", got)
	}
}
