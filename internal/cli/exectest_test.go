package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/proc"
)

// fakeGo puts a fake go first in PATH. "go env GOMODCACHE" prints $FAKE_MOD. Any other call
// sources ./fake.sh of the working folder when it exists, and prints its environment
// otherwise. The child of the wrapper has a fixed environment, so a test steers the fake
// through that file.
func fakeGo(t *testing.T, modCache string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = env ]; then echo \"$FAKE_MOD\"; exit 0; fi\n" +
		"if [ -f ./fake.sh ]; then . ./fake.sh; else /usr/bin/env; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_MOD", modCache)
}

// newTestItem makes <item>/out/wt, which is the working folder of a test call, and goes
// there. The path is canonical, as the guard's path is.
func newTestItem(t *testing.T) (item, wt string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	item = filepath.Join(root, "items", "job", "i_a-1")
	wt = filepath.Join(item, "out", "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(wt)
	return item, wt
}

// fastTest lowers the waits and limits of execTest for a test.
func fastTest(t *testing.T) {
	t.Helper()
	fastSpike(t)
	c := testCacheMax
	t.Cleanup(func() { testCacheMax = c })
}

// runTest runs execTest and returns its exit code and what it printed.
func runTest(t *testing.T, timeout string, argv ...string) (int, string, string) {
	t.Helper()
	stdout, stderr := capture(t, &os.Stdout), capture(t, &os.Stderr)
	code := execTest(timeout, argv)
	return code, stdout(), stderr()
}

func writeFake(t *testing.T, wt, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(wt, "fake.sh"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExecTestRunsGo(t *testing.T) {
	fastTest(t)
	item, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "pwd\necho \"args: $*\"\necho oops >&2\nexit 3\n")
	code, out, _ := runTest(t, "1m", "go", "test", "-count=1", "-timeout", "7m", "./...")
	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	for _, want := range []string{wt + "\n", "args: test -count=1 -timeout 7m ./...", "oops", "exit status: 3", "duration: "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	dir := filepath.Join(item, "out", "tests", "1")
	if b, _ := os.ReadFile(filepath.Join(dir, "log")); !strings.Contains(string(b), "args: test") {
		t.Errorf("log = %q", b)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil || !strings.HasPrefix(string(b), strconv.Itoa(os.Getpid())+" ") {
		t.Errorf("pid file = %q, %v", b, err)
	}
	// The next call takes the next free folder.
	writeFake(t, wt, "true\n")
	if code, out, _ := runTest(t, "1m", "go", "test"); code != 0 {
		t.Fatalf("second call: code = %d, output = %q", code, out)
	}
	if _, err := os.Stat(filepath.Join(item, "out", "tests", "2", "pid")); err != nil {
		t.Errorf("the second call has no folder 2: %v", err)
	}
}

func TestExecTestEnvironment(t *testing.T) {
	fastTest(t)
	item, _ := newTestItem(t)
	fakeGo(t, "/the/run/modcache")
	t.Setenv("GH_TOKEN", "secret-value")
	t.Setenv("ANTHROPIC_API_KEY", "secret-value")
	t.Setenv("CUE_REPORT_SOCKET", "/x/report.sock")
	t.Setenv("GOFLAGS", "-toolexec=x")
	t.Setenv("GOPATH", "/run/gopath")
	_, out, _ := runTest(t, "1m", "go", "test", "./...")
	if strings.Contains(out, "secret-value") || strings.Contains(out, "CUE_REPORT_SOCKET") || strings.Contains(out, "toolexec") || strings.Contains(out, "/run/gopath") {
		t.Fatalf("a value of the run reached the child: %q", out)
	}
	dir := filepath.Join(item, "out", "tests", "1")
	cache := filepath.Join(item, "out", "gocache")
	want := map[string]string{
		"HOME": filepath.Join(dir, "home"), "TMPDIR": filepath.Join(dir, "tmp"), "PATH": os.Getenv("PATH"),
		"GOCACHE": cache, "GOTMPDIR": filepath.Join(cache, "tmp"), "GOMODCACHE": "/the/run/modcache",
		"CGO_ENABLED": "0", "GOFLAGS": "-mod=readonly", "GOPROXY": "off", "GOTOOLCHAIN": "auto",
		"GOENV": "off", "GOWORK": "off", "CUE_TEST_SANDBOX": "1",
	}
	allowed := map[string]bool{"PWD": true, "OLDPWD": true, "SHLVL": true, "_": true, "__CF_USER_TEXT_ENCODING": true}
	got := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok || strings.HasPrefix(l, "exit status") {
			continue
		}
		if _, ok := want[k]; !ok && !allowed[k] {
			t.Errorf("unexpected variable %s", k)
		}
		got[k] = v
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	for _, d := range []string{cache, filepath.Join(cache, "tmp"), filepath.Join(dir, "home"), filepath.Join(dir, "tmp")} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Errorf("%s is not a folder: %v", d, err)
		}
	}
}

// go test prints its failures last, so the screen shows the end of the output.
func TestExecTestPrintsTheLastLines(t *testing.T) {
	fastTest(t)
	_, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "i=0\nwhile [ $i -lt 300 ]; do printf 'L%03d\\n' $i; i=$((i+1)); done\n")
	_, out, _ := runTest(t, "1m", "go", "test")
	if !strings.Contains(out, "L299\n") || !strings.Contains(out, "L100\n") || strings.Contains(out, "L099\n") {
		t.Errorf("output is not the last 200 lines: %q", out)
	}
	if !strings.Contains(out, "the last 200 are shown") {
		t.Errorf("output does not say that lines are left out: %q", out)
	}
	if !strings.Contains(out, "exit status: 0") {
		t.Errorf("output lacks the exit status: %q", out)
	}
}

// The log keeps the first bytes, and the screen still shows the end of the output.
func TestExecTestCapsTheLog(t *testing.T) {
	fastTest(t)
	spikeLogCap = 1000
	item, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "head -c 5000 /dev/zero | tr '\\0' a\necho\necho THE-END\n")
	_, out, _ := runTest(t, "1m", "go", "test")
	if st, err := os.Stat(filepath.Join(item, "out", "tests", "1", "log")); err != nil || st.Size() != 1000 {
		t.Errorf("log = %v, %v", st, err)
	}
	if !strings.Contains(out, "passed 1000 bytes") || !strings.Contains(out, "THE-END") {
		t.Errorf("output = %q", out)
	}
}

func TestExecTestStopsAHungTest(t *testing.T) {
	fastTest(t)
	_, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "sleep 300\n")
	start := time.Now()
	code, out, _ := runTest(t, "1s", "go", "test")
	if code != spikeTimedOut || !strings.Contains(out, "the test was stopped by the time limit") {
		t.Errorf("code = %d, output = %q", code, out)
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("the stop took %s", time.Since(start))
	}
}

func TestExecTestStopsTheWholeTree(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl is not installed")
	}
	fastTest(t)
	_, wt := newTestItem(t)
	fakeGo(t, "/mod")
	// The child calls setsid, so it leaves the process group. It writes its pid, then sleeps.
	// The fake go runs in the working folder, so the child file is there.
	writeFake(t, wt, "perl -e 'use POSIX; POSIX::setsid(); open(F, \">child\"); print F $$; close F; exec(\"sleep\", \"300\")' &\nsleep 300\n")
	code, out, _ := runTest(t, "1s", "go", "test")
	if code != spikeTimedOut || !strings.Contains(out, "time limit") {
		t.Errorf("code = %d, output = %q", code, out)
	}
	b, err := os.ReadFile(filepath.Join(wt, "child"))
	if err != nil {
		t.Fatalf("the child did not start: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 || !gone(pid) {
		t.Errorf("the setsid child %d is still alive", pid)
	}
}

func TestExecTestStopsACacheThatGrowsTooBig(t *testing.T) {
	fastTest(t)
	testCacheMax = 100000
	_, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "head -c 1000000 /dev/zero > \"$GOCACHE/big\"\nsleep 300\n")
	start := time.Now()
	code, out, _ := runTest(t, "5m", "go", "test")
	if code != spikeTimedOut || !strings.Contains(out, "size limit of 100000 bytes in the Go cache") {
		t.Errorf("code = %d, output = %q", code, out)
	}
	if time.Since(start) > 30*time.Second {
		t.Errorf("the stop took %s", time.Since(start))
	}
}

func TestExecTestStopsAFolderThatGrowsTooBig(t *testing.T) {
	fastTest(t)
	spikeMaxSize = 100000
	_, wt := newTestItem(t)
	fakeGo(t, "/mod")
	writeFake(t, wt, "head -c 1000000 /dev/zero > \"$TMPDIR/big\"\nsleep 300\n")
	code, out, _ := runTest(t, "5m", "go", "test")
	if code != spikeTimedOut || !strings.Contains(out, "size limit") {
		t.Errorf("code = %d, output = %q", code, out)
	}
}

// goNamedProc starts a process with the given name that sleeps, and returns its pid, its
// start value, and a channel that closes when it ends. It uses a copy of sleep with that
// name when a short run of the copy succeeds. A multi-call sleep (the coreutils of newer
// Linux) picks its program from the file name, so a copy called go prints "unknown
// program" and exits at once; a check of the running copy can still catch it alive under
// load. Then it runs a shell script with that name: on Linux a script gets the name of
// its file, and the loop keeps the shell itself alive.
func goNamedProc(t *testing.T, name string, setpgid bool) (int, int64, chan struct{}) {
	t.Helper()
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep is not installed")
	}
	if bin, ok := namedSleep(t, name); ok {
		c := exec.Command(bin, "300")
		c.Args[0] = "sleep"
		pid, st, waited := startTestCmd(t, setpgid, c)
		if namedAndAlive(pid, st, name) {
			return pid, st, waited
		}
	}
	script := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(script, []byte("#!/bin/sh\nwhile :; do sleep 1; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid, st, waited := startTestCmd(t, setpgid, exec.Command(script))
	if !namedAndAlive(pid, st, name) {
		t.Skip("cannot start a process with the name " + name)
	}
	return pid, st, waited
}

// namedSleep copies sleep to a file with the given name, and reports whether the copy
// sleeps when it runs under that name: "<name> 0" must exit 0.
func namedSleep(t *testing.T, name string) (string, bool) {
	t.Helper()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(sleep)
	if err != nil {
		return "", false
	}
	bin := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(bin, b, 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(bin, "0")
	c.Args[0] = "sleep"
	return bin, c.Run() == nil
}

// A multi-call sleep exits at once under another name, so goNamedProc must give a process
// that stays alive under that name.
func TestGoNamedProcStaysAlive(t *testing.T) {
	for _, name := range []string{"go", "other"} {
		pid, st, waited := goNamedProc(t, name, true)
		select {
		case <-waited:
			t.Fatalf("the process called %s ended", name)
		case <-time.After(300 * time.Millisecond):
		}
		if !namedAndAlive(pid, st, name) {
			t.Errorf("the process called %s is not alive under that name", name)
		}
	}
}

// namedAndAlive reports whether the process is alive and has the given name, after a short
// wait for the start.
func namedAndAlive(pid int, st int64, name string) bool {
	for i := 0; i < 20; i++ {
		if info, err := proc.Get(pid); err == nil && info.Start == st && filepath.Base(info.Comm) == name {
			return proc.Alive(pid, st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// A go test tree that a dead wrapper left is stopped by the next call.
func TestExecTestCleansUpAfterADeadWrapper(t *testing.T) {
	fastTest(t)
	item, _ := newTestItem(t)
	fakeGo(t, "/mod")
	stale := filepath.Join(item, "out", "tests", "1")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, st, waited := goNamedProc(t, "go", true)
	body := "999999 1\n" + strconv.Itoa(pid) + " " + strconv.FormatInt(st, 10) + " " + strconv.Itoa(pid) + "\n"
	if err := os.WriteFile(filepath.Join(stale, "pid"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runTest(t, "1m", "go", "test"); code != 0 {
		t.Fatalf("code = %d, output = %q", code, out)
	}
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		t.Error("the stale go process is still alive")
	}
}

// A forged pid file must not make a call stop a process that is not a stale go test.
func TestExecTestIgnoresForgedPidFiles(t *testing.T) {
	fastTest(t)
	cases := []struct {
		name    string
		wrapper bool
		goName  string
		setpgid bool
	}{
		{"a live wrapper", true, "go", true},
		{"not named go", false, "other", true},
		{"not a group leader", false, "go", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			item, _ := newTestItem(t)
			fakeGo(t, "/mod")
			stale := filepath.Join(item, "out", "tests", "1")
			if err := os.MkdirAll(stale, 0o755); err != nil {
				t.Fatal(err)
			}
			pid, st, _ := goNamedProc(t, c.goName, c.setpgid)
			line1 := "999999 1"
			if c.wrapper {
				wp, ws, _ := startTestProc(t, false, "sleep", "300")
				line1 = strconv.Itoa(wp) + " " + strconv.FormatInt(ws, 10)
			}
			body := line1 + "\n" + strconv.Itoa(pid) + " " + strconv.FormatInt(st, 10) + " " + strconv.Itoa(pid) + "\n"
			if err := os.WriteFile(filepath.Join(stale, "pid"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := runTest(t, "1m", "go", "test"); code != 0 {
				t.Fatalf("code = %d, output = %q", code, out)
			}
			if !proc.Alive(pid, st) {
				t.Errorf("the call stopped process %d", pid)
			}
		})
	}
}

// The wrapper does not trust its caller: it checks the words and the folder again.
func TestExecTestRefusesForgedCalls(t *testing.T) {
	fastTest(t)
	item, _ := newTestItem(t)
	fakeGo(t, "/mod")
	cases := []struct {
		name, timeout string
		argv          []string
	}{
		{"-exec", "1m", []string{"go", "test", "-exec", "x", "./..."}},
		{"-toolexec", "1m", []string{"go", "test", "-toolexec=x", "./..."}},
		{"-args", "1m", []string{"go", "test", "-args", "-update"}},
		{"-race", "1m", []string{"go", "test", "-race", "./..."}},
		{"-run", "1m", []string{"go", "test", "-run", "x"}},
		{"-coverprofile", "1m", []string{"go", "test", "-coverprofile", "c.out"}},
		{"-c", "1m", []string{"go", "test", "-c"}},
		{"-o", "1m", []string{"go", "test", "-o", "x"}},
		{"flag after a package", "1m", []string{"go", "test", "./...", "-exec", "x"}},
		{"-count without a number", "1m", []string{"go", "test", "-count=x"}},
		{"-count as two words", "1m", []string{"go", "test", "-count", "1"}},
		{"-timeout joined", "1m", []string{"go", "test", "-timeout=7m"}},
		{"-timeout without a value", "1m", []string{"go", "test", "-timeout"}},
		{"parent folder", "1m", []string{"go", "test", "../.."}},
		{"inner parent folder", "1m", []string{"go", "test", "./../x"}},
		{"absolute folder", "1m", []string{"go", "test", "/etc"}},
		{"home folder", "1m", []string{"go", "test", "~/x"}},
		{"std", "1m", []string{"go", "test", "std"}},
		{"all", "1m", []string{"go", "test", "all"}},
		{"go build", "1m", []string{"go", "build", "./..."}},
		{"go run", "1m", []string{"go", "run", "./x"}},
		{"sh", "1m", []string{"sh", "-c", "go test"}},
		{"a path to go", "1m", []string{"/usr/bin/go", "test"}},
		{"no words", "1m", nil},
		{"zero time limit", "0s", []string{"go", "test"}},
		{"time limit too long", "11m", []string{"go", "test"}},
		{"bad time limit", "soon", []string{"go", "test"}},
	}
	for _, c := range cases {
		code, _, errOut := runTest(t, c.timeout, c.argv...)
		if code != 1 || errOut == "" {
			t.Errorf("%s: code = %d, stderr = %q", c.name, code, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(item, "out", "tests")); err == nil {
		t.Error("a refused call made a test folder")
	}
}

func TestExecTestRefusesAWorkingFolderOutsideOut(t *testing.T) {
	fastTest(t)
	fakeGo(t, "/mod")
	// Not in an out folder.
	plain, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(plain)
	if code, _, errOut := runTest(t, "1m", "go", "test"); code != 1 || !strings.Contains(errOut, "out folder") {
		t.Errorf("outside out: code = %d, stderr = %q", code, errOut)
	}
	// A link to a folder in out.
	_, wt := newTestItem(t)
	link := filepath.Join(plain, "link")
	if err := os.Symlink(wt, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", link)
	if err := os.Chdir(link); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runTest(t, "1m", "go", "test"); code != 1 {
		t.Errorf("a link: code = %d, stderr = %q", code, errOut)
	}
}

func TestExecTestRefusesABadModuleCache(t *testing.T) {
	fastTest(t)
	newTestItem(t)
	for _, mod := range []string{"", "relative/modcache"} {
		fakeGo(t, mod)
		if code, _, errOut := runTest(t, "1m", "go", "test"); code != 1 || !strings.Contains(errOut, "GOMODCACHE") {
			t.Errorf("modcache %q: code = %d, stderr = %q", mod, code, errOut)
		}
	}
}

// --test does not combine with --grant or --spike.
func TestExecTestFlagDoesNotMix(t *testing.T) {
	stderr := capture(t, &os.Stderr)
	for _, args := range [][]string{
		{"--grant", "g1", "--test", "1m", "--", "go", "test"},
		{"--spike", "1m", "--test", "1m", "--", "go", "test"},
	} {
		if code := cmdExec(args); code != 1 {
			t.Errorf("%v: code = %d", args, code)
		}
	}
	if !strings.Contains(stderr(), "--test") {
		t.Error("the usage does not name --test")
	}
}

func TestTailBuffer(t *testing.T) {
	tb := &tailBuffer{max: 100}
	for i := 0; i < 50; i++ {
		fmt.Fprintf(tb, "line %02d\n", i)
	}
	b, dropped := tb.last(5)
	if !dropped || string(b) != "line 45\nline 46\nline 47\nline 48\nline 49\n" {
		t.Errorf("last(5) = %q, dropped %v", b, dropped)
	}
	// The kept bytes cut a line in the middle: the cut line is left out.
	b, dropped = tb.last(1000)
	if !dropped || !strings.HasPrefix(string(b), "line ") || !strings.HasSuffix(string(b), "line 49\n") || len(b) > 100 {
		t.Errorf("last(1000) = %q, dropped %v", b, dropped)
	}
	short := &tailBuffer{max: 100}
	short.Write([]byte("a\nb"))
	b, dropped = short.last(10)
	if dropped || string(b) != "a\nb" {
		t.Errorf("short output = %q, dropped %v", b, dropped)
	}
}
