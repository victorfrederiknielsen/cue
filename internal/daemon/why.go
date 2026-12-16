package daemon

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The causes of Why, in the order of the list in docs/design.md.
const (
	CauseMoving     = "moving"
	CauseEnded      = "ended"
	CausePerson     = "person"
	CauseLimit      = "limit"
	CauseBroken     = "broken"
	CauseModelLimit = "model_limit"
	CauseUnlisted   = "unlisted"
	// CauseDependency means that the work waits for another item; the gate says so.
	CauseDependency = "dependency"
)

// maxWhyEntries is how many entries of a gate's waiting list a job's Why names.
const maxWhyEntries = 5

// maxEvidenceBytes is the longest evidence line that Lines gives.
const maxEvidenceBytes = 200

// Why is the answer to "why does this not move".
type Why struct {
	Ref      string   `json:"ref"`      // item:<id> or job:<name>
	Cause    string   `json:"cause"`    // one of the Cause constants
	Text     string   `json:"text"`     // one sentence
	Evidence []string `json:"evidence"` // short lines: facts with times
	Action   string   `json:"action"`   // what the user does, or ""
	Since    int64    `json:"since"`    // when it began, Unix seconds; 0 when unknown
}

// Lines is the text of a Why. The CLI prints it and the TUI shows it.
func (w Why) Lines() []string {
	out := []string{"cause   " + w.Cause, "text    " + cutLine(w.Text)}
	for _, e := range w.Evidence {
		out = append(out, "        "+cutLine(e))
	}
	if w.Action != "" {
		out = append(out, "action  "+cutLine(w.Action))
	}
	return out
}

// cutLine removes control characters and cuts a line at maxEvidenceBytes on a rune boundary.
func cutLine(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(store.Clean(s), "\n", " "), "\t", " ")
	if len(s) <= maxEvidenceBytes {
		return s
	}
	n := maxEvidenceBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// whyItem is an open item with the facts that the rules need.
type whyItem struct {
	item  store.Item
	run   *store.Run  // the item's run, when it has one
	entry *QueueEntry // the queue entry of the item's key
}

// whyInput is a snapshot of everything that decides a Why.
type whyInput struct {
	job     string
	loaded  bool
	loadErr string
	js      store.JobState
	// item is set for an item and nil for a job.
	item *whyItem
	// check is the job's last real check: not a hook row and not a dry run.
	check *store.GateCheck
	// gateNote is why the last due check did not run, such as a full queue.
	gateNote string
	// webhook is the text of webhookHeld.
	webhook string
	// entry is the first queue entry of the job that holds ready items.
	entry *QueueEntry
	// open lists the job's open items.
	open []whyItem
	// waiting is the list of the last check that set it, and waitingAt is when that check began.
	waiting   []store.WaitingEntry
	waitingAt int64
}

// Why says why an item (item:<id>) or a job (job:<name>) does not move.
func (d *Daemon) Why(ref string) (Why, error) {
	kind, id, ok := strings.Cut(ref, ":")
	if !ok || id == "" || kind != "item" && kind != "job" {
		return Why{}, fmt.Errorf("give a ref, such as item:<id> or job:<name>")
	}
	now := time.Now()
	if kind == "item" {
		it, err := d.Store.Item(id)
		if err != nil {
			return Why{}, fmt.Errorf("no item %s", id)
		}
		in := d.whyInput(it.Job, now)
		wi := d.whyItemOf(it, in)
		in.item = &wi
		return explain(in, now), nil
	}
	if err := d.knownJob(id); err != nil {
		return Why{}, err
	}
	in := d.whyInput(id, now)
	items, _ := d.Store.OpenItems(id)
	for _, it := range items {
		in.open = append(in.open, d.whyItemOf(it, in))
	}
	return explain(in, now), nil
}

// whyInput reads the job-level facts.
func (d *Daemon) whyInput(name string, now time.Time) whyInput {
	in := whyInput{job: name}
	_, in.loaded = d.Job(name)
	d.mu.Lock()
	in.loadErr = d.jobErrs[name]
	in.gateNote = d.gateNotes[name].why
	d.mu.Unlock()
	if js, err := d.Store.Job(name); err == nil {
		in.js = js
	} else {
		in.js = store.JobState{Name: name, Holds: map[string]string{}, Conditions: map[string]string{}}
	}
	if checks, err := d.Store.Checks(name, 30); err == nil {
		for i := range checks {
			if checks[i].Hook == "" && !checks[i].Dry {
				in.check = &checks[i]
				break
			}
		}
	}
	if ws, at, ok := d.Store.LastWaiting(name); ok {
		in.waiting, in.waitingAt = ws, at
	}
	in.webhook = d.webhookHeld(name, now)
	for _, e := range d.Queue(name).Entries {
		if e.Kind == QRun || e.Kind == QManual {
			e := e
			in.entry = &e
			break
		}
	}
	return in
}

// whyItemOf adds the run and the queue entry of an item.
func (d *Daemon) whyItemOf(it store.Item, in whyInput) whyItem {
	wi := whyItem{item: it}
	if it.RunID != "" {
		if r, err := d.Store.Run(it.RunID); err == nil {
			wi.run = &r
		}
	}
	if it.Status == store.Ready {
		for _, e := range d.Queue(it.Job).Entries {
			if (e.Kind == QRun || e.Kind == QManual) && e.Key == it.Key {
				e := e
				wi.entry = &e
				break
			}
		}
	}
	return wi
}

func whyAgo(now time.Time, ts int64) string {
	if ts <= 0 {
		return "at an unknown time"
	}
	d := now.Sub(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

func whyIn(now time.Time, ts int64) string {
	d := time.Unix(ts, 0).Sub(now)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("in %d s", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("in %d min", int(d.Minutes()))
	}
	return fmt.Sprintf("in %d h", int(d.Hours()))
}

// explain chooses the one cause of an item or a job. The order of the rules is in
// docs/design.md, "Why an item does not move".
func explain(in whyInput, now time.Time) Why {
	if in.item != nil {
		return explainItem(in, now)
	}
	return explainJob(in, now)
}

// hookTries is how many times the pending hook of an item failed. A failed prepare counts
// as an attempt of the item (store.PrepareFailed), so prepare uses Attempts; the other
// hooks use HookAttempts.
func hookTries(it store.Item) int {
	if it.Hook == "prepare" {
		return it.Attempts
	}
	return it.HookAttempts
}

// triesText is "1 try" or "<n> tries".
func triesText(n int) string {
	if n == 1 {
		return "1 try"
	}
	return fmt.Sprintf("%d tries", n)
}

func explainItem(in whyInput, now time.Time) Why {
	wi := *in.item
	it := wi.item
	w := Why{Ref: "item:" + it.ID, Since: it.Updated}
	// 1. The item is over.
	if store.Terminal(it.Status) {
		w.Cause, w.Text = CauseEnded, "the item is "+it.Status
		w.Evidence = []string{fmt.Sprintf("status %s since %s", it.Status, whyAgo(now, it.Updated))}
		return w
	}
	// 2. The job is not loaded.
	if !in.loaded {
		return notLoaded(w, in)
	}
	// 3. A run works on the item.
	if it.Status == store.InFlight || it.Status == store.Started {
		if wi.run != nil {
			w.Since = wi.run.Started
			w.Evidence = []string{fmt.Sprintf("run %s started %s", wi.run.ID, whyAgo(now, wi.run.Started))}
			if wi.run.NeedsYou {
				w.Cause, w.Text = CausePerson, "run "+wi.run.ID+" waits for you"
				w.Action = "cue reply run:" + wi.run.ID
				return w
			}
		} else if it.RunID != "" {
			w.Evidence = []string{"run " + it.RunID}
		}
		w.Cause, w.Text = CauseMoving, "a run works on the item"
		return w
	}
	// 4. The item asks a question.
	if it.Status == store.Waiting {
		w.Cause, w.Text = CausePerson, "the item waits for your answer"
		w.Evidence = []string{"question: " + it.Question}
		w.Action = "cue reply run:" + it.RunID
		if it.RunID == "" {
			w.Action = "cue show item:" + it.ID
		}
		return w
	}
	// 5. A hook fails.
	if it.Hook != "" && it.HookError != "" {
		w.Cause, w.Text = CauseBroken, "the "+it.Hook+" hook fails"
		w.Evidence = []string{"error: " + it.HookError, triesText(hookTries(it))}
		if it.HookNextAt > 0 {
			w.Evidence = append(w.Evidence, "tries again "+whyIn(now, it.HookNextAt))
		}
		w.Action = "cue logs item:" + it.ID
		return w
	}
	// 6. A person must look at the item.
	if it.Status == store.Unsure || it.Status == store.Stuck {
		w.Cause, w.Text = CausePerson, "the item is "+it.Status
		if it.Error != "" {
			w.Evidence = append(w.Evidence, "error: "+it.Error)
		}
		w.Evidence = append(w.Evidence, fmt.Sprintf("%d attempts, %d requeues", it.Attempts, it.Requeues))
		w.Action = "cue retry item:" + it.ID
		return w
	}
	// 7 to 10. The job.
	if jw, ok := jobWide(in, now); ok {
		jw.Ref = w.Ref
		return jw
	}
	// 14. A PR waits for a merge. This rule goes before the backoff and the queue texts.
	if it.PRLink != "" {
		w.Cause, w.Text = CausePerson, "the PR waits for a merge"
		w.Evidence = []string{"pr " + it.PRLink}
		w.Action = "merge the PR"
		return w
	}
	// 11. The prepare hook has not succeeded yet.
	if it.Status == store.Preparing {
		w.Cause, w.Text = CauseMoving, "the prepare hook has not succeeded yet"
		if n := hookTries(it); n > 0 {
			w.Evidence = []string{triesText(n)}
		}
		return w
	}
	if it.Status == store.Ready {
		// 12. The item waits for its backoff.
		if it.NextAt > now.Unix() {
			w.Cause, w.Text = CauseLimit, "tries again "+whyIn(now, it.NextAt)
			w.Evidence = []string{fmt.Sprintf("%d attempts", it.Attempts)}
			if it.Error != "" {
				w.Evidence = append(w.Evidence, "last error: "+it.Error)
			}
			w.Action = "wait for the backoff to end"
			return w
		}
		// 13. The queue.
		if e := wi.entry; e != nil {
			w.Since = e.Since
			if e.Start {
				w.Cause, w.Text = CauseMoving, "the item starts next"
				w.Evidence = []string{fmt.Sprintf("queue position %d", e.Pos)}
				return w
			}
			return queueCause(w, e.Why)
		}
	}
	// 15. The gate says why it does not list the item.
	for _, e := range in.waiting {
		if e.ID == it.SourceID && e.On != "" {
			w.Cause, w.Text = CauseDependency, "the item waits for "+e.On
			w.Evidence = []string{"gate: " + e.Reason, "reasons from the check " + whyAgo(now, in.waitingAt)}
			w.Action = "wait for " + e.On + " to be done"
			return w
		}
	}
	return unlisted(w, in, now)
}

// notLoaded is the cause of a job that does not load.
func notLoaded(w Why, in whyInput) Why {
	w.Cause, w.Text = CauseBroken, "job:"+in.job+" is not loaded"
	if in.loadErr != "" {
		w.Evidence = []string{"error: " + in.loadErr}
	}
	w.Action = "cue validate job:" + in.job
	return w
}

// jobWide applies the rules that hold for a whole job: the harness hold, the conditions, the
// pause, and the other holds. It reports false when none applies.
func jobWide(in whyInput, now time.Time) (Why, bool) {
	w := Why{Ref: "job:" + in.job}
	subject := "job:" + in.job
	// The harness hold.
	if reason, ok := in.js.Holds["harness"]; ok {
		w.Evidence = []string{"hold: " + reason}
		if harness.IsModelLimit(reason) {
			w.Cause, w.Text = CauseModelLimit, "the model's usage limit holds the harness of "+subject
			w.Action = "wait for the limit to reset"
			return w, true
		}
		w.Cause, w.Text = CauseBroken, "the harness of "+subject+" is unhealthy"
		w.Action = "cue doctor"
		return w, true
	}
	// A condition that stops the job.
	for _, c := range []string{"lifecycle", "failing"} {
		if text := in.js.Conditions[c]; text != "" {
			w.Cause, w.Text = CauseBroken, subject+" has the condition "+c
			w.Evidence = []string{c + ": " + text}
			w.Action = "cue doctor"
			return w, true
		}
	}
	if in.js.Paused {
		w.Cause = CauseLimit
		w.Text = subject + " is paused"
		w.Action = "cue resume " + subject
		if by, ok := strings.CutPrefix(in.js.PausedBy, "lifecycle:"); ok {
			w.Text = subject + " is paused by the lifecycle " + by
			w.Action = "cue resume " + in.js.PausedBy
		}
		return w, true
	}
	if len(in.js.Holds) > 0 {
		names := make([]string, 0, len(in.js.Holds))
		for h := range in.js.Holds {
			names = append(names, h)
		}
		sort.Strings(names)
		first := names[0]
		for _, h := range names {
			if h == "budget" {
				first = h
			}
		}
		w.Cause, w.Text = CauseLimit, subject+" has the hold "+first
		w.Evidence = []string{first + ": " + in.js.Holds[first]}
		w.Action = "cue hold clear " + subject + " " + first
		return w, true
	}
	return w, false
}

// queueCause is the cause of a ready item that the queue does not start.
func queueCause(w Why, why string) Why {
	w.Cause, w.Text = CauseLimit, why
	switch {
	case strings.HasPrefix(why, WhyBudget):
		w.Action = "wait for the next day, or raise daily_cost"
	case strings.HasPrefix(why, "machine full"):
		w.Action = "wait for a run to end, or raise max_runs"
	case strings.HasPrefix(why, "job at its limit"):
		w.Action = "wait for a run of the job to end, or raise limit.max_runs"
	case strings.HasPrefix(why, "key busy"):
		w.Action = "wait for the run to end"
	case strings.HasPrefix(why, "rate limit"):
		w.Action = "wait for the hour to end, or raise max_runs_per_hour"
	case strings.HasPrefix(why, "gates at their limit"):
		w.Action = "wait for a gate check to end"
	}
	return w
}

// unlisted says what the daemon knows about the gate when no other cause fits.
func unlisted(w Why, in whyInput, now time.Time) Why {
	w.Cause = CauseUnlisted
	if in.item == nil {
		w.Text = "the gate lists no work for job:" + in.job
	} else {
		w.Text = "the gate does not list the item"
		for _, e := range in.waiting {
			if e.ID == in.item.item.SourceID {
				w.Evidence = append(w.Evidence, "gate: "+e.Reason)
				break
			}
		}
	}
	w.Evidence = append(w.Evidence, lastCheckLines(in, now)...)
	if in.js.NextCheck > 0 {
		w.Evidence = append(w.Evidence, "next check "+whyIn(now, in.js.NextCheck))
	}
	if n := len(in.open); n > 0 {
		w.Evidence = append(w.Evidence, fmt.Sprintf("%d open items", n))
	}
	w.Action = "cue check job:" + in.job
	return w
}

// lastCheckLines says when the gate last ran, what started it, and what it returned.
func lastCheckLines(in whyInput, now time.Time) []string {
	c := in.check
	if c == nil {
		return []string{"no check has run"}
	}
	at := c.StartedAt
	if at == 0 {
		at = c.At
	}
	trigger := c.Trigger
	if trigger == "" {
		trigger = "unknown"
	}
	out := []string{fmt.Sprintf("last check %s, trigger %s, result %s", whyAgo(now, at), trigger, c.Result)}
	if c.Summary != "" {
		out = append(out, "summary: "+c.Summary)
	}
	if c.Error != "" {
		out = append(out, "error: "+c.Error)
	}
	return out
}

func explainJob(in whyInput, now time.Time) Why {
	w := Why{Ref: "job:" + in.job}
	if !in.loaded {
		return notLoaded(w, in)
	}
	if jw, ok := jobWide(in, now); ok {
		return jw
	}
	// 1. The last check failed.
	if c := in.check; c != nil && c.Result == "failed" {
		w.Cause, w.Since = CauseBroken, c.At
		w.Text = "the last gate check failed"
		if rest, ok := strings.CutPrefix(c.Error, "gate.env "); ok {
			name, _, _ := strings.Cut(rest, ":")
			w.Text = "a secret cannot be read: " + name
			w.Action = "cue doctor"
		} else {
			w.Action = "cue check job:" + in.job
		}
		w.Evidence = []string{fmt.Sprintf("check %s, trigger %s", whyAgo(now, c.At), c.Trigger), "error: " + c.Error}
		return w
	}
	// 2. The gate skipped its check.
	if in.gateNote != "" {
		w.Cause, w.Text = CauseLimit, in.gateNote
		w.Action = "wait for the ready items to start, or raise limit.max_queue"
		return w
	}
	// 3. The webhook cap or gap.
	if in.webhook != "" {
		w.Text = in.webhook
		if strings.HasPrefix(in.webhook, "webhook cap") {
			w.Cause = CauseLimit
			w.Action = "wait; a resync still checks"
		} else {
			w.Cause = CauseMoving
		}
		return w
	}
	// 4. Ready items.
	if e := in.entry; e != nil {
		w.Since = e.Since
		if e.Start {
			w.Cause, w.Text = CauseMoving, "the first item starts next"
			w.Evidence = []string{fmt.Sprintf("queue position %d", e.Pos)}
			return w
		}
		return queueCause(w, e.Why)
	}
	// 5. Open items: the counts by cause.
	if len(in.open) > 0 {
		counts := map[string]int{}
		for _, o := range in.open {
			o := o
			sub := in
			sub.item = &o
			counts[explainItem(sub, now).Cause]++
		}
		w.Cause = CauseLimit
		for _, c := range []string{CauseMoving, CausePerson, CauseBroken, CauseLimit, CauseModelLimit, CauseDependency, CauseUnlisted} {
			if counts[c] > 0 {
				w.Cause = c
				break
			}
		}
		w.Text = fmt.Sprintf("%d open items", len(in.open))
		for _, c := range []string{CauseMoving, CausePerson, CauseBroken, CauseLimit, CauseModelLimit, CauseDependency, CauseUnlisted, CauseEnded} {
			if counts[c] > 0 {
				w.Evidence = append(w.Evidence, fmt.Sprintf("%d %s", counts[c], c))
			}
		}
		if n := len(in.waiting); n > 0 {
			w.Evidence = append(w.Evidence, fmt.Sprintf("%d more wait, as the gate says", n))
		}
		w.Action = "cue why item:<id>"
		return w
	}
	// 6. Nothing is open, and the gate says that work waits.
	if n := len(in.waiting); n > 0 {
		w.Cause = CauseDependency
		for _, e := range in.waiting {
			if e.On == "" {
				w.Cause = CauseUnlisted
				break
			}
		}
		w.Since = in.waitingAt
		w.Text = fmt.Sprintf("%d tasks wait", n)
		for i, e := range in.waiting {
			if i == maxWhyEntries {
				w.Evidence = append(w.Evidence, fmt.Sprintf("and %d more", n-maxWhyEntries))
				break
			}
			w.Evidence = append(w.Evidence, e.ID+": "+e.Reason)
		}
		w.Evidence = append(w.Evidence, lastCheckLines(in, now)...)
		w.Action = "cue check job:" + in.job
		return w
	}
	// 7. Otherwise the gate lists no work.
	return unlisted(w, in, now)
}
