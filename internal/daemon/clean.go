package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// CleanEntry is one folder that cue clean lists or deletes.
type CleanEntry struct {
	Kind   string `json:"kind"` // "run", "item", or "orphan"
	ID     string `json:"id"`   // run ID, orphan run ID, or "<job>/<uid>-<gen>"
	Reason string `json:"reason"`
	Size   int64  `json:"size"`           // bytes
	Hint   string `json:"hint,omitempty"` // set when the daemon will not delete the entry
}

// CleanRef names one folder in a delete request: a kind and an ID, never a path.
type CleanRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// CleanRequest is the body of a delete: the age of the run list, and the confirmed entries.
type CleanRequest struct {
	Older   string     `json:"older,omitempty"`
	Entries []CleanRef `json:"entries"`
}

// CleanSkip is an entry that the daemon did not delete, with the reason.
type CleanSkip struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// CleanResult is the answer to a delete.
type CleanResult struct {
	Deleted []CleanEntry `json:"deleted"`
	Skipped []CleanSkip  `json:"skipped"`
	Freed   int64        `json:"freed"`
}

// parseOlder reads the age of a run list. An empty text is keep_runs. A negative age is an error.
func (d *Daemon) parseOlder(text string) (time.Duration, error) {
	if strings.TrimSpace(text) == "" {
		return d.cfg().KeepRuns.D(), nil
	}
	v, err := job.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("older %q: not a duration", text)
	}
	if v < 0 {
		return 0, fmt.Errorf("older %q: must not be negative", text)
	}
	return v, nil
}

// runOrphans lists the run folders that have no run row. It changes nothing and logs nothing.
func (d *Daemon) runOrphans() []string {
	var out []string
	for _, name := range runFolderNames() {
		if _, err := d.Store.Run(name); err != nil {
			out = append(out, name)
		}
	}
	return out
}

// CleanList lists the folders that cue clean would delete at the age older, and the
// folders that it lists with a hint and never deletes. It changes nothing on disk.
func (d *Daemon) CleanList(older time.Duration) []CleanEntry {
	out := []CleanEntry{}
	for _, p := range d.runDirsToPrune(time.Now(), older) {
		out = append(out, CleanEntry{Kind: "run", ID: p.ID, Reason: p.Reason, Size: p.Size})
	}
	for _, name := range d.runOrphans() {
		out = append(out, CleanEntry{Kind: "orphan", ID: name, Reason: "no run row", Size: dirSize(paths.RunDir(name))})
	}
	for _, f := range d.itemFoldersToSweep() {
		// List only what a delete accepts: a stray file such as .DS_Store must not
		// make the whole delete request fail.
		if _, err := checkCleanRef(CleanRef{Kind: "item", ID: f.ID}); err != nil {
			continue
		}
		if fi, err := os.Lstat(f.Dir); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, CleanEntry{Kind: "item", ID: f.ID, Reason: f.Reason, Size: f.Size})
	}
	if keep, err := d.Store.ItemFolders(); err == nil {
		for _, f := range keep {
			it, err := d.Store.Item(f.ID)
			if err != nil || !(store.Terminal(it.Status) || it.Hook == "ended") {
				continue
			}
			dir := paths.ItemDir(f.Job, f.ID, f.Gen)
			if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
				continue
			}
			out = append(out, CleanEntry{
				Kind: "item", ID: fmt.Sprintf("%s/%s-%d", f.Job, f.ID, f.Gen), Reason: "ended hook pending",
				Size: dirSize(dir), Hint: "run cue item clean item:" + f.ID,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// cleanTarget is a checked entry of a delete request.
type cleanTarget struct {
	ref  CleanRef
	dir  string
	job  string // item only
	uid  string // item only
	gen  int    // item only
	root string // the folder that dir must sit directly under
}

// checkCleanRef validates one entry and builds its path from the checked parts.
func checkCleanRef(ref CleanRef) (cleanTarget, error) {
	bad := func() (cleanTarget, error) {
		return cleanTarget{}, fmt.Errorf("bad entry %s %q", ref.Kind, ref.ID)
	}
	if strings.ContainsRune(ref.ID, 0) {
		return bad()
	}
	t := cleanTarget{ref: ref}
	switch ref.Kind {
	case "run", "orphan":
		if !paths.IsRunID(ref.ID) {
			return bad()
		}
		t.dir, t.root = paths.RunDir(ref.ID), paths.RunsDir()
	case "item":
		jobName, name, ok := strings.Cut(ref.ID, "/")
		if !ok || !job.ValidName(jobName) {
			return bad()
		}
		cut := strings.LastIndex(name, "-")
		if cut <= 0 {
			return bad()
		}
		uid, genText := name[:cut], name[cut+1:]
		if strings.ContainsAny(uid, `-/\`) || strings.Contains(uid, "..") || strings.HasPrefix(uid, ".") {
			return bad()
		}
		gen, err := strconv.Atoi(genText)
		if err != nil || gen < 0 || strconv.Itoa(gen) != genText {
			return bad()
		}
		t.job, t.uid, t.gen = jobName, uid, gen
		t.dir, t.root = paths.ItemDir(jobName, uid, gen), filepath.Join(paths.ItemsDir(), jobName)
	default:
		return cleanTarget{}, fmt.Errorf("bad kind %q", ref.Kind)
	}
	if filepath.Dir(t.dir) != t.root {
		return bad()
	}
	return t, nil
}

// CleanDelete deletes the confirmed folders. It checks every entry before the first delete: one
// bad entry returns an error and deletes nothing. It then checks each entry again at delete
// time, and skips with a reason an entry that changed since the list.
func (d *Daemon) CleanDelete(req CleanRequest) (CleanResult, error) {
	res := CleanResult{Deleted: []CleanEntry{}, Skipped: []CleanSkip{}}
	older, err := d.parseOlder(req.Older)
	if err != nil {
		return res, err
	}
	targets := make([]cleanTarget, 0, len(req.Entries))
	for _, ref := range req.Entries {
		t, err := checkCleanRef(ref)
		if err != nil {
			return res, err
		}
		targets = append(targets, t)
	}
	cutoff := time.Now().Add(-older).Unix()
	for _, t := range targets {
		skip := func(reason string) {
			res.Skipped = append(res.Skipped, CleanSkip{Kind: t.ref.Kind, ID: t.ref.ID, Reason: reason})
		}
		if reason := d.cleanRecheck(t, cutoff); reason != "" {
			skip(reason)
			continue
		}
		size := dirSize(t.dir)
		if err := os.RemoveAll(t.dir); err != nil {
			skip("not removed: " + err.Error())
			continue
		}
		d.logf("clean: %s %s removed (%d bytes)", t.ref.Kind, t.ref.ID, size)
		res.Deleted = append(res.Deleted, CleanEntry{Kind: t.ref.Kind, ID: t.ref.ID, Reason: "deleted", Size: size})
		res.Freed += size
	}
	return res, nil
}

// cleanRecheck returns why the daemon must not delete a checked entry now, or "".
func (d *Daemon) cleanRecheck(t cleanTarget, cutoff int64) string {
	fi, err := os.Lstat(t.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "the folder is gone"
		}
		return err.Error()
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "not a real folder"
	}
	switch t.ref.Kind {
	case "run":
		r, err := d.Store.Run(t.ref.ID)
		if err != nil {
			return "the run has no row"
		}
		if r.Status == store.RunRunning || r.Ended == 0 {
			return "the run is running"
		}
		if r.Ended >= cutoff {
			return "the run ended too recently"
		}
	case "orphan":
		if _, err := d.Store.Run(t.ref.ID); err == nil {
			return "the run has a row now"
		}
	case "item":
		keep, err := d.Store.ItemFolders()
		if err != nil {
			return err.Error()
		}
		if f, kept := keep[t.job+"/"+t.uid]; kept && f.Gen == t.gen {
			return "an item keeps the folder; run cue item clean item:" + t.uid
		}
	}
	return ""
}
