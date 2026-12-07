package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

func hookJob(repo string) *job.Job {
	return &job.Job{Trigger: job.Trigger{Webhook: &job.Webhook{Repo: repo}}}
}

func renderLines(lines []forwardLine) string {
	var b strings.Builder
	for _, l := range lines {
		mark := map[string]string{"ok": "✓", "warn": "!", "fail": "✗"}[l.Level]
		fmt.Fprintf(&b, "%s %-12s %s\n", mark, l.What, l.Text)
	}
	return b.String()
}

// The golden output: one entry up, one backing off, and a job whose repo is in no entry.
func TestForwardChecksGolden(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	v := daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{
		{Repo: "kit/cue", State: "up", StartedAt: now.Add(-3 * time.Hour).Unix(), LastDelivery: now.Add(-3 * time.Minute).Unix()},
		{Repo: "kit/board", State: "backing off", LastDelivery: now.Add(-2 * time.Hour).Unix(), Restarts: 4},
	}}
	jobs := map[string]*job.Job{
		"review":  hookJob("kit/web"),
		"council": hookJob(""),
		"plain":   {},
	}
	want := "✓ forward:kit/cue up  uptime 3h  last delivery 3m ago  restarts 0\n" +
		"✗ forward:kit/board backing off  uptime —  last delivery 2h ago  restarts 4\n" +
		"! job:council  takes deliveries of 2 forward entries and names no repo\n" +
		"✗ job:review   repo kit/web is in no webhooks.forward entry\n"
	if got := renderLines(forwardChecks(v, jobs, now)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestForwardChecksCases(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	up := daemon.ForwardEntryView{Repo: "kit/a", State: "up", StartedAt: now.Add(-time.Hour).Unix()}
	level := func(v daemon.ForwardView, jobs map[string]*job.Job) string {
		var out []string
		for _, l := range forwardChecks(v, jobs, now) {
			out = append(out, l.Level+":"+l.What)
		}
		return strings.Join(out, " ")
	}
	silent := up
	silent.Silent = true
	invalid := daemon.ForwardEntryView{Repo: "bad", State: "invalid", Problem: "repo is not owner/name"}
	down := daemon.ForwardEntryView{Repo: "kit/b", State: "down"}
	two := daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up, down}}

	cases := []struct {
		name string
		v    daemon.ForwardView
		jobs map[string]*job.Job
		want string
	}{
		{"off", daemon.ForwardView{Entries: []daemon.ForwardEntryView{up}}, map[string]*job.Job{"j": hookJob("kit/z")}, ""},
		{"silent", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{silent}}, nil, "warn:forward:kit/a"},
		{"invalid", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{invalid}}, nil, "fail:forward:bad"},
		{"down", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{down}}, nil, "fail:forward:kit/b"},
		{"no repo, one entry", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up}}, map[string]*job.Job{"j": hookJob("")}, "ok:forward:kit/a"},
		{"no repo, two entries", two, map[string]*job.Job{"j": hookJob("")}, "ok:forward:kit/a fail:forward:kit/b warn:job:j"},
		{"no repo, one valid and one invalid", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up, invalid}},
			map[string]*job.Job{"j": hookJob("")}, "ok:forward:kit/a fail:forward:bad"},
		{"repo in an entry, case differs", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up}},
			map[string]*job.Job{"j": hookJob("KIT/A")}, "ok:forward:kit/a"},
		{"repo only in an invalid entry", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{invalid}},
			map[string]*job.Job{"j": hookJob("bad")}, "fail:forward:bad fail:job:j"},
		{"job without a webhook", daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up}},
			map[string]*job.Job{"j": {}}, "ok:forward:kit/a"},
	}
	for _, c := range cases {
		if got := level(c.v, c.jobs); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A fail line counts as a problem, so cue doctor exits 1. A warn line does not count.
func TestDoctorForwardCounts(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	run := func(v daemon.ForwardView, jobs map[string]*job.Job, err error) (int, string) {
		bad := 0
		var out strings.Builder
		check := checkFunc(func(ok bool, what, detail string) {
			if !ok {
				bad++
			}
			fmt.Fprintf(&out, "check %v %s\n", ok, what)
		})
		doctorForward(&out, func(p *daemon.ForwardView) error { *p = v; return err }, jobs, check, now)
		return bad, out.String()
	}
	up := daemon.ForwardEntryView{Repo: "kit/a", State: "up", StartedAt: now.Add(-time.Hour).Unix()}
	down := daemon.ForwardEntryView{Repo: "kit/b", State: "down"}

	if bad, out := run(daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up, down}}, nil, nil); bad != 1 {
		t.Errorf("one fail: bad = %d\n%s", bad, out)
	}
	two := daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{up, {Repo: "kit/c", State: "up", StartedAt: up.StartedAt}}}
	bad, out := run(two, map[string]*job.Job{"j": hookJob("")}, nil)
	if bad != 0 || !strings.Contains(out, "! job:j") || !strings.Contains(out, "takes deliveries of 2 forward entries") {
		t.Errorf("warn only: bad = %d\n%s", bad, out)
	}
	if bad, out := run(daemon.ForwardView{}, nil, errors.New("boom")); bad != 1 || !strings.Contains(out, "check false forward") {
		t.Errorf("API error: bad = %d\n%s", bad, out)
	}
}

// A leftover cli webhook stops every start of gh webhook forward; doctor says how to clear it.
func TestForwardDetailLeftoverHook(t *testing.T) {
	e := daemon.ForwardEntryView{Repo: "o/r", State: "backing off", LastExit: "exit status 1: Hook already exists on this repository"}
	got := forwardDetail(e, time.Unix(1_800_000_000, 0))
	for _, want := range []string{"last exit: exit status 1: Hook already exists", "gh api -X DELETE repos/o/r/hooks/<id>"} {
		if !strings.Contains(got, want) {
			t.Errorf("forwardDetail = %q, want it to contain %q", got, want)
		}
	}
}
