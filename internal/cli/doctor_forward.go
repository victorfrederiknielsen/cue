package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// forwardLine is one line of cue doctor about webhook routing.
type forwardLine struct {
	Level string // "ok", "warn", or "fail"
	What  string // "forward:<repo>" or "job:<name>"
	Text  string
}

// forwardDetail is the text of one forward entry, as cue webhook forward status prints it,
// without the repository.
func forwardDetail(e daemon.ForwardEntryView, now time.Time) string {
	if e.State == "invalid" {
		return "invalid: " + e.Problem
	}
	state := e.State
	if e.Silent {
		state = "up, silent"
	}
	uptime := "—"
	if e.State == "up" && e.StartedAt > 0 {
		uptime = since(now, e.StartedAt)
	}
	last := "none"
	if e.LastDelivery > 0 {
		last = since(now, e.LastDelivery) + " ago"
	}
	out := fmt.Sprintf("%s  uptime %s  last delivery %s  restarts %d", state, uptime, last, e.Restarts)
	// The reason gh gave for its last exit says why a forwarder backs off.
	if e.State != "up" && e.LastExit != "" {
		out += "  last exit: " + e.LastExit
		// gh creates a "cli" webhook when it starts and deletes it when it stops. A forwarder
		// that was killed leaves its hook, and every later start fails until it is gone.
		if strings.Contains(e.LastExit, "Hook already exists") {
			out += ". A forwarder that was killed left its cli webhook. List it with: gh api repos/" + e.Repo +
				"/hooks --jq '.[] | select(.name==\"cli\") | .id', and delete it with: gh api -X DELETE repos/" + e.Repo + "/hooks/<id>"
		}
	}
	return out
}

// doctorForward prints the forward lines of cue doctor. A fail goes through check, so that
// it counts as a problem. A warn prints the mark ! and does not count. get reads the view
// of the daemon.
func doctorForward(w io.Writer, get func(*daemon.ForwardView) error, jobs map[string]*job.Job, check checkFunc, now time.Time) {
	var v daemon.ForwardView
	if err := get(&v); err != nil {
		check(false, "forward", err.Error())
		return
	}
	for _, l := range forwardChecks(v, jobs, now) {
		switch l.Level {
		case "fail":
			check(false, l.What, l.Text)
		case "warn":
			fmt.Fprintf(w, "! %-12s %s\n", l.What, l.Text)
		default:
			check(true, l.What, l.Text)
		}
	}
}

// forwardChecks returns the lines for the forward entries and the jobs of one daemon. It
// returns nothing when webhooks.forward is not set.
func forwardChecks(v daemon.ForwardView, jobs map[string]*job.Job, now time.Time) []forwardLine {
	if !v.On {
		return nil
	}
	var lines []forwardLine
	var valid []string
	for _, e := range v.Entries {
		level := "ok"
		switch {
		case e.State == "invalid" || e.State == "down" || e.State == "backing off":
			level = "fail"
		case e.Silent:
			level = "warn"
		}
		if e.State != "invalid" {
			valid = append(valid, e.Repo)
		}
		lines = append(lines, forwardLine{Level: level, What: "forward:" + e.Repo, Text: forwardDetail(e, now)})
	}
	names := make([]string, 0, len(jobs))
	for n, j := range jobs {
		if j.Trigger.Webhook != nil {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		repo := jobs[n].Trigger.Webhook.Repo
		switch {
		case repo != "":
			found := false
			for _, r := range valid {
				found = found || job.RepoMatch(repo, r)
			}
			if !found {
				lines = append(lines, forwardLine{Level: "fail", What: "job:" + n,
					Text: "repo " + repo + " is in no webhooks.forward entry"})
			}
		case len(valid) >= 2:
			lines = append(lines, forwardLine{Level: "warn", What: "job:" + n,
				Text: fmt.Sprintf("takes deliveries of %d forward entries and names no repo", len(valid))})
		}
	}
	return lines
}
