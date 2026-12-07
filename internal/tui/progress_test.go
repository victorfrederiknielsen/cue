package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// progressFixture is the Runs tab at 80x24 with a running run that reported progress and
// whose item has a PR (ux.md S1).
func progressFixture() model {
	m := runsFixture()
	m.w, m.h = 80, 24
	r := &m.data.runs[0]
	r.Progress = "Round 2 of 2: 1 of 4 reviews written"
	r.ProgressAt = time.Now().Add(-3 * time.Minute).Unix()
	r.PRLink = "https://github.com/acme/cue/pull/142"
	r.PRAt = time.Now().Add(-3 * time.Minute).Unix()
	return m
}

func TestRunsDockShowsTheProgressAndThePR(t *testing.T) {
	m := progressFixture()
	ls := lines(m)
	view := strings.Join(ls, "\n")
	for _, s := range []string{"   Round 2 of 2: 1 of 4 reviews written", "   PR #142 draft · updated 3m ago"} {
		if !strings.Contains(view, s) {
			t.Errorf("no %q:\n%s", s, view)
		}
	}
	if len(ls) > 24 {
		t.Errorf("%d lines on a 24-line screen", len(ls))
	}
	for _, l := range ls {
		if lipgloss.Width(l) > 80 {
			t.Errorf("a line is %d wide: %q", lipgloss.Width(l), l)
		}
	}
	// The progress line comes before the PR line, and the PR is a link.
	if strings.Index(view, "Round 2 of 2") > strings.Index(view, "PR #142") {
		t.Error("the PR line is above the progress line")
	}
	if !strings.Contains(m.View(), "\x1b]8;;https://github.com/acme/cue/pull/142\x1b\\") {
		t.Error("the PR is not an OSC 8 link")
	}
	// A long text is cut to one line with "…".
	m.data.runs[0].Progress = strings.Repeat("word ", 40)
	for _, l := range lines(m) {
		if strings.HasPrefix(l, "   word") && !strings.HasSuffix(l, "…") {
			t.Errorf("a long progress text is not cut: %q", l)
		}
	}
}

func TestRunsDockShowsAFailedUpdate(t *testing.T) {
	withColour(t)
	m := progressFixture()
	m.data.runs[0].PRAt = time.Now().Add(-14 * time.Minute).Unix()
	m.data.runs[0].UpdateFailed = "HTTP 403"
	view := m.View()
	if !strings.Contains(ansi.Strip(view), "PR #142 draft · updated 14m ago · last update failed: HTTP 403") {
		t.Errorf("no failed update:\n%s", ansi.Strip(view))
	}
	if !strings.Contains(view, stRed.Render(" · last update failed: HTTP 403")) {
		t.Error("the failure is not red")
	}
	// A backoff shows when cue tries again, in dim (ux.md S3, GitHub's write limit). With
	// the failure too, the line is wider than 80 columns and wraps, so clear the failure.
	next := time.Now().Add(4 * time.Minute).Unix()
	m.data.runs[0].UpdateFailed = ""
	m.data.runs[0].NextUpdate = next
	want := " · next update " + time.Unix(next, 0).Format("15:04")
	if view := m.View(); !strings.Contains(view, stDim.Render(want)) {
		t.Errorf("no dim %q:\n%s", want, ansi.Strip(view))
	}
}

func TestRunsDockShowsTheNextAttemptOfAFailedRun(t *testing.T) {
	m := progressFixture()
	r := &m.data.runs[0]
	next := time.Now().Add(10 * time.Minute).Unix()
	r.Status, r.Ended, r.Reason, r.NextAttempt = store.RunFailed, time.Now().Unix(), "the council wrote no out/doc.md", next
	view := strings.Join(lines(m), "\n")
	want := "✗ the council wrote no out/doc.md · next attempt " + time.Unix(next, 0).Format("15:04")
	if !strings.Contains(view, want) || !strings.Contains(view, "PR #142 draft") {
		t.Errorf("no %q or PR line:\n%s", want, view)
	}
	// A done run's PR is ready for review: no "draft".
	r.Status, r.Reason, r.NextAttempt = store.RunDone, "", 0
	if view := strings.Join(lines(m), "\n"); strings.Contains(view, "draft") || !strings.Contains(view, "PR #142 · updated") {
		t.Errorf("a done run's PR line:\n%s", view)
	}
}

func TestPRName(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/cue/pull/142":  "PR #142",
		"https://github.com/acme/cue/pull/142/": "PR #142",
		"https://example.com/review/7":          "https://example.com/review/7",
		"https://github.com/acme/cue/pull/x":    "https://github.com/acme/cue/pull/x",
	} {
		if got := prName(in); got != want {
			t.Errorf("prName(%q) = %q, want %q", in, got, want)
		}
	}
}
