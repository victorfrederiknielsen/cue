package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/proc"
)

// Limits of one spike. Tests lower them.
var (
	spikeLogCap   int64 = 1 << 20   // bytes of output kept in the log
	spikeMaxSize  int64 = 100 << 20 // bytes in the spike folder
	spikeShowLine       = 200       // lines of the log that cue exec prints
	spikeGrace          = 10 * time.Second
	spikePoll           = 250 * time.Millisecond
)

// spikeTimedOut is the exit status when a limit stopped the spike (as timeout(1) does).
const spikeTimedOut = 124

// execSpike runs one spike script for cue exec --spike. It runs /bin/sh on the script in its
// own process group, with a clean environment, and stops the whole tree at the time limit or
// when the spike folder grows past spikeMaxSize. The guard approved the call, but the wrapper
// checks the path again.
func execSpike(timeout string, argv []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "cue exec --spike: "+format+"\n", a...)
		return 1
	}
	limit, err := job.ParseDuration(timeout)
	if err != nil || limit <= 0 || limit > job.MaxSpikeTimeout {
		return fail("the time limit must be above 0 and at most %s", job.MaxSpikeTimeout)
	}
	if len(argv) != 1 {
		return fail("give exactly one path")
	}
	script := argv[0]
	if !filepath.IsAbs(script) || filepath.Clean(script) != script || !guard.SpikeScript(script) {
		return fail("%s is not out/spikes/<n>/run.sh", script)
	}
	// The folder above out/spikes/<n> is the item's: a spike inside another spike's folder
	// is in no spike count.
	if strings.Contains(guard.SpikeItem(script)+"/", "/out/spikes/") {
		return fail("%s is inside another spike's folder", script)
	}
	if real, err := filepath.EvalSymlinks(script); err != nil || real != script {
		return fail("%s is not a canonical path; a link is refused", script)
	}
	st, err := os.Lstat(script)
	if err != nil || !st.Mode().IsRegular() {
		return fail("%s is not a regular file", script)
	}
	dir := filepath.Dir(script)
	for _, d := range []string{"home", "tmp"} {
		if fi, err := os.Lstat(filepath.Join(dir, d)); err == nil && !fi.IsDir() {
			return fail("%s is not a folder", filepath.Join(dir, d))
		}
	}
	return runLimited(limitedRun{
		label: "spike",
		dir:   dir,
		argv:  []string{"/bin/sh", script},
		env:   []string{"HOME=" + filepath.Join(dir, "home"), "TMPDIR=" + filepath.Join(dir, "tmp"), "PATH=" + os.Getenv("PATH")},
		// /bin/sh shows as bash on macOS and as sh or dash on Linux.
		comms: []string{"sh", "bash", "dash"},
		limit: limit,
		over: func() string {
			if dirSize(dir) > spikeMaxSize {
				return fmt.Sprintf("the size limit of %d bytes in the spike folder", spikeMaxSize)
			}
			return ""
		},
	})
}

// limitedRun describes one command that cue exec runs with limits: a spike or a test.
type limitedRun struct {
	// label names the kind in messages: "spike" or "test".
	label string
	// dir is the call's folder, out/<spikes or tests>/<n>. Its parent holds the folders of
	// the other calls of the item.
	dir string
	// argv is the command, and env its whole environment.
	argv, env []string
	// workDir is the working folder of the command. The default is dir.
	workDir string
	// comms are the command names that a stale child of this kind may have.
	comms []string
	limit time.Duration
	// over returns why a limit on size stopped the command, or "" while it holds.
	over func() string
	// tail prints the last lines of the log, not the first, and the duration.
	tail bool
}

// runLimited runs r in its own process group, with the given environment only. It stops the
// whole tree at the time limit or when over reports a reason, keeps the first spikeLogCap
// bytes of output in dir/log, prints the result, and returns the exit status.
func runLimited(r limitedRun) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "cue exec --"+r.label+": "+format+"\n", a...)
		return 1
	}
	dir, limit := r.dir, r.limit
	began := time.Now()
	cleanStale(filepath.Dir(dir), dir, r.comms)

	self := os.Getpid()
	if err := os.WriteFile(filepath.Join(dir, "pid"), []byte(fmt.Sprintf("%d %d\n", self, proc.StartTime(self))), 0o600); err != nil {
		return fail("%v", err)
	}
	for _, d := range []string{"home", "tmp"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return fail("%v", err)
		}
	}
	logPath := filepath.Join(dir, "log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fail("%v", err)
	}
	defer lf.Close()
	capped := &capWriter{f: lf, left: spikeLogCap}
	var out io.Writer = capped
	var ring *tailBuffer
	if r.tail {
		// The log keeps the first bytes; go test prints its failures last, so the screen
		// shows the end of the output.
		ring = &tailBuffer{max: tailKeep}
		out = io.MultiWriter(capped, ring)
	}

	cmd := exec.Command(r.argv[0], r.argv[1:]...)
	cmd.Dir = dir
	if r.workDir != "" {
		cmd.Dir = r.workDir
	}
	cmd.Env = r.env
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return fail("%v", err)
	}
	pid := cmd.Process.Pid
	start := proc.StartTime(pid)
	// The second line lets a later spike find this child when the wrapper is gone.
	if f, err := os.OpenFile(filepath.Join(dir, "pid"), os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%d %d %d\n", pid, start, pid)
		f.Close()
	}

	// known holds every process that the tree had at some poll, so that a child that called
	// setsid and lost its parent is still stopped.
	var mu sync.Mutex
	known := map[int]int64{pid: start}
	refresh := func() {
		ps := proc.Descendants(pid, pid)
		mu.Lock()
		for _, p := range ps {
			known[p.PID] = p.Start
		}
		mu.Unlock()
	}
	snapshot := func() map[int]int64 {
		refresh()
		mu.Lock()
		defer mu.Unlock()
		c := make(map[int]int64, len(known))
		for k, v := range known {
			c[k] = v
		}
		return c
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(spikePoll)
	defer tick.Stop()

	stopped := ""
	var waitErr error
loop:
	for {
		select {
		case waitErr = <-done:
			break loop
		case <-deadline.C:
			stopped = "the time limit of " + limit.String()
			break loop
		case <-tick.C:
			refresh()
			if why := r.over(); why != "" {
				stopped = why
				break loop
			}
		}
	}
	tree := snapshot()
	if stopped != "" {
		stopTree(tree, pid, spikeGrace)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	} else {
		// A script that ends leaves no background process behind.
		stopTree(tree, pid, time.Second)
	}

	if ring != nil {
		printTail(ring, capped.cut)
	} else {
		printLog(logPath, capped.cut)
	}
	duration := func() {
		if r.tail {
			fmt.Printf("duration: %s\n", time.Since(began).Round(time.Millisecond))
		}
	}
	if stopped != "" {
		fmt.Printf("cue: the %s was stopped by %s\n", r.label, stopped)
		duration()
		return spikeTimedOut
	}
	code := 0
	if waitErr != nil {
		var ee *exec.ExitError
		switch {
		case errors.As(waitErr, &ee):
			code = ee.ExitCode()
		case errors.Is(waitErr, exec.ErrWaitDelay) && cmd.ProcessState != nil:
			// The script ended, and a child that it left kept the output open: the status is
			// the script's own.
			code = cmd.ProcessState.ExitCode()
		default:
			code = 1
		}
	}
	fmt.Printf("exit status: %d\n", code)
	duration()
	return code
}

// tailKeep is the bytes of the end of the output that a test call keeps in memory.
const tailKeep = 256 << 10

// tailBuffer keeps the last max bytes that were written to it.
type tailBuffer struct {
	mu    sync.Mutex
	max   int
	b     []byte
	total int64
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.total += int64(len(p))
	t.b = append(t.b, p...)
	if len(t.b) > 2*t.max {
		t.b = append([]byte(nil), t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

// last returns the last lines of the output, up to the line limit, and whether earlier
// output was dropped.
func (t *tailBuffer) last(lines int) ([]byte, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.b
	dropped := t.total > int64(len(b))
	if len(b) > t.max {
		b, dropped = b[len(b)-t.max:], true
	}
	if dropped {
		// The first line may be cut in the middle.
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	all := bytes.SplitAfter(b, []byte("\n"))
	if n := len(all); n > 0 && len(all[n-1]) == 0 {
		all = all[:n-1]
	}
	if len(all) > lines {
		all, dropped = all[len(all)-lines:], true
	}
	return bytes.Join(all, nil), dropped
}

// printTail prints the last spikeShowLine lines of the output of a test call.
func printTail(t *tailBuffer, cut bool) {
	b, dropped := t.last(spikeShowLine)
	if dropped {
		fmt.Printf("cue: the output has more lines; the last %d are shown (the log file holds the first %d bytes)\n", spikeShowLine, spikeLogCap)
	}
	os.Stdout.Write(b)
	if n := len(b); n > 0 && b[n-1] != '\n' {
		fmt.Println()
	}
	if cut {
		fmt.Printf("cue: the output passed %d bytes; the log keeps the first %d\n", spikeLogCap, spikeLogCap)
	}
}

// printLog prints the first spikeShowLine lines of the log.
func printLog(path string, cut bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := bytes.SplitAfter(b, []byte("\n"))
	shown := lines
	more := false
	if len(shown) > spikeShowLine {
		shown, more = shown[:spikeShowLine], true
	}
	os.Stdout.Write(bytes.Join(shown, nil))
	if n := len(shown); n > 0 && !bytes.HasSuffix(shown[n-1], []byte("\n")) {
		fmt.Println()
	}
	if more {
		fmt.Printf("cue: the log has more lines; the first %d are shown (the whole log is in the log file)\n", spikeShowLine)
	}
	if cut {
		fmt.Printf("cue: the output passed %d bytes; the log keeps the first %d\n", spikeLogCap, spikeLogCap)
	}
}

// capWriter writes the first left bytes to a file and drops the rest.
type capWriter struct {
	mu   sync.Mutex
	f    *os.File
	left int64
	cut  bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := int64(len(p))
	if n > w.left {
		n, w.cut = w.left, true
	}
	if n > 0 {
		if _, err := w.f.Write(p[:n]); err != nil {
			return 0, err
		}
		w.left -= n
	}
	return len(p), nil
}

// dirSize returns the bytes that the files below dir use. It does not follow links.
func dirSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// stopTree sends SIGTERM to every process in tree and to the group pgid, waits up to grace,
// then sends SIGKILL.
func stopTree(tree map[int]int64, pgid int, grace time.Duration) {
	group := pgid > 1 && pgid != syscall.Getpgrp()
	signal := func(sig syscall.Signal) {
		for pid, start := range tree {
			proc.Kill(pid, start, sig)
		}
		if group {
			syscall.Kill(-pgid, sig)
		}
	}
	live := func() bool {
		for pid, start := range tree {
			if proc.Alive(pid, start) {
				return true
			}
		}
		return false
	}
	if !live() {
		return
	}
	signal(syscall.SIGTERM)
	end := time.Now().Add(grace)
	for time.Now().Before(end) && live() {
		time.Sleep(50 * time.Millisecond)
	}
	signal(syscall.SIGKILL)
}

// cleanStale stops what the other call folders in group (out/spikes or out/tests) left
// running: a wrapper that died leaves its child behind. Each pid file holds the wrapper
// (line 1) and the child (line 2): pid, start value, and process group. The run can write
// these files, so they are a hint, not a fact: it never stops a wrapper (a live one is
// another call at work), and it stops a child only when its wrapper is gone, its pid and
// start value match a live process, and that process has one of the names in comms and
// leads its own process group, as runLimited starts it. The group it signals is that
// process's own, never the number in the file.
func cleanStale(spikes, self string, comms []string) {
	entries, err := os.ReadDir(spikes)
	if err != nil {
		return
	}
	for _, e := range entries {
		dir := filepath.Join(spikes, e.Name())
		if !e.IsDir() || dir == self {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err != nil {
			continue
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) < 2 {
			continue
		}
		if w, ok := pidLine(lines[0]); !ok || proc.Alive(w.PID, w.Start) {
			continue
		}
		c, ok := pidLine(lines[1])
		if !ok {
			continue
		}
		info, err := proc.Get(c.PID)
		if err != nil || info.Start != c.Start || info.PGID != c.PID || !slices.Contains(comms, filepath.Base(info.Comm)) {
			continue
		}
		tree := map[int]int64{c.PID: c.Start}
		for _, p := range proc.Descendants(c.PID, c.PID) {
			tree[p.PID] = p.Start
		}
		stopTree(tree, c.PID, spikeGrace)
	}
}

// pidLine reads "pid start ..." from a line of a pid file.
func pidLine(l string) (proc.Info, bool) {
	f := strings.Fields(l)
	if len(f) < 2 {
		return proc.Info{}, false
	}
	pid, err1 := strconv.Atoi(f[0])
	start, err2 := strconv.ParseInt(f[1], 10, 64)
	if err1 != nil || err2 != nil || pid <= 1 {
		return proc.Info{}, false
	}
	return proc.Info{PID: pid, Start: start}, true
}
