package daemon

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// RunNow starts work for a job now. A manual job makes one item from its params. A
// scheduled job runs its gate now, or skips it and makes one item.
func (d *Daemon) RunNow(name string, params map[string]string, skipGate, force, once bool) (map[string]any, error) {
	j, ok := d.Job(name)
	if !ok {
		return nil, fmt.Errorf("job %s is not loaded", name)
	}
	js, err := d.Store.Job(name)
	if err != nil {
		return nil, err
	}
	if _, h := js.Holds["harness"]; h {
		return nil, fmt.Errorf("job %s has a harness hold: %s", name, js.Holds["harness"])
	}
	if _, h := js.Holds["budget"]; h {
		return nil, fmt.Errorf("job %s has a budget hold: %s", name, js.Holds["budget"])
	}
	if why := js.Conditions["lifecycle"]; why != "" {
		return nil, fmt.Errorf("job %s is stopped by its lifecycle: %s", name, why)
	}
	if js.Paused && !once {
		return nil, fmt.Errorf("job %s is paused; run it once anyway with --once, or resume it", name)
	}
	// A manual run goes before gate items and ignores the failures hold; on a paused
	// job it also ignores the pause, for this run only.
	manual := store.ManualRun
	if js.Paused {
		manual = store.ManualOnce
	}
	if len(j.Params) > 0 {
		if err := j.CheckParams(params); err != nil {
			return nil, err
		}
		src, err := renderItemID(j.ItemID, j.Vars, params)
		if err != nil {
			return nil, err
		}
		key := j.KeyFor(params)
		if existing, err := d.Store.ItemBySource(name, src); err == nil {
			if !store.Terminal(existing.Status) && existing.Status != store.Unsure && existing.Status != store.Stuck {
				return nil, fmt.Errorf("item %s is already %s (item:%s)", src, existing.Status, existing.ID)
			}
			if !force {
				return map[string]any{"already": existing.Status, "item": existing.ID, "source": src,
					"message": fmt.Sprintf("%s is already %s; run it again with --force", src, existing.Status)}, nil
			}
			if err := d.Store.RetryItem(existing.ID, true); err != nil {
				return nil, err
			}
			d.Store.SetItemManual(existing.ID, manual)
		} else {
			data, _ := json.Marshal(map[string]any{"params": params})
			_, v := d.Store.Cursor(name)
			cur, _ := d.Store.Cursor(name)
			if _, err := d.Store.CommitGateQueueRevisions(name, v, cur, []store.GateItem{{ID: src, Title: src, Key: key, Data: data, Manual: manual}}, nil, key, 0, j.Limit.Revisions()); err != nil {
				return nil, err
			}
		}
		it, _ := d.Store.ItemBySource(name, src)
		return d.startManual(it.ID), nil
	}
	if skipGate || j.Gate == nil {
		src := fmt.Sprintf("manual:%d", time.Now().Unix())
		_, v := d.Store.Cursor(name)
		cur, _ := d.Store.Cursor(name)
		key := j.KeyFor(nil)
		if _, err := d.Store.CommitGateQueueRevisions(name, v, cur, []store.GateItem{{ID: src, Title: "manual run", Key: key, Manual: manual}}, nil, key, 0, j.Limit.Revisions()); err != nil {
			return nil, err
		}
		it, _ := d.Store.ItemBySource(name, src)
		return d.startManual(it.ID), nil
	}
	d.mu.Lock()
	if d.gating[name] {
		d.mu.Unlock()
		return nil, fmt.Errorf("a gate check of %s is already running", name)
	}
	d.gating[name] = true
	d.mu.Unlock()
	res := d.check(name, "manual", false, manual)
	if res.Error != "" {
		return map[string]any{"check": res}, errors.New(res.Error)
	}
	d.dispatch()
	out := map[string]any{"check": res}
	if q := d.Queue(name); len(q.Entries) > 0 {
		out["queued"] = q.Entries
	}
	return out, nil
}

// startManual starts the run of a manual item when the queue gives it a slot, and
// otherwise says where it waits and why.
func (d *Daemon) startManual(itemID string) map[string]any {
	d.dispatch()
	it, err := d.Store.Item(itemID)
	if err != nil {
		return map[string]any{"item": itemID, "message": "item:" + itemID + ": " + err.Error()}
	}
	if it.Status != store.Ready && it.RunID != "" {
		return map[string]any{"item": it.ID, "run": it.RunID}
	}
	why, pos := "it waits for its backoff", 0
	for _, e := range d.Queue(it.Job).Entries {
		if e.Kind != QReply && e.Kind != QGate && e.Key == it.Key {
			why, pos = e.Why, e.Pos
			break
		}
	}
	msg := fmt.Sprintf("item:%s is queued: %s", it.ID, why)
	if pos > 0 {
		msg = fmt.Sprintf("item:%s is queued at position %d: %s", it.ID, pos, why)
	}
	return map[string]any{"item": it.ID, "queued": true, "pos": pos, "why": why, "message": msg}
}

func renderItemID(tmpl string, vars, params map[string]string) (string, error) {
	out := tmpl
	for k, v := range params {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	if strings.Contains(out, "{") {
		return "", fmt.Errorf("item_id %q has an unfilled name", out)
	}
	return out, nil
}

// Reply resumes the latest session of a run's chain with answers and a message.
// answers maps item IDs or refs to text. With wait, a busy key queues the reply. When
// every slot is taken, the reply always queues; queued replies start first.
func (d *Daemon) Reply(runID string, answers map[string]string, message string, wait bool) (string, error) {
	d.slotMu.Lock()
	defer d.slotMu.Unlock()
	id, err := d.reply(runID, answers, message, wait, false)
	if id == "queued" {
		d.events.publish("queue", "")
	}
	return id, err
}

// reply is Reply. fromQueue starts a queued reply, which plan gave a slot. The caller
// holds slotMu.
func (d *Daemon) reply(runID string, answers map[string]string, message string, wait, fromQueue bool) (string, error) {
	latest, err := d.Store.LatestInChain(runID)
	if err != nil {
		return "", err
	}
	if latest.Status == store.RunRunning {
		return "", fmt.Errorf("run %s is still running", latest.ID)
	}
	j, ok := d.Job(latest.Job)
	if !ok {
		return "", fmt.Errorf("job %s is not loaded", latest.Job)
	}
	if latest.Session == "" && j.Harness != "exec" {
		return "", fmt.Errorf("run %s has no session to resume", latest.ID)
	}
	ids := map[string]string{}
	for k, v := range answers {
		if strings.TrimSpace(v) == "" {
			continue
		}
		ids[protocol.ItemRef(k)] = v
	}
	for id := range ids {
		it, err := d.Store.Item(id)
		if err != nil {
			return "", fmt.Errorf("item %s: %w", id, err)
		}
		if it.Status != store.Waiting {
			return "", fmt.Errorf("item %s is %s, not waiting", id, it.Status)
		}
	}
	if len(ids) == 0 && strings.TrimSpace(message) == "" {
		return "", errors.New("give at least one answer or a message")
	}
	queue := func() (string, error) {
		if err := d.Store.AddPendingReply(store.PendingReply{Run: latest.ID, Job: latest.Job, Key: latest.Key, Answers: answers, Message: message}); err != nil {
			return "", err
		}
		return "queued", nil
	}
	if d.Store.KeyBusy(latest.Job, latest.Key) {
		if !wait {
			return "", fmt.Errorf("key %s is busy: %w", latest.Key, store.ErrKeyBusy)
		}
		return queue()
	}
	if !fromQueue {
		if free, _ := d.slotFree(); !free {
			return queue()
		}
	}
	id, err := d.launch(j, latest.Key, harness.ModeReply, &latest, message, ids)
	if errors.Is(err, store.ErrKeyBusy) && wait {
		return queue()
	}
	return id, err
}

// PrepareAttach creates an attach record and its run directory. The client starts the
// shim itself, in its own terminal, and then registers it.
func (d *Daemon) PrepareAttach(runID string) (map[string]any, error) {
	latest, err := d.Store.LatestInChain(runID)
	if err != nil {
		return nil, err
	}
	if latest.Status == store.RunRunning {
		return nil, fmt.Errorf("run %s is still running; wait for it, or cancel it first", latest.ID)
	}
	if latest.Session == "" {
		return nil, fmt.Errorf("run %s has no session", latest.ID)
	}
	if d.Store.KeyBusy(latest.Job, latest.Key) {
		return nil, fmt.Errorf("key %s is busy", latest.Key)
	}
	j, ok := d.Job(latest.Job)
	if !ok {
		return nil, fmt.Errorf("job %s is not loaded", latest.Job)
	}
	h, err := harness.Get(j.Harness)
	if err != nil {
		return nil, err
	}
	id := store.NewID("a")
	if err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: id, Job: j.Name, Key: latest.Key, Kind: store.KindAttach, Parent: latest.ID, Session: latest.Session})
	}); err != nil {
		return nil, err
	}
	// From here on, a failure ends the attach record, so it never holds the key without a process.
	fail := func(e error) (map[string]any, error) {
		d.Store.Tx(func(tx *sql.Tx) error { return store.EndRun(tx, id, store.RunCanceled, "harness", e.Error()) })
		return nil, e
	}
	dir := paths.RunDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	// The run's environment points TMPDIR at its private temp folder (Linux), so make it, as
	// launch does for a run.
	if t := harness.RunTemp(dir); t != "" {
		if err := os.MkdirAll(t, 0o700); err != nil {
			return fail(err)
		}
	}
	r, _ := d.Store.Run(id)
	if err := d.writeInput(r, nil, ""); err != nil {
		return fail(err)
	}
	l, err := h.Build(harness.Request{Job: j, RunID: id, RunDir: dir, Mode: harness.ModeAttach, Session: latest.Session,
		CueBin: d.CueBin, BaseEnv: d.Env, Binary: d.binary(j.Harness)})
	if err != nil {
		return fail(err)
	}
	spec := protocol.Spec{Version: 1, RunID: id, Job: j.Name, Kind: store.KindAttach, Harness: j.Harness, Argv: l.Argv, Env: l.Env,
		Dir: l.Dir, Guard: l.Guard, Policy: j.Policy, CueBin: d.CueBin, CueConfig: paths.ConfigDir(), Interactive: true}
	if err := protocol.WriteJSON(protocol.SpecFile(dir), spec, 0o600); err != nil {
		return fail(err)
	}
	// The watcher ends the attach as lost when the client never registers a shim.
	go d.watch(id)
	return map[string]any{"attach": id, "dir": dir, "parent": latest.ID}, nil
}

// RegisterAttach records the shim that the client started.
func (d *Daemon) RegisterAttach(id string, pid int) error {
	r, err := d.Store.Run(id)
	if err != nil || r.Kind != store.KindAttach {
		return fmt.Errorf("no attach %s", id)
	}
	start := proc.StartTime(pid)
	if start == 0 {
		return fmt.Errorf("process %d does not exist", pid)
	}
	d.Store.SetShim(id, pid, start, "")
	go d.watch(id)
	d.events.publish("runs", r.Job)
	return nil
}

// Cancel stops a run.
func (d *Daemon) Cancel(id string) error {
	r, err := d.Store.Run(id)
	if err != nil {
		return err
	}
	if r.Status != store.RunRunning {
		return fmt.Errorf("run %s is %s", id, r.Status)
	}
	if !signalShim(r) {
		go d.watch(id)
	}
	return nil
}

// Retry retries an item, or a run's unfinished items. It returns one line that says what
// the retry did.
func (d *Daemon) Retry(ref string) (string, error) {
	var msg, job string
	switch {
	case strings.HasPrefix(ref, "item:") || strings.HasPrefix(ref, "i"):
		id := protocol.ItemRef(ref)
		before, err := d.Store.Item(id)
		if err != nil {
			return "", err
		}
		if err := d.Store.RetryItem(id, false); err != nil {
			return "", err
		}
		after, err := d.Store.Item(id)
		if err != nil {
			return "", err
		}
		msg, job = retryText(before, after), after.Job
		if after.Status != store.Ready && after.Status != store.Preparing {
			job = ""
		}
	case strings.HasPrefix(ref, "run:") || strings.HasPrefix(ref, "r"):
		id := strings.TrimPrefix(ref, "run:")
		run, err := d.Store.Run(id)
		if err != nil {
			return "", err
		}
		items, err := d.Store.RunItems(id)
		if err != nil {
			return "", err
		}
		n := 0
		for _, it := range items {
			if it.Status == store.Unsure || it.Status == store.Stuck {
				if d.Store.RetryItem(it.ID, false) == nil {
					n++
				}
			}
		}
		if n == 0 {
			return "", fmt.Errorf("run %s has no unsure or stuck items", id)
		}
		msg, job = fmt.Sprintf("run:%s: %d items start again", id, n), run.Job
	default:
		return "", fmt.Errorf("retry takes item:<id> or run:<id>")
	}
	if job != "" {
		if _, ok := d.Job(job); !ok {
			msg += "; job:" + job + " is not loaded, so no run starts until it loads"
		}
	}
	d.poke()
	return msg, nil
}

// retryText says what a retry did to one item, from the item before and after it.
func retryText(before, after store.Item) string {
	ref := "item:" + after.ID
	switch {
	case after.Status == store.Ready:
		return ref + " is ready again"
	case after.Status == store.Preparing:
		return ref + " is preparing: its prepare hook runs now"
	case before.Hook == "ended" && before.HookAttempts >= store.MaxEndedTries:
		return "the ended hook of " + ref + " runs again; the item stays " + after.Status
	case after.Hook == "ended":
		return "the ended hook of " + ref + " runs first; then the item starts again"
	}
	return ref + " is " + after.Status
}

// Dismiss dismisses an item or an inbox row.
func (d *Daemon) Dismiss(ref string) error {
	switch {
	case strings.HasPrefix(ref, "item:"):
		return d.Store.DismissItem(protocol.ItemRef(ref))
	case strings.HasPrefix(ref, "run:"):
		id := strings.TrimPrefix(ref, "run:")
		if _, err := d.Store.Run(id); err != nil {
			return err
		}
		d.Store.DeletePendingReply(id)
		items, _ := d.Store.RunItems(id)
		for _, it := range items {
			if it.Status == store.Waiting {
				d.Store.DismissItem(it.ID)
			}
		}
		return d.Store.Dismiss(ref)
	default:
		// Every inbox ref starts with its kind, such as harness: or run:. Anything else is
		// a typo or a flag, and storing it would dismiss nothing.
		if kind, _, ok := strings.Cut(ref, ":"); !ok || kind == "" || strings.HasPrefix(ref, "-") {
			return fmt.Errorf("%q is not a ref, such as item:<id> or run:<id>", ref)
		}
		// The TUI sends <ref>|<detail>: the one row that it shows.
		if strings.Contains(ref, "|") {
			return d.Store.Dismiss(ref)
		}
		// A bare ref dismisses each inbox row that has it, by the same key.
		n := 0
		for _, r := range d.Inbox() {
			if r.Ref != ref || r.Kind == "needs_you" || r.Kind == "unsure" || r.Kind == "stuck" {
				continue
			}
			if err := d.Store.Dismiss(r.Ref + "|" + r.Detail); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return fmt.Errorf("%s has no row in the inbox", ref)
		}
		return nil
	}
}

// RemoveResult says what removing a job did.
type RemoveResult struct {
	Canceled  []string `json:"canceled"`
	Dismissed int      `json:"dismissed"`
	File      string   `json:"file"`
}

// RemoveJob cancels a job's running runs, dismisses its open items, deletes its file,
// and forgets its state. Its items and runs stay in the store as history, so a job file
// with the same name starts fresh but does not repeat done work.
func (d *Daemon) RemoveJob(name string) (RemoveResult, error) {
	if !job.ValidName(name) {
		return RemoveResult{}, fmt.Errorf("%q is not a valid job name", name)
	}
	res := RemoveResult{File: filepath.Join(paths.JobsDir(), name+".yaml")}
	_, loaded := d.Job(name)
	_, statErr := os.Stat(res.File)
	if !loaded && statErr != nil {
		if _, err := d.Store.Job(name); err != nil {
			return res, fmt.Errorf("no job %s", name)
		}
	}
	// Pause first, so no check or run starts while the job goes away.
	d.Store.SetPaused(name, true)
	runs, _ := d.Store.Runs(name, []string{store.RunRunning}, 100)
	for _, r := range runs {
		if err := d.Cancel(r.ID); err == nil {
			res.Canceled = append(res.Canceled, r.ID)
		}
	}
	items, _ := d.Store.Items(name, []string{store.Preparing, store.Ready, store.Waiting, store.Unsure, store.Stuck}, 10000)
	for _, it := range items {
		if d.Store.DismissItem(it.ID) == nil {
			res.Dismissed++
		}
	}
	if err := os.Remove(res.File); err != nil && !os.IsNotExist(err) {
		return res, err
	}
	d.mu.Lock()
	delete(d.jobs, name)
	delete(d.jobErrs, name)
	delete(d.jobMtimes, name)
	d.mu.Unlock()
	d.Store.DB.Exec(`DELETE FROM jobs WHERE name=?`, name)
	d.Store.DB.Exec(`DELETE FROM cursors WHERE job=?`, name)
	d.Store.DB.Exec(`DELETE FROM pending_replies WHERE job=?`, name)
	d.logf("job %s removed by you: %d runs canceled, %d items dismissed", name, len(res.Canceled), res.Dismissed)
	d.events.publish("jobs", "")
	d.events.publish("items", name)
	return res, nil
}

// ClearHold clears one hold by hand.
func (d *Daemon) ClearHold(name, hold string) error {
	js, err := d.Store.Job(name)
	if err != nil {
		return err
	}
	if _, ok := js.Holds[hold]; !ok {
		return fmt.Errorf("job %s has no %s hold", name, hold)
	}
	if hold == "harness" {
		if j, ok := d.Job(name); ok {
			d.ClearHarnessHold(j.Harness)
			return nil
		}
	}
	if hold == "failures" {
		d.Store.SetJobCounters(name, 0, js.FailedChecks)
	}
	if hold == "budget" {
		return d.clearBudgetHold(name)
	}
	return d.Store.SetHold(name, hold, "")
}

// budgetClearKey is the meta key that holds the day on which a person last cleared the
// budget hold of a job.
func budgetClearKey(name string) string { return "budget_cleared:" + name }

// clearBudgetHold clears the budget hold of a job by hand, when it has one. The clear lasts
// for the rest of the local day: checkBudget does not set the hold again on that day.
func (d *Daemon) clearBudgetHold(name string) error {
	js, err := d.Store.Job(name)
	if err != nil {
		return err
	}
	if _, held := js.Holds["budget"]; !held {
		return nil
	}
	if err := d.Store.SetMeta(budgetClearKey(name), store.Today()); err != nil {
		return err
	}
	return d.Store.SetHold(name, "budget", "")
}

// checkBudget sets the budget hold of a job whose spend today reached its limit.daily_cost,
// unless a person cleared the hold today.
func (d *Daemon) checkBudget(name string, j *job.Job) {
	if j == nil || j.Limit.DailyCost <= 0 || d.Store.CostToday(name) < j.Limit.DailyCost {
		return
	}
	if d.Store.GetMeta(budgetClearKey(name)) == store.Today() {
		return
	}
	js, err := d.Store.Job(name)
	if err != nil {
		return
	}
	if _, held := js.Holds["budget"]; !held {
		d.Store.SetHold(name, "budget", fmt.Sprintf("daily_cost $%.2f reached on %s", j.Limit.DailyCost, store.Today()))
	}
}

// BudgetRelease is the answer of ReleaseBudgetHold.
type BudgetRelease struct {
	Released bool    `json:"released"`
	Limit    float64 `json:"limit"`
	Spent    float64 `json:"spent"`
}

// ReleaseBudgetHold clears the budget hold of a job when the limit of the loaded job is above
// today's spend, or when the job has no limit. It is the opposite of the check that sets the
// hold (dispatch compares CostToday with the limit). It never changes the paused flag, so a job
// that the user paused stays paused. A hold that it keeps would come back at the next dispatch
// anyway.
func (d *Daemon) ReleaseBudgetHold(name string) (BudgetRelease, error) {
	var res BudgetRelease
	j, ok := d.Job(name)
	if !ok {
		return res, nil
	}
	js, err := d.Store.Job(name)
	if err != nil {
		return res, err
	}
	if _, held := js.Holds["budget"]; !held {
		return res, nil
	}
	res.Limit, res.Spent = j.Limit.DailyCost, d.Store.CostToday(name)
	if res.Limit > 0 && res.Spent >= res.Limit {
		return res, nil
	}
	if err := d.Store.SetHold(name, "budget", ""); err != nil {
		return res, err
	}
	res.Released = true
	return res, nil
}

// GuardTest decides one call against a job's policy without a run.
func (d *Daemon) GuardTest(name string, call guard.Call) (guard.Decision, error) {
	j, ok := d.Job(name)
	if !ok {
		return guard.Decision{}, fmt.Errorf("job %s is not loaded", name)
	}
	cwd := j.Cwd
	if cwd == "" {
		cwd, _ = os.UserHomeDir()
	}
	ctx := &guard.Context{Policy: j.Policy, Cwd: cwd, CueBin: d.CueBin, Items: 1, RunDir: paths.RunDir("rTEST"),
		NewGrantID: func() string { return "gTEST" }}
	return guard.Decide(call, ctx), nil
}

// InboxRow is one thing that needs you.
type InboxRow struct {
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Job    string `json:"job"`
	Detail string `json:"detail"`
	At     int64  `json:"at"`
	Run    string `json:"run,omitempty"` // the last run of an item row
	// Title is the item's title, for item rows.
	Title string `json:"title,omitempty"`
	// Questions are the waiting items of a needs_you row.
	Questions []InboxQuestion `json:"questions,omitempty"`
}

// InboxQuestion is one waiting item of a run that needs you.
type InboxQuestion struct {
	Item     string `json:"item"`
	Source   string `json:"source"`
	Title    string `json:"title,omitempty"`
	Question string `json:"question"`
	// Answer is the answer the item got last time, when the run asks again.
	Answer string `json:"answer,omitempty"`
}

// Inbox lists everything that needs you.
func (d *Daemon) Inbox() []InboxRow {
	var rows []InboxRow
	waiting := map[string][]store.Item{}
	items, _ := d.Store.Items("", []string{store.Waiting, store.Unsure, store.Stuck}, 500)
	for _, it := range items {
		switch it.Status {
		case store.Waiting:
			waiting[it.RunID] = append(waiting[it.RunID], it)
		case store.Unsure:
			why := "it may have had side effects"
			if it.Error != "" {
				why = it.Error
			}
			if it.Gone {
				why += " (the gate says it is gone)"
			}
			rows = append(rows, InboxRow{Kind: "unsure", Ref: "item:" + it.ID, Job: it.Job, Detail: it.SourceID + " · " + why, At: it.Updated, Run: it.RunID, Title: it.Title})
		case store.Stuck:
			used := fmt.Sprintf("%d tries", it.Attempts)
			if it.Attempts == 1 {
				used = "1 try"
			}
			if it.Requeues > 0 {
				used += fmt.Sprintf(", %d requeues", it.Requeues)
			}
			rows = append(rows, InboxRow{Kind: "stuck", Ref: "item:" + it.ID, Job: it.Job,
				Detail: fmt.Sprintf("%s · %s · %s", it.SourceID, used, it.Error), At: it.Updated, Run: it.RunID, Title: it.Title})
		}
	}
	if failed, err := d.Store.EndedFailures(); err == nil {
		for _, it := range failed {
			rows = append(rows, InboxRow{Kind: "ended_failed", Ref: "item:" + it.ID, Job: it.Job, Title: it.Title, At: it.Updated,
				Detail: fmt.Sprintf("%s · the ended hook failed %d times: %s · retry runs it again; cue item clean item:%s removes the folder without it · cue logs item:%s shows the output",
					it.SourceID, it.HookAttempts, it.HookError, it.ID, it.ID)})
		}
	}
	for run, its := range waiting {
		var qs []string
		var iq []InboxQuestion
		for _, it := range its {
			qs = append(qs, fmt.Sprintf("%s: %q", it.SourceID, it.Question))
			iq = append(iq, InboxQuestion{Item: it.ID, Source: it.SourceID, Title: it.Title, Question: it.Question, Answer: it.Answer})
		}
		rows = append(rows, InboxRow{Kind: "needs_you", Ref: "run:" + run, Job: its[0].Job,
			Detail: fmt.Sprintf("%d waiting · %s", len(its), strings.Join(qs, "; ")), At: its[0].Updated, Questions: iq})
	}
	jobs, _ := d.Store.Jobs()
	for _, js := range jobs {
		for h, why := range js.Holds {
			if h == "harness" {
				continue
			}
			rows = append(rows, InboxRow{Kind: "hold", Ref: "job:" + js.Name, Job: js.Name, Detail: h + ": " + why})
		}
		for c, why := range js.Conditions {
			// One row for the lifecycle replaces one row for each held job.
			if c == "lifecycle" {
				continue
			}
			rows = append(rows, InboxRow{Kind: c, Ref: "job:" + js.Name, Job: js.Name, Detail: why})
		}
	}
	rows = append(rows, d.lifecycleRows()...)
	for h, why := range d.HarnessHolds() {
		rows = append(rows, InboxRow{Kind: "harness", Ref: "harness:" + h, Detail: why})
	}
	if pending, err := d.Store.PendingReplies(); err == nil {
		for _, p := range pending {
			if p.Error != "" {
				rows = append(rows, InboxRow{Kind: "reply_failed", Ref: "run:" + p.Run, Job: p.Job,
					Detail: "a queued reply did not start: " + p.Error, At: p.At})
			}
		}
	}
	leaked, _ := d.Store.DB.Query(`SELECT id, job FROM runs WHERE leaked=1 AND status='running'`)
	if leaked != nil {
		for leaked.Next() {
			var id, j string
			leaked.Scan(&id, &j)
			procs, _ := d.Store.Processes(id)
			var live []string
			for _, p := range procs {
				if proc.Alive(p.PID, p.Start) {
					live = append(live, fmt.Sprintf("pid %d %s", p.PID, p.Cmd))
				}
			}
			rows = append(rows, InboxRow{Kind: "leaked", Ref: "run:" + id, Job: j, Detail: strings.Join(live, ", ")})
		}
		leaked.Close()
	}
	// A job whose file is gone shows nothing; its items stay in the store and come back
	// with the file.
	known := map[string]bool{}
	for _, n := range d.jobNames() {
		known[n] = true
	}
	var out []InboxRow
	for _, r := range rows {
		if r.Job != "" && !known[r.Job] {
			continue
		}
		if r.Kind != "needs_you" && r.Kind != "unsure" && r.Kind != "stuck" && d.Store.Dismissed(r.Ref+"|"+r.Detail) {
			continue
		}
		out = append(out, r)
	}
	// The order is fixed: questions first, then what may have side effects, then what is
	// stuck, then what stops a job; the newest first within a kind.
	rank := map[string]int{"needs_you": 0, "reply_failed": 1, "unsure": 2, "stuck": 3, "leaked": 4, "hold": 5, "harness": 6}
	order := func(k string) int {
		if r, ok := rank[k]; ok {
			return r
		}
		return 7
	}
	sort.SliceStable(out, func(i, k int) bool {
		if order(out[i].Kind) != order(out[k].Kind) {
			return order(out[i].Kind) < order(out[k].Kind)
		}
		return out[i].At > out[k].At
	})
	return out
}
