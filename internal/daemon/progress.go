package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// progressTimeout is the time limit of one progress hook. Tests shorten it.
var progressTimeout = 60 * time.Second

// maxSteps is the most step rows that cue sends for one item, over all generations.
const maxSteps = 12

// runProgress runs the progress hook of an item with its pending rows. It sends the newest
// body row and drops the older ones, sends at most maxSteps step rows for the item, and
// sends the newest status row. A failure backs off and never changes the item's status.
func (d *Daemon) runProgress(j *job.Job, it store.Item, rows []store.ProgressRow) {
	ctx := context.Background()
	logHook := func(result, summary, errText string) {
		d.Store.LogCheck(store.GateCheck{Job: j.Name, Result: result, Summary: summary, Error: errText, Hook: "progress", Item: it.ID})
		d.events.publish("checks", j.Name)
	}
	fail := func(msg, stderr string) {
		errText := msg
		if stderr != "" {
			errText += "\n" + stderr
		}
		logHook("failed", "", errText)
		gaveUp, err := d.Store.ProgressFailed(it.ID, it.Gen, msg)
		if err != nil {
			d.logf("item %s: progress: %v", it.ID, err)
		}
		if gaveUp {
			d.logf("item %s: progress: gave up after %d failures: %s", it.ID, store.MaxEndedTries, msg)
			d.notify("cue: "+j.Name+" progress updates failed", it.Title+": "+msg)
		}
	}

	var body, status *store.ProgressRow
	var sent, combined, limited []int64
	steps := []gate.ProgressStep{}
	room := maxSteps - d.Store.SentSteps(it.ID)
	run := it.RunID
	for i := range rows {
		r := &rows[i]
		if r.Run != "" {
			run = r.Run
		}
		switch r.Kind {
		case store.ProgressBody:
			if body != nil {
				combined = append(combined, body.Seq)
			}
			body = r
		case store.ProgressStep:
			if room <= 0 {
				limited = append(limited, r.Seq)
				continue
			}
			room--
			steps = append(steps, gate.ProgressStep{Seq: r.Seq, Text: r.Text, At: stamp(r.At)})
			sent = append(sent, r.Seq)
		case store.ProgressStatus:
			status = r
			sent = append(sent, r.Seq)
		}
	}
	info := &gate.ProgressInfo{Steps: steps}
	if body != nil {
		sent = append(sent, body.Seq)
		info.Text, info.At = body.Text, stamp(body.At)
	} else if p, ok := d.Store.LatestProgress(it.ID); ok {
		info.Text, info.At = p.Text, stamp(p.At)
	}
	if status != nil {
		switch status.Status {
		case store.Waiting:
			info.Question = status.Text
		case store.Stuck:
			info.Reason = status.Text
		case store.Ready:
			info.Reason = status.Text
			if it.Status == store.Ready && it.NextAt > 0 {
				info.NextAt = stamp(it.NextAt)
			}
		}
	}

	secrets, err := d.gateSecrets(j)
	if err != nil {
		fail(err.Error(), "")
		return
	}
	for try := 0; try < 2; try++ {
		t, err := gate.Describe(ctx, j, d.Env)
		if err != nil {
			fail(err.Error(), "")
			return
		}
		if !t.Has("progress") {
			// The gate no longer has the hook: the rows stay for the TUI and cue show only.
			d.Store.DropProgress(it.ID, it.Gen)
			logHook("dropped", "the gate has no progress hook", "")
			return
		}
		item := gate.ItemWithPR(it)
		d.withRevision(j, it, &item)
		req := gate.Request{Hook: "progress", Item: &item, Dir: paths.ItemDir(j.Name, it.ID, it.Gen), Attempt: it.Attempts + 1,
			MaxAttempts: limits(j).MaxAttempts, Run: run, Progress: info}
		r, stderr, err := gate.Hook(ctx, j, req, d.Env, secrets, progressTimeout)
		if err == nil && r.Types != t.Hash {
			gate.ForgetTypes(j.Name)
			continue
		}
		if err == nil {
			err = gate.CheckProgressReply(&r, it.SourceID)
		}
		if err != nil {
			msg := err.Error()
			if tail := lastLine(stderr); tail != "" {
				msg += ": " + tail
			}
			fail(msg, stderr)
			return
		}
		if err := d.Store.ProgressSent(it.ID, it.Gen, sent, combined, limited, r.Link); err != nil {
			d.logf("item %s: progress: %v", it.ID, err)
			return
		}
		summary := info.Text
		if status != nil {
			summary = "status " + status.Status
			if info.Text != "" {
				summary += " · " + info.Text
			}
		}
		if len(steps) > 0 {
			summary += fmt.Sprintf(" · %d steps", len(steps))
		}
		logHook("sent", summary, stderr)
		if len(combined) > 0 {
			logHook("combined", fmt.Sprintf("%d older progress reports were not sent", len(combined)), "")
		}
		if len(limited) > 0 {
			logHook("limited", fmt.Sprintf("over %d step comments", maxSteps), "")
		}
		if len(r.Gone) == 1 {
			if err := d.Store.MarkGoneByID(it.ID); err != nil {
				d.logf("item %s: progress: gone: %v", it.ID, err)
				return
			}
			d.logf("item %s: the progress hook says the work is gone", it.ID)
			d.refreshInputs(j.Name)
		}
		return
	}
	fail("the gate's types changed twice during one hook", "")
}

// stamp writes a Unix time as RFC 3339 in UTC, or "" for 0.
func stamp(ts int64) string {
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}
