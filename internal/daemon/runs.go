package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// CheckResult is the outcome of one gate check.
type CheckResult struct {
	Input  gate.Input         `json:"input"`
	Output gate.Output        `json:"output"`
	Commit store.CommitResult `json:"commit"`
	Stderr string             `json:"stderr,omitempty"`
	Error  string             `json:"error,omitempty"`
	Prompt string             `json:"prompt,omitempty"`
	Dry    bool               `json:"dry"`
	Known  map[string]string  `json:"known,omitempty"` // source ID to status, for a dry run
}

// isModelGate reports whether a job's gate is a model: then a check holds a slot.
func (d *Daemon) isModelGate(name string) bool {
	j, ok := d.Job(name)
	return ok && j.Gate != nil && j.Gate.Model != ""
}

// check runs a job's gate once, now; you asked for it, so it never waits for a slot.
// A dry check stores no items and no cursor. The new items of a check that is not dry
// get the manual mark.
func (d *Daemon) check(name, kind string, dry bool, manual int) CheckResult {
	model := d.isModelGate(name)
	if model {
		d.mu.Lock()
		d.modelGates++
		d.mu.Unlock()
	}
	return d.runCheck(name, kind, dry, model, manual)
}

// startGate starts a model gate check in the background, holding a slot for it.
// The caller holds slotMu.
func (d *Daemon) startGate(name, kind string) bool {
	d.mu.Lock()
	if d.gating[name] {
		d.mu.Unlock()
		return false
	}
	d.gating[name] = true
	d.modelGates++
	d.mu.Unlock()
	if d.takeResync(name) && kind == "interval" {
		kind = "resync"
	}
	if j, ok := d.Job(name); ok && j.Scheduled() {
		now := time.Now()
		d.Store.SetNextCheck(name, d.nextCheck(j, now).Unix(), now.Unix())
	}
	go d.runCheck(name, kind, false, true, store.ManualNone)
	return true
}

// runCheck runs a job's gate once. model says that the check holds a model gate slot,
// which it gives back when it ends.
func (d *Daemon) runCheck(name, kind string, dry, model bool, manual int) CheckResult {
	defer func() {
		d.mu.Lock()
		if model {
			d.modelGates--
		}
		if !dry {
			delete(d.gating, name)
		}
		d.mu.Unlock()
		d.poke()
	}()
	res := CheckResult{Dry: dry}
	j, ok := d.Job(name)
	if !ok {
		res.Error = "job " + name + " is not loaded"
		return res
	}
	// The start time uses the store's clock; the duration uses the process clock.
	started, began := store.Now(), time.Now()
	open, _ := d.Store.OpenSources(name)
	cursor, version := d.Store.Cursor(name)
	// A check takes every webhook delivery that waits for the gate, so deliveries that
	// arrive while a check runs go to the next one together.
	claim := d.Store.ClaimDeliveries
	if dry {
		claim = d.Store.PeekDeliveries
	}
	claimed, _ := claim(name)
	var hookIDs []int64
	var events []gate.Event
	for _, dl := range claimed {
		hookIDs = append(hookIDs, dl.ID)
		events = append(events, gate.Event{Delivery: dl.Delivery, Event: dl.Event, Repo: dl.Repo, At: time.Unix(dl.At, 0), Payload: dl.Body})
	}
	if len(events) > 0 {
		kind = "webhook"
	}
	// logCheck writes the check's row with its trigger kind, start time, and duration.
	// changeAt is 0 for a check that starts no run and for a dry check.
	logCheck := func(c store.GateCheck, startsRun bool) {
		c.Trigger = kind
		c.StartedAt = started.Unix()
		c.DurationMS = time.Since(began).Milliseconds()
		if len(events) > 0 {
			c.Announced = 1
		}
		if startsRun && !dry {
			if len(claimed) > 0 {
				c.ChangeAt = claimed[0].At
				for _, dl := range claimed {
					c.ChangeAt = min(c.ChangeAt, dl.At)
				}
			} else {
				c.ChangeAt = d.Store.LastCheckStart(name)
			}
		}
		d.Store.LogCheck(c)
	}
	finishHooks := func(status, detail string) {
		if !dry && len(hookIDs) > 0 {
			d.Store.FinishDeliveries(hookIDs, status, detail)
			d.events.publish("checks", name)
		}
	}
	in := gate.Input{Version: 1, Job: name, Vars: j.Vars, Cursor: cursor, Open: open, Trigger: gate.Trigger{Kind: kind, At: time.Now(), Events: events}}
	var v2 *check2State
	if j.Gate.ProtocolVersion() == 2 {
		v2 = &check2State{dry: dry}
		in.Version = 2
	}
	res.Input = in
	if p, err := j.Prompt(nil); err == nil {
		res.Prompt = p
	}
	var out gate.Output
	var stderr string
	var err error
	if v2 != nil {
		out, stderr, err = d.check2(j, in.Trigger, v2)
		res.Input.Cursor = v2.cursor
	} else {
		out, stderr, err = gate.Run(context.Background(), j, in, d.Env, d.binary("claude-code"))
	}
	res.Output, res.Stderr = out, stderr
	d.Store.AddCost(name, out.Cost)
	if err != nil {
		res.Error = err.Error()
		finishHooks(store.DeliveryFailed, "the gate failed: "+err.Error())
		logCheck(store.GateCheck{Job: name, Result: "failed", Error: err.Error() + tailNote(stderr), Cost: out.Cost, Dry: dry}, false)
		if !dry {
			js, _ := d.Store.Job(name)
			n := js.FailedChecks + 1
			d.Store.SetJobCounters(name, js.FailedRuns, n)
			if n >= 5 {
				d.Store.SetCondition(name, "failing", fmt.Sprintf("%d failed gate checks in a row: %s", n, err.Error()))
				backoff := time.Duration(min(30, 1<<min(n-5, 5))) * time.Minute
				d.Store.SetNextCheck(name, time.Now().Add(backoff).Unix(), time.Now().Unix())
				d.notify("cue: "+name+" gate failing", err.Error())
			}
		}
		d.events.publish("checks", name)
		return res
	}
	if dry {
		res.Known = map[string]string{}
		for _, it := range out.Items {
			if existing, err := d.Store.ItemBySource(name, it.ID); err == nil {
				res.Known[it.ID] = existing.Status
			}
		}
		logCheck(store.GateCheck{Job: name, Result: "dry", Summary: summarize(out, store.CommitResult{}), Cost: out.Cost, Dry: true}, false)
		return res
	}
	items := out.Items
	if manual > store.ManualNone {
		items = append([]store.GateItem(nil), out.Items...)
		for i := range items {
			items[i].Manual = manual
		}
	}
	var c store.CommitResult
	if v2 != nil {
		c, err = d.Store.CommitGate2(name, v2.version, v2.opts, items, out.Gone, j.KeyFor(nil), j.Limit.MaxQueue)
	} else {
		c, err = d.Store.CommitGateQueue(name, version, out.Cursor, items, out.Gone, j.KeyFor(nil), j.Limit.MaxQueue)
	}
	res.Commit = c
	if err != nil {
		res.Error = err.Error()
		finishHooks(store.DeliveryFailed, "the gate's items were not stored: "+err.Error())
		logCheck(store.GateCheck{Job: name, Result: "failed", Error: err.Error(), Cost: out.Cost}, false)
		return res
	}
	js, _ := d.Store.Job(name)
	d.Store.SetJobCounters(name, js.FailedRuns, 0)
	d.Store.SetCondition(name, "failing", "")
	result := "quiet"
	if c.New+c.Reopened > 0 {
		result = "items"
	}
	logCheck(store.GateCheck{Job: name, Result: result, Summary: summarize(out, c), Cost: out.Cost, Waiting: out.Waiting, WaitingSet: out.WaitingSet}, result == "items")
	finishHooks(store.DeliveryAccepted, "gate: "+summarize(out, c))
	if c.Gone > 0 {
		d.refreshInputs(name)
	}
	d.events.publish("checks", name)
	d.events.publish("items", name)
	return res
}

func tailNote(stderr string) string {
	if strings.TrimSpace(stderr) == "" {
		return ""
	}
	return "\n" + stderr
}

func summarize(o gate.Output, c store.CommitResult) string {
	parts := []string{}
	if c.New > 0 {
		parts = append(parts, fmt.Sprintf("%d new", c.New))
	}
	if c.Reopened > 0 {
		parts = append(parts, fmt.Sprintf("%d reopened", c.Reopened))
	}
	if c.Ignored > 0 {
		parts = append(parts, fmt.Sprintf("%d known", c.Ignored))
	}
	if c.Gone > 0 {
		parts = append(parts, fmt.Sprintf("%d gone", c.Gone))
	}
	if c.Deferred > 0 {
		parts = append(parts, fmt.Sprintf("%d deferred: queue full, cursor kept", c.Deferred))
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%d items", len(o.Items)))
	}
	// The gate's own summary already says what it found; the counts add only what it
	// cannot know: which items cue had seen before.
	if o.Summary != "" {
		var extra []string
		for _, p := range parts {
			if !strings.HasSuffix(p, " new") && !strings.HasSuffix(p, " items") {
				extra = append(extra, p)
			}
		}
		if len(extra) > 0 {
			return o.Summary + " · " + strings.Join(extra, ", ")
		}
		return o.Summary
	}
	return strings.Join(parts, ", ")
}

// refreshInputs rewrites input.json of a job's running runs, so skills see gone items.
func (d *Daemon) refreshInputs(name string) {
	runs, _ := d.Store.Runs(name, []string{store.RunRunning}, 100)
	for _, r := range runs {
		items, _ := d.Store.RunItems(r.ID)
		d.writeInput(r, items, "")
	}
}

func (d *Daemon) writeInput(r store.Run, items []store.Item, message string) error {
	in := protocol.Input{Version: 1, Run: r.ID, Job: r.Job, Message: message}
	for _, it := range items {
		in.Items = append(in.Items, inputItem(it, d.itemTypes(it.Job)))
	}
	return protocol.WriteJSON(protocol.InputFile(paths.RunDir(r.ID)), in, 0o600)
}

// hasContext reports whether an item of the run has a field that its gate marked as context.
func hasContext(items []store.Item, d *Daemon) bool {
	for _, it := range items {
		if len(inputItem(it, d.itemTypes(it.Job)).Context) > 0 {
			return true
		}
	}
	return false
}

func inputItem(it store.Item, t *gate.Types) protocol.InputItem {
	in := protocol.InputItem{Ref: "item:" + it.ID, ID: it.ID, Source: it.SourceID, Title: it.Title, Data: it.Data,
		Attempt: it.Attempts + 1, PriorStatus: it.PriorStatus, Answer: it.Answer, Gone: it.Gone, Types: it.Types}
	if len(it.Prepared) > 0 {
		in.Prepared = it.Prepared
	}
	if it.Hooks != 0 {
		in.Dir = paths.ItemDir(it.Job, it.ID, it.Gen)
		if t != nil && t.Prepared != nil && len(it.Prepared) > 0 {
			for field, rel := range t.Prepared.Files(it.Prepared) {
				if in.Files == nil {
					in.Files = map[string]string{}
				}
				in.Files[field] = filepath.Join(in.Dir, rel)
			}
			in.Context = t.Prepared.ContextFiles(it.Prepared)
		}
	}
	return in
}

// itemTypes returns the types of a job's protocol 2 gate, as the last check or hook read
// them, or nil.
func (d *Daemon) itemTypes(name string) *gate.Types {
	j, ok := d.Job(name)
	if !ok || j.Gate.ProtocolVersion() != 2 {
		return nil
	}
	return gate.CachedTypes(name)
}

// dispatch starts the queue entries that have a slot: queued replies, runs, and model
// gate checks. See plan for the order.
func (d *Daemon) dispatch() {
	d.mu.Lock()
	stopping := d.stopping
	d.mu.Unlock()
	if stopping {
		return
	}
	for _, name := range d.jobNames() {
		if j, ok := d.Job(name); ok {
			d.checkBudget(name, j)
		}
	}
	d.slotMu.Lock()
	defer d.slotMu.Unlock()
	started := false
	for _, e := range plan(d.snapshot(time.Now())) {
		if !e.Start {
			continue
		}
		switch e.Kind {
		case QReply:
			d.startQueuedReply(e.Run)
		case QGate:
			d.startGate(e.Job, "interval")
		default:
			j, ok := d.Job(e.Job)
			if !ok {
				continue
			}
			if _, err := d.launch(j, e.Key, harness.ModeRun, nil, ""); err != nil && !errors.Is(err, store.ErrKeyBusy) {
				d.logf("job %s: launch: %v", e.Job, err)
			}
		}
		started = true
	}
	if started {
		d.events.publish("queue", "")
	}
}

// startQueuedReply starts a queued reply. A failed one stays as an inbox row. The
// caller holds slotMu.
func (d *Daemon) startQueuedReply(run string) {
	pending, _ := d.Store.PendingReplies()
	for _, p := range pending {
		if p.Run != run {
			continue
		}
		_, err := d.reply(p.Run, p.Answers, p.Message, false, true)
		switch {
		case errors.Is(err, store.ErrKeyBusy):
		case err != nil:
			d.logf("queued reply on %s: %v", p.Run, err)
			d.Store.FailPendingReply(p.Run, err.Error())
			d.notify("cue: a queued reply failed", "run "+p.Run+": "+err.Error())
		default:
			d.Store.DeletePendingReply(p.Run)
		}
		return
	}
}

// slotFree reports whether a slot is free for work that you start. The caller holds slotMu.
func (d *Daemon) slotFree() (bool, string) {
	d.mu.Lock()
	maxRuns, gates := d.cfg().MaxRuns, d.modelGates
	d.mu.Unlock()
	n := d.Store.RunningCount("") + gates
	return n < maxRuns, fmt.Sprintf("%d/%d running", n, maxRuns)
}

var versionCache = struct {
	sync.Mutex
	m map[string]string
	t map[string]time.Time
}{m: map[string]string{}, t: map[string]time.Time{}}

func (d *Daemon) harnessVersion(h harness.Harness, bin string) string {
	versionCache.Lock()
	defer versionCache.Unlock()
	k := h.Name() + bin
	if time.Since(versionCache.t[k]) < 10*time.Minute {
		return versionCache.m[k]
	}
	v := h.Version(bin)
	versionCache.m[k], versionCache.t[k] = v, time.Now()
	return v
}

// withPluginReads returns the job with each plugin folder added to policy.read, so that a
// run can read the files of its skills. It returns j itself when there are no plugins.
func withPluginReads(j *job.Job, plugins []job.Plugin) *job.Job {
	if len(plugins) == 0 {
		return j
	}
	c := *j
	c.Policy.Read = append([]string{}, j.Policy.Read...)
	for _, p := range plugins {
		c.Policy.Read = append(c.Policy.Read, filepath.Join(p.Path, "**"))
	}
	return &c
}

// runVersion is the harness version of a run, followed by its plugins:
// "2.1.323 (Claude Code) · dev@acmecorp-internal 1.0.24 (installed)".
func runVersion(harnessVersion string, plugins []job.Plugin) string {
	var parts []string
	if harnessVersion != "" {
		parts = append(parts, harnessVersion)
	}
	for _, p := range plugins {
		parts = append(parts, p.String())
	}
	return strings.Join(parts, " · ")
}

// launch creates a run for ready items of a key and starts its shim. For a reply,
// parent is the run it continues and answers map item IDs to answers.
func (d *Daemon) launch(j *job.Job, key string, mode harness.Mode, parent *store.Run, message string, answers ...map[string]string) (string, error) {
	h, err := harness.Get(j.Harness)
	if err != nil {
		return "", err
	}
	bin := d.binary(j.Harness)
	if want := d.pinnedVersion(j.Harness); want != "" && h.Name() == "claude-code" {
		if got := d.harnessVersion(h, bin); got != "" && !strings.Contains(got, want) {
			d.holdHarness(j.Harness, fmt.Sprintf("pinned version %s, found %s", want, got))
			return "", fmt.Errorf("harness version mismatch")
		}
	}
	id := store.NewID("r")
	var itemIDs []string
	var params map[string]string
	kind := store.KindRun
	session := ""
	parentID := ""
	if parent != nil {
		kind, session, parentID = store.KindReply, parent.Session, parent.ID
	}
	err = d.Store.Tx(func(tx *sql.Tx) error {
		if err := store.InsertRun(tx, store.Run{ID: id, Job: j.Name, Key: key, Kind: kind, Parent: parentID, Session: session}); err != nil {
			return err
		}
		if mode == harness.ModeReply {
			if len(answers) > 0 && len(answers[0]) > 0 {
				if err := store.AnswerItems(tx, answers[0], id); err != nil {
					return err
				}
			}
			return nil
		}
		max := j.Limit.MaxItems
		if len(j.Params) > 0 {
			max = 1
		}
		ids, err := store.ClaimItems(tx, j.Name, key, id, max)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return errNoItems
		}
		itemIDs = ids
		return nil
	})
	if errors.Is(err, errNoItems) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_ = itemIDs
	items, _ := d.Store.RunItems(id)
	if len(j.Params) > 0 && len(items) > 0 {
		var data struct {
			Params map[string]string `json:"params"`
		}
		json.Unmarshal(items[0].Data, &data)
		params = data.Params
	}
	r, _ := d.Store.Run(id)
	fail := func(e error) (string, error) {
		d.Store.Tx(func(tx *sql.Tx) error {
			store.EndRun(tx, id, store.RunCanceled, "harness", e.Error())
			return store.EndRunItems(tx, id, store.EndHarness, limits(j))
		})
		return id, e
	}
	runDir := paths.RunDir(id)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return fail(err)
	}
	if t := harness.RunTemp(runDir); t != "" {
		if err := os.MkdirAll(t, 0o700); err != nil {
			return fail(err)
		}
	}
	if err := d.writeInput(r, items, message); err != nil {
		return fail(err)
	}
	prompt := ""
	if mode == harness.ModeRun {
		prompt, err = j.Prompt(params)
		if err != nil {
			return fail(err)
		}
		d.Store.Tx(func(tx *sql.Tx) error { return store.SetRunField(tx, id, "prompt", prompt) })
	}
	refAnswers := map[string]string{}
	if len(answers) > 0 {
		for itemID, a := range answers[0] {
			refAnswers["item:"+itemID] = a
		}
	}
	itemDirs := runItemDirs(j, items)
	fields := ""
	if t := d.itemTypes(j.Name); t != nil {
		fields = gate.FieldTable(t)
	}
	plugins, err := j.ResolvePlugins(envGet(d.Env, "HOME"))
	if err != nil {
		return fail(err)
	}
	j = withPluginReads(j, plugins)
	gateFiles := d.gateFiles(j)
	l, err := h.Build(harness.Request{Job: j, RunID: id, Plugins: plugins, RunDir: runDir, Mode: mode, Prompt: prompt, Session: session,
		Answers: refAnswers, Message: message, CueBin: d.CueBin, BaseEnv: d.Env, Binary: bin, MaxCost: j.Limit.MaxCost,
		ItemDirs: itemDirs, ItemFields: fields, Context: hasContext(items, d), GateFiles: gateFiles})
	if err != nil {
		return fail(err)
	}
	spec := protocol.Spec{Version: 1, RunID: id, Job: j.Name, Kind: kind, Harness: j.Harness, Argv: l.Argv, Env: l.Env, Dir: l.Dir,
		TimeoutSec: int(j.Limit.Timeout.D().Seconds()), ProbeRequired: l.ProbeRequired, ProbeTimeoutSec: 30, Guard: l.Guard,
		Policy: j.Policy, CueBin: d.CueBin, CueHome: paths.Root(), CueConfig: paths.ConfigDir(), ItemDirs: itemDirs,
		GateFiles: gateFiles, ContextStdin: l.ContextStdin, MaxAttempts: j.Limit.MaxAttempts, MaxRequeues: j.Limit.MaxRequeues, Unreported: j.Limit.Unreported}
	for _, it := range items {
		spec.Items = append(spec.Items, inputItem(it, d.itemTypes(it.Job)))
	}
	if err := protocol.WriteJSON(protocol.SpecFile(runDir), spec, 0o600); err != nil {
		return fail(err)
	}
	cmd := exec.Command(d.CueBin, "shim", runDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(harness.CleanEnv(d.Env), "CUE_HOME="+paths.Root(), "CUE_CONFIG="+paths.ConfigDir())
	devnull, _ := os.Open(os.DevNull)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, nil, nil
	if err := cmd.Start(); err != nil {
		return fail(fmt.Errorf("start shim: %w", err))
	}
	pid := cmd.Process.Pid
	start := proc.StartTime(pid)
	go cmd.Wait()
	d.Store.SetShim(id, pid, start, runVersion(d.harnessVersion(h, bin), plugins))
	d.logf("run %s: job %s, key %s, %d items, shim %d", id, j.Name, key, len(items), pid)
	d.events.publish("runs", j.Name)
	go d.watch(id)
	return id, nil
}

var errNoItems = errors.New("no ready items")

func (d *Daemon) pinnedVersion(h string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg().Harnesses[h].Version
}

func limits(j *job.Job) store.Limits {
	return store.Limits{MaxAttempts: j.Limit.MaxAttempts, MaxRequeues: j.Limit.MaxRequeues, Unreported: j.Limit.Unreported}
}

// runLimits returns the retry limits of a run. The run's spec file holds the limits of the
// job when the run started, so an edit of the job or its lifecycle does not change them. A
// run that started before the spec held them uses the live job, and with no job the fixed
// values.
func runLimits(r store.Run, j *job.Job) store.Limits {
	var s protocol.Spec
	if err := protocol.ReadJSON(protocol.SpecFile(paths.RunDir(r.ID)), &s); err == nil && s.MaxAttempts != 0 {
		return store.Limits{MaxAttempts: s.MaxAttempts, MaxRequeues: s.MaxRequeues, Unreported: s.Unreported}
	}
	if j != nil {
		return limits(j)
	}
	return store.Limits{MaxAttempts: 3, MaxRequeues: 5, Unreported: "ready"}
}

// runHarness returns the harness of a run: the one in its spec file, so that an edit or a
// delete of the job does not change how the run ends. A run with no harness in its spec
// uses the live job's harness, and with no job, claude-code.
func (d *Daemon) runHarness(r store.Run) string {
	var s protocol.Spec
	if err := protocol.ReadJSON(protocol.SpecFile(paths.RunDir(r.ID)), &s); err == nil && s.Harness != "" {
		return s.Harness
	}
	if j, ok := d.Job(r.Job); ok {
		return j.Harness
	}
	return "claude-code"
}

// watch follows one run's journal until its shim writes the exit record or dies.
func (d *Daemon) watch(id string) {
	d.mu.Lock()
	if d.watching[id] {
		d.mu.Unlock()
		return
	}
	d.watching[id] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.watching, id)
		d.mu.Unlock()
	}()
	dir := paths.RunDir(id)
	var result, exit *protocol.Entry
	for {
		d.mu.Lock()
		stopping := d.stopping
		d.mu.Unlock()
		if stopping {
			return
		}
		r, err := d.Store.Run(id)
		if errors.Is(err, sql.ErrNoRows) {
			return
		}
		if err != nil {
			d.logf("run %s: read: %v", id, err)
			time.Sleep(2 * time.Second)
			continue
		}
		if r.Status != store.RunRunning {
			return
		}
		alive := shimAlive(r)
		entries, err := protocol.ReadJournal(dir, r.JournalSeq)
		if err != nil {
			d.logf("run %s: journal: %v", id, err)
		}
		applied := true
		for i := range entries {
			e := entries[i]
			// Entries apply in order; a failed one is retried before any later one.
			if err := d.apply(r, e); err != nil {
				d.logf("run %s: apply %d: %v (retrying)", id, e.Seq, err)
				applied = false
				break
			}
			if e.Type == protocol.EResult {
				result = &e
			}
			if e.Type == protocol.EExit {
				exit = &e
			}
		}
		if !applied {
			time.Sleep(time.Second)
			continue
		}
		if exit != nil {
			if result == nil {
				result = lastResult(dir)
			}
			if err := d.finish(r, *exit, result); err != nil {
				d.logf("run %s: end: %v (retrying)", id, err)
				time.Sleep(2 * time.Second)
				continue
			}
			return
		}
		if !alive && len(entries) == 0 {
			grace := 10 * time.Second
			if r.Kind == store.KindAttach {
				grace = 30 * time.Second
			}
			if r.ShimPID == 0 && time.Since(time.Unix(r.Started, 0)) < grace {
				time.Sleep(300 * time.Millisecond)
				continue
			}
			if err := d.shimLost(r); err != nil {
				d.logf("run %s: end: %v (retrying)", id, err)
				time.Sleep(2 * time.Second)
				continue
			}
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func lastResult(dir string) *protocol.Entry {
	all, _ := protocol.ReadJournal(dir, 0)
	var res *protocol.Entry
	for i := range all {
		if all[i].Type == protocol.EResult {
			res = &all[i]
		}
	}
	return res
}

// apply stores one journal entry and the new sequence number in one transaction.
func (d *Daemon) apply(r store.Run, e protocol.Entry) error {
	j, _ := d.Job(r.Job)
	lim := runLimits(r, j)
	var notify string
	overCap := false
	err := d.Store.Tx(func(tx *sql.Tx) error {
		var cur int64
		tx.QueryRow(`SELECT journal_seq FROM runs WHERE id=?`, r.ID).Scan(&cur)
		if e.Seq <= cur {
			return nil
		}
		switch e.Type {
		case protocol.EReport:
			if e.Verb == "progress" {
				// The shim writes the last entry under its cap with no text.
				if e.Text == "" {
					overCap = true
					break
				}
				if err := store.AddProgress(tx, r.ID, e.Item, e.Text, e.Step); err != nil {
					d.logf("run %s: report progress %s: %v", r.ID, e.Item, err)
				}
				break
			}
			if e.Verb == "summary" {
				if err := store.SetRunField(tx, r.ID, "summary", store.Clean(e.Text)); err != nil {
					return err
				}
				break
			}
			if err := store.ReportItem(tx, r.ID, e.Item, e.Verb, e.Text, lim); err != nil {
				d.logf("run %s: report %s %s: %v", r.ID, e.Verb, e.Item, err)
			}
			if e.Verb == "needs-input" {
				notify = "needs-input"
			}
		case protocol.EGuard:
			dec := e.Decision
			if e.Verb == "egress" && dec == "allow" {
				dec = "allow-egress"
			}
			if err := store.LogEgress(tx, store.Egress{Run: r.ID, Item: e.Item, Agent: e.Agent, At: e.At, Tool: e.Tool,
				Input: e.Input, Decision: dec, Rule: e.Rule, Reason: e.Reason}); err != nil {
				return err
			}
		case protocol.EGrant:
			store.LogEgress(tx, store.Egress{Run: r.ID, At: e.At, Tool: "cue exec", Input: e.Rule, Decision: "grant", Rule: e.Text})
		case protocol.EContext:
			// One line for each file. It holds the size and the hash, never the text.
			d.logf("run %s: context %s %s: %s, %d bytes, sha256 %s %s", r.ID, e.Item, e.Field, e.State, e.Bytes, e.SHA256, e.Reason)
		case protocol.EProbe:
			store.SetRunField(tx, r.ID, "probe", 1)
		case protocol.EStart, protocol.EProcs:
			for _, p := range e.Procs {
				store.UpsertProcess(tx, store.Process{Run: r.ID, PID: p.PID, Start: p.Start, Cmd: p.Cmd})
			}
		case protocol.ESession:
			if r.Session == "" || r.Kind == store.KindRun {
				store.SetRunField(tx, r.ID, "session", e.Session)
			}
		case protocol.EResult:
			if e.Session != "" {
				store.SetRunField(tx, r.ID, "session", e.Session)
			}
		case protocol.ELeaked:
			store.SetRunField(tx, r.ID, "leaked", 1)
			notify = "leaked"
		}
		return store.SetRunField(tx, r.ID, "journal_seq", e.Seq)
	})
	if err == nil {
		if overCap {
			d.logf("run %s: dropped: over %d progress reports in this run", r.ID, protocol.MaxProgress)
			d.Store.LogCheck(store.GateCheck{Job: r.Job, Result: "dropped", Summary: fmt.Sprintf("over %d progress reports in this run", protocol.MaxProgress),
				Hook: "progress", Item: e.Item})
		}
		d.events.publish("run", r.ID)
		switch notify {
		case "needs-input":
			d.notify("cue: "+r.Job+" needs you", "run "+r.ID+" asked a question")
		case "leaked":
			d.notify("cue: run "+r.ID+" leaked a process", "the key stays held for 10 minutes")
		}
	}
	return err
}

// finish ends a run by its exit record.
func (d *Daemon) finish(r store.Run, exit protocol.Entry, result *protocol.Entry) error {
	h, err := harness.Get(d.runHarness(r))
	if err != nil {
		h = harness.Exec{}
	}
	o := h.Classify(exit, result)
	if r.Kind == store.KindAttach {
		o.Status, o.Class = store.RunDone, "item"
	}
	itemOutcome := store.EndDone
	switch {
	case o.Status == store.RunDone:
		itemOutcome = store.EndDone
	case o.Status == store.RunFailed:
		itemOutcome = store.EndFailed
	case o.Class == "harness":
		itemOutcome = store.EndHarness
	default:
		itemOutcome = store.EndCanceled
	}
	if exit.Leaked {
		o.Reason = strings.TrimSpace(o.Reason + " (a process outlived the run)")
	}
	return d.endRun(r, o, itemOutcome)
}

// shimLost ends a run whose shim died without an exit record.
func (d *Daemon) shimLost(r store.Run) error {
	procs, _ := d.Store.Processes(r.ID)
	killed := 0
	for _, p := range procs {
		if proc.Kill(p.PID, p.Start, syscall.SIGKILL) {
			killed++
		}
	}
	d.logf("run %s: shim lost; killed %d processes", r.ID, killed)
	return d.endRun(r, harness.Outcome{Status: store.RunCanceled, Class: "lost", Reason: "shim_lost"}, store.EndLost)
}

// endRun ends a run, moves its items, and updates job counters and holds.
func (d *Daemon) endRun(r store.Run, o harness.Outcome, itemOutcome string) error {
	j, _ := d.Job(r.Job)
	lim := runLimits(r, j)
	if r.Kind == store.KindAttach {
		itemOutcome = store.EndCanceled
	}
	// A resumed session reports the cost of the whole session; an attach reports none.
	// Both cost what their own tokens cost.
	u := readUsage(r, time.Now())
	if (r.Parent != "" || r.Kind == store.KindAttach) && u.Source != "none" {
		o.Cost = u.Cost
	}
	err := d.Store.Tx(func(tx *sql.Tx) error {
		status := o.Status
		if status == "" {
			status = store.RunCanceled
		}
		if err := store.EndRun(tx, r.ID, status, o.Class, o.Reason); err != nil {
			return err
		}
		if o.Cost > 0 {
			store.SetRunField(tx, r.ID, "cost", o.Cost)
		}
		if o.Session != "" {
			store.SetRunField(tx, r.ID, "session", o.Session)
		}
		// The usage record and the daily cost commit with the run's end, so the ended hook
		// of its items never sees a run without them.
		if err := store.InsertUsage(tx, r.ID, u); err != nil {
			return err
		}
		if err := store.AddJobCost(tx, r.Job, o.Cost); err != nil {
			return err
		}
		if r.Kind == store.KindAttach {
			return nil
		}
		return store.EndRunItems(tx, r.ID, itemOutcome, lim)
	})
	if err != nil {
		return err
	}
	source := u.Source
	if source == "" {
		source = "none"
	}
	d.logf("run %s ended: %s (%s) %s · $%.2f (%s)", r.ID, o.Status, o.Class, o.Reason, o.Cost, source)
	js, err := d.Store.Job(r.Job)
	if err == nil && r.Kind != store.KindAttach {
		switch {
		case o.Status == store.RunDone:
			d.Store.SetJobCounters(r.Job, 0, js.FailedChecks)
			d.Store.SetHold(r.Job, "failures", "")
		case o.Status == store.RunFailed:
			n := js.FailedRuns + 1
			d.Store.SetJobCounters(r.Job, n, js.FailedChecks)
			if n >= 3 {
				d.Store.SetHold(r.Job, "failures", fmt.Sprintf("%d failed runs in a row; last: %s", n, o.Reason))
				d.notify("cue: "+r.Job+" held", fmt.Sprintf("%d failed runs in a row", n))
			}
		case o.Class == "job":
			d.Store.SetHold(r.Job, "failures", o.Reason)
			d.notify("cue: "+r.Job+" held", o.Reason)
		case o.Class == "harness" && j != nil:
			d.holdHarness(j.Harness, o.Reason)
		}
	}
	d.checkBudget(r.Job, j)
	nr, _ := d.Store.Run(r.ID)
	if nr.NeedsYou {
		d.notify("cue: "+r.Job+" needs you", "run "+r.ID+" has waiting items")
	}
	d.events.publish("runs", r.Job)
	d.events.publish("items", r.Job)
	d.poke()
	return nil
}

// recover follows every run that was active when the daemon stopped.
func (d *Daemon) recover() {
	runs, _ := d.Store.ActiveRuns()
	for _, r := range runs {
		if shimAlive(r) {
			d.logf("run %s: shim %d alive; re-adopted", r.ID, r.ShimPID)
		}
		go d.watch(r.ID)
	}
}

// gateFiles returns the gate files of every loaded job and of the run's own job, and what
// they load (gate.ProtectedFiles), sorted. A run never writes them.
func (d *Daemon) gateFiles(own *job.Job) []string {
	d.mu.Lock()
	jobs := []*job.Job{own}
	for _, j := range d.jobs {
		jobs = append(jobs, j)
	}
	d.mu.Unlock()
	var out []string
	for _, j := range jobs {
		for _, f := range gate.ProtectedFiles(j) {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	slices.Sort(out)
	return out
}

// runItemDirs returns the folders of a run's items that have them (a gate with item
// hooks), and makes sure that each has its out folder.
func runItemDirs(j *job.Job, items []store.Item) []string {
	if j.Gate.ProtocolVersion() != 2 {
		return nil
	}
	var out []string
	for _, it := range items {
		if it.Hooks == 0 {
			continue
		}
		dir := paths.ItemDir(j.Name, it.ID, it.Gen)
		os.MkdirAll(paths.ItemOut(dir), 0o700)
		out = append(out, dir)
	}
	return out
}
