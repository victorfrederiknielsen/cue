package daemon

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// The forwarder supervisor starts `gh webhook forward` for each webhooks.forward entry. The
// child posts signed GitHub events to POST /hooks (see fanOut in webhook.go).

// ForwardEvents are the events that a forward entry may name.
var ForwardEvents = []string{"push", "pull_request", "pull_request_review", "check_suite"}

// Supervisor timing. Tests replace the variables.
var (
	fwdBackoffMin  = time.Second
	fwdBackoffMax  = 5 * time.Minute
	fwdStableAfter = 60 * time.Second
	fwdKillAfter   = 5 * time.Second
	fwdSilentAfter = 30 * time.Minute
)

// fwdWaitFn waits for d, or until ctx ends. Tests replace it to read the waits.
var fwdWaitFn = func(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// fwdState is the state of one forward entry. d.fwdMu guards it.
type fwdState struct {
	entry        config.Forward
	problem      string // why the entry has no forwarder; "" for a valid entry
	running      bool
	backingOff   bool
	startedAt    time.Time
	connectedAt  time.Time
	lastDelivery time.Time
	restarts     int
	lastExit     string
	downLogged   bool
	silentLogged bool
}

// ForwardView is the answer of GET /webhook/forward.
type ForwardView struct {
	On      bool               `json:"on"`
	Entries []ForwardEntryView `json:"entries"`
}

// ForwardEntryView is the state of one forward entry. State is up, down, backing off, or
// invalid. Times are Unix seconds, 0 for none.
type ForwardEntryView struct {
	Repo         string `json:"repo"`
	State        string `json:"state"`
	Problem      string `json:"problem,omitempty"`
	Silent       bool   `json:"silent,omitempty"`
	StartedAt    int64  `json:"started_at"`
	ConnectedAt  int64  `json:"connected_at"`
	LastDelivery int64  `json:"last_delivery_at"`
	Restarts     int    `json:"restarts"`
	LastExit     string `json:"last_exit,omitempty"`
}

// validateForward checks one entry. It returns the events to forward: the entry's, or all
// of ForwardEvents when it names none.
func validateForward(f config.Forward) ([]string, error) {
	if err := job.ValidRepo(f.Repo); err != nil {
		return nil, err
	}
	if len(f.Events) == 0 {
		return append([]string(nil), ForwardEvents...), nil
	}
	for _, e := range f.Events {
		ok := false
		for _, a := range ForwardEvents {
			ok = ok || e == a
		}
		if !ok {
			return nil, fmt.Errorf("event %q is not one of %s", e, strings.Join(ForwardEvents, ", "))
		}
	}
	return f.Events, nil
}

// forwardSecret returns the secret that signs forwarded deliveries. The first call reads
// forward.secret, or makes it with 32 random bytes as hex and mode 0600. The value is never
// logged.
func (d *Daemon) forwardSecret() (string, error) {
	d.fwdMu.Lock()
	defer d.fwdMu.Unlock()
	if d.fwdSecret != "" {
		return d.fwdSecret, nil
	}
	file := paths.ForwardSecret()
	if b, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(b)) != "" {
		d.fwdSecret = strings.TrimSpace(string(b))
		return d.fwdSecret, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s := hex.EncodeToString(b)
	if err := os.WriteFile(file, []byte(s+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(file, 0o600); err != nil {
		return "", err
	}
	d.fwdSecret = s
	return s, nil
}

// entrySecret returns the secret of one forward entry: the hex HMAC-SHA256 of
// "cue-forward:" and the entry's repository key, with the root secret as the key. A case
// variant of a name gives the same secret. It returns "" for a name that has no key.
func entrySecret(root, repo string) string {
	key, ok := job.RepoKey(repo)
	if !ok {
		return ""
	}
	m := hmac.New(sha256.New, []byte(root))
	m.Write([]byte("cue-forward:" + key))
	return hex.EncodeToString(m.Sum(nil))
}

// forwardEntries returns a copy of the forward entries of the config that pass
// validateForward.
func (d *Daemon) forwardEntries() []config.Forward {
	d.mu.Lock()
	all := append([]config.Forward(nil), d.cfg().Webhooks.Forward...)
	d.mu.Unlock()
	var out []config.Forward
	for _, e := range all {
		if _, err := validateForward(e); err == nil {
			out = append(out, e)
		}
	}
	return out
}

// repoTakes reports whether a job with the repository jobRepo takes the deliveries of the
// entry repository. A job without a repository takes every one; owner/* takes every repository of the owner.
func repoTakes(jobRepo, entryRepo string) bool {
	return jobRepo == "" || job.RepoMatch(jobRepo, entryRepo)
}

// forwardOn reports whether the config names a forward entry.
func (d *Daemon) forwardOn() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.cfg().Webhooks.Forward) > 0
}

// hooksURL is the URL that the forwarder posts to.
func hooksURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/hooks"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/hooks"
}

// forwardArgs is the fixed argument list of one forwarder. It holds the validated repo and
// events, the URL, and the secret. No value of a delivery reaches it.
func forwardArgs(repo string, events []string, url, secret string) []string {
	return []string{"webhook", "forward", "--repo=" + repo, "--events=" + strings.Join(events, ","), "--url=" + url, "--secret=" + secret}
}

func envGet(env []string, k string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, k+"="); ok {
			return v
		}
	}
	return os.Getenv(k)
}

// lookIn finds an executable in the directories of a PATH value.
func lookIn(name, pathList string) (string, error) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s is not in PATH", name)
}

// startForwarders starts one supervisor for each valid forward entry. An invalid entry gets
// a log line and no forwarder. Without webhooks.listen no entry starts.
func (d *Daemon) startForwarders(ctx context.Context) {
	d.mu.Lock()
	cfg := d.cfg()
	listen := cfg.Webhooks.Listen
	entries := append([]config.Forward(nil), cfg.Webhooks.Forward...)
	d.mu.Unlock()
	if len(entries) == 0 {
		return
	}
	var states []*fwdState
	secret := ""
	if listen == "" {
		for _, e := range entries {
			states = append(states, &fwdState{entry: e, problem: "webhooks.listen is not set"})
		}
		d.logf("webhooks.forward needs webhooks.listen; no forwarder starts")
	} else if s, err := d.forwardSecret(); err != nil {
		for _, e := range entries {
			states = append(states, &fwdState{entry: e, problem: "the forwarder secret file cannot be made"})
		}
		d.logf("forwarder secret: %v; no forwarder starts", err)
	} else {
		secret = s
	}
	type start struct {
		st     *fwdState
		events []string
	}
	var starts []start
	if secret != "" {
		for _, e := range entries {
			events, err := validateForward(e)
			if err != nil {
				states = append(states, &fwdState{entry: e, problem: err.Error()})
				d.logf("webhooks.forward: %v; no forwarder for it", err)
				continue
			}
			st := &fwdState{entry: e}
			states = append(states, st)
			starts = append(starts, start{st, events})
		}
	}
	d.fwdMu.Lock()
	d.fwd = states
	d.fwdMu.Unlock()
	for _, s := range starts {
		args := forwardArgs(s.st.entry.Repo, s.events, hooksURL(listen), entrySecret(secret, s.st.entry.Repo))
		d.fwdWG.Add(1)
		go func() {
			defer d.fwdWG.Done()
			d.superviseForward(ctx, s.st, args)
		}()
	}
}

// superviseForward runs one forwarder until ctx ends. When the child exits, it waits 1 s,
// then doubles the wait up to 5 minutes. A child that ran for 60 s resets the wait.
func (d *Daemon) superviseForward(ctx context.Context, st *fwdState, args []string) {
	wait := fwdBackoffMin
	first := true
	for ctx.Err() == nil {
		began := time.Now()
		d.fwdMu.Lock()
		st.running, st.backingOff, st.startedAt = true, false, began
		st.connectedAt = time.Time{}
		st.silentLogged = false
		if !first {
			st.restarts++
		}
		st.downLogged = false
		d.fwdMu.Unlock()
		first = false
		d.resync("forwarder")
		var errOut tailBuffer
		err := d.runForwarder(ctx, args, &errOut)
		exit := exitText(err)
		if why := errOut.lastLine(); why != "" {
			exit += ": " + why
		}
		d.fwdMu.Lock()
		st.running = false
		changed := exit != st.lastExit
		st.lastExit = exit
		d.fwdMu.Unlock()
		// gh writes why it stopped to stderr. Log it when it changes, so a forwarder that
		// keeps failing for one reason writes one line, not one per restart.
		if changed && ctx.Err() == nil {
			d.logf("forwarder for %s exited: %s", st.entry.Repo, exit)
		}
		if ctx.Err() != nil {
			return
		}
		d.capNextChecks(5*time.Minute, st.entry.Repo)
		if time.Since(began) >= fwdStableAfter {
			wait = fwdBackoffMin
		}
		d.fwdMu.Lock()
		st.backingOff = true
		d.fwdMu.Unlock()
		fwdWaitFn(ctx, wait)
		wait = min(wait*2, fwdBackoffMax)
	}
}

// tailBuffer keeps the last 4 KiB written to it: the end of a child's stderr.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - 4096; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

// lastLine is the last line that is not empty and is not part of gh's usage text.
func (t *tailBuffer) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(string(t.buf), "\n")
	for i := range lines {
		// gh prints its usage after the error; the error is the line before "Usage:".
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "Usage:") {
			lines = lines[:i]
			break
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

func exitText(err error) string {
	if err == nil {
		return "exit status 0"
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.Error()
	}
	return err.Error()
}

// runForwarder starts gh in its own process group and waits for it. The environment is HOME
// and PATH. The group gets SIGTERM when ctx ends. When gh exits, for any reason, stopGroup
// ends the rest of the group, because gh starts the extension as a child that survives a
// signal to gh alone, and an extension left behind would forward next to the new one.
func (d *Daemon) runForwarder(ctx context.Context, args []string, stderr io.Writer) error {
	pathList := envGet(d.Env, "PATH")
	bin, err := lookIn("gh", pathList)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"HOME=" + envGet(d.Env, "HOME"), "PATH=" + pathList}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	cmd.WaitDelay = fwdKillAfter + time.Second
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	err = cmd.Wait()
	stopGroup(cmd.Process.Pid, fwdKillAfter)
	return err
}

// stopGroup ends what is left of a process group: SIGTERM, then SIGKILL when the group still
// has a process after grace. It returns when the group is gone, so the daemon does not exit
// before the forwarder's extension. A process group ID is not reused while the group has a
// process, so the signals reach no other group.
func stopGroup(pgid int, grace time.Duration) {
	if syscall.Kill(-pgid, syscall.SIGTERM) != nil {
		return // the group is gone
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
	}
	syscall.Kill(-pgid, syscall.SIGKILL)
}

// forwarderDown reports whether a forward entry exists for the job's repository and its
// child does not run. A job with trigger.webhook.repo looks only at the entries of that
// repository. A job without it looks at every entry. The daemon logs "forwarder down" once
// for each outage.
func (d *Daemon) forwarderDown(j *job.Job) bool {
	if j.Trigger.Webhook == nil {
		return false
	}
	d.fwdMu.Lock()
	defer d.fwdMu.Unlock()
	for _, s := range d.fwd {
		if s.problem == "" && !s.running && repoTakes(j.Trigger.Webhook.Repo, s.entry.Repo) {
			if !s.downLogged {
				s.downLogged = true
				d.logf("forwarder down for %s; jobs with a webhook check every 5 minutes at most", s.entry.Repo)
			}
			return true
		}
	}
	return false
}

// capNextChecks brings the next check of every webhook job of a repository to at most max
// from now. A webhook job without trigger.webhook.repo counts for every repository. It runs
// when a forwarder exits, so a sweep that was 30 minutes away does not wait that long.
func (d *Daemon) capNextChecks(max time.Duration, repo string) {
	at := time.Now().Add(max).Unix()
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok || j.Trigger.Webhook == nil || !j.Scheduled() || !repoTakes(j.Trigger.Webhook.Repo, repo) {
			continue
		}
		if js, err := d.Store.Job(name); err == nil && js.NextCheck > at {
			d.Store.SetNextCheck(name, at, js.LastCheck)
		}
	}
}

// waitForwarders waits until every supervisor has stopped its child, or until max passes.
// The daemon calls it when it stops, so that no gh process outlives it.
func (d *Daemon) waitForwarders(max time.Duration) {
	done := make(chan struct{})
	go func() { d.fwdWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(max):
		d.logf("a forwarder did not stop within %s", max)
	}
}

// forwardStatus returns the state of every forward entry.
func (d *Daemon) forwardStatus(now time.Time) ForwardView {
	v := ForwardView{On: d.forwardOn(), Entries: []ForwardEntryView{}}
	d.fwdMu.Lock()
	d.fwdEntries(&v, now)
	d.fwdMu.Unlock()
	// The store is not read under fwdMu. A restart clears the memory value, so the store
	// gives the last delivery of an entry.
	for i := range v.Entries {
		if v.Entries[i].LastDelivery == 0 {
			v.Entries[i].LastDelivery = d.Store.LastDeliveryAt(v.Entries[i].Repo)
		}
	}
	return v
}

// fwdEntries adds the view of every forward entry to v. The caller holds fwdMu.
func (d *Daemon) fwdEntries(v *ForwardView, now time.Time) {
	for _, s := range d.fwd {
		e := ForwardEntryView{Repo: s.entry.Repo, Restarts: s.restarts, LastExit: s.lastExit, Problem: s.problem,
			StartedAt: unix(s.startedAt), ConnectedAt: unix(s.connectedAt), LastDelivery: unix(s.lastDelivery)}
		switch {
		case s.problem != "":
			e.State = "invalid"
		case s.running:
			e.State = "up"
			e.Silent = fwdSilent(s, now)
		case s.backingOff:
			e.State = "backing off"
		default:
			e.State = "down"
		}
		v.Entries = append(v.Entries, e)
	}
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// fwdSilent reports that a running forwarder has had no delivery for fwdSilentAfter. The
// caller holds fwdMu.
func fwdSilent(s *fwdState, now time.Time) bool {
	since := s.startedAt
	if s.lastDelivery.After(since) {
		since = s.lastDelivery
	}
	return s.running && now.Sub(since) >= fwdSilentAfter
}

// checkSilentForwarders logs one line for each forwarder that turns silent.
func (d *Daemon) checkSilentForwarders(now time.Time) {
	d.fwdMu.Lock()
	var repos []string
	for _, s := range d.fwd {
		if fwdSilent(s, now) && !s.silentLogged {
			s.silentLogged = true
			repos = append(repos, s.entry.Repo)
		}
	}
	d.fwdMu.Unlock()
	for _, r := range repos {
		d.logf("forwarder for %s is up and has had no delivery for %s", r, fwdSilentAfter)
	}
}

// fwdTouch applies f to the state of a forward entry: the valid states with the same
// repository key. It touches no other entry.
func (d *Daemon) fwdTouch(entry config.Forward, f func(*fwdState)) {
	d.fwdMu.Lock()
	defer d.fwdMu.Unlock()
	for _, s := range d.fwd {
		if s.problem == "" && job.SameRepo(s.entry.Repo, entry.Repo) {
			f(s)
		}
	}
}
