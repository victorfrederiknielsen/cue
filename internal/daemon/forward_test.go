package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// fakeGH is a folder with a `gh` script on its own PATH. The script appends its arguments
// and its environment to files in the folder, then runs body.
type fakeGH struct {
	dir string
}

func newFakeGH(t *testing.T, body string) fakeGH {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(bin, 0o755)
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + dir + "/args.txt\n" +
		"env > " + dir + "/env.txt\n" +
		"echo start >> " + dir + "/starts.txt\n" +
		"echo $$ > " + dir + "/gh.pid\n" +
		body + "\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeGH{dir}
}

func (g fakeGH) bin() string { return filepath.Join(g.dir, "bin") }

// starts counts how often the script started.
func (g fakeGH) starts() int {
	b, _ := os.ReadFile(filepath.Join(g.dir, "starts.txt"))
	return strings.Count(string(b), "start")
}

func (g fakeGH) waitStarts(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if g.starts() >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the script started %d times, want %d", g.starts(), n)
}

func (g fakeGH) lines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(g.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// forwardDaemon is a daemon whose environment holds only the fake gh on PATH.
func forwardDaemon(t *testing.T, g fakeGH, entries ...config.Forward) *Daemon {
	t.Helper()
	cfg := pushConfig(t)
	cfg.Webhooks.Forward = entries
	d := testDaemon(t, cfg)
	d.Env = []string{"PATH=" + g.bin() + ":/usr/bin:/bin", "HOME=" + g.dir, "SECRET_THING=must-not-reach-the-child"}
	return d
}

// startFwd starts the forwarders of d. The cleanup ends them and waits for the supervisors,
// before the timing variables return to their values.
func startFwd(t *testing.T, d *Daemon) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); d.fwdWG.Wait() })
	d.startForwarders(ctx)
	return cancel
}

// speedUp makes the supervisor timing short, and restores it when the test ends.
func speedUp(t *testing.T) {
	t.Helper()
	oMin, oMax, oStable, oKill := fwdBackoffMin, fwdBackoffMax, fwdStableAfter, fwdKillAfter
	oWait := fwdWaitFn
	fwdBackoffMin, fwdBackoffMax, fwdStableAfter, fwdKillAfter = 10*time.Millisecond, 80*time.Millisecond, 300*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() {
		fwdBackoffMin, fwdBackoffMax, fwdStableAfter, fwdKillAfter = oMin, oMax, oStable, oKill
		fwdWaitFn = oWait
	})
}

func TestValidateForwardAndURL(t *testing.T) {
	for _, repo := range []string{"owner/name", "a-b/c.d_e", "A1/B2"} {
		if ev, err := validateForward(config.Forward{Repo: repo}); err != nil || !slices.Equal(ev, ForwardEvents) {
			t.Errorf("%s: %v %v", repo, ev, err)
		}
	}
	for _, repo := range []string{"", "owner", "a/b/c", "a b/c", "a/b;rm", "a/$(id)", "-x/y z", "a/b\n", "../x", "x/..", "./x"} {
		if _, err := validateForward(config.Forward{Repo: repo}); err == nil {
			t.Errorf("repo %q was accepted", repo)
		}
	}
	if _, err := validateForward(config.Forward{Repo: "o/r", Events: []string{"push", "issues"}}); err == nil {
		t.Error("an event outside the allow-list was accepted")
	}
	if ev, err := validateForward(config.Forward{Repo: "o/r", Events: []string{"push", "check_suite"}}); err != nil || len(ev) != 2 {
		t.Errorf("%v %v", ev, err)
	}
	for in, want := range map[string]string{
		"127.0.0.1:7460": "http://127.0.0.1:7460/hooks",
		":7460":          "http://127.0.0.1:7460/hooks",
		"0.0.0.0:7460":   "http://127.0.0.1:7460/hooks",
		"[::1]:7460":     "http://[::1]:7460/hooks",
		"localhost:80":   "http://localhost:80/hooks",
	} {
		if got := hooksURL(in); got != want {
			t.Errorf("hooksURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// The child gets the fixed argument list, and an environment of HOME and PATH only.
func TestForwarderArgumentsAndEnvironment(t *testing.T) {
	speedUp(t)
	g := newFakeGH(t, "sleep 30")
	d := forwardDaemon(t, g, config.Forward{Repo: "owner/name", Events: []string{"push", "pull_request"}})
	var logs strings.Builder
	d.Log.SetOutput(&logs)
	cancel := startFwd(t, d)
	g.waitStarts(t, 1)
	time.Sleep(100 * time.Millisecond) // the script writes the files before it starts
	root, _ := d.forwardSecret()
	secret := entrySecret(root, "owner/name")
	want := []string{"webhook", "forward", "--repo=owner/name", "--events=push,pull_request", "--url=http://127.0.0.1:7460/hooks", "--secret=" + secret}
	if got := g.lines(t, "args.txt"); !slices.Equal(got, want) {
		t.Errorf("arguments = %q, want %q", got, want)
	}
	var env []string
	for _, l := range g.lines(t, "env.txt") {
		switch strings.SplitN(l, "=", 2)[0] {
		case "PWD", "OLDPWD", "SHLVL", "_", "__CF_USER_TEXT_ENCODING":
		default:
			env = append(env, l)
		}
	}
	slices.Sort(env)
	if want := []string{"HOME=" + g.dir, "PATH=" + g.bin() + ":/usr/bin:/bin"}; !slices.Equal(env, want) {
		t.Errorf("environment = %q, want %q", env, want)
	}
	v := d.forwardStatus(time.Now())
	if !v.On || len(v.Entries) != 1 || v.Entries[0].State != "up" || v.Entries[0].Restarts != 0 || v.Entries[0].StartedAt == 0 {
		t.Errorf("status = %+v", v)
	}
	// No log line holds the argument list or the secret.
	cancel()
	d.fwdWG.Wait()
	if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), root) || strings.Contains(logs.String(), "--secret") {
		t.Errorf("the log shows the argument list: %q", logs.String())
	}
}

// An invalid repo or event, a missing listen address, and an empty config start no child.
func TestInvalidForwardEntriesStartNoChild(t *testing.T) {
	speedUp(t)
	g := newFakeGH(t, "sleep 30")
	d := forwardDaemon(t, g,
		config.Forward{Repo: "bad repo; rm -rf /"},
		config.Forward{Repo: "o/r", Events: []string{"issues"}},
		config.Forward{Repo: "o/$(id)"})
	startFwd(t, d)
	time.Sleep(200 * time.Millisecond)
	if n := g.starts(); n != 0 {
		t.Fatalf("%d children started", n)
	}
	v := d.forwardStatus(time.Now())
	if len(v.Entries) != 3 {
		t.Fatalf("status = %+v", v)
	}
	for _, e := range v.Entries {
		if e.State != "invalid" || e.Problem == "" {
			t.Errorf("entry = %+v", e)
		}
	}

	// A valid entry without webhooks.listen starts no child either.
	d2 := forwardDaemon(t, g, config.Forward{Repo: "o/r"})
	d2.mutateCfg(func(c *config.Config) { c.Webhooks.Listen = "" })
	startFwd(t, d2)
	time.Sleep(200 * time.Millisecond)
	if n := g.starts(); n != 0 {
		t.Errorf("%d children started without listen", n)
	}
	if e := d2.forwardStatus(time.Now()).Entries; len(e) != 1 || !strings.Contains(e[0].Problem, "listen") {
		t.Errorf("status = %+v", e)
	}

	// Without webhooks.forward, nothing starts and the status says it is off.
	d3 := forwardDaemon(t, g)
	startFwd(t, d3)
	if v := d3.forwardStatus(time.Now()); v.On || len(v.Entries) != 0 {
		t.Errorf("status = %+v", v)
	}
}

// A child that exits is restarted with a doubling wait, up to the maximum. A child that ran
// for the stable time resets the wait.
func TestForwarderBackoff(t *testing.T) {
	speedUp(t)
	// The stable time is long here, so a child that exits at once never reaches it on a
	// busy machine; speedUp's cleanup restores it.
	fwdStableAfter = 1500 * time.Millisecond
	// The fourth start runs for 2 s, longer than the stable time of 1.5 s.
	g := newFakeGH(t, "n=$(wc -l < $(dirname $0)/../starts.txt)\nif [ \"$n\" -eq 4 ]; then sleep 2; fi\nexit 1")
	d := forwardDaemon(t, g, config.Forward{Repo: "o/r"})
	var mu sync.Mutex
	var waits []time.Duration
	var cancel context.CancelFunc
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(func() { stop(); d.fwdWG.Wait() })
	cancel = stop
	fwdWaitFn = func(ctx context.Context, w time.Duration) {
		mu.Lock()
		waits = append(waits, w)
		n := len(waits)
		mu.Unlock()
		if n >= 7 {
			cancel()
		}
	}
	d.startForwarders(ctx)
	for i := 0; i < 500; i++ {
		mu.Lock()
		n := len(waits)
		mu.Unlock()
		if n >= 7 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	want := []time.Duration{ms(10), ms(20), ms(40), ms(10), ms(20), ms(40), ms(80)}
	if len(waits) < 7 || !slices.Equal(waits[:7], want) {
		t.Errorf("waits = %v, want %v", waits, want)
	}
}

// Each (re)start of a child asks for a resync, but a job gets at most one in 5 minutes.
func TestFlappingForwarderCausesOneResync(t *testing.T) {
	speedUp(t)
	g := newFakeGH(t, "exit 1")
	d := forwardDaemon(t, g, config.Forward{Repo: "o/r"})
	a, _ := pushJob(t, "a", "push")
	b, _ := pushJob(t, "b", "push")
	d.jobs["a"], d.jobs["b"] = a, b
	n := fastJitter(t)
	cancel := startFwd(t, d)
	g.waitStarts(t, 6)
	cancel()
	d.fwdWG.Wait()
	if *n != 2 {
		t.Errorf("%d resyncs armed in %d starts, want 1 for each of 2 jobs", *n, g.starts())
	}
	v := d.forwardStatus(time.Now())
	// The cancel can stop a child that is running, so the last exit is a signal then.
	last := v.Entries[0].LastExit
	if v.Entries[0].Restarts < 5 || !(strings.Contains(last, "exit status 1") || strings.Contains(last, "signal:")) {
		t.Errorf("status = %+v", v.Entries[0])
	}
}

// Cancel ends the child and everything it started: gh starts the extension, which a signal
// to gh alone would leave running.
func TestForwarderStopsTheProcessGroup(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"SIGTERM", "sleep 300 &\necho $! > $(dirname $0)/../child.pid\nwait"},
		{"ignores SIGTERM", "trap '' TERM\nsleep 300 &\necho $! > $(dirname $0)/../child.pid\nwait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			speedUp(t)
			g := newFakeGH(t, tc.body)
			d := forwardDaemon(t, g, config.Forward{Repo: "o/r"})
			cancel := startFwd(t, d)
			var child, parent int
			for i := 0; i < 500 && (child == 0 || parent == 0); i++ {
				child = readPID(filepath.Join(g.dir, "child.pid"))
				parent = readPID(filepath.Join(g.dir, "gh.pid"))
				time.Sleep(10 * time.Millisecond)
			}
			if child == 0 || parent == 0 {
				t.Fatal("the script did not start its child")
			}
			if syscall.Kill(child, 0) != nil || syscall.Kill(parent, 0) != nil {
				t.Fatal("the processes are not running before the cancel")
			}
			cancel()
			for _, pid := range []int{parent, child} {
				gone := false
				for i := 0; i < 300 && !gone; i++ {
					gone = syscall.Kill(pid, 0) == syscall.ESRCH
					time.Sleep(10 * time.Millisecond)
				}
				if !gone {
					t.Errorf("process %d still runs after the cancel", pid)
					syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		})
	}
}

// When gh exits by itself, the extension it started must not keep forwarding next to the
// forwarder that the supervisor starts next.
func TestForwarderEndsTheGroupWhenGHExitsAlone(t *testing.T) {
	speedUp(t)
	// The child ignores SIGTERM, so only the SIGKILL after the grace ends it.
	g := newFakeGH(t, "(trap '' TERM; exec sleep 300) &\necho $! > $(dirname $0)/../child.pid\nsleep 0.2\nexit 1")
	d := forwardDaemon(t, g, config.Forward{Repo: "o/r"})
	cancel := startFwd(t, d)
	defer cancel()
	var child int
	for i := 0; i < 500 && child == 0; i++ {
		child = readPID(filepath.Join(g.dir, "child.pid"))
		time.Sleep(10 * time.Millisecond)
	}
	if child == 0 {
		t.Fatal("the script did not start its child")
	}
	gone := false
	for i := 0; i < 300 && !gone; i++ {
		gone = syscall.Kill(child, 0) == syscall.ESRCH
		time.Sleep(10 * time.Millisecond)
	}
	if !gone {
		t.Errorf("the child %d of a gh that exited still runs", child)
		syscall.Kill(child, syscall.SIGKILL)
	}
}

func readPID(file string) int {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// A forwarder that is up and has no delivery for 30 minutes shows as silent, with one log line.
func TestSilentForwarder(t *testing.T) {
	cfg := pushConfig(t)
	d := testDaemon(t, cfg)
	start := time.Now()
	d.fwd = []*fwdState{{entry: config.Forward{Repo: "o/r"}, running: true, startedAt: start}}
	if v := d.forwardStatus(start.Add(29 * time.Minute)); v.Entries[0].Silent {
		t.Error("silent after 29 minutes")
	}
	late := start.Add(31 * time.Minute)
	if v := d.forwardStatus(late); !v.Entries[0].Silent || v.Entries[0].State != "up" {
		t.Errorf("status = %+v", v.Entries[0])
	}
	// A delivery ends the silence.
	d.fwd[0].lastDelivery = late
	if v := d.forwardStatus(late.Add(time.Minute)); v.Entries[0].Silent {
		t.Error("silent after a delivery")
	}
	// The log line comes once.
	var buf strings.Builder
	d.Log.SetOutput(&buf)
	d.fwd[0].lastDelivery = time.Time{}
	d.checkSilentForwarders(late)
	d.checkSilentForwarders(late.Add(time.Minute))
	if n := strings.Count(buf.String(), "no delivery"); n != 1 {
		t.Errorf("%d log lines: %q", n, buf.String())
	}
	// A child that is not up is never silent.
	d.fwd[0].running = false
	if v := d.forwardStatus(late.Add(time.Hour)); v.Entries[0].Silent {
		t.Error("a child that is down is silent")
	}
}

// The forwarder's exit reason is gh's error line, not its usage text.
func TestTailBufferLastLine(t *testing.T) {
	var b tailBuffer
	b.Write([]byte("Forwarding Webhook events from GitHub...\n"))
	b.Write([]byte("Error: error receiving json event: websocket: close 1006 (abnormal closure): unexpected EOF\nUsage:\n  forward --events=<types> [--url=<url>] [flags]\n\nFlags:\n  -E, --github-host string\n"))
	if got, want := b.lastLine(), "Error: error receiving json event: websocket: close 1006 (abnormal closure): unexpected EOF"; got != want {
		t.Errorf("lastLine = %q, want %q", got, want)
	}
	var big tailBuffer
	for range 1000 {
		big.Write([]byte("noise line\n"))
	}
	big.Write([]byte("Error: the last one\n"))
	if got := big.lastLine(); got != "Error: the last one" {
		t.Errorf("lastLine after 11 KB = %q", got)
	}
	if len(big.buf) > 4096 {
		t.Errorf("tailBuffer keeps %d bytes, want at most 4096", len(big.buf))
	}
}
