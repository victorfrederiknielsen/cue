// Package stats sums up runs: cost, token use, refusals, per job, per item, per day.
package stats

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/runrec"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Filter selects the runs of a report.
type Filter struct {
	Job   string        `json:"job,omitempty"`
	Item  string        `json:"item,omitempty"` // an item key, or a part of a key or a title
	Since time.Duration `json:"since,omitempty"`
	Day   string        `json:"day,omitempty"` // only the runs that started on this day, 2006-01-02
}

// Run is one run with its token use.
type Run struct {
	ID          string  `json:"run"`
	Job         string  `json:"job"`
	Kind        string  `json:"kind"`
	Status      string  `json:"status"`
	Key         string  `json:"key"`
	Title       string  `json:"title,omitempty"`
	Parent      string  `json:"parent,omitempty"`
	Failure     string  `json:"failure,omitempty"`
	Reason      string  `json:"reason,omitempty"`
	Started     int64   `json:"started"`
	Ended       int64   `json:"ended"`
	Seconds     int64   `json:"seconds"`
	Cost        float64 `json:"cost"`
	Input       int64   `json:"input"`
	CacheWrite  int64   `json:"cache_write"`
	CacheRead   int64   `json:"cache_read"`
	Output      int64   `json:"output"`
	Startup     int64   `json:"startup"`
	StartupCost float64 `json:"startup_cost"`
	Turns       int     `json:"turns"`
	Tools       int     `json:"tools"`
	Refused     int     `json:"refused"`
	Denied      []Count `json:"denied,omitempty"` // the refused calls, the first three different ones
	Model       string  `json:"model,omitempty"`
	Source      string  `json:"source"` // events, transcript, none, or "" when no use is recorded
}

// Count is a refused call and how often the guard refused it.
type Count struct {
	Call string `json:"call"`
	N    int    `json:"n"`
}

// Sum is the total of a group of runs.
type Sum struct {
	Runs        int     `json:"runs"`
	Failed      int     `json:"failed"`
	FailedCost  float64 `json:"failed_cost"`
	Refused     int     `json:"refused"`
	Cost        float64 `json:"cost"`
	StartupCost float64 `json:"startup_cost"`
	CacheWrite  int64   `json:"cache_write"`
	CacheRead   int64   `json:"cache_read"`
	Output      int64   `json:"output"`
	Startup     int64   `json:"startup"`
	Seconds     int64   `json:"seconds"`
}

func (s *Sum) add(r Run) {
	s.Runs++
	if r.Status == store.RunFailed {
		s.Failed++
		s.FailedCost += r.Cost
	}
	s.Refused += r.Refused
	s.Cost += r.Cost
	s.StartupCost += r.StartupCost
	s.CacheWrite += r.CacheWrite
	s.CacheRead += r.CacheRead
	s.Output += r.Output
	s.Startup += r.Startup
	s.Seconds += r.Seconds
}

// Job is the sum of one job's runs, with its cost a day.
type Job struct {
	Job string `json:"job"`
	Sum
	Daily []float64 `json:"daily"`
	// MostRefused are the calls the guard refused most often, by tool and command.
	MostRefused []Count `json:"most_refused,omitempty"`
}

// Item is the roll-up of the runs of one item key.
type Item struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	// Status is the item's state now: the open status that needs you most, else done,
	// dismissed, or gone.
	Status  string   `json:"status"`
	Jobs    []string `json:"jobs"`
	Retries int      `json:"retries"`
	First   int64    `json:"first"` // when a gate first reported the item
	Done    int64    `json:"done"`  // when its last open part ended; 0 while it is open
	Sum
}

// Day is the sum of the runs that started on one day.
type Day struct {
	Day   string `json:"day"` // 2006-01-02, local time
	Start int64  `json:"start"`
	Sum
}

// Report is everything that the stats screens show.
type Report struct {
	Filter Filter    `json:"filter"`
	From   int64     `json:"from"` // the first day of the period, local midnight
	Until  int64     `json:"until"`
	Total  Sum       `json:"total"`
	Daily  []float64 `json:"daily"` // the cost a day, oldest first, one per day from From
	Jobs   []Job     `json:"jobs"`
	Items  []Item    `json:"items"`
	Days   []Day     `json:"days"` // newest first
	Runs   []Run     `json:"runs"` // newest first
	// Checks sums up each job's gate checks in the period, by job name.
	Checks []CheckStat `json:"checks"`
}

// Build reads the runs that the filter selects and sums them up.
func Build(st *store.Store, f Filter, now time.Time) (Report, error) {
	rep := Report{Filter: f, Until: now.Unix()}
	q := `SELECT r.id, r.job, r.kind, r.status, r.key, r.parent, r.failure, r.reason, r.started, r.ended, r.cost,
		u.input, u.cache_write, u.cache_read, u.output, u.startup, u.startup_cost, u.turns, u.tools, u.cost, u.model, u.source,
		(SELECT COUNT(*) FROM egress_log e WHERE e.run = r.id AND e.decision LIKE 'deny%')
		FROM runs r LEFT JOIN run_usage u ON u.run = r.id WHERE r.status != 'running'`
	var args []any
	if f.Job != "" {
		q += ` AND r.job = ?`
		args = append(args, f.Job)
	}
	var from time.Time
	if f.Since > 0 {
		from = midnight(now.Add(-f.Since).Add(24 * time.Hour))
		if f.Since < 24*time.Hour {
			from = now.Add(-f.Since)
		}
		q += ` AND r.started >= ?`
		args = append(args, from.Unix())
	}
	periodStart := from // zero for all time
	q += ` ORDER BY r.started DESC, r.id`
	rows, err := st.DB.Query(q, args...)
	if err != nil {
		return rep, err
	}
	var runs []Run
	for rows.Next() {
		var r Run
		var in, cw, cr, out, su, turns, tools *int64
		var sc, uc *float64
		var model, source *string
		var runCost float64
		if err := rows.Scan(&r.ID, &r.Job, &r.Kind, &r.Status, &r.Key, &r.Parent, &r.Failure, &r.Reason, &r.Started, &r.Ended, &runCost,
			&in, &cw, &cr, &out, &su, &sc, &turns, &tools, &uc, &model, &source, &r.Refused); err != nil {
			rows.Close()
			return rep, err
		}
		r.Cost = runCost
		if source != nil {
			r.Input, r.CacheWrite, r.CacheRead, r.Output, r.Startup = *in, *cw, *cr, *out, *su
			r.StartupCost, r.Turns, r.Tools, r.Model, r.Source = *sc, int(*turns), int(*tools), *model, *source
			if *source != "none" {
				r.Cost = *uc
			}
		}
		if r.Ended > r.Started {
			r.Seconds = r.Ended - r.Started
		}
		runs = append(runs, r)
	}
	rows.Close()

	items, err := itemsByKey(st, f.Job)
	if err != nil {
		return rep, err
	}
	// The item filter matches a key, or a part of a key or a title.
	if f.Item != "" {
		needle := strings.ToLower(strings.TrimPrefix(f.Item, "item:"))
		exact := false
		for _, r := range runs {
			exact = exact || strings.ToLower(r.Key) == needle
		}
		var keep []Run
		for _, r := range runs {
			if exact {
				if strings.ToLower(r.Key) == needle {
					keep = append(keep, r)
				}
				continue
			}
			title := ""
			if it, ok := items[r.Key]; ok {
				title = it.title
			}
			if strings.Contains(strings.ToLower(r.Key), needle) || strings.Contains(strings.ToLower(title), needle) {
				keep = append(keep, r)
			}
		}
		runs = keep
	}
	if f.Day != "" {
		var keep []Run
		for _, r := range runs {
			if dayOf(r.Started) == f.Day {
				keep = append(keep, r)
			}
		}
		runs = keep
	}
	if err := denied(st, runs); err != nil {
		return rep, err
	}
	for i := range runs {
		if it, ok := items[runs[i].Key]; ok {
			runs[i].Title = it.title
		}
	}

	// The period: from the filter, or from the first run.
	if from.IsZero() {
		from = now
		for _, r := range runs {
			if t := time.Unix(r.Started, 0); t.Before(from) {
				from = t
			}
		}
	}
	from = midnight(from)
	rep.From = from.Unix()
	ndays := int(midnight(now).Sub(from).Hours()/24+0.5) + 1
	dayIndex := func(ts int64) int {
		i := int(midnight(time.Unix(ts, 0)).Sub(from).Hours()/24 + 0.5)
		if i < 0 || i >= ndays {
			return -1
		}
		return i
	}
	rep.Daily = make([]float64, ndays)
	jobs := map[string]*Job{}
	itemRows := map[string]*Item{}
	days := map[string]*Day{}
	for _, r := range runs {
		rep.Total.add(r)
		di := dayIndex(r.Started)
		if di >= 0 {
			rep.Daily[di] += r.Cost
		}
		j := jobs[r.Job]
		if j == nil {
			j = &Job{Job: r.Job, Daily: make([]float64, ndays)}
			jobs[r.Job] = j
		}
		j.add(r)
		if di >= 0 {
			j.Daily[di] += r.Cost
		}
		d := dayOf(r.Started)
		if days[d] == nil {
			days[d] = &Day{Day: d, Start: midnight(time.Unix(r.Started, 0)).Unix()}
		}
		days[d].add(r)
		if it, ok := items[r.Key]; ok && r.Key != r.Job {
			ir := itemRows[r.Key]
			if ir == nil {
				ir = &Item{Key: r.Key, Title: it.title, Status: it.status, Retries: it.retries, First: it.first, Done: it.done}
				itemRows[r.Key] = ir
			}
			ir.add(r)
			if !contains(ir.Jobs, r.Job) {
				ir.Jobs = append(ir.Jobs, r.Job)
			}
		}
	}
	rep.Runs = runs
	if rep.Checks, err = checkStats(st, f.Job, periodStart); err != nil {
		return rep, err
	}
	if err := mostRefused(st, runs, jobs); err != nil {
		return rep, err
	}
	for _, j := range jobs {
		rep.Jobs = append(rep.Jobs, *j)
	}
	sort.Slice(rep.Jobs, func(a, b int) bool {
		if rep.Jobs[a].Cost != rep.Jobs[b].Cost {
			return rep.Jobs[a].Cost > rep.Jobs[b].Cost
		}
		return rep.Jobs[a].Job < rep.Jobs[b].Job
	})
	for _, it := range itemRows {
		rep.Items = append(rep.Items, *it)
	}
	sort.Slice(rep.Items, func(a, b int) bool {
		if rep.Items[a].Cost != rep.Items[b].Cost {
			return rep.Items[a].Cost > rep.Items[b].Cost
		}
		return rep.Items[a].Key < rep.Items[b].Key
	})
	for _, d := range days {
		rep.Days = append(rep.Days, *d)
	}
	sort.Slice(rep.Days, func(a, b int) bool { return rep.Days[a].Day > rep.Days[b].Day })
	return rep, nil
}

type itemInfo struct {
	title, status string
	retries       int
	first, done   int64
}

var openRank = map[string]int{store.Waiting: 0, store.Unsure: 1, store.Stuck: 2, store.Started: 3, store.InFlight: 4, store.Ready: 5}

// itemsByKey reads what the items of each key say: the newest title, the status that
// needs you most, the attempts, when the first one appeared, and when the last one ended.
func itemsByKey(st *store.Store, job string) (map[string]itemInfo, error) {
	q := `SELECT key, title, status, attempts, created, ended FROM items`
	var args []any
	if job != "" {
		q += ` WHERE job = ?`
		args = append(args, job)
	}
	q += ` ORDER BY created`
	rows, err := st.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]itemInfo{}
	for rows.Next() {
		var key, title, status string
		var attempts int
		var created, ended int64
		if err := rows.Scan(&key, &title, &status, &attempts, &created, &ended); err != nil {
			return nil, err
		}
		it, seen := out[key]
		if !seen {
			it.first = created
			it.status = status
		}
		if title != "" {
			it.title = title
		}
		it.retries += attempts
		r, open := openRank[status]
		cur, curOpen := openRank[it.status]
		switch {
		case open && (!curOpen || r < cur):
			it.status = status
		case !open && !curOpen && status == store.Done:
			it.status = status
		}
		if ended > it.done {
			it.done = ended
		}
		out[key] = it
	}
	for k, it := range out {
		if _, open := openRank[it.status]; open {
			it.done = 0
			out[k] = it
		}
	}
	return out, nil
}

// denied adds the refused calls of each run that has refusals: the first three different
// shapes, each with how often the guard refused a call of that shape. Raw input never
// leaves this function.
func denied(st *store.Store, runs []Run) error {
	for i := range runs {
		if runs[i].Refused == 0 {
			continue
		}
		rows, err := st.DB.Query(`SELECT tool, input FROM egress_log WHERE run = ? AND decision LIKE 'deny%' ORDER BY id`, runs[i].ID)
		if err != nil {
			return err
		}
		var order []string
		counts := map[string]int{}
		for rows.Next() {
			var tool, input string
			rows.Scan(&tool, &input)
			s := shapeOf(tool, input)
			if _, seen := counts[s]; !seen {
				order = append(order, s)
			}
			counts[s]++
		}
		rows.Close()
		if len(order) > 3 {
			order = order[:3]
		}
		for _, s := range order {
			runs[i].Denied = append(runs[i].Denied, Count{Call: s, N: counts[s]})
		}
	}
	return nil
}

// mostRefused counts the refused calls of each job's runs by tool and shape:
// "Bash git commit", "Write ~".
func mostRefused(st *store.Store, runs []Run, jobs map[string]*Job) error {
	byRun := map[string]string{}
	for _, r := range runs {
		if r.Refused > 0 {
			byRun[r.ID] = r.Job
		}
	}
	if len(byRun) == 0 {
		return nil
	}
	counts := map[string]map[string]int{}
	rows, err := st.DB.Query(`SELECT run, tool, input FROM egress_log WHERE decision LIKE 'deny%'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var run, tool, input string
		rows.Scan(&run, &tool, &input)
		job, ok := byRun[run]
		if !ok {
			continue
		}
		if counts[job] == nil {
			counts[job] = map[string]int{}
		}
		counts[job][shapeOf(tool, input)]++
	}
	rows.Close()
	for job, cs := range counts {
		var out []Count
		for c, n := range cs {
			out = append(out, Count{Call: c, N: n})
		}
		sort.Slice(out, func(a, b int) bool {
			if out[a].N != out[b].N {
				return out[a].N > out[b].N
			}
			return out[a].Call < out[b].Call
		})
		if len(out) > 3 {
			out = out[:3]
		}
		jobs[job].MostRefused = out
	}
	return nil
}

// shapeOf parses the JSON input of an egress_log row and returns the tool and the shape of
// the call: "Bash git commit", "Read ~". The store has no worktree path, so a path in the
// worktree shows as "other" or "~" and not as a relative path.
func shapeOf(tool, input string) string {
	var main string
	var m map[string]any
	if json.Unmarshal([]byte(input), &m) == nil {
		if c, ok := m["command"].(string); ok {
			main = c
		} else {
			for _, k := range []string{"file_path", "url", "skill", "path", "pattern"} {
				if v, ok := m[k].(string); ok {
					main = v
					break
				}
			}
		}
	} else {
		main = input
	}
	home, _ := os.UserHomeDir()
	name := runrec.Tool(tool)
	if s := runrec.NewShape(tool, main, runrec.Where{Home: home}).String(); s != "" {
		return name + " " + s
	}
	return name
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func dayOf(ts int64) string { return time.Unix(ts, 0).Format("2006-01-02") }

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ParseSince reads a period such as 7d, 12h, 30m, or "all" (zero). A negative period is
// an error.
func ParseSince(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "all" {
		return 0, nil
	}
	var d time.Duration
	var err error
	if n, ok := strings.CutSuffix(s, "d"); ok {
		d, err = time.ParseDuration(n + "h")
		d *= 24
	} else if n, ok := strings.CutSuffix(s, "w"); ok {
		d, err = time.ParseDuration(n + "h")
		d *= 24 * 7
	} else {
		d, err = time.ParseDuration(s)
	}
	if err == nil && d < 0 {
		err = fmt.Errorf("the period %s is negative", s)
	}
	return d, err
}
