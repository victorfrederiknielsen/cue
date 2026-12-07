package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// lifecycleMetaPrefix starts the meta key that holds the jobs of a lifecycle at its last
// good parse.
const lifecycleMetaPrefix = "lifecycle:"

// lifecycleMeta returns the jobs that the lifecycle listed at its last good parse.
func (d *Daemon) lifecycleMeta(name string) []string {
	v := d.Store.GetMeta(lifecycleMetaPrefix + name)
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// lifecycleMetaNames returns the names of the lifecycles that have a meta list.
func (d *Daemon) lifecycleMetaNames() []string {
	rows, err := d.Store.DB.Query(`SELECT key FROM meta WHERE key LIKE ? AND value<>''`, lifecycleMetaPrefix+"%")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		out = append(out, strings.TrimPrefix(k, lifecycleMetaPrefix))
	}
	return out
}

func union(lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, s := range l {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

// lifecycleStep reads the lifecycle files. It returns what it read, and the jobs that must
// reload because a lifecycle file changed, appeared, or went away. A broken lifecycle also
// lists the jobs of its last good parse, so that the jobs stay held across a restart.
func (d *Daemon) lifecycleStep() (*job.Lifecycles, map[string]bool) {
	lcs := job.LoadLifecycles(paths.JobsDir())
	sig := map[string]string{}
	for name, path := range lcs.Files {
		s := "missing"
		if fi, err := os.Stat(path); err == nil {
			s = fi.ModTime().String()
		}
		if err := lcs.Errs[name]; err != nil {
			s += "|" + err.Error()
		}
		sig[name] = s
	}
	d.mu.Lock()
	old, oldListed := d.lifecycleSig, d.lifecycleListed
	d.lifecycleSig = sig
	d.mu.Unlock()

	// known holds the jobs that each lifecycle listed at its last good parse, and at the
	// last read of this daemon.
	known := map[string][]string{}
	for _, n := range d.lifecycleMetaNames() {
		known[n] = d.lifecycleMeta(n)
	}
	for n := range old {
		known[n] = union(known[n], oldListed[n])
	}
	force := map[string]bool{}
	for name, s := range sig {
		if old != nil && old[name] == s {
			continue
		}
		for _, j := range union(lcs.Listed[name], known[name]) {
			force[j] = true
		}
	}
	for name, jobs := range known {
		if _, ok := sig[name]; !ok {
			for _, j := range jobs {
				force[j] = true
			}
		}
	}

	errs := map[string]string{}
	for name, err := range lcs.Errs {
		lcs.Listed[name] = union(lcs.Listed[name], known[name])
		errs[name] = err.Error()
	}
	for name, l := range lcs.OK {
		if cur := strings.Join(l.Jobs(), ","); cur != strings.Join(known[name], ",") {
			d.Store.SetMeta(lifecycleMetaPrefix+name, cur)
		}
	}
	for name := range known {
		if _, ok := sig[name]; !ok {
			d.Store.SetMeta(lifecycleMetaPrefix+name, "")
		}
	}
	d.mu.Lock()
	for name, msg := range errs {
		if d.lifecycleErrs[name] != msg {
			d.logf("lifecycle %s is broken: %s", name, msg)
		}
	}
	d.lifecycleErrs = errs
	d.lifecycles = lcs.OK
	d.lifecycleListed = lcs.Listed
	d.mu.Unlock()
	if len(force) > 0 {
		d.markDrift()
	}
	return lcs, force
}

// checkHandovers records the handover problems of each good lifecycle against the loaded
// jobs. A handover problem does not hold a job: it marks the lifecycle's flow as wrong.
func (d *Daemon) checkHandovers(lcs *job.Lifecycles) {
	d.mu.Lock()
	defer d.mu.Unlock()
	jobs := map[string]*job.Job{}
	for n, j := range d.jobs {
		jobs[n] = j
	}
	flow := map[string][]string{}
	for name, l := range lcs.OK {
		probs := l.CheckHandovers(jobs)
		if len(probs) == 0 {
			continue
		}
		flow[name] = probs
		if strings.Join(d.lifecycleFlow[name], "\n") != strings.Join(probs, "\n") {
			d.logf("lifecycle %s: the declared flow is wrong: %s", name, strings.Join(probs, "; "))
		}
	}
	d.lifecycleFlow = flow
}

// LifecycleProblems returns the handover problems of a lifecycle, or nil. The flow of a
// lifecycle with a problem is never drawn as true.
func (d *Daemon) LifecycleProblems(name string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.lifecycleFlow[name]...)
}

// Lifecycle returns a good lifecycle by name.
func (d *Daemon) Lifecycle(name string) (*job.Lifecycle, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	l, ok := d.lifecycles[name]
	return l, ok
}

// lifecycleOf returns the lifecycle that lists a job and its 1-based stage, or "" and 0.
// A broken lifecycle lists its jobs (lifecycleListed) but gives no stage.
func (d *Daemon) lifecycleOf(jobName string) (name string, stage int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, n := range sortedKeys(d.lifecycles) {
		for i, s := range d.lifecycles[n].Stages {
			if s.Job == jobName {
				return n, i + 1
			}
		}
	}
	for _, n := range sortedKeys(d.lifecycleListed) {
		if _, good := d.lifecycles[n]; good {
			continue
		}
		if slices.Contains(d.lifecycleListed[n], jobName) {
			return n, 0
		}
	}
	return "", 0
}

// lifecycleViews returns the good lifecycles, then the broken ones, each sorted by name. A
// lifecycle with a handover problem has stages without a flow.
func (d *Daemon) lifecycleViews() []LifecycleView {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []LifecycleView{}
	for _, n := range sortedKeys(d.lifecycles) {
		l := d.lifecycles[n]
		v := LifecycleView{Name: n, File: l.File, Description: l.Description, Jobs: l.Jobs(),
			Vars: l.Vars, Cwd: l.Cwd, Secrets: l.Secrets, Problems: append([]string(nil), d.lifecycleFlow[n]...),
			Model: l.Model, Limit: settings.LifecycleLimitValues(l.Limit), Drift: d.driftReport(n)}
		for i, s := range l.Stages {
			sv := StageView{Job: s.Job, Stage: i + 1}
			if len(v.Problems) == 0 {
				sv.Approve, sv.Then = s.Approve, s.Then
				// d.mu is held, so this reads d.jobs as itemTypes does and not d.Job.
				if j := d.jobs[s.Job]; j != nil && j.Gate.ProtocolVersion() == 2 {
					for _, k := range gate.Kinds(gate.CachedTypes(s.Job)) {
						sv.Kinds = append(sv.Kinds, KindView{Name: k.Name, Doc: k.Doc})
					}
				}
			}
			v.Stages = append(v.Stages, sv)
		}
		out = append(out, v)
	}
	for _, n := range sortedKeys(d.lifecycleErrs) {
		if _, good := d.lifecycles[n]; good {
			continue
		}
		jobs := d.lifecycleListed[n]
		if jobs == nil {
			jobs = []string{}
		}
		out = append(out, LifecycleView{Name: n, File: d.lifecycleFile(n), Error: d.lifecycleErrs[n], Jobs: jobs, Drift: d.driftReport(n)})
	}
	return out
}

// UnknownLifecycle is the error for a lifecycle name that no file gives. It lists the known
// names, or "none". The daemon and the CLI both build the text with this function.
func UnknownLifecycle(name string, known []string) error {
	known = append([]string(nil), known...)
	sort.Strings(known)
	list := "none"
	if len(known) > 0 {
		list = strings.Join(known, ", ")
	}
	return fmt.Errorf("no lifecycle %q. Known: %s", name, list)
}

// lifecycleJobs returns the jobs of a lifecycle, good or broken, in stage order for a good one
// and in the order of the last good list for a broken one.
func (d *Daemon) lifecycleJobs(name string) ([]string, error) {
	views := d.lifecycleViews()
	var known []string
	for _, v := range views {
		if v.Name == name {
			return v.Jobs, nil
		}
		known = append(known, v.Name)
	}
	return nil, UnknownLifecycle(name, known)
}

// activeRuns returns the IDs of the running runs of a job.
func (d *Daemon) activeRuns(name string) []string {
	runs, _ := d.Store.Runs(name, []string{store.RunRunning}, 20)
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	return ids
}

// resetNextCheck sets the next check of a job to now when it is not set or is past. The
// single resume and the lifecycle resume both call it.
func (d *Daemon) resetNextCheck(name string) {
	js, err := d.Store.Job(name)
	if err != nil {
		return
	}
	if now := time.Now().Unix(); js.NextCheck == 0 || js.NextCheck < now {
		d.Store.SetNextCheck(name, now, js.LastCheck)
	}
}

// pauseLifecycle pauses each job of a lifecycle with the marker "lifecycle:<name>". It works
// job by job: a failure on one job does not change the result of another. A run is never touched.
func (d *Daemon) pauseLifecycle(name string) (LifecycleResult, error) {
	jobs, err := d.lifecycleJobs(name)
	if err != nil {
		return LifecycleResult{}, err
	}
	res := LifecycleResult{Lifecycle: name, Verb: "pause", Jobs: []JobResult{}}
	for _, n := range jobs {
		r := JobResult{Job: n}
		d.Store.EnsureJob(n)
		js, err := d.Store.Job(n)
		switch {
		case err != nil:
			r.Result, r.Error = ResultFailed, err.Error()
		case js.Paused:
			r.Result = ResultAlreadyPaused
		default:
			if err := d.Store.PauseFor(n, lifecycleMetaPrefix+name); err != nil {
				r.Result, r.Error = ResultFailed, err.Error()
			} else {
				r.Result = ResultPaused
			}
		}
		r.Running = d.activeRuns(n)
		res.Jobs = append(res.Jobs, r)
	}
	return res, nil
}

// resumeLifecycle resumes the jobs that the lifecycle pause paused. A job that someone else
// paused stays paused. A hold stays, except the budget hold with overBudget.
func (d *Daemon) resumeLifecycle(name string, overBudget bool) (LifecycleResult, error) {
	jobs, err := d.lifecycleJobs(name)
	if err != nil {
		return LifecycleResult{}, err
	}
	marker := lifecycleMetaPrefix + name
	res := LifecycleResult{Lifecycle: name, Verb: "resume", Jobs: []JobResult{}}
	for _, n := range jobs {
		res.Jobs = append(res.Jobs, d.resumeJob(n, marker, overBudget))
	}
	return res, nil
}

// resumeJob does the resume steps of one job of a lifecycle.
func (d *Daemon) resumeJob(n, marker string, overBudget bool) JobResult {
	r := JobResult{Job: n}
	fail := func(err error) JobResult {
		r.Result, r.Error = ResultFailed, err.Error()
		return r
	}
	if _, ok := d.Job(n); !ok {
		return fail(fmt.Errorf("job %s is not loaded", n))
	}
	js, err := d.Store.Job(n)
	if err != nil {
		return fail(err)
	}
	if js.Paused && js.PausedBy != marker {
		r.Result, r.PausedBy = ResultStaysPaused, js.PausedBy
		if r.PausedBy == "" {
			r.PausedBy = "hand"
		}
		return r
	}
	if overBudget && js.Holds["budget"] != "" {
		if err := d.Store.SetHold(n, "budget", ""); err != nil {
			return fail(err)
		}
		if js, err = d.Store.Job(n); err != nil {
			return fail(err)
		}
	}
	resumed := false
	if js.Paused {
		if err := d.Store.SetPaused(n, false); err != nil {
			return fail(err)
		}
		d.resetNextCheck(n)
		resumed = true
	}
	switch {
	case len(js.Holds) > 0:
		r.Result, r.Holds = ResultHeld, sortedKeys(js.Holds)
	case resumed:
		r.Result = ResultResumed
	default:
		r.Result = ResultNotPaused
	}
	return r
}

// markNewJobs gives the marker of a lifecycle to each listed job that is paused with no
// marker. POST /reload calls it for the jobs that an install wrote as new.
func (d *Daemon) markNewJobs(lifecycle string, jobs []string) {
	for _, n := range jobs {
		js, err := d.Store.Job(n)
		if err != nil || !js.Paused || js.PausedBy != "" {
			continue
		}
		d.Store.PauseFor(n, lifecycleMetaPrefix+lifecycle)
	}
}

// lifecycleFile returns the path of the lifecycle file that a name gives.
func (d *Daemon) lifecycleFile(name string) string {
	return filepath.Join(paths.JobsDir(), name+job.LifecycleSuffix)
}

// sortedKeys returns the keys of a map in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// lifecycleHold is the reason of the condition lifecycle on a job.
func lifecycleHold(name string, err error) string {
	return fmt.Sprintf("lifecycle:%s is broken, so the job waits: %v", name, err)
}

// lifecycleRows returns one inbox row for each broken lifecycle.
func (d *Daemon) lifecycleRows() []InboxRow {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []InboxRow
	for _, name := range sortedNames(d.lifecycleErrs) {
		rows = append(rows, InboxRow{Kind: "lifecycle", Ref: "lifecycle:" + name, Detail: d.lifecycleErrs[name]})
	}
	return rows
}

func sortedNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
