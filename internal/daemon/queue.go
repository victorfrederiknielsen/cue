package daemon

import (
	"fmt"
	"sort"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Queue entry kinds, in the order the queue serves them.
const (
	QReply  = "reply"  // a queued reply
	QManual = "manual" // ready items of a key that hold a manual run
	QGate   = "gate"   // a model gate check that is due
	QRun    = "run"    // ready items of a key that a gate reported
)

// Why texts of the queue.
const (
	WhyNext      = "starts next"
	WhyPaused    = "job paused"
	WhyBudget    = "budget used"
	WhyGateSkip  = "gate skipped: queue full"
	whyHeld      = "held: %s"
	whyFull      = "machine full (%d/%d)"
	whyJobLimit  = "job at its limit (%d/%d)"
	whyKeyBusy   = "key busy (run %s)"
	whyRate      = "rate limit (%d/h)"
	whyGatesFull = "gates at their limit (%d/%d)"
)

// QueueEntry is one thing that waits for a slot: a queued reply, the ready items of one
// key (the work of one run), or a model gate check.
type QueueEntry struct {
	// Pos is the place in the start order, from 1; 0 when the entry cannot start until
	// you act (a pause or a hold).
	Pos   int    `json:"pos"`
	Kind  string `json:"kind"`
	Job   string `json:"job"`
	Key   string `json:"key,omitempty"`
	Item  string `json:"item,omitempty"` // the oldest item
	Title string `json:"title,omitempty"`
	Items int    `json:"items,omitempty"`
	Run   string `json:"run,omitempty"` // the run that a reply continues
	Since int64  `json:"since"`         // when it started to wait
	Why   string `json:"why"`
	// Start is true for the entries that take a slot now.
	Start bool `json:"start"`

	priority int
	once     bool // a manual run on a paused job
}

// QueueView is the queue as the API shows it.
type QueueView struct {
	// Running counts the processes with a Claude session that cue started: runs,
	// replies, attaches, and model gates.
	Running int `json:"running"`
	Slots   int `json:"slots"`
	// Borrowed is the number of attaches above the limit.
	Borrowed int `json:"borrowed"`
	Gates    int `json:"gates"`
	MaxGates int `json:"max_gates"`
	// Queued counts the items and replies that wait.
	Queued         int          `json:"queued"`
	RunsLastHour   int          `json:"runs_last_hour"`
	MaxRunsPerHour int          `json:"max_runs_per_hour,omitempty"`
	Entries        []QueueEntry `json:"entries"`
}

// planJob is what the queue needs to know about one job.
type planJob struct {
	maxRuns  int
	priority int // 0 high, 1 normal, 2 low
	paused   bool
	holds    map[string]string
}

// planInput is a snapshot of everything that decides the start order.
type planInput struct {
	maxRuns, maxGates, maxPerHour int
	running                       int // sessions held now: running runs and model gates
	gates                         int // model gates running now
	runsLastHour                  int
	budgetUsed                    bool              // the global daily_cost is reached
	jobRunning                    map[string]int    // running runs per job
	busy                          map[string]string // job NUL key to the run that holds it
	jobs                          map[string]planJob
	replies                       []QueueEntry
	keys                          []store.KeyQueue
	gatesDue                      []QueueEntry
	notes                         []QueueEntry // entries that only explain, such as a skipped gate
}

// plan orders the queue and decides which entries start now. The order: queued replies,
// oldest first; manual runs, oldest first; due model gates; then the other runs by job
// priority, and within a priority round robin across jobs. In the round robin the job
// with the fewest running runs goes next, and among equals the one whose oldest key
// waits longest. Within a job, the key with the oldest item goes first.
func plan(in planInput) []QueueEntry {
	var replies, manual, runs []QueueEntry
	replies = append(replies, in.replies...)
	for _, k := range in.keys {
		e := QueueEntry{Kind: QRun, Job: k.Job, Key: k.Key, Item: k.Item, Title: k.Title, Items: k.Items, Since: k.Since,
			priority: in.jobs[k.Job].priority}
		if k.Manual > store.ManualNone {
			e.Kind, e.Since, e.once = QManual, k.ManualSince, k.Manual == store.ManualOnce
			manual = append(manual, e)
			continue
		}
		runs = append(runs, e)
	}
	bySince := func(xs []QueueEntry) {
		sort.SliceStable(xs, func(a, b int) bool {
			if xs[a].Since != xs[b].Since {
				return xs[a].Since < xs[b].Since
			}
			return xs[a].Job+"\x00"+xs[a].Key < xs[b].Job+"\x00"+xs[b].Key
		})
	}
	bySince(replies)
	bySince(manual)
	gates := append([]QueueEntry(nil), in.gatesDue...)
	bySince(gates)
	bySince(runs)

	order := append(append(append(replies, manual...), gates...), fair(runs, in.jobRunning)...)

	free := in.maxRuns - in.running
	gatesFree := in.maxGates - in.gates
	rateLeft := -1
	if in.maxPerHour > 0 {
		rateLeft = max(0, in.maxPerHour-in.runsLastHour)
	}
	jobRunning := map[string]int{}
	for k, v := range in.jobRunning {
		jobRunning[k] = v
	}
	busy := map[string]string{}
	for k, v := range in.busy {
		busy[k] = v
	}
	var out, stopped []QueueEntry
	for _, e := range order {
		if why := blocked(e, in); why != "" {
			e.Why = why
			stopped = append(stopped, e)
			continue
		}
		j := in.jobs[e.Job]
		switch {
		case e.Kind != QGate && busy[e.Job+"\x00"+e.Key] != "":
			e.Why = fmt.Sprintf(whyKeyBusy, busy[e.Job+"\x00"+e.Key])
		case (e.Kind == QRun || e.Kind == QManual) && jobRunning[e.Job] >= j.maxRuns:
			e.Why = fmt.Sprintf(whyJobLimit, jobRunning[e.Job], j.maxRuns)
		case e.Kind == QRun && rateLeft == 0:
			e.Why = fmt.Sprintf(whyRate, in.maxPerHour)
		case e.Kind == QGate && gatesFree <= 0:
			e.Why = fmt.Sprintf(whyGatesFull, in.maxGates-gatesFree, in.maxGates)
		case free <= 0:
			e.Why = fmt.Sprintf(whyFull, in.maxRuns-free, in.maxRuns)
		default:
			e.Why, e.Start = WhyNext, true
			free--
			if e.Kind == QGate {
				gatesFree--
				break
			}
			jobRunning[e.Job]++
			busy[e.Job+"\x00"+e.Key] = "starting"
			if e.Kind != QReply && rateLeft > 0 {
				rateLeft--
			}
		}
		e.Pos = len(out) + 1
		out = append(out, e)
	}
	out = append(out, stopped...)
	return append(out, in.notes...)
}

// blocked returns why an entry cannot start until you act, or "".
func blocked(e QueueEntry, in planInput) string {
	if in.budgetUsed {
		return WhyBudget
	}
	if e.Kind == QReply {
		return ""
	}
	j := in.jobs[e.Job]
	if j.paused && !e.once {
		return WhyPaused
	}
	var hs []string
	for h := range j.holds {
		if h == "failures" && e.Kind == QManual {
			continue
		}
		hs = append(hs, h)
	}
	sort.Strings(hs)
	for _, h := range hs {
		if h == "budget" {
			return WhyBudget
		}
	}
	if len(hs) > 0 {
		return fmt.Sprintf(whyHeld, hs[0])
	}
	return ""
}

// fair orders the runs by priority, then round robin across jobs. xs is oldest first.
func fair(xs []QueueEntry, running map[string]int) []QueueEntry {
	var out []QueueEntry
	for p := 0; p <= 2; p++ {
		perJob := map[string][]QueueEntry{}
		var names []string
		for _, e := range xs {
			if e.priority != p {
				continue
			}
			if _, ok := perJob[e.Job]; !ok {
				names = append(names, e.Job)
			}
			perJob[e.Job] = append(perJob[e.Job], e)
		}
		served := map[string]int{}
		for _, n := range names {
			served[n] = running[n]
		}
		for {
			best := ""
			for _, n := range names {
				if len(perJob[n]) == 0 {
					continue
				}
				if best == "" || served[n] < served[best] ||
					served[n] == served[best] && (perJob[n][0].Since < perJob[best][0].Since ||
						perJob[n][0].Since == perJob[best][0].Since && n < best) {
					best = n
				}
			}
			if best == "" {
				break
			}
			out = append(out, perJob[best][0])
			perJob[best] = perJob[best][1:]
			served[best]++
		}
	}
	return out
}

// snapshot reads the state that plan needs. It does not start anything.
func (d *Daemon) snapshot(now time.Time) planInput {
	d.mu.Lock()
	cfg := d.cfg()
	in := planInput{maxRuns: cfg.MaxRuns, maxGates: cfg.MaxGates, maxPerHour: cfg.MaxRunsPerHour, gates: d.modelGates,
		budgetUsed: d.Store.CostToday("") >= cfg.DailyCost}
	for name, why := range d.gateNotes {
		in.notes = append(in.notes, QueueEntry{Kind: QGate, Job: name, Why: why.why, Since: why.since})
	}
	d.mu.Unlock()
	sort.Slice(in.notes, func(a, b int) bool { return in.notes[a].Job < in.notes[b].Job })
	in.running = d.Store.RunningCount("") + in.gates
	in.runsLastHour = d.Store.RunsStartedSince(now.Add(-time.Hour).Unix())
	in.busy = d.Store.RunningKeys()
	in.jobRunning = map[string]int{}
	for k := range in.busy {
		job, _, _ := cut0(k)
		in.jobRunning[job]++
	}
	in.jobs = map[string]planJob{}
	known := map[string]bool{}
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok {
			continue
		}
		known[name] = true
		js, _ := d.Store.Job(name)
		in.jobs[name] = planJob{maxRuns: j.Limit.MaxRuns, priority: j.Limit.PriorityRank(), paused: js.Paused, holds: js.Holds}
	}
	pending, _ := d.Store.PendingReplies()
	for _, p := range pending {
		if p.Error != "" || !known[p.Job] {
			continue
		}
		in.replies = append(in.replies, QueueEntry{Kind: QReply, Job: p.Job, Key: p.Key, Run: p.Run, Since: p.At, Items: len(p.Answers)})
	}
	keys, _ := d.Store.ReadyQueue("")
	for _, k := range keys {
		if known[k.Job] {
			in.keys = append(in.keys, k)
		}
	}
	in.gatesDue = d.dueModelGates(now)
	return in
}

func cut0(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

// Queue returns the queue in start order. A job name limits the entries to that job.
func (d *Daemon) Queue(job string) QueueView {
	in := d.snapshot(time.Now())
	v := QueueView{Running: in.running, Slots: in.maxRuns, Gates: in.gates, MaxGates: in.maxGates,
		RunsLastHour: in.runsLastHour, MaxRunsPerHour: in.maxPerHour, Entries: []QueueEntry{}}
	v.Borrowed = max(0, in.running-in.maxRuns)
	for _, e := range plan(in) {
		if e.Kind == QReply {
			v.Queued++
		} else {
			v.Queued += e.Items
		}
		if job == "" || e.Job == job {
			v.Entries = append(v.Entries, e)
		}
	}
	return v
}
