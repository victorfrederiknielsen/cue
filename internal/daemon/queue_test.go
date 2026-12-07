package daemon

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func key(job, k string, since int64, items int) store.KeyQueue {
	return store.KeyQueue{Job: job, Key: k, Item: "i-" + k, Title: k, Items: items, Since: since}
}

func baseInput() planInput {
	return planInput{maxRuns: 4, maxGates: 2, jobRunning: map[string]int{}, busy: map[string]string{},
		jobs: map[string]planJob{
			"hi":  {maxRuns: 4, priority: 0},
			"a":   {maxRuns: 4, priority: 1},
			"b":   {maxRuns: 4, priority: 1},
			"low": {maxRuns: 4, priority: 2},
		}}
}

// order returns "job/key" of each entry, with a * for the ones that start now.
func order(es []QueueEntry) string {
	var out []string
	for _, e := range es {
		s := e.Job + "/" + e.Key
		if e.Kind == QReply {
			s = "reply:" + e.Run
		}
		if e.Kind == QGate {
			s = "gate:" + e.Job
		}
		if e.Start {
			s += "*"
		}
		if e.Pos == 0 {
			s = "-" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestQueueOrder(t *testing.T) {
	in := baseInput()
	in.maxRuns = 3
	manual := key("b", "m", 50, 1)
	manual.Manual, manual.ManualSince = store.ManualRun, 50
	in.keys = []store.KeyQueue{
		key("a", "a1", 1, 1), key("a", "a2", 2, 1), key("a", "a3", 3, 1),
		key("b", "b1", 10, 1), key("b", "b2", 11, 1),
		key("low", "l1", 0, 1),
		key("hi", "h1", 40, 1),
		manual,
	}
	in.replies = []QueueEntry{{Kind: QReply, Job: "a", Key: "ra", Run: "r2", Since: 30}, {Kind: QReply, Job: "b", Key: "rb", Run: "r1", Since: 20}}
	got := order(plan(in))
	// Replies oldest first, then the manual run, then high priority, then a and b in
	// turns (a's oldest key is older, so a goes first), then low.
	want := "reply:r1* reply:r2* b/m* hi/h1 a/a1 b/b1 a/a2 b/b2 a/a3 low/l1"
	if got != want {
		t.Fatalf("order\n got %s\nwant %s", got, want)
	}
}

func TestQueueRoundRobinCountsRunningRuns(t *testing.T) {
	in := baseInput()
	// Job a already runs two runs; b's newer keys go first.
	in.running = 2
	in.jobRunning = map[string]int{"a": 2}
	in.busy = map[string]string{"a\x00x": "rx", "a\x00y": "ry"}
	in.maxRuns = 4
	in.keys = []store.KeyQueue{key("a", "a1", 1, 1), key("a", "a2", 2, 1), key("b", "b1", 10, 1), key("b", "b2", 11, 1)}
	got := order(plan(in))
	want := "b/b1* b/b2* a/a1 a/a2"
	if got != want {
		t.Fatalf("order\n got %s\nwant %s", got, want)
	}
	es := plan(in)
	// The why counts the slots that this plan gives out.
	if es[2].Why != "machine full (4/4)" {
		t.Errorf("why = %q", es[2].Why)
	}
}

func TestQueueWhy(t *testing.T) {
	in := baseInput()
	in.maxRuns = 4
	in.running = 1
	in.jobs["a"] = planJob{maxRuns: 1, priority: 1}
	in.jobs["p"] = planJob{maxRuns: 1, priority: 1, paused: true}
	in.jobs["h"] = planJob{maxRuns: 1, priority: 1, holds: map[string]string{"failures": "3 failed"}}
	in.jobs["once"] = planJob{maxRuns: 1, priority: 1, paused: true}
	in.jobs["bud"] = planJob{maxRuns: 1, priority: 1, holds: map[string]string{"budget": "x"}}
	in.busy = map[string]string{"b\x00b1": "rb"}
	in.jobRunning = map[string]int{"b": 1}
	once := key("once", "o1", 9, 1)
	once.Manual, once.ManualSince = store.ManualOnce, 9
	hm := key("h", "hm", 8, 1)
	hm.Manual, hm.ManualSince = store.ManualRun, 8
	in.keys = []store.KeyQueue{
		key("a", "a1", 1, 1), key("a", "a2", 2, 3),
		key("b", "b1", 3, 1),
		key("p", "p1", 4, 1),
		key("h", "h1", 5, 1),
		key("bud", "x1", 6, 1),
		once, hm,
	}
	whys := map[string]string{}
	pos := map[string]int{}
	for _, e := range plan(in) {
		whys[e.Key] = e.Why
		pos[e.Key] = e.Pos
	}
	want := map[string]string{
		"hm": WhyNext, // a manual run ignores the failures hold
		"o1": WhyNext, // a manual run on a paused job ignores the pause
		"a1": WhyNext, // a's one slot
		"a2": "job at its limit (1/1)",
		"b1": "key busy (run rb)",
		"p1": "job paused",
		"h1": "held: failures",
		"x1": "budget used",
	}
	for k, w := range want {
		if whys[k] != w {
			t.Errorf("%s: why = %q, want %q", k, whys[k], w)
		}
	}
	for _, k := range []string{"p1", "h1", "x1"} {
		if pos[k] != 0 {
			t.Errorf("%s: pos = %d, want none", k, pos[k])
		}
	}
	if pos["hm"] != 1 || pos["o1"] != 2 || pos["a1"] != 3 {
		t.Errorf("pos = %v", pos)
	}
}

func TestQueueSlots(t *testing.T) {
	// Two attaches borrow above the limit: nothing automatic starts.
	in := baseInput()
	in.maxRuns = 4
	in.running = 5
	in.keys = []store.KeyQueue{key("a", "a1", 1, 1)}
	in.replies = []QueueEntry{{Kind: QReply, Job: "b", Key: "rb", Run: "r1", Since: 1}}
	es := plan(in)
	for _, e := range es {
		if e.Start || e.Why != "machine full (5/4)" {
			t.Errorf("%s/%s: start=%v why=%q", e.Job, e.Key, e.Start, e.Why)
		}
	}
	// Model gates take slots and wait for max_gates; they go before gate items.
	in = baseInput()
	in.maxRuns = 4
	in.running, in.gates = 1, 1
	in.gatesDue = []QueueEntry{{Kind: QGate, Job: "g1", Since: 1}, {Kind: QGate, Job: "g2", Since: 2}}
	in.keys = []store.KeyQueue{key("a", "a1", 0, 1), key("b", "b1", 0, 1), key("a", "a2", 3, 1)}
	got := order(plan(in))
	want := "gate:g1* gate:g2 a/a1* b/b1* a/a2"
	if got != want {
		t.Fatalf("order\n got %s\nwant %s", got, want)
	}
	if es := plan(in); es[1].Why != "gates at their limit (2/2)" {
		t.Errorf("gate why = %q", es[1].Why)
	}
}

func TestQueueRateLimit(t *testing.T) {
	in := baseInput()
	in.maxPerHour, in.runsLastHour = 3, 2
	manual := key("b", "m", 9, 1)
	manual.Manual, manual.ManualSince = store.ManualRun, 9
	in.keys = []store.KeyQueue{key("a", "a1", 1, 1), key("b", "b1", 2, 1), manual}
	in.replies = []QueueEntry{{Kind: QReply, Job: "a", Key: "r", Run: "r1", Since: 1}}
	es := plan(in)
	got := order(es)
	// The reply and the manual run do not wait for the rate; they still count toward it.
	want := "reply:r1* b/m* a/a1 b/b1"
	if got != want {
		t.Fatalf("order\n got %s\nwant %s", got, want)
	}
	if es[2].Why != "rate limit (3/h)" {
		t.Errorf("why = %q", es[2].Why)
	}
}

func TestQueueGlobalBudget(t *testing.T) {
	in := baseInput()
	in.budgetUsed = true
	in.keys = []store.KeyQueue{key("a", "a1", 1, 1)}
	in.replies = []QueueEntry{{Kind: QReply, Job: "a", Key: "r", Run: "r1", Since: 1}}
	for _, e := range plan(in) {
		if e.Start || e.Pos != 0 || e.Why != WhyBudget {
			t.Errorf("%+v", e)
		}
	}
}

// testDaemon is a daemon on a temporary store, with jobs and no API.
func testDaemon(t *testing.T, cfg config.Config, jobs ...*job.Job) *Daemon {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	d := &Daemon{Store: st, Log: log.New(io.Discard, "", 0), jobs: map[string]*job.Job{}, jobErrs: map[string]string{},
		jobMtimes: map[string]time.Time{}, gating: map[string]bool{}, watching: map[string]bool{}, harnessHold: map[string]string{},
		gateNotes: map[string]gateNote{}, events: newHub(), wake: make(chan struct{}, 1)}
	d.setCfg(cfg)
	// A config.yaml that exists now is not a change: the test sets its own config.
	d.cfgMtime = configMtime()
	for _, j := range jobs {
		d.jobs[j.Name] = j
		st.EnsureJob(j.Name)
		st.SetPaused(j.Name, false)
	}
	return d
}

func testJob(name string, maxRuns, maxQueue int, prio string) *job.Job {
	return &job.Job{Name: name, Trigger: job.Trigger{Every: job.Duration(time.Minute)}, Gate: &job.Gate{Command: []string{"g"}},
		Limit: job.Limit{MaxRuns: maxRuns, MaxItems: 20, MaxQueue: maxQueue, Priority: prio}}
}

func TestQueueViewCountsAttachesAndGates(t *testing.T) {
	cfg := config.Config{MaxRuns: 2, MaxGates: 2, DailyCost: 20}
	g := testJob("g", 1, 50, "normal")
	g.Gate = &job.Gate{Model: "haiku", Prompt: "x"}
	d := testDaemon(t, cfg, testJob("a", 1, 50, "normal"), g)
	if _, err := d.Store.CommitGate("a", 0, nil, []store.GateItem{{ID: "x", Key: "k1"}, {ID: "y", Key: "k2"}}, nil, "a"); err != nil {
		t.Fatal(err)
	}
	// Three attaches hold sessions: one borrows a slot above the limit of two.
	for i, k := range []string{"t1", "t2", "t3"} {
		err := d.Store.Tx(func(tx *sql.Tx) error {
			return store.InsertRun(tx, store.Run{ID: fmt.Sprintf("a%d", i), Job: "other", Key: k, Kind: store.KindAttach})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	q := d.Queue("")
	if q.Running != 3 || q.Slots != 2 || q.Borrowed != 1 || q.Queued != 2 {
		t.Fatalf("view = %+v", q)
	}
	for _, e := range q.Entries {
		if e.Start || e.Why != "machine full (3/2)" {
			t.Errorf("%+v", e)
		}
	}
	// A due model gate shows in the queue and counts once it runs.
	d.Store.SetNextCheck("g", time.Now().Add(-time.Second).Unix(), 0)
	q = d.Queue("g")
	if len(q.Entries) != 1 || q.Entries[0].Kind != QGate {
		t.Fatalf("gate entries = %+v", q.Entries)
	}
	d.modelGates = 1
	if q = d.Queue(""); q.Running != 4 || q.Gates != 1 {
		t.Fatalf("with a gate: %+v", q)
	}
}

func TestScheduleSkipsAFullQueue(t *testing.T) {
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, testJob("a", 1, 2, "normal"))
	d.Store.CommitGate("a", 0, nil, []store.GateItem{{ID: "x"}, {ID: "y"}}, nil, "a")
	now := time.Now()
	d.Store.SetNextCheck("a", now.Add(-time.Second).Unix(), 0)
	d.schedule(now)
	d.mu.Lock()
	gating := d.gating["a"]
	d.mu.Unlock()
	if gating {
		t.Fatal("the gate ran on a full queue")
	}
	cs, _ := d.Store.Checks("a", 5)
	if len(cs) != 1 || cs[0].Result != "skipped" {
		t.Fatalf("checks = %+v", cs)
	}
	q := d.Queue("a")
	last := q.Entries[len(q.Entries)-1]
	if last.Kind != QGate || last.Why != WhyGateSkip || last.Pos != 0 {
		t.Errorf("queue = %+v", q.Entries)
	}
	if js, _ := d.Store.Job("a"); js.NextCheck <= now.Unix() {
		t.Error("the skipped check stays due")
	}
	// A second skip in a row adds no row to the check log.
	d.Store.SetNextCheck("a", now.Add(-time.Second).Unix(), 0)
	d.schedule(now)
	if cs, _ := d.Store.Checks("a", 5); len(cs) != 1 {
		t.Errorf("checks = %d", len(cs))
	}
}

func TestQueueReplyTakesItsKeyFirst(t *testing.T) {
	in := baseInput()
	in.keys = []store.KeyQueue{key("a", "k", 1, 2)}
	in.replies = []QueueEntry{{Kind: QReply, Job: "a", Key: "k", Run: "r1", Since: 5}}
	es := plan(in)
	if got := order(es); got != "reply:r1* a/k" {
		t.Fatalf("order = %s", got)
	}
	if es[1].Why != "key busy (run starting)" || es[1].Pos != 2 {
		t.Errorf("why = %q pos %d", es[1].Why, es[1].Pos)
	}
}
