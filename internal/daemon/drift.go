package daemon

import (
	"os"
	"sort"
	"sync"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// driftEvery is the time between two drift checks. A `git pull` in the source folder changes
// the result while no installed file changes, so a reload alone is not enough.
const driftEvery = 60 * time.Second

// driftFn computes the drift of one lifecycle. A test replaces it.
var driftFn = lifecycleinstall.Drift

// driftState holds the last drift report of each lifecycle. lifecycleViews reads it; the
// refresh writes it. The check itself runs outside Daemon.mu.
type driftState struct {
	mu      sync.Mutex
	reports map[string]*lifecycleinstall.Report
	dirty   bool      // a reload asks for a new check
	last    time.Time // the start of the last check
	busy    bool
}

// markDrift asks for a drift check at the next tick. A reload calls it.
func (d *Daemon) markDrift() {
	d.drift.mu.Lock()
	d.drift.dirty = true
	d.drift.mu.Unlock()
}

// driftReport returns the cached report of a lifecycle, or nil when there is none: the
// lifecycle has no install record, or the first check has not run.
func (d *Daemon) driftReport(name string) *lifecycleinstall.Report {
	d.drift.mu.Lock()
	defer d.drift.mu.Unlock()
	return d.drift.reports[name]
}

// driftDue says whether a check is due at now, and when it is, claims it. Only one check runs
// at a time.
func (d *Daemon) driftDue(now time.Time) bool {
	d.drift.mu.Lock()
	defer d.drift.mu.Unlock()
	if d.drift.busy || (!d.drift.dirty && now.Sub(d.drift.last) < driftEvery) {
		return false
	}
	d.drift.busy, d.drift.dirty, d.drift.last = true, false, now
	return true
}

// refreshDrift runs a drift check when one is due. The caller runs it in a goroutine: it reads
// the files of each lifecycle.
func (d *Daemon) refreshDrift(now time.Time) {
	if !d.driftDue(now) {
		return
	}
	d.computeDrift()
}

// computeDrift computes the drift of each lifecycle that has an install record and stores the
// reports. It holds Daemon.mu only to read the lifecycle names.
func (d *Daemon) computeDrift() {
	defer func() {
		d.drift.mu.Lock()
		d.drift.busy = false
		d.drift.mu.Unlock()
	}()
	d.mu.Lock()
	names := map[string]bool{}
	for n := range d.lifecycles {
		names[n] = true
	}
	for n := range d.lifecycleErrs {
		names[n] = true
	}
	d.mu.Unlock()
	home, _ := os.UserHomeDir()
	dest := lifecycleinstall.Dest{JobsDir: paths.JobsDir(), Home: home}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Strings(list)
	reports := map[string]*lifecycleinstall.Report{}
	for _, n := range list {
		r := driftFn(paths.InstallsDir(), n, dest)
		if r.State == lifecycleinstall.StateNoRecord {
			continue
		}
		reports[n] = &r
	}
	d.drift.mu.Lock()
	d.drift.reports = reports
	d.drift.mu.Unlock()
}

// recordedCommit returns the short commit of the source file of a lifecycle for the log, or "".
func recordedCommit(lifecycle string) string {
	if lifecycle == "" {
		return ""
	}
	s, err := lifecycleinstall.ReadSource(paths.InstallsDir(), lifecycle)
	if err != nil || s.Commit == "" {
		return ""
	}
	if len(s.Commit) > 12 {
		return s.Commit[:12]
	}
	return s.Commit
}
