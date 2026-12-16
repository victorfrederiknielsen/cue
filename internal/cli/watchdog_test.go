package cli

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
)

// fakeService replaces every service lookup and action of the watchdog. No test of this
// file reaches launchd, systemd, or a real process.
type fakeService struct {
	loaded, running bool
	pid             int    // the service daemon
	holder          int    // the pid in the lock file of CUE_HOME
	holderStart     int64  // its start value
	holderAlive     bool   // whether that process runs
	env             string // the state folder in the service daemon's environment
	quits           []string
	notes           []string
}

// install makes the watchdog use f, with a heartbeat that is an hour old in a new CUE_HOME.
func (f *fakeService) install(t *testing.T) {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	hb := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	if err := os.WriteFile(paths.Heartbeat(), []byte(hb+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := []any{serviceStateFn, servicePIDFn, lockHolderFn, processHomeFn, quitFn, notifyFn, awakeSinceFn}
	t.Cleanup(func() {
		serviceStateFn = saved[0].(func() (bool, bool, bool, string))
		servicePIDFn = saved[1].(func() int)
		lockHolderFn = saved[2].(func(string) (int, int64, bool))
		processHomeFn = saved[3].(func(int) string)
		quitFn = saved[4].(func(int, int64) bool)
		notifyFn = saved[5].(func(string, string) error)
		awakeSinceFn = saved[6].(func() int64)
	})
	serviceStateFn = func() (bool, bool, bool, string) { return f.loaded, f.running, false, "fake service" }
	servicePIDFn = func() int { return f.pid }
	lockHolderFn = func(root string) (int, int64, bool) {
		if root != paths.Root() {
			t.Errorf("the lock of %s was read, want %s", root, paths.Root())
		}
		return f.holder, f.holderStart, f.holderAlive
	}
	processHomeFn = func(int) string { return f.env }
	quitFn = func(pid int, start int64) bool {
		f.quits = append(f.quits, strconv.Itoa(pid)+" "+strconv.FormatInt(start, 10))
		return true
	}
	notifyFn = func(_, msg string) error { f.notes = append(f.notes, msg); return nil }
	awakeSinceFn = func() int64 { return time.Now().Add(-24 * time.Hour).Unix() }
}

// With CUE_HOME on a sample state folder, the watchdog never signals the service daemon,
// which serves another folder.
func TestWatchdogLeavesTheServiceOfAnotherHome(t *testing.T) {
	cases := []struct {
		name string
		f    fakeService
		want string
	}{
		{"a sample daemon holds the lock", fakeService{loaded: true, running: true, pid: 4242,
			holder: 777, holderStart: 9, holderAlive: true, env: "/home/u/.local/state/cue"},
			"serves /home/u/.local/state/cue, not"},
		{"no daemon holds the lock", fakeService{loaded: true, running: true, pid: 4242,
			holder: 777, holderStart: 9, env: "/home/u/.local/state/cue"},
			"serves /home/u/.local/state/cue, not"},
		{"the service's environment cannot be read", fakeService{loaded: true, running: true, pid: 4242}, "does not hold the lock of"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.f
			f.install(t)
			var code int
			out := captureStdout(t, func() { code = cmdWatchdog(nil) })
			if len(f.quits) > 0 {
				t.Errorf("the watchdog signalled %v", f.quits)
			}
			if len(f.notes) > 0 {
				t.Errorf("the watchdog alerted: %v", f.notes)
			}
			if code != 0 {
				t.Errorf("exit code %d, want 0", code)
			}
			for _, w := range []string{c.want, "CUE_HOME is not the state folder of the service", "it does nothing"} {
				if !strings.Contains(out, w) {
					t.Errorf("the output does not say %q:\n%s", w, out)
				}
			}
		})
	}
}

// The watchdog restarts a hung service daemon that holds the lock of CUE_HOME, and checks
// its start value, so that a reused pid gets no signal.
func TestWatchdogRestartsTheServiceOfThisHome(t *testing.T) {
	f := fakeService{loaded: true, running: true, pid: 4242, holder: 4242, holderStart: 99, holderAlive: true}
	f.install(t)
	var code int
	out := captureStdout(t, func() { code = cmdWatchdog(nil) })
	if strings.Join(f.quits, ",") != "4242 99" {
		t.Errorf("quits = %v, want [4242 99]", f.quits)
	}
	if code != 1 || !strings.Contains(out, "The watchdog restarted it") || len(f.notes) != 1 {
		t.Errorf("code %d, notes %v, output:\n%s", code, f.notes, out)
	}
}

// A service daemon from before the lock writes no lock file. The watchdog restarts it when
// its environment names CUE_HOME.
func TestWatchdogRestartsAServiceWithoutALockFile(t *testing.T) {
	self := os.Getpid()
	f := fakeService{loaded: true, running: true, pid: self}
	f.install(t)
	f.env = paths.Root()
	captureStdout(t, func() { cmdWatchdog(nil) })
	want := strconv.Itoa(self) + " " + strconv.FormatInt(proc.StartTime(self), 10)
	if strings.Join(f.quits, ",") != want {
		t.Errorf("quits = %v, want [%s]", f.quits, want)
	}
}

// A daemon that runs by hand is never signalled; a stale heartbeat alerts.
func TestWatchdogWithNoService(t *testing.T) {
	f := fakeService{pid: 4242, holder: 4242, holderStart: 1, holderAlive: true}
	f.install(t)
	var code int
	captureStdout(t, func() { code = cmdWatchdog(nil) })
	if len(f.quits) > 0 || code != 1 || len(f.notes) != 1 {
		t.Errorf("quits %v, code %d, notes %v; want no signal and one alert", f.quits, code, f.notes)
	}
}

// doctor and daemon status name the state folder that the service daemon serves.
func TestServiceHomeText(t *testing.T) {
	f := fakeService{loaded: true, running: true, pid: 4242, holder: 777, holderStart: 9, holderAlive: true, env: "/x/state"}
	f.install(t)
	out := captureStdout(t, func() { doctorHome(os.Stdout) })
	if !strings.HasPrefix(out, "▲ home") || !strings.Contains(out, "serves /x/state, not "+paths.Root()) {
		t.Errorf("doctor line = %q", out)
	}
	f.holder = 4242
	out = captureStdout(t, func() { doctorHome(os.Stdout) })
	if !strings.HasPrefix(out, "✓ home") || !strings.Contains(out, "(pid 4242) serves "+paths.Root()) {
		t.Errorf("doctor line = %q", out)
	}
	f.pid = 0
	if out := captureStdout(t, func() { doctorHome(os.Stdout) }); out != "" {
		t.Errorf("doctor printed %q for a service daemon that does not run", out)
	}
}

func TestSameDir(t *testing.T) {
	d := t.TempDir()
	link := filepath.Join(t.TempDir(), "l")
	if err := os.Symlink(d, link); err != nil {
		t.Fatal(err)
	}
	if !sameDir(d, link) || !sameDir(d+"/", d) || sameDir(d, filepath.Dir(d)) {
		t.Error("sameDir is wrong")
	}
}

// processHome reads the state folder from the environment of another process.
func TestProcessHome(t *testing.T) {
	cases := []struct {
		env  []string
		want string
	}{
		{[]string{"HOME=/h", "CUE_HOME=/x/s"}, "/x/s"},
		{[]string{"HOME=/h"}, "/h/.local/state/cue"},
		{[]string{"PATH=/bin"}, ""},
	}
	for _, c := range cases {
		// The test binary itself is the other process: macOS hides the environment of
		// its own platform binaries, such as /bin/sleep.
		cmd := exec.Command(os.Args[0], "-test.run=^TestProcessHomeSleeper$")
		cmd.Env = append([]string{"CUE_TEST_SLEEPER=1"}, c.env...)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		// The child writes a line when it runs the test function: its environment is in
		// place then. A read before that can see the process before its exec.
		ready := false
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if sc.Text() == "ready" {
				ready = true
				break
			}
		}
		if !ready {
			cmd.Process.Kill()
			cmd.Wait()
			t.Fatalf("the child ended before it was ready: %v", sc.Err())
		}
		got := processHome(cmd.Process.Pid)
		cmd.Process.Kill()
		cmd.Wait()
		if got != c.want {
			t.Errorf("processHome with %v = %q, want %q", c.env, got, c.want)
		}
	}
}

// TestProcessHomeSleeper is the other process of TestProcessHome.
func TestProcessHomeSleeper(t *testing.T) {
	if os.Getenv("CUE_TEST_SLEEPER") == "" {
		t.Skip("runs only as the process of TestProcessHome")
	}
	fmt.Println("ready")
	time.Sleep(5 * time.Second)
}
