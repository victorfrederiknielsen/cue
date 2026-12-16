package daemon

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

var whyNow = time.Unix(1_800_000_000, 0)

// jobIn is the input of a loaded job with no hold.
func jobIn() whyInput {
	return whyInput{job: "build", loaded: true,
		js: store.JobState{Name: "build", Holds: map[string]string{}, Conditions: map[string]string{}}}
}

// itemIn is the input of one item of a loaded job.
func itemIn(status string, edit func(*whyItem)) whyInput {
	in := jobIn()
	wi := whyItem{item: store.Item{ID: "i1", Job: "build", Key: "k", Status: status, Updated: whyNow.Unix() - 60}}
	if edit != nil {
		edit(&wi)
	}
	in.item = &wi
	return in
}

func TestExplainGivesOneCauseForEachCase(t *testing.T) {
	cases := []struct {
		name  string
		in    whyInput
		cause string
		text  string // a part of the text or the evidence
	}{
		{"done item", itemIn(store.Done, nil), CauseEnded, "done"},
		{"gone item", itemIn(store.Gone, nil), CauseEnded, "gone"},
		{"waiting item", itemIn(store.Waiting, func(w *whyItem) { w.item.Question = "which branch?" }), CausePerson, "which branch?"},
		{"unsure item", itemIn(store.Unsure, func(w *whyItem) { w.item.Error = "no report"; w.item.Attempts = 2 }), CausePerson, "no report"},
		{"stuck item", itemIn(store.Stuck, func(w *whyItem) { w.item.Requeues = 5 }), CausePerson, "5 requeues"},
		{"pr waits", itemIn(store.Ready, func(w *whyItem) { w.item.PRLink = "https://github.com/o/r/pull/1" }), CausePerson, "pull/1"},
		{"started item", itemIn(store.Started, func(w *whyItem) { w.run = &store.Run{ID: "r1", Started: whyNow.Unix() - 30} }), CauseMoving, "r1"},
		{"run needs you", itemIn(store.InFlight, func(w *whyItem) { w.run = &store.Run{ID: "r1", NeedsYou: true} }), CausePerson, "r1"},
		{"preparing item", itemIn(store.Preparing, nil), CauseMoving, "prepare hook"},
		{"ready item starts next", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Pos: 1, Start: true, Why: WhyNext} }), CauseMoving, "queue position 1"},
		{"backoff", itemIn(store.Ready, func(w *whyItem) { w.item.NextAt = whyNow.Unix() + 180; w.item.Attempts = 1 }), CauseLimit, "tries again in 3 min"},
		{"machine full", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Why: "machine full (4/4)"} }), CauseLimit, "machine full"},
		{"job at its limit", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Why: "job at its limit (1/1)"} }), CauseLimit, "job at its limit"},
		{"key busy", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Why: "key busy (run r2)"} }), CauseLimit, "key busy"},
		{"rate limit", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Why: "rate limit (10/h)"} }), CauseLimit, "rate limit"},
		{"budget used", itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Why: WhyBudget} }), CauseLimit, "budget used"},
		{"paused job", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Paused = true; js.PausedBy = "lifecycle:dev-cue" }), CauseLimit, "paused by the lifecycle dev-cue"},
		{"budget hold", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Holds["budget"] = "daily_cost reached" }), CauseLimit, "budget"},
		{"failures hold", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Holds["failures"] = "3 failed runs" }), CauseLimit, "failures"},
		{"hook error", itemIn(store.Ready, func(w *whyItem) { w.item.Hook = "prepare"; w.item.HookError = "exit 1"; w.item.HookAttempts = 2 }), CauseBroken, "exit 1"},
		{"failing condition", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Conditions["failing"] = "3 checks failed" }), CauseBroken, "3 checks failed"},
		{"job not loaded", func() whyInput { in := itemIn(store.Ready, nil); in.loaded = false; in.loadErr = "bad yaml"; return in }(), CauseBroken, "bad yaml"},
		{"harness not logged in", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Holds["harness"] = "Not logged in" }), CauseBroken, "Not logged in"},
		{"model limit", withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Holds["harness"] = "You've hit your 5-hour limit" }), CauseModelLimit, "5-hour limit"},
		{"ready item the queue does not know", itemIn(store.Ready, nil), CauseUnlisted, "no check has run"},
	}
	for _, c := range cases {
		w := explain(c.in, whyNow)
		all := w.Text + "\n" + strings.Join(w.Evidence, "\n")
		if w.Cause != c.cause || !strings.Contains(all, c.text) {
			t.Errorf("%s: cause %q, text %q, evidence %q; want %q with %q", c.name, w.Cause, w.Text, w.Evidence, c.cause, c.text)
		}
		if !strings.HasPrefix(w.Ref, "item:") {
			t.Errorf("%s: ref %q", c.name, w.Ref)
		}
	}
}

func withJob(in whyInput, edit func(*store.JobState)) whyInput {
	edit(&in.js)
	return in
}

func TestExplainOrdersTheRules(t *testing.T) {
	paused := func(js *store.JobState) { js.Paused = true }
	t.Run("a question beats a pause", func(t *testing.T) {
		in := withJob(itemIn(store.Waiting, func(w *whyItem) { w.item.Question = "q" }), paused)
		if w := explain(in, whyNow); w.Cause != CausePerson {
			t.Fatalf("cause = %q", w.Cause)
		}
	})
	t.Run("the model limit beats the queue", func(t *testing.T) {
		in := withJob(itemIn(store.Ready, func(w *whyItem) { w.entry = &QueueEntry{Start: true} }),
			func(js *store.JobState) { js.Holds["harness"] = "usage limit reached" })
		if w := explain(in, whyNow); w.Cause != CauseModelLimit {
			t.Fatalf("cause = %q", w.Cause)
		}
	})
	t.Run("a hook error beats a pause", func(t *testing.T) {
		in := withJob(itemIn(store.Ready, func(w *whyItem) { w.item.Hook = "ended"; w.item.HookError = "x" }), paused)
		if w := explain(in, whyNow); w.Cause != CauseBroken {
			t.Fatalf("cause = %q", w.Cause)
		}
	})
	t.Run("a PR beats the backoff", func(t *testing.T) {
		in := itemIn(store.Ready, func(w *whyItem) { w.item.PRLink = "u"; w.item.NextAt = whyNow.Unix() + 100 })
		if w := explain(in, whyNow); w.Cause != CausePerson {
			t.Fatalf("cause = %q", w.Cause)
		}
	})
	t.Run("a pause beats a PR", func(t *testing.T) {
		in := withJob(itemIn(store.Ready, func(w *whyItem) { w.item.PRLink = "u" }), paused)
		if w := explain(in, whyNow); w.Cause != CauseLimit {
			t.Fatalf("cause = %q", w.Cause)
		}
	})
	t.Run("the budget hold comes first among holds", func(t *testing.T) {
		in := withJob(itemIn(store.Ready, nil), func(js *store.JobState) { js.Holds["a"] = "x"; js.Holds["budget"] = "y" })
		if w := explain(in, whyNow); !strings.Contains(w.Text, "budget") {
			t.Fatalf("text = %q", w.Text)
		}
	})
}

func TestExplainJob(t *testing.T) {
	check := func(result, trigger, summary, errText string) *store.GateCheck {
		return &store.GateCheck{At: whyNow.Unix() - 300, StartedAt: whyNow.Unix() - 300, Result: result, Trigger: trigger, Summary: summary, Error: errText}
	}
	cases := []struct {
		name  string
		in    whyInput
		cause string
		text  string
	}{
		{"failed check", func() whyInput { in := jobIn(); in.check = check("failed", "interval", "", "exit 2"); return in }(), CauseBroken, "exit 2"},
		{"secret cannot be read", func() whyInput {
			in := jobIn()
			in.check = check("failed", "interval", "", "gate.env GH_TOKEN: not in the keychain")
			return in
		}(), CauseBroken, "GH_TOKEN"},
		{"gate skipped", func() whyInput { in := jobIn(); in.gateNote = WhyGateSkip; return in }(), CauseLimit, WhyGateSkip},
		{"webhook cap", func() whyInput {
			in := jobIn()
			in.webhook = "webhook cap: 60 checks in the last hour"
			return in
		}(), CauseLimit, "webhook cap"},
		{"webhook gap", func() whyInput {
			in := jobIn()
			in.webhook = "waits for the gap: next check in 40 s"
			return in
		}(), CauseMoving, "gap"},
		{"ready items start", func() whyInput { in := jobIn(); in.entry = &QueueEntry{Pos: 1, Start: true}; return in }(), CauseMoving, "position 1"},
		{"ready items wait", func() whyInput { in := jobIn(); in.entry = &QueueEntry{Why: "machine full (4/4)"}; return in }(), CauseLimit, "machine full"},
		{"paused", withJob(jobIn(), func(js *store.JobState) { js.Paused = true }), CauseLimit, "paused"},
		{"model limit", withJob(jobIn(), func(js *store.JobState) { js.Holds["harness"] = "You've hit your 5-hour limit" }), CauseModelLimit, "5-hour"},
		{"not loaded", func() whyInput { in := jobIn(); in.loaded = false; in.loadErr = "bad"; return in }(), CauseBroken, "bad"},
		{"no items", func() whyInput {
			in := jobIn()
			in.check = check("none", "interval", "no new work", "")
			in.js.NextCheck = whyNow.Unix() + 600
			return in
		}(), CauseUnlisted, "trigger interval, result none"},
		{"no check at all", jobIn(), CauseUnlisted, "no check has run"},
	}
	for _, c := range cases {
		w := explain(c.in, whyNow)
		all := w.Text + "\n" + strings.Join(w.Evidence, "\n")
		if w.Cause != c.cause || !strings.Contains(all, c.text) {
			t.Errorf("%s: cause %q, text %q, evidence %q; want %q with %q", c.name, w.Cause, w.Text, w.Evidence, c.cause, c.text)
		}
		if w.Ref != "job:build" {
			t.Errorf("%s: ref %q", c.name, w.Ref)
		}
	}
}

func TestExplainJobCountsOpenItemsByCause(t *testing.T) {
	in := jobIn()
	in.open = []whyItem{
		{item: store.Item{ID: "i1", Job: "build", Status: store.Waiting, Question: "q"}},
		{item: store.Item{ID: "i2", Job: "build", Status: store.Waiting, Question: "q"}},
		{item: store.Item{ID: "i3", Job: "build", Status: store.Started}},
	}
	w := explain(in, whyNow)
	if w.Cause != CauseMoving || w.Text != "3 open items" || strings.Join(w.Evidence, "|") != "1 moving|2 person" {
		t.Fatalf("%+v", w)
	}
}

var waitingAt = whyNow.Unix() - 120

func withWaiting(in whyInput, ws ...store.WaitingEntry) whyInput {
	in.waiting, in.waitingAt = ws, waitingAt
	return in
}

func sourceItem(status, source string) whyInput {
	return itemIn(status, func(w *whyItem) { w.item.SourceID = source })
}

func TestExplainItemWithTheGatesReason(t *testing.T) {
	dep := store.WaitingEntry{ID: "CUE-2:build", Reason: "CUE-1 is not Done", On: "CUE-1"}
	plain := store.WaitingEntry{ID: "CUE-3:review@abc", Reason: "PR #7: CI is red"}
	other := store.WaitingEntry{ID: "CUE-9:build", Reason: "CUE-8 is not Done", On: "CUE-8"}

	w := explain(withWaiting(sourceItem(store.Ready, "CUE-2:build"), other, dep), whyNow)
	if w.Cause != CauseDependency || w.Text != "the item waits for CUE-1" || w.Action != "wait for CUE-1 to be done" {
		t.Fatalf("dependency: %+v", w)
	}
	if got := strings.Join(w.Evidence, "|"); got != "gate: CUE-1 is not Done|reasons from the check 2 min ago" {
		t.Fatalf("dependency evidence: %q", got)
	}

	// An entry with no "on" is unlisted, with the reason ahead of the last-check lines.
	in := withWaiting(sourceItem(store.Ready, "CUE-3:review@abc"), plain)
	in.check = &store.GateCheck{StartedAt: whyNow.Unix() - 300, At: whyNow.Unix() - 300, Result: "none", Trigger: "interval"}
	w = explain(in, whyNow)
	if w.Cause != CauseUnlisted || w.Text != "the gate does not list the item" {
		t.Fatalf("unlisted: %+v", w)
	}
	if len(w.Evidence) < 2 || w.Evidence[0] != "gate: PR #7: CI is red" || !strings.HasPrefix(w.Evidence[1], "last check") {
		t.Fatalf("unlisted evidence: %q", w.Evidence)
	}

	// An item that no entry names prints what slice 1 printed.
	w = explain(withWaiting(sourceItem(store.Ready, "CUE-4:build"), dep, plain), whyNow)
	if w.Cause != CauseUnlisted || len(w.Evidence) == 0 || strings.HasPrefix(w.Evidence[0], "gate:") || strings.Contains(strings.Join(w.Evidence, "|"), "reasons from") {
		t.Fatalf("no entry: %+v", w)
	}

	// The job's holds and the queue come first.
	paused := withJob(withWaiting(sourceItem(store.Ready, "CUE-2:build"), dep), func(js *store.JobState) { js.Paused = true })
	if w := explain(paused, whyNow); w.Cause != CauseLimit {
		t.Fatalf("paused: %+v", w)
	}
}

func TestExplainJobWithTheGatesReasons(t *testing.T) {
	dep := func(n int) store.WaitingEntry {
		return store.WaitingEntry{ID: fmt.Sprintf("CUE-%d:build", n), Reason: fmt.Sprintf("CUE-%d is not Done", n-1), On: fmt.Sprintf("CUE-%d", n-1)}
	}
	// Every entry has "on": dependency.
	in := withWaiting(jobIn(), dep(2), dep(3))
	w := explain(in, whyNow)
	if w.Cause != CauseDependency || w.Text != "2 tasks wait" || w.Since != waitingAt {
		t.Fatalf("dependency: %+v", w)
	}
	if w.Evidence[0] != "CUE-2:build: CUE-1 is not Done" || w.Evidence[1] != "CUE-3:build: CUE-2 is not Done" || !strings.Contains(w.Evidence[2], "no check has run") {
		t.Fatalf("dependency evidence: %q", w.Evidence)
	}
	// One entry without "on": unlisted.
	in = withWaiting(jobIn(), dep(2), store.WaitingEntry{ID: "x", Reason: "PR #1: CI is red"})
	if w := explain(in, whyNow); w.Cause != CauseUnlisted || w.Text != "2 tasks wait" {
		t.Fatalf("unlisted: %+v", w)
	}
	// More than 5 entries: the first 5, then the count of the rest.
	var many []store.WaitingEntry
	for i := 2; i < 10; i++ {
		many = append(many, dep(i))
	}
	w = explain(withWaiting(jobIn(), many...), whyNow)
	if w.Text != "8 tasks wait" || w.Evidence[5] != "and 3 more" || strings.Contains(strings.Join(w.Evidence[:5], "|"), "CUE-7:build") {
		t.Fatalf("more than 5: %q", w.Evidence)
	}
	// The order: a pause, a failed check, and a ready item come before the reasons.
	if w := explain(withJob(withWaiting(jobIn(), dep(2)), func(js *store.JobState) { js.Paused = true }), whyNow); w.Cause != CauseLimit {
		t.Fatalf("paused job with entries: %+v", w)
	}
	failed := withWaiting(jobIn(), dep(2))
	failed.check = &store.GateCheck{At: whyNow.Unix() - 60, Result: "failed", Error: "exit 2"}
	if w := explain(failed, whyNow); w.Cause != CauseBroken {
		t.Fatalf("failed check with entries: %+v", w)
	}
	ready := withWaiting(jobIn(), dep(2))
	ready.entry = &QueueEntry{Pos: 1, Start: true}
	if w := explain(ready, whyNow); w.Cause != CauseMoving {
		t.Fatalf("ready item with entries: %+v", w)
	}
	// Open items keep their cause and get one more line.
	open := withWaiting(jobIn(), dep(2), dep(3))
	open.open = []whyItem{{item: store.Item{ID: "i1", Job: "build", Status: store.Started}}}
	w = explain(open, whyNow)
	if w.Cause != CauseMoving || w.Text != "1 open items" || strings.Join(w.Evidence, "|") != "1 moving|2 more wait, as the gate says" {
		t.Fatalf("open items: %+v", w)
	}
	// With no entries, the job says what slice 1 said.
	if w := explain(jobIn(), whyNow); w.Cause != CauseUnlisted || w.Text != "the gate lists no work for job:build" {
		t.Fatalf("no entries: %+v", w)
	}
}

// A reason is data: Lines cleans it and cuts it, and nothing runs it.
func TestWhyLinesShowAReasonAsData(t *testing.T) {
	reasons := []string{"a\x1b[2Jb\x00c\rd", strings.Repeat("é", 300), "$(rm -rf ~)", "; cue why x"}
	for _, r := range reasons {
		in := withWaiting(jobIn(), store.WaitingEntry{ID: "a", Reason: r, On: "CUE-1"})
		for _, w := range []Why{explain(in, whyNow), explain(withWaiting(sourceItem(store.Ready, "a"), store.WaitingEntry{ID: "a", Reason: r, On: "CUE-1"}), whyNow)} {
			for _, line := range w.Lines() {
				if strings.IndexFunc(line, func(c rune) bool { return c < ' ' || c == 0x7f }) >= 0 {
					t.Errorf("reason %.20q: a line holds a control character: %q", r, line)
				}
				if len(line) > maxEvidenceBytes+len("action  ") {
					t.Errorf("reason %.20q: a line of %d bytes", r, len(line))
				}
			}
		}
	}
	w := explain(withWaiting(jobIn(), store.WaitingEntry{ID: "a", Reason: "$(rm -rf ~)"}), whyNow)
	if !strings.Contains(strings.Join(w.Lines(), "\n"), "a: $(rm -rf ~)") {
		t.Errorf("a command-like reason is not shown as text: %q", w.Lines())
	}
}

func TestWhyLinesCutLongEvidence(t *testing.T) {
	w := Why{Cause: CauseBroken, Text: "t", Evidence: []string{strings.Repeat("é", 300), "a\x1b[31mb"}, Action: "cue doctor"}
	lines := w.Lines()
	if len(lines) != 5 || lines[0] != "cause   broken" || lines[4] != "action  cue doctor" {
		t.Fatalf("lines = %q", lines)
	}
	if got := len(lines[2]) - len("        "); got > maxEvidenceBytes || got%2 != 0 {
		t.Fatalf("evidence is %d bytes", got)
	}
	if strings.ContainsRune(lines[3], 0x1b) {
		t.Fatalf("an escape stays: %q", lines[3])
	}
}

func TestWebhookHeld(t *testing.T) {
	j := testJob("a", 1, 50, "normal")
	d := testDaemon(t, config.Config{}, j)
	now := time.Now()
	if got := d.webhookHeld("a", now); got != "" {
		t.Fatalf("no delivery: %q", got)
	}
	if _, err := d.Store.LogDelivery(store.Delivery{Job: "a", At: now.Unix(), Delivery: "d1", Event: "push", Source: "webhook", Status: store.DeliveryPending, Code: 202}); err != nil {
		t.Fatal(err)
	}
	if got := d.webhookHeld("a", now); got != "" {
		t.Fatalf("no check yet: %q", got)
	}
	d.Store.LogCheck(store.GateCheck{Job: "a", Result: "none", Trigger: "webhook", StartedAt: now.Unix() - 20})
	if got := d.webhookHeld("a", now); got != "waits for the gap: next check in 40 s" {
		t.Fatalf("gap: %q", got)
	}
	for i := 0; i < maxWebhookChecksPerHour; i++ {
		d.Store.LogCheck(store.GateCheck{Job: "a", Result: "none", Trigger: "webhook", StartedAt: now.Unix() - 600 - int64(i)})
	}
	if got := d.webhookHeld("a", now); !strings.HasPrefix(got, "webhook cap: 61 checks") {
		t.Fatalf("cap: %q", got)
	}
}

func TestWhyOfADaemon(t *testing.T) {
	j := testJob("a", 1, 50, "normal")
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	if _, err := d.Store.CommitGate("a", 0, nil, []store.GateItem{{ID: "x", Key: "k1"}}, nil, "a"); err != nil {
		t.Fatal(err)
	}
	items, _ := d.Store.OpenItems("a")
	w, err := d.Why("item:" + items[0].ID)
	if err != nil || w.Cause != CauseMoving {
		t.Fatalf("item: %+v, %v", w, err)
	}
	d.Store.SetPaused("a", true)
	if w, _ = d.Why("job:a"); w.Cause != CauseLimit || !strings.Contains(w.Text, "paused") {
		t.Fatalf("job: %+v", w)
	}
	for _, ref := range []string{"item:nope", "job:nope", "a", "run:r1", "item:"} {
		if _, err := d.Why(ref); err == nil {
			t.Errorf("%q gave no error", ref)
		}
	}
}

// A failed prepare counts as an attempt of the item, not as a hook try, so the tries of a
// failing prepare hook are the item's attempts.
func TestWhyCountsTheTriesOfAFailedPrepare(t *testing.T) {
	in := itemIn(store.Preparing, func(w *whyItem) {
		w.item.Hook, w.item.HookError, w.item.Attempts = "prepare", "prepare failed: exit 1", 2
	})
	w := explain(in, whyNow)
	if w.Cause != CauseBroken || !slices.Contains(w.Evidence, "2 tries") {
		t.Fatalf("cause %q, evidence %q; want broken with 2 tries", w.Cause, w.Evidence)
	}
	in = itemIn(store.Preparing, func(w *whyItem) { w.item.Hook, w.item.Attempts = "prepare", 1 })
	if w := explain(in, whyNow); !slices.Contains(w.Evidence, "1 try") {
		t.Fatalf("a prepare that waits for its next try: evidence %q", w.Evidence)
	}
	in = itemIn(store.Unsure, func(w *whyItem) { w.item.Hook, w.item.HookError, w.item.HookAttempts = "ended", "boom", 5 })
	if w := explain(in, whyNow); !slices.Contains(w.Evidence, "5 tries") {
		t.Fatalf("an ended hook counts its own tries: evidence %q", w.Evidence)
	}
}
