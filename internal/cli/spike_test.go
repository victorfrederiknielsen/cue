package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/proc"
)

// spikeDir makes <root>/out/spikes/<n> with a run.sh, and returns the folder and the script.
// The root path is canonical, as the guard's path is.
func spikeDir(t *testing.T, n, body string) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "out", "spikes", n)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, script
}

// fastSpike lowers the waits and limits of execSpike for a test.
func fastSpike(t *testing.T) {
	t.Helper()
	g, p, l, m := spikeGrace, spikePoll, spikeLogCap, spikeMaxSize
	spikeGrace, spikePoll = 500*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { spikeGrace, spikePoll, spikeLogCap, spikeMaxSize = g, p, l, m })
}

// runSpike runs execSpike and returns its exit code and what it printed.
func runSpike(t *testing.T, timeout string, argv ...string) (int, string, string) {
	t.Helper()
	stdout, stderr := capture(t, &os.Stdout), capture(t, &os.Stderr)
	code := execSpike(timeout, argv)
	return code, stdout(), stderr()
}

func gone(pid int) bool {
	for i := 0; i < 60; i++ {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func TestExecSpikeRunsTheScript(t *testing.T) {
	fastSpike(t)
	dir, script := spikeDir(t, "1", "echo hello\necho oops >&2\nexit 3\n")
	code, out, _ := runSpike(t, "1m", script)
	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "oops") || !strings.Contains(out, "exit status: 3") {
		t.Errorf("output = %q", out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "log")); !strings.Contains(string(b), "hello") {
		t.Errorf("log = %q", b)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil || !strings.HasPrefix(string(b), strconv.Itoa(os.Getpid())+" ") {
		t.Errorf("pid file = %q, %v", b, err)
	}
}

func TestExecSpikePrintsOnlyTheFirstLines(t *testing.T) {
	fastSpike(t)
	_, script := spikeDir(t, "1", "i=0\nwhile [ $i -lt 300 ]; do echo line$i; i=$((i+1)); done\n")
	_, out, _ := runSpike(t, "1m", script)
	if !strings.Contains(out, "line199\n") || strings.Contains(out, "line200\n") {
		t.Errorf("output is not the first 200 lines: %q", out)
	}
}

func TestExecSpikeEnvironment(t *testing.T) {
	fastSpike(t)
	t.Setenv("GH_TOKEN", "secret-value")
	t.Setenv("ANTHROPIC_API_KEY", "secret-value")
	t.Setenv("CUE_REPORT_SOCKET", "/x/report.sock")
	dir, script := spikeDir(t, "1", "/usr/bin/env\n")
	_, out, _ := runSpike(t, "1m", script)
	if strings.Contains(out, "secret-value") || strings.Contains(out, "CUE_REPORT_SOCKET") {
		t.Fatalf("a secret reached the script: %q", out)
	}
	allowed := map[string]bool{"HOME": true, "PATH": true, "TMPDIR": true, "PWD": true, "OLDPWD": true, "SHLVL": true, "_": true, "__CF_USER_TEXT_ENCODING": true}
	got := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok || strings.HasPrefix(l, "exit status") {
			continue
		}
		if !allowed[k] {
			t.Errorf("unexpected variable %s", k)
		}
		got[k] = v
	}
	if got["HOME"] != filepath.Join(dir, "home") || got["TMPDIR"] != filepath.Join(dir, "tmp") || got["PATH"] != os.Getenv("PATH") {
		t.Errorf("environment = %v", got)
	}
}

func TestExecSpikeStopsTheWholeTree(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl is not installed")
	}
	fastSpike(t)
	// The child calls setsid, so it leaves the process group. It writes its pid, then sleeps.
	dir, script := spikeDir(t, "1", "perl -e 'use POSIX; POSIX::setsid(); open(F, \">child\"); print F $$; close F; exec(\"sleep\", \"300\")' &\nsleep 300\n")
	start := time.Now()
	code, out, _ := runSpike(t, "1s", script)
	if code != spikeTimedOut || !strings.Contains(out, "time limit") {
		t.Errorf("code = %d, output = %q", code, out)
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("the stop took %s", time.Since(start))
	}
	b, err := os.ReadFile(filepath.Join(dir, "child"))
	if err != nil {
		t.Fatalf("the child did not start: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 || !gone(pid) {
		t.Errorf("the setsid child %d is still alive", pid)
	}
}

func TestExecSpikeCapsTheLog(t *testing.T) {
	fastSpike(t)
	spikeLogCap = 1000
	dir, script := spikeDir(t, "1", "head -c 5000 /dev/zero | tr '\\0' a\necho\n")
	_, out, _ := runSpike(t, "1m", script)
	if st, err := os.Stat(filepath.Join(dir, "log")); err != nil || st.Size() != 1000 {
		t.Errorf("log = %v, %v", st, err)
	}
	if !strings.Contains(out, "passed 1000 bytes") {
		t.Errorf("output does not say that the log is cut: %q", out)
	}
}

func TestExecSpikeStopsAFolderThatGrowsTooBig(t *testing.T) {
	fastSpike(t)
	spikeMaxSize = 100000
	dir, script := spikeDir(t, "1", "head -c 1000000 /dev/zero > big\nsleep 300\n")
	start := time.Now()
	code, out, _ := runSpike(t, "5m", script)
	if code != spikeTimedOut || !strings.Contains(out, "size limit") {
		t.Errorf("code = %d, output = %q", code, out)
	}
	if time.Since(start) > 30*time.Second {
		t.Errorf("the stop took %s", time.Since(start))
	}
	if _, err := os.Stat(filepath.Join(dir, "big")); err != nil {
		t.Errorf("the script did not write its file: %v", err)
	}
}

func TestExecSpikeCleansUpAfterADeadWrapper(t *testing.T) {
	fastSpike(t)
	_, script := spikeDir(t, "2", "true\n")
	// A spike 1 whose wrapper died and whose child still runs.
	stale := filepath.Join(filepath.Dir(filepath.Dir(script)), "1")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	// An sh that leads its own group, as execSpike starts a script; ": " keeps sh alive.
	pid, st, waited := startTestProc(t, true, "/bin/sh", "-c", "sleep 300; :")
	// Line 1 names a wrapper that does not exist; line 2 names the child.
	body := "999999 1\n" + strconv.Itoa(pid) + " " + strconv.FormatInt(st, 10) + " " + strconv.Itoa(pid) + "\n"
	if err := os.WriteFile(filepath.Join(stale, "pid"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runSpike(t, "1m", script); code != 0 {
		t.Fatalf("code = %d, output = %q", code, out)
	}
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		t.Error("the stale child is still alive")
	}
}

// The run can write the pid files, so a forged one must not make a spike stop a process
// that is not a stale spike child: not a live wrapper's child, not a process that is not an
// sh, and not one that does not lead its own group.
func TestExecSpikeIgnoresForgedPidFiles(t *testing.T) {
	fastSpike(t)
	cases := []struct {
		name    string
		wrapper bool // line 1 names a live process
		setpgid bool
		argv    []string
	}{
		{"a live wrapper", true, true, []string{"/bin/sh", "-c", "sleep 300; :"}},
		{"not an sh", false, true, []string{"sleep", "300"}},
		{"not a group leader", false, false, []string{"/bin/sh", "-c", "sleep 300; :"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, script := spikeDir(t, "2", "true\n")
			stale := filepath.Join(filepath.Dir(filepath.Dir(script)), "1")
			if err := os.MkdirAll(stale, 0o755); err != nil {
				t.Fatal(err)
			}
			pid, st, _ := startTestProc(t, c.setpgid, c.argv[0], c.argv[1:]...)
			line1 := "999999 1"
			if c.wrapper {
				wp, ws, _ := startTestProc(t, false, "sleep", "300")
				line1 = strconv.Itoa(wp) + " " + strconv.FormatInt(ws, 10)
			}
			body := line1 + "\n" + strconv.Itoa(pid) + " " + strconv.FormatInt(st, 10) + " " + strconv.Itoa(pid) + "\n"
			if err := os.WriteFile(filepath.Join(stale, "pid"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := runSpike(t, "1m", script); code != 0 {
				t.Fatalf("code = %d, output = %q", code, out)
			}
			if !proc.Alive(pid, st) {
				t.Errorf("the spike stopped process %d", pid)
			}
		})
	}
}

// startTestProc starts a process that the test stops at its end, and returns its pid, start
// value, and a channel that closes when it exits.
func startTestProc(t *testing.T, setpgid bool, name string, args ...string) (int, int64, chan struct{}) {
	t.Helper()
	return startTestCmd(t, setpgid, exec.Command(name, args...))
}

// startTestCmd starts c as startTestProc does.
func startTestCmd(t *testing.T, setpgid bool, c *exec.Cmd) (int, int64, chan struct{}) {
	t.Helper()
	if setpgid {
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan struct{})
	go func() { c.Wait(); close(waited) }()
	t.Cleanup(func() {
		if setpgid {
			syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
		c.Process.Kill()
	})
	pid := c.Process.Pid
	var st int64
	for i := 0; i < 100 && st == 0; i++ {
		st = proc.StartTime(pid)
		time.Sleep(5 * time.Millisecond)
	}
	return pid, st, waited
}

// The wrapper does not trust its caller: it refuses a path that is not run.sh in
// out/spikes/<n>/, whatever the guard decided.
func TestExecSpikeRefusesBadPaths(t *testing.T) {
	fastSpike(t)
	dir, script := spikeDir(t, "1", "echo hi\n")
	other := filepath.Join(dir, "other.sh")
	os.WriteFile(other, []byte("echo hi\n"), 0o600)
	letter, _ := spikeDir(t, "a", "echo hi\n")
	zero, _ := spikeDir(t, "0", "echo hi\n")
	flat := filepath.Join(filepath.Dir(filepath.Dir(dir)), "run.sh")
	os.WriteFile(flat, []byte("echo hi\n"), 0o600)
	outside := filepath.Join(t.TempDir(), "x.sh")
	os.WriteFile(outside, []byte("echo hi\n"), 0o600)
	link := filepath.Join(dir, "..", "2")
	os.MkdirAll(link, 0o755)
	os.Symlink(outside, filepath.Join(link, "run.sh"))
	target := t.TempDir()
	os.MkdirAll(filepath.Join(target, "spikes", "1"), 0o755)
	os.WriteFile(filepath.Join(target, "spikes", "1", "run.sh"), []byte("echo hi\n"), 0o600)
	// out is a link to a folder that holds a good script.
	linkedOut := filepath.Join(t.TempDir(), "out")
	os.Symlink(target, linkedOut)
	// A spike inside another spike's folder, which no spike count sees.
	nested := filepath.Join(dir, "out", "spikes", "2")
	os.MkdirAll(nested, 0o755)
	os.WriteFile(filepath.Join(nested, "run.sh"), []byte("echo hi\n"), 0o600)

	cases := []struct {
		name, timeout string
		argv          []string
	}{
		{"nested in another spike", "1m", []string{filepath.Join(nested, "run.sh")}},
		{"not run.sh", "1m", []string{other}},
		{"folder is a letter", "1m", []string{filepath.Join(letter, "run.sh")}},
		{"folder is 0", "1m", []string{filepath.Join(zero, "run.sh")}},
		{"not in a spikes folder", "1m", []string{flat}},
		{"symlink", "1m", []string{filepath.Join(link, "run.sh")}},
		{"out is a symlink", "1m", []string{filepath.Join(linkedOut, "spikes", "1", "run.sh")}},
		{"relative path", "1m", []string{"out/spikes/1/run.sh"}},
		{"with ..", "1m", []string{dir + "/../1/run.sh"}},
		{"sh as the command", "1m", []string{"sh", script}},
		{"two paths", "1m", []string{script, script}},
		{"no path", "1m", nil},
		{"zero time limit", "0s", []string{script}},
		{"time limit too long", "11m", []string{script}},
		{"bad time limit", "soon", []string{script}},
	}
	for _, c := range cases {
		code, _, errOut := runSpike(t, c.timeout, c.argv...)
		if code != 1 || errOut == "" {
			t.Errorf("%s: code = %d, stderr = %q", c.name, code, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pid")); err == nil {
		t.Error("a refused call wrote a pid file")
	}
}

// The --grant path of cue exec does not take --spike, and a call with neither flag fails.
func TestExecKeepsTheGrantPath(t *testing.T) {
	stderr := capture(t, &os.Stderr)
	if code := cmdExec([]string{"--", "ls"}); code != 1 {
		t.Errorf("no flag: code = %d", code)
	}
	if !strings.Contains(stderr(), "--grant") {
		t.Error("the usage does not name --grant")
	}
	stderr = capture(t, &os.Stderr)
	if code := cmdExec([]string{"--grant", "g1", "--spike", "1m", "--", "ls"}); code != 1 {
		t.Errorf("both flags: code = %d", code)
	}
	stderr()
}
