// Package daemon is the long-running cue process.
package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	mrand "math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Daemon holds the running state.
type Daemon struct {
	Store *store.Store
	Log   *log.Logger
	// orphansLogged holds the run folders with no run row that the daemon logged since it
	// started, so it logs each one once for each process start.
	orphansLogged sync.Map
	CueBin        string
	Env           []string

	// pruning is set while pruneRunDirs runs beside the main loop.
	pruning atomic.Bool

	mu sync.Mutex
	// cfgp holds the config snapshot. A reload swaps it; read it with cfg().
	cfgp atomic.Pointer[config.Config]
	// cfgMtime is the modification time of config.yaml at the last load, cfgErr the error of
	// the last load ("" when it loaded), settingVals the table values of each file at its last
	// load, and announces the file hashes that a caller said it will write. mu guards them.
	cfgMtime    time.Time
	cfgErr      string
	settingVals map[string]map[string]string
	announces   map[string]announced
	jobs        map[string]*job.Job // last valid version of each job
	jobErrs     map[string]string
	jobMtimes   map[string]time.Time
	stale       map[string]string // job name to its "stale" condition text, as last set
	// lifecycleSig is the last read state of each lifecycle file (nil before the first
	// read), lifecycleErrs the load failure of each broken lifecycle, and lifecycleFlow the
	// handover problems of each good one.
	lifecycleSig  map[string]string
	lifecycleErrs map[string]string
	// lifecycleListed holds the jobs that each lifecycle listed at the last read.
	lifecycleListed map[string][]string
	lifecycleFlow   map[string][]string
	// lifecycles holds the good lifecycles at the last read, by name.
	lifecycles  map[string]*job.Lifecycle
	gating      map[string]bool
	watching    map[string]bool
	harnessHold map[string]string // harness to reason
	modelGates  int               // model gate checks that run now; each holds a slot
	gateNotes   map[string]gateNote
	// slotMu makes the slot decision and the start of a run, reply, or gate one step.
	slotMu sync.Mutex
	// hookMu makes the duplicate check and the store of a delivery one step.
	hookMu sync.Mutex
	// rejects caps the rows of refused webhook requests.
	rejects  rejectLimit
	events   *hub
	token    string
	stopping bool
	wake     chan struct{}
	// secretMu guards secretCache, the values of command secrets with a cache time.
	secretMu    sync.Mutex
	secretCache map[string]cachedSecret
	// hooking holds the jobs that run an item hook now: one at a time per job.
	hooking map[string]bool
	// fwdMu guards fwd and fwdSecret: the forwarder state and the secret of POST /hooks.
	fwdMu     sync.Mutex
	fwd       []*fwdState
	fwdSecret string
	fwdWG     sync.WaitGroup // the forwarder supervisors
	// resyncMu guards the resync state: lastResync is when a job last got one, resyncDue
	// holds the jobs with a resync check due, and lastTick is the previous tick of Run.
	resyncMu   sync.Mutex
	lastResync map[string]time.Time
	resyncDue  map[string]bool
	lastTick   time.Time
	// drift caches the drift report of each lifecycle (see drift.go).
	drift driftState
	// lock holds the exclusive lock of the state folder for the life of the daemon.
	lock *os.File
}

// Resync limits and the check cap.
const (
	// resyncGap is the least time between two resyncs of one job.
	resyncGap = 5 * time.Minute
	// sleepGap is the gap between two ticks that counts as a sleep.
	sleepGap = 10 * time.Second
	// maxWebhookChecksPerHour caps the checks that a delivery starts for one job: one a
	// minute on average. A job that takes many events of a busy repository needs room for a
	// person's review to start a check at once.
	maxWebhookChecksPerHour = 60
	// webhookCheckGap is the least time between two webhook checks of one job. A burst of
	// deliveries waits for the gap and goes to one check, so it cannot spend the hour's cap.
	webhookCheckGap = time.Hour / maxWebhookChecksPerHour
	// downEvery is the longest time between two checks while a forwarder is down.
	downEvery = 5 * time.Minute
)

// resyncJitter returns the random delay of a resync, from 0 to 30 s. Tests replace it.
var resyncJitter = func() time.Duration { return time.Duration(mrand.Int63n(int64(30 * time.Second))) }

// New takes the lock of the state folder, opens the store, and prepares the daemon. It
// returns a *LockedError when another daemon holds the lock, and then changes nothing in
// the state folder.
func New(cueBin string) (d *Daemon, err error) {
	if err := paths.EnsureDirs(); err != nil {
		return nil, err
	}
	lock, err := lockState()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			lock.Close()
		}
	}()
	st, err := store.Open(paths.DB())
	if err != nil {
		return nil, err
	}
	lg, err := openLog()
	if err != nil {
		return nil, err
	}
	d = &Daemon{Store: st, Log: lg, CueBin: cueBin, Env: os.Environ(), lock: lock,
		jobs: map[string]*job.Job{}, jobErrs: map[string]string{}, jobMtimes: map[string]time.Time{},
		gating: map[string]bool{}, watching: map[string]bool{}, harnessHold: map[string]string{}, gateNotes: map[string]gateNote{},
		events: newHub(), wake: make(chan struct{}, 1)}
	d.loadStartConfig()
	if p := d.cfg().Path; p != "" {
		d.Env = setEnv(d.Env, "PATH", p)
	}
	tok, err := loadToken()
	if err != nil {
		return nil, err
	}
	d.token = tok
	return d, nil
}

func setEnv(env []string, k, v string) []string {
	out := []string{}
	for _, kv := range env {
		if !strings.HasPrefix(kv, k+"=") {
			out = append(out, kv)
		}
	}
	return append(out, k+"="+v)
}

func loadToken() (string, error) {
	if b, err := os.ReadFile(paths.ClientToken()); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b)), nil
	}
	b := make([]byte, 24)
	rand.Read(b)
	t := hex.EncodeToString(b)
	return t, os.WriteFile(paths.ClientToken(), []byte(t+"\n"), 0o600)
}

func (d *Daemon) logf(format string, a ...any) { d.Log.Printf(format, a...) }

// Run runs the daemon until ctx ends.
func (d *Daemon) Run(ctx context.Context) error {
	d.logf("cue daemon started, pid %d", os.Getpid())
	if err := CheckSocketPaths(); err != nil {
		return err
	}
	d.checkReboot()
	d.reloadJobs()
	d.restoreHarnessHolds()
	d.recover()
	d.resync("start")
	d.sweepItemFolders()
	if n, _ := d.Store.RequeueDeliveries(); n > 0 {
		d.logf("%d webhook deliveries wait for a gate check again", n)
	}
	// Every ended run has a usage record before the first prune removes an events file.
	d.backfillUsage()
	srv, err := d.serveAPI()
	if err != nil {
		return err
	}
	defer srv.Close()
	if hooks, err := d.serveWebhooks(); err != nil {
		d.logf("webhook listener: %v", err)
	} else if hooks != nil {
		defer hooks.Close()
	}
	d.startForwarders(ctx)
	d.heartbeat()
	d.noteTick(time.Now())
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	slow := time.NewTicker(30 * time.Second)
	defer slow.Stop()
	for {
		select {
		case <-ctx.Done():
			d.mu.Lock()
			d.stopping = true
			d.mu.Unlock()
			d.logf("cue daemon stopping")
			d.waitForwarders(fwdKillAfter + 3*time.Second)
			return nil
		case <-tick.C:
			d.noteTick(time.Now())
			d.reloadJobs()
			go d.refreshDrift(time.Now())
			d.schedule(time.Now())
			d.dispatch()
			d.runHooks()
		case <-d.wake:
			d.dispatch()
		case <-slow.C:
			d.heartbeat()
			d.checkSilentForwarders(time.Now())
			d.housekeeping()
		}
	}
}

func (d *Daemon) poke() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *Daemon) heartbeat() {
	os.WriteFile(paths.Heartbeat(), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o600)
}

// bootID returns the current boot ID. Tests replace it.
var bootID = proc.BootID

// rebooted reports whether the boot ID changed. An empty ID is unknown, not a change.
func rebooted(prev, now string) bool {
	return prev != "" && now != "" && prev != now
}

// checkReboot marks every active run lost when the machine rebooted since the last start.
// The meta key boot_time holds the boot ID; on darwin that is kern.boottime as a decimal.
func (d *Daemon) checkReboot() {
	boot := bootID()
	if rebooted(d.Store.GetMeta("boot_time"), boot) {
		runs, _ := d.Store.ActiveRuns()
		for _, r := range runs {
			d.logf("run %s: machine rebooted; marking it lost", r.ID)
			d.endRun(r, harness.Outcome{Status: store.RunCanceled, Class: "lost", Reason: "the machine rebooted"}, store.EndLost)
		}
	}
	if boot != "" {
		d.Store.SetMeta("boot_time", boot)
	}
}

// reloadJobs reads job files whose modification time changed.
//
// A lifecycle file change reloads each job that the lifecycle lists. A job that a broken
// lifecycle lists keeps its last version and gets the condition lifecycle, which stops its
// checks and runs.
func (d *Daemon) reloadJobs() {
	d.reloadConfig()
	entries, _ := os.ReadDir(paths.JobsDir())
	lcs, force := d.lifecycleStep()
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") || job.IsLifecycleFile(e.Name()) {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".yaml")
		seen[name] = true
		d.checkStale(name, filepath.Join(paths.JobsDir(), e.Name()))
		info, err := e.Info()
		if err != nil {
			continue
		}
		d.mu.Lock()
		same := d.jobMtimes[name].Equal(info.ModTime()) && !force[name]
		d.mu.Unlock()
		if same {
			continue
		}
		d.Store.EnsureJob(name)
		if lc, cause := lcs.Broken(name); cause != nil {
			d.mu.Lock()
			d.jobMtimes[name] = info.ModTime()
			if _, loaded := d.jobs[name]; !loaded {
				d.jobErrs[name] = fmt.Sprintf("lifecycle:%s is broken: %v", lc, cause)
			}
			d.mu.Unlock()
			d.Store.SetCondition(name, "lifecycle", lifecycleHold(lc, cause))
			continue
		}
		d.Store.SetCondition(name, "lifecycle", "")
		j, err := job.LoadFileIn(filepath.Join(paths.JobsDir(), e.Name()), lcs.For(name))
		if err == nil {
			// A run of the old gate holds items that the new protocol reads otherwise. The
			// change waits: the mtime stays unrecorded, so the next tick tries again.
			if old, ok := d.Job(name); ok && old.Gate.ProtocolVersion() != j.Gate.ProtocolVersion() {
				if runs, _ := d.Store.Runs(name, []string{store.RunRunning}, 1); len(runs) > 0 {
					d.Store.SetCondition(name, "invalid", fmt.Sprintf("the gate protocol changes from %d to %d; cue keeps the old gate until run %s ends (pause the job first)",
						old.Gate.ProtocolVersion(), j.Gate.ProtocolVersion(), runs[0].ID))
					continue
				}
				gate.ForgetTypes(name)
			}
		}
		d.mu.Lock()
		d.jobMtimes[name] = info.ModTime()
		if err != nil {
			d.jobErrs[name] = err.Error()
			d.mu.Unlock()
			d.Store.SetCondition(name, "invalid", err.Error())
			d.logf("job %s is invalid: %v", name, err)
			continue
		}
		d.jobs[name] = j
		delete(d.jobErrs, name)
		d.mu.Unlock()
		raw, _ := os.ReadFile(filepath.Join(paths.JobsDir(), e.Name()))
		var lcFile, lcHash string
		if j.Lifecycle != "" {
			lcFile = j.Lifecycle + job.LifecycleSuffix
			lcRaw, _ := os.ReadFile(filepath.Join(paths.JobsDir(), lcFile))
			lcHash = lifecycleinstall.HashHex(lcRaw)
		}
		d.logSettings(settings.LevelJob, e.Name(), name, jobLogVals(j), lifecycleinstall.HashHex(raw), j.Origin, lcFile, lcHash)
		d.Store.SetCondition(name, "invalid", "")
		// A launchd agent cannot read ~/Documents and similar folders; only the daemon's
		// own process can tell.
		if j.Cwd != "" {
			if _, err := os.ReadDir(j.Cwd); err != nil {
				d.Store.SetCondition(name, "cwd", "the daemon cannot read "+j.Cwd+": "+err.Error()+cwdHint)
			} else {
				d.Store.SetCondition(name, "cwd", "")
			}
		}
		js, _ := d.Store.Job(name)
		if js.NextCheck == 0 && j.Scheduled() {
			d.Store.SetNextCheck(name, time.Now().Unix(), js.LastCheck)
		}
		d.markDrift()
		if c := recordedCommit(j.Lifecycle); c != "" {
			d.logf("job %s loaded (lifecycle:%s installed from %s)", name, j.Lifecycle, c)
		} else {
			d.logf("job %s loaded", name)
		}
	}
	d.mu.Lock()
	for name := range d.jobs {
		if !seen[name] {
			delete(d.jobs, name)
			delete(d.jobMtimes, name)
			delete(d.settingVals, name+".yaml")
			d.logf("job %s removed", name)
		}
	}
	for name := range d.jobErrs {
		if !seen[name] {
			delete(d.jobErrs, name)
			delete(d.jobMtimes, name)
		}
	}
	d.mu.Unlock()
	d.checkHandovers(lcs)
}

// checkStale sets the condition "stale" when a file in the header of a rendered job file
// has another hash, and clears it when the hashes match. The job keeps running. The check
// hashes files and runs no job code. It runs on every tick, because a job source can change
// while the job file does not.
func (d *Daemon) checkStale(name, path string) {
	has, changed, _ := job.SourceChanged(path)
	d.mu.Lock()
	if d.stale == nil {
		d.stale = map[string]string{}
	}
	last, known := d.stale[name]
	d.mu.Unlock()
	if !has {
		if known {
			d.mu.Lock()
			delete(d.stale, name)
			d.mu.Unlock()
			d.Store.SetCondition(name, "stale", "")
		}
		return
	}
	want := ""
	if changed != "" {
		want = changed + " changed; run cue job render"
	}
	if known && last == want {
		return
	}
	d.Store.EnsureJob(name)
	if err := d.Store.SetCondition(name, "stale", want); err != nil {
		return
	}
	d.mu.Lock()
	d.stale[name] = want
	d.mu.Unlock()
}

// Job returns the loaded version of a job.
func (d *Daemon) Job(name string) (*job.Job, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j, ok := d.jobs[name]
	return j, ok
}

func (d *Daemon) jobNames() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for n := range d.jobs {
		out = append(out, n)
	}
	for n := range d.jobErrs {
		if _, ok := d.jobs[n]; !ok {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// knownJob returns a store.NotFoundError ("no job <name>") when name has no job file and
// no row in the store, and nil otherwise.
func (d *Daemon) knownJob(name string) error {
	d.mu.Lock()
	_, loaded := d.jobs[name]
	_, broken := d.jobErrs[name]
	d.mu.Unlock()
	if loaded || broken {
		return nil
	}
	if _, err := d.Store.Job(name); err != nil {
		return &store.NotFoundError{Kind: "job", ID: name}
	}
	return nil
}

// gateNote says why a job's gate check did not run when it was due.
type gateNote struct {
	why   string
	since int64
}

// webhookHeld says why pending deliveries do not start a check now, or "". It returns ""
// when no delivery is pending or when none is held.
func (d *Daemon) webhookHeld(name string, now time.Time) string {
	if d.Store.PendingDeliveries(name) == 0 {
		return ""
	}
	if n := d.Store.CountChecks(name, "webhook", now.Add(-time.Hour).Unix()); n >= maxWebhookChecksPerHour {
		return fmt.Sprintf("webhook cap: %d checks in the last hour", n)
	}
	last := d.Store.LastCheckStartOf(name, "webhook")
	if wait := last + int64(webhookCheckGap/time.Second) - now.Unix(); wait > 0 {
		return fmt.Sprintf("waits for the gap: next check in %d s", wait)
	}
	return ""
}

// dueGate reports whether a job's gate check is due now and may run: the job is
// scheduled and runnable, no check of it runs, and its queue has room.
func (d *Daemon) dueGate(name string, now time.Time) (due, queueFull bool) {
	j, ok := d.Job(name)
	if !ok {
		return false, false
	}
	// Webhook deliveries that wait for the gate make a check due at once, unless the job
	// had a webhook check in the last webhookCheckGap, or maxWebhookChecksPerHour such
	// checks in the last hour. Deliveries that wait for the gap go to one check together;
	// the deliveries over the cap stay pending, and the next sweep takes them. A resync
	// makes a check due too, and neither limit applies to it.
	hooked := j.Trigger.Webhook != nil && j.Gate != nil && d.Store.PendingDeliveries(name) > 0 &&
		d.webhookHeld(name, now) == ""
	forced := hooked || d.resyncIsDue(name)
	if !j.Scheduled() && !forced {
		return false, false
	}
	js, err := d.Store.Job(name)
	if err != nil || !js.Runnable() || js.NextCheck > now.Unix() && !forced {
		return false, false
	}
	d.mu.Lock()
	busy := d.gating[name]
	d.mu.Unlock()
	if busy {
		return false, false
	}
	if d.Store.ReadyCount(name) >= j.Limit.MaxQueue {
		return false, true
	}
	return true, false
}

// dueModelGates lists the model gate checks that are due and wait for a slot.
func (d *Daemon) dueModelGates(now time.Time) []QueueEntry {
	var out []QueueEntry
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok || j.Gate == nil || j.Gate.Model == "" {
			continue
		}
		if due, _ := d.dueGate(name, now); due {
			js, _ := d.Store.Job(name)
			out = append(out, QueueEntry{Kind: QGate, Job: name, Title: "gate check", Since: js.NextCheck})
		}
	}
	return out
}

// schedule starts the command gate checks that are due, and skips the checks of jobs
// whose queue is full. A model gate check holds a slot, so dispatch starts it.
func (d *Daemon) schedule(now time.Time) {
	for _, name := range d.jobNames() {
		due, full := d.dueGate(name, now)
		j, _ := d.Job(name)
		if full {
			d.skipGate(name, j, now)
			continue
		}
		if d.Store.ReadyCount(name) < maxQueue(j) {
			d.mu.Lock()
			delete(d.gateNotes, name)
			d.mu.Unlock()
		}
		if !due {
			continue
		}
		if j.Gate != nil && j.Gate.Model != "" {
			continue
		}
		d.mu.Lock()
		d.gating[name] = true
		d.mu.Unlock()
		js, _ := d.Store.Job(name)
		resync := d.takeResync(name)
		if !j.Scheduled() || js.NextCheck > now.Unix() {
			// Only webhook deliveries or a resync made this check due; the schedule stays
			// as it is.
			kind := "webhook"
			if resync {
				kind = "resync"
			}
			go d.runCheck(name, kind, false, false, store.ManualNone)
			continue
		}
		// Missed triggers after sleep collapse into this one check, spread over 60s.
		next := d.nextCheck(j, now)
		if js.NextCheck != 0 && now.Unix()-js.NextCheck > 120 {
			delay := time.Duration(int64(time.Minute) * int64(len(name)%60) / 60)
			time.AfterFunc(delay, func() { d.runCheck(name, "interval", false, false, store.ManualNone) })
		} else {
			go d.runCheck(name, "interval", false, false, store.ManualNone)
		}
		d.Store.SetNextCheck(name, next.Unix(), now.Unix())
	}
}

// skipGate passes over a due gate check because the job's queue is full. It costs
// nothing; the first skip in a row goes into the check log.
func (d *Daemon) skipGate(name string, j *job.Job, now time.Time) {
	d.mu.Lock()
	_, already := d.gateNotes[name]
	if !already {
		d.gateNotes[name] = gateNote{why: WhyGateSkip, since: now.Unix()}
	}
	d.mu.Unlock()
	if !already {
		d.Store.LogCheck(store.GateCheck{Job: name, Result: "skipped", Summary: fmt.Sprintf("queue full: %d ready items", d.Store.ReadyCount(name))})
		d.events.publish("checks", name)
	}
	js, _ := d.Store.Job(name)
	d.Store.SetNextCheck(name, d.nextCheck(j, now).Unix(), js.LastCheck)
}

// nextCheck is the time of the job's next scheduled check. While a forwarder is down it is
// at most downEvery from now. j.NextTrigger stays as it is.
func (d *Daemon) nextCheck(j *job.Job, now time.Time) time.Time {
	next := j.NextTrigger(now)
	if next.IsZero() && j.Scheduled() {
		// A cron that never fires: the check is not due, and stays not due.
		next = now.AddDate(100, 0, 0)
	}
	if limit := now.Add(downEvery); next.After(limit) && d.forwarderDown(j) {
		return limit
	}
	return next
}

// resync makes one check of kind resync due for each job with trigger.webhook and a gate,
// after a random delay of 0 to 30 s. A job gets at most one in resyncGap, so a forwarder
// that restarts every second causes one. why names the cause in the log.
func (d *Daemon) resync(why string) { d.resyncAt(why, time.Now()) }

func (d *Daemon) resyncAt(why string, now time.Time) {
	var names []string
	for _, name := range d.jobNames() {
		if j, ok := d.Job(name); ok && j.Trigger.Webhook != nil && j.Gate != nil {
			names = append(names, name)
		}
	}
	d.resyncMu.Lock()
	if d.lastResync == nil {
		d.lastResync = map[string]time.Time{}
		d.resyncDue = map[string]bool{}
	}
	var armed []string
	for _, name := range names {
		if last, ok := d.lastResync[name]; ok && now.Sub(last) < resyncGap {
			continue
		}
		d.lastResync[name] = now
		armed = append(armed, name)
	}
	d.resyncMu.Unlock()
	for _, name := range armed {
		time.AfterFunc(resyncJitter(), func() {
			d.resyncMu.Lock()
			d.resyncDue[name] = true
			d.resyncMu.Unlock()
			d.poke()
		})
	}
	if len(armed) > 0 {
		d.logf("resync (%s): %d jobs", why, len(armed))
	}
}

// resyncIsDue reports whether a resync check of the job waits to start.
func (d *Daemon) resyncIsDue(name string) bool {
	d.resyncMu.Lock()
	defer d.resyncMu.Unlock()
	return d.resyncDue[name]
}

// takeResync clears the job's resync mark and reports whether it was set. Any check that
// starts takes it, because that check does what a resync does.
func (d *Daemon) takeResync(name string) bool {
	d.resyncMu.Lock()
	defer d.resyncMu.Unlock()
	was := d.resyncDue[name]
	delete(d.resyncDue, name)
	return was
}

// noteTick keeps the time of the last tick. A gap of over sleepGap between two ticks means
// that the computer slept, and it starts one resync. The wall clock measures the gap, because
// the monotonic clock stops during a sleep on macOS.
func (d *Daemon) noteTick(now time.Time) {
	now = now.Round(0)
	d.resyncMu.Lock()
	slept := !d.lastTick.IsZero() && now.Sub(d.lastTick) > sleepGap
	d.lastTick = now
	d.resyncMu.Unlock()
	if slept {
		d.resyncAt("sleep", now)
	}
}

func maxQueue(j *job.Job) int {
	if j == nil {
		return 0
	}
	return j.Limit.MaxQueue
}

func (d *Daemon) housekeeping() {
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok {
			continue
		}
		if n, _ := d.Store.ExpireWaiting(name, j.Limit.WaitingTTL.D()); n > 0 {
			d.logf("job %s: %d waiting items expired", name, n)
			d.events.publish("items", name)
		}
		js, err := d.Store.Job(name)
		if err == nil {
			if _, ok := js.Holds["budget"]; ok && !strings.Contains(js.Holds["budget"], store.Today()) {
				d.Store.SetHold(name, "budget", "")
			}
		}
	}
	keep := d.cfg().KeepRuns.D()
	d.Store.PruneEnded(time.Now().Add(-keep))
	d.Store.PruneDeliveries(time.Now().Add(-keep))
	d.probeHarnesses()
	// The run folders are many and the walk reads each one, so it runs beside the main loop:
	// a slow walk must not stop dispatch or the heartbeat. One walk at a time.
	if d.pruning.CompareAndSwap(false, true) {
		go func() {
			defer d.pruning.Store(false)
			d.pruneRunDirs()
		}()
	}
	d.sweepItemFolders()
}

// prunable is a run folder that pruneRunDirs removes.
type prunable struct {
	ID     string
	Dir    string
	Size   int64
	Reason string
}

// runDirsToPrune lists the run folders that left keep. A folder goes when its run has
// ended more than keep before now, by runs.ended. A folder with no run row stays. The
// function changes nothing on disk.
func (d *Daemon) runDirsToPrune(now time.Time, keep time.Duration) []prunable {
	cutoff := now.Add(-keep).Unix()
	var out []prunable
	for _, name := range runFolderNames() {
		r, err := d.Store.RunEnd(name)
		if err != nil {
			if _, seen := d.orphansLogged.LoadOrStore(name, true); !seen {
				d.logf("run folder %s has no run row: kept", name)
			}
			continue
		}
		if r.Status == store.RunRunning || r.Ended == 0 || r.Ended >= cutoff {
			continue
		}
		dir := paths.RunDir(name)
		out = append(out, prunable{ID: name, Dir: dir, Size: dirSize(dir), Reason: "after keep_runs"})
	}
	return out
}

// runFolderNames lists the folders under the runs folder that are real folders (not links)
// with the name of a run ID.
func runFolderNames() []string {
	entries, _ := os.ReadDir(paths.RunsDir())
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || e.Type()&os.ModeSymlink != 0 || !paths.IsRunID(name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// dirSize adds the sizes of the files under dir. It does not follow links.
func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.Type().IsRegular() {
			if info, err := e.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func (d *Daemon) pruneRunDirs() {
	for _, p := range d.runDirsToPrune(time.Now(), d.cfg().KeepRuns.D()) {
		if err := os.RemoveAll(p.Dir); err != nil {
			d.logf("run %s: folder not removed: %v", p.ID, err)
			continue
		}
		removeGuardSock(p.Dir)
		if err := d.Store.DeleteEgress(p.ID); err != nil {
			d.logf("run %s: guard decisions not deleted: %v", p.ID, err)
		}
		d.logf("run %s: folder removed %s (%d bytes)", p.ID, p.Reason, p.Size)
	}
}

// restoreHarnessHolds rebuilds the in-memory harness holds from the store after a start.
// Each job with a harness hold sets the hold of its harness. lastProbe has no entry for
// it, so the first tick probes. The hold never changes a pause that the user set.
func (d *Daemon) restoreHarnessHolds() {
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok {
			continue
		}
		js, err := d.Store.Job(name)
		if err != nil || js.Holds["harness"] == "" {
			continue
		}
		d.mu.Lock()
		d.harnessHold[j.Harness] = js.Holds["harness"]
		d.mu.Unlock()
	}
}

// healthFn runs the health check of a harness. Tests replace it.
var healthFn = func(h harness.Harness, bin string) error {
	return h.Health(context.Background(), bin)
}

// probeHarnesses checks held harnesses every 10 minutes and clears their holds.
var lastProbe = map[string]time.Time{}

func (d *Daemon) probeHarnesses() {
	d.mu.Lock()
	held := map[string]string{}
	for h, r := range d.harnessHold {
		held[h] = r
	}
	d.mu.Unlock()
	for h := range held {
		if time.Since(lastProbe[h]) < 10*time.Minute {
			continue
		}
		lastProbe[h] = time.Now()
		hn, err := harness.Get(h)
		if err != nil {
			continue
		}
		go func(h string, hn harness.Harness) {
			if err := healthFn(hn, d.binary(h)); err != nil {
				d.logf("harness %s still unhealthy: %v", h, err)
				return
			}
			d.ClearHarnessHold(h)
		}(h, hn)
	}
}

// ClearHarnessHold removes a harness hold from the harness and all its jobs.
func (d *Daemon) ClearHarnessHold(h string) {
	d.mu.Lock()
	delete(d.harnessHold, h)
	d.mu.Unlock()
	for _, name := range d.jobNames() {
		if j, ok := d.Job(name); ok && j.Harness == h {
			d.Store.SetHold(name, "harness", "")
		}
	}
	d.logf("harness %s healthy again; holds cleared", h)
	d.events.publish("jobs", "")
	d.notify("cue", "harness "+h+" is healthy again")
}

func (d *Daemon) holdHarness(h, reason string) {
	d.mu.Lock()
	_, already := d.harnessHold[h]
	d.harnessHold[h] = reason
	d.mu.Unlock()
	for _, name := range d.jobNames() {
		if j, ok := d.Job(name); ok && j.Harness == h {
			d.Store.SetHold(name, "harness", reason)
		}
	}
	if !already {
		lastProbe[h] = time.Now()
		d.notify("cue: harness "+h+" unhealthy", reason)
	}
	d.events.publish("jobs", "")
}

// HarnessHolds lists unhealthy harnesses.
func (d *Daemon) HarnessHolds() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]string{}
	for k, v := range d.harnessHold {
		out[k] = v
	}
	return out
}

func (d *Daemon) binary(h string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg().Binary(h)
}

// sendFn sends a desktop notification. Tests replace it.
var sendFn = send

// notify is the one place for an alert. It writes the alert to the log on every call, then
// sends a desktop notification, one per title and body pair per 10 minutes. The log is the
// alert channel of a machine with no desktop.
var notified = map[string]time.Time{}
var notifyMu sync.Mutex

func (d *Daemon) notify(title, body string) {
	d.logf("%s%s: %s", alertPrefix, title, body)
	if os.Getenv("CUE_NO_NOTIFY") != "" {
		return
	}
	notifyMu.Lock()
	k := title + "\x00" + body
	if time.Since(notified[k]) < 10*time.Minute {
		notifyMu.Unlock()
		return
	}
	notified[k] = time.Now()
	notifyMu.Unlock()
	go func() {
		if err := sendFn(title, body); err != nil {
			d.logf("notification failed: %v", err)
		}
	}()
}

// cachedSecret is a value from a secret command with a cache time.
type cachedSecret struct {
	source string
	value  string
	until  time.Time
}

// Secret resolves a secret's value. A command source runs outside any sandbox with the
// daemon's clean environment; its value is reused for the source's cache time.
func (d *Daemon) Secret(name string) (string, error) {
	d.mu.Lock()
	src := d.cfg().Secrets[name]
	d.mu.Unlock()
	desc := src.String()
	if src.Cache > 0 {
		d.secretMu.Lock()
		c, ok := d.secretCache[name]
		d.secretMu.Unlock()
		if ok && c.source == desc && time.Now().Before(c.until) {
			return c.value, nil
		}
	}
	v, err := config.Resolve(name, src, harness.SecretEnv(d.Env))
	if err != nil || src.Cache <= 0 {
		return v, err
	}
	d.secretMu.Lock()
	if d.secretCache == nil {
		d.secretCache = map[string]cachedSecret{}
	}
	// Round(0) drops the monotonic reading, so the expiry is compared on the wall clock. On
	// macOS the monotonic clock stops while the computer sleeps, and a value such as a
	// one-hour token would stay in the cache after it expired.
	d.secretCache[name] = cachedSecret{source: desc, value: v, until: time.Now().Add(time.Duration(src.Cache)).Round(0)}
	d.secretMu.Unlock()
	return v, nil
}

// shimAlive reports whether a run's shim still runs.
func shimAlive(r store.Run) bool { return proc.Alive(r.ShimPID, r.ShimStart) }

// signalShim asks a shim to stop its run.
func signalShim(r store.Run) bool { return proc.Kill(r.ShimPID, r.ShimStart, syscall.SIGTERM) }
