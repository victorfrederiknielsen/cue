package daemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// gateHooks turns a gate's declared hooks into the store's bit set.
func gateHooks(t *gate.Types) int {
	h := 0
	if t.Has("prepare") {
		h |= store.HookPrepare
	}
	if t.Has("ended") {
		h |= store.HookEnded
	}
	if t.Has("progress") {
		h |= store.HookProgress
	}
	return h
}

// runHooks starts the hooks that are due: at most one at a time for each job, outside
// the job's check lock. A job that is paused or held runs only ended hooks, so it still
// cleans up, and progress hooks, because its runs go on working. prepare and ended go
// before progress. The compare-and-swap in the store keeps hooks, checks, runs, and your
// actions apart.
func (d *Daemon) runHooks() {
	d.mu.Lock()
	if d.stopping {
		d.mu.Unlock()
		return
	}
	if d.hooking == nil {
		d.hooking = map[string]bool{}
	}
	d.mu.Unlock()
	jobs, _ := d.Store.PendingHookJobs()
	for _, name := range jobs {
		j, ok := d.Job(name)
		if !ok {
			continue
		}
		if j.Gate.ProtocolVersion() != 2 {
			continue
		}
		js, err := d.Store.Job(name)
		prepare := err == nil && !js.Paused && len(js.Holds) == 0
		d.mu.Lock()
		if d.hooking[name] {
			d.mu.Unlock()
			continue
		}
		it, ok := d.Store.NextHook(name, prepare)
		var rows []store.ProgressRow
		progress := false
		if !ok {
			it, rows, ok = d.Store.NextProgress(name)
			progress = ok
		}
		if !ok {
			d.mu.Unlock()
			continue
		}
		d.hooking[name] = true
		d.mu.Unlock()
		go func() {
			defer func() {
				d.mu.Lock()
				delete(d.hooking, name)
				d.mu.Unlock()
				d.events.publish("items", name)
				d.poke()
			}()
			if progress {
				d.runProgress(j, it, rows)
				return
			}
			d.runHook(j, it)
		}()
	}
}

// runHook runs one pending hook of an item and stores its result.
func (d *Daemon) runHook(j *job.Job, it store.Item) {
	ctx := context.Background()
	dir := paths.ItemDir(j.Name, it.ID, it.Gen)
	logHook := func(result, summary, errText, stderr string) {
		if stderr != "" {
			errText += "\n" + stderr
		}
		d.Store.LogCheck(store.GateCheck{Job: j.Name, Result: result, Summary: summary, Error: errText, Hook: it.Hook, Item: it.ID})
		d.events.publish("checks", j.Name)
	}
	secrets, err := d.gateSecrets(j)
	if err != nil {
		d.Store.DeferHook(it.ID, err.Error(), time.Minute)
		logHook("failed", "", err.Error(), "")
		return
	}
	// The ended hook's line in the gate log: the reason, the last run, and its cost.
	endedSummary := it.HookReason
	for try := 0; try < 2; try++ {
		t, err := gate.Describe(ctx, j, d.Env)
		if err != nil {
			d.Store.DeferHook(it.ID, err.Error(), time.Minute)
			logHook("failed", "", err.Error(), "")
			return
		}
		if it.Types != t.Hash && passes(it, t) {
			d.Store.SetItemTypes(it.ID, t.Hash)
			it.Types = t.Hash
		}
		req := gate.Request{Hook: it.Hook, Dir: dir}
		item := gate.ItemOf(it)
		req.Item = &item
		switch it.Hook {
		case "prepare":
			if !t.Has("prepare") {
				// The gate no longer prepares: the item is ready as it is.
				d.Store.PrepareDone(it.ID, it.Gen, it.HookSeq, nil)
				return
			}
			if it.Types != t.Hash {
				d.Store.StuckForTypes(it.ID, it.Gen, it.HookSeq)
				logHook("failed", "", "the item's data does not fit the gate's new types", "")
				return
			}
			if err := os.MkdirAll(paths.ItemOut(dir), 0o700); err != nil {
				d.Store.DeferHook(it.ID, err.Error(), time.Minute)
				return
			}
			req.Attempt = it.Attempts + 1
		case "ended":
			if !t.Has("ended") {
				d.endedDone(j, it, dir)
				logHook("ended", it.HookReason, "", "")
				return
			}
			req.Reason = it.HookReason
			req.Attempt = it.HookAttempts + 1
			req.Run = it.RunID
			req.MaxAttempts = limits(j).MaxAttempts
			item = gate.ItemWithPR(it)
			runs, err := d.Store.ItemRuns(it.ID, it.Gen)
			if err != nil {
				d.Store.DeferHook(it.ID, err.Error(), time.Minute)
				logHook("failed", "", err.Error(), "")
				return
			}
			req.Runs = runInfos(runs)
			endedSummary = it.HookReason + runSummary(req.Runs)
		default:
			return
		}
		d.withRevision(j, it, &item)
		r, stderr, err := gate.Hook(ctx, j, req, d.Env, secrets, j.Gate.HookTimeout.D())
		if err == nil && r.Types != t.Hash {
			gate.ForgetTypes(j.Name)
			continue
		}
		if err == nil && it.Hook == "prepare" && r.Refused != "" {
			// A refusal is not a failure: the request does not count, and the item keeps its PR.
			if err = gate.CheckRefused(r.Refused); err == nil {
				ok, rerr := d.Store.PrepareRefused(it.ID, it.Gen, it.HookSeq, r.Refused)
				if rerr == nil {
					if ok {
						logHook("refused", it.Title+" · "+r.Refused, "", stderr)
						d.poke()
					}
					return
				}
				err = rerr
			}
		}
		if err == nil && it.Hook == "prepare" {
			err = gate.CheckPrepared(r.Prepared, t, dir)
		}
		if err != nil {
			msg := err.Error()
			if tail := lastLine(stderr); tail != "" {
				msg += ": " + tail
			}
			if it.Hook == "prepare" {
				stuck, _ := d.Store.PrepareFailed(it.ID, it.Gen, it.HookSeq, msg, j.Limit.MaxAttempts)
				if stuck {
					d.notify("cue: "+j.Name+" item stuck", it.Title+": prepare failed: "+msg)
				}
			} else {
				d.Store.EndedFailed(it.ID, it.Gen, msg)
			}
			logHook("failed", "", msg, stderr)
			return
		}
		if it.Hook == "prepare" {
			if ok, _ := d.Store.PrepareDone(it.ID, it.Gen, it.HookSeq, r.Prepared); ok {
				logHook("prepared", it.Title, "", stderr)
				d.poke()
			}
			return
		}
		d.endedDone(j, it, dir)
		logHook("ended", endedSummary, "", stderr)
		return
	}
	d.Store.DeferHook(it.ID, "the gate's types changed twice during one hook", time.Minute)
}

// runInfos turns an item's runs into what the ended hook gets. The list is never nil, so
// an item with no runs sends "runs": [].
func runInfos(runs []store.RunCost) []gate.RunInfo {
	out := make([]gate.RunInfo, 0, len(runs))
	for _, r := range runs {
		out = append(out, gate.RunInfo{ID: r.ID, Status: r.Status, Cost: r.Cost, Outcome: r.Outcome})
	}
	return out
}

// runSummary names the last run and its cost for the gate log, such as " · run:rat36 · $1.87".
// It is "" for no runs.
func runSummary(runs []gate.RunInfo) string {
	if len(runs) == 0 {
		return ""
	}
	last := runs[len(runs)-1]
	cost := "cost unknown"
	if last.Cost != nil {
		cost = fmt.Sprintf("$%.2f", *last.Cost)
	}
	return " · run:" + last.ID + " · " + cost
}

// endedDone records a successful ended hook, then removes the generation's folder.
func (d *Daemon) endedDone(j *job.Job, it store.Item, dir string) {
	if err := d.Store.EndedDone(it.ID, it.Gen); err != nil {
		d.logf("item %s: %v", it.ID, err)
		return
	}
	os.RemoveAll(dir)
}

// maxReason is the longest reason, in bytes, that lastLine returns.
const maxReason = 300

// lastLine returns the last non-empty line of a hook's stderr, cut to maxReason bytes on
// a rune boundary. A kit gate writes the thrown error's message on that line.
func lastLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if len(l) > maxReason {
			n := maxReason
			for n > 0 && !utf8.RuneStart(l[n]) {
				n--
			}
			l = l[:n]
		}
		return l
	}
	return ""
}

// CleanItem gives up on a pending ended hook: cue removes the item's folder and applies
// what the item waits for, as a successful ended would.
func (d *Daemon) CleanItem(id string) error {
	it, err := d.Store.Item(id)
	if err != nil {
		return err
	}
	if it.Hooks == 0 || it.EndedGen >= it.Gen {
		return fmt.Errorf("item %s has no folder to clean", id)
	}
	if it.Hook == "prepare" {
		return fmt.Errorf("item %s is preparing; dismiss it first", id)
	}
	if err := d.Store.EndedDone(it.ID, it.Gen); err != nil {
		return err
	}
	os.RemoveAll(paths.ItemDir(it.Job, it.ID, it.Gen))
	d.logf("item %s: folder cleaned by you", id)
	d.events.publish("items", it.Job)
	return nil
}

// sweepItemFolders gives up the hooks of items whose job file is gone, and removes the
// folders that no item generation keeps: those of ended generations, of pruned items,
// and of removed jobs.
func (d *Daemon) sweepItemFolders() {
	jobs, _ := d.Store.PendingHookJobs()
	for _, name := range jobs {
		if _, ok := d.Job(name); ok {
			continue
		}
		d.mu.Lock()
		_, invalid := d.jobErrs[name]
		d.mu.Unlock()
		if invalid {
			continue
		}
		for {
			it, ok := d.Store.NextHook(name, true)
			if !ok {
				it, ok = d.firstHooked(name)
			}
			if !ok {
				break
			}
			if it.Hook == "prepare" {
				d.Store.DismissItem(it.ID)
				continue
			}
			if err := d.Store.EndedDone(it.ID, it.Gen); err != nil {
				break
			}
			d.logf("item %s: job %s is gone; its folder is removed without the ended hook", it.ID, name)
		}
	}
	for _, f := range d.itemFoldersToSweep() {
		os.RemoveAll(f.Dir)
		d.logf("item folder %s removed: %s", f.ID, f.Reason)
	}
}

// itemFolder is an item folder that no item generation keeps.
type itemFolder struct {
	ID     string // <job>/<name>, where name is <uid>-<gen>
	Dir    string
	Size   int64
	Reason string
}

// itemFoldersToSweep lists the folders under the items folder that no item generation
// keeps. It changes nothing on disk.
func (d *Daemon) itemFoldersToSweep() []itemFolder {
	keep, err := d.Store.ItemFolders()
	if err != nil {
		return nil
	}
	var out []itemFolder
	jobDirs, _ := os.ReadDir(paths.ItemsDir())
	for _, jd := range jobDirs {
		if !jd.IsDir() {
			continue
		}
		dirs, _ := os.ReadDir(filepath.Join(paths.ItemsDir(), jd.Name()))
		for _, e := range dirs {
			// A folder is <uid>-<gen>; the uid has no "-".
			uid, genText, ok := strings.Cut(e.Name(), "-")
			gen, err := strconv.Atoi(genText)
			f, kept := keep[jd.Name()+"/"+uid]
			if ok && err == nil && kept && f.Gen == gen {
				continue
			}
			dir := filepath.Join(paths.ItemsDir(), jd.Name(), e.Name())
			out = append(out, itemFolder{ID: jd.Name() + "/" + e.Name(), Dir: dir, Size: dirSize(dir), Reason: "no generation keeps it"})
		}
	}
	return out
}

// firstHooked returns any item of a job with a pending hook, also one that NextHook
// skips (a live run, a backoff, too many tries).
func (d *Daemon) firstHooked(name string) (store.Item, bool) {
	items, err := d.Store.Items(name, nil, 10000)
	if err != nil {
		return store.Item{}, false
	}
	for _, it := range items {
		if it.Hook != "" && it.Status != store.InFlight && it.Status != store.Started {
			return it, true
		}
	}
	return store.Item{}, false
}
