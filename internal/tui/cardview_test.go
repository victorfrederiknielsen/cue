package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// cardModel is devCueModel with the cursor on the row of job name.
func cardModel(t *testing.T, w, h int, name string) model {
	t.Helper()
	m := devCueModel(w, h)
	for i, n := range rowNames(m.jobRows()) {
		if n == "J:"+name {
			m.cursor[scJobs], m.job = i, name
		}
	}
	if m.job != name {
		t.Fatalf("no row for job %s", name)
	}
	return m
}

func sampleCard(name string) *card.Card {
	j := &job.Job{Name: name, Description: "Builds each Ready task that has a spec.", Skill: "build", Model: "sonnet", Permission: "auto",
		Gate:   &job.Gate{File: name + ".gate.ts"},
		Policy: job.Policy{Commands: []string{"ls", "cat"}},
		Limit:  job.Limit{MaxRuns: 2, MaxItems: 1}}
	d := &gate.CardDecl{
		Kinds:   []gate.CardKind{{Name: "build", Match: "^b$", Starts: "the task is Ready"}},
		Refuses: []gate.CardRefuse{{ID: "path", Prefix: "refused: ", Text: "a file outside the allowed paths"}},
	}
	c := card.Build(j, d, nil, nil)
	return &c
}

// v opens the card of the job under the cursor, f toggles the full card, esc closes it, and
// no line is wider than the screen.
func TestCardScreen(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {100, 30}} {
		w, h := sz[0], sz[1]
		m := cardModel(t, w, h, "build")
		m = pressJ(t, m, "v")
		if m.screen != scCard || m.job != "build" {
			t.Fatalf("%dx%d: after v: screen %v, job %q", w, h, m.screen, m.job)
		}
		// Before the card loads, the screen says so.
		if v := ansi.Strip(m.View()); !strings.Contains(v, "loading the card") {
			t.Errorf("%dx%d: no loading line:\n%s", w, h, v)
		}
		m.data.card, m.data.cardOf = sampleCard("build"), "build"
		view := ansi.Strip(m.View())
		for _, want := range []string{"job:build", "ITEMS", "RUN", "PASS", "LIMITS", "HAND-OVER", "a file outside the allowed paths"} {
			if !strings.Contains(view, want) {
				t.Errorf("%dx%d: no %q in:\n%s", w, h, want, view)
			}
		}
		lines := strings.Split(view, "\n")
		if len(lines) > h {
			t.Errorf("%dx%d: %d lines", w, h, len(lines))
		}
		for _, l := range lines {
			if n := ansi.StringWidth(l); n > w {
				t.Errorf("%dx%d: a line is %d columns wide: %q", w, h, n, l)
			}
		}
		// f shows the full card, and f again the short one.
		m = pressJ(t, m, "f")
		if !m.cardFull {
			t.Errorf("%dx%d: f did not show the full card", w, h)
		}
		if got := strings.Join(m.cardLines(), "\n"); !strings.Contains(got, "  commands ls") {
			t.Errorf("%dx%d: the full card has no command list:\n%s", w, h, got)
		}
		m = pressJ(t, m, "f")
		if got := strings.Join(m.cardLines(), "\n"); strings.Contains(got, "  commands ls") {
			t.Errorf("%dx%d: the short card lists commands:\n%s", w, h, got)
		}
		// esc returns to the Jobs tab with the same row.
		m = pressJ(t, m, "esc")
		if m.screen != scJobs || m.job != "build" {
			t.Errorf("%dx%d: after esc: screen %v, job %q", w, h, m.screen, m.job)
		}
	}
}

// The key shows only on a job row that has a card.
func TestCardKeyOnlyOnAJobRow(t *testing.T) {
	// A job row lists v when the bar fits on one line.
	m := cardModel(t, 100, 30, "build")
	acts, _ := m.keys()
	if !strings.Contains(keyLabels(acts), "v card") {
		t.Errorf("job row: keys %q", keyLabels(acts))
	}
	// A heading row does not list it, and v does nothing there.
	h := devCueModel(100, 30)
	h.cursor[scJobs] = 0
	if r, ok := h.selRow(); !ok || r.head == nil {
		t.Fatal("row 0 is not a heading")
	}
	acts, _ = h.keys()
	if strings.Contains(keyLabels(acts), "v card") {
		t.Errorf("heading row: keys %q", keyLabels(acts))
	}
	if h = pressJ(t, h, "v"); h.screen != scJobs {
		t.Errorf("v on a heading opened screen %v", h.screen)
	}
	// A card for another job is not shown.
	m = pressJ(t, m, "v")
	m.data.card, m.data.cardOf = sampleCard("triage"), "triage"
	if lines := m.cardLines(); lines != nil {
		t.Errorf("a card of another job shows: %q", lines)
	}
	// A job that is not loaded has no card.
	u := devCueModel(100, 30)
	for i := range u.data.jobs {
		if u.data.jobs[i].Name == "triage" {
			u.data.jobs[i].Loaded = false
		}
	}
	for i, n := range rowNames(u.jobRows()) {
		if n == "J:triage" {
			u.cursor[scJobs], u.job = i, "triage"
		}
	}
	acts, _ = u.keys()
	if strings.Contains(keyLabels(acts), "v card") {
		t.Errorf("a job that is not loaded: keys %q", keyLabels(acts))
	}
	if u = pressJ(t, u, "v"); u.screen != scJobs {
		t.Errorf("v on a job that is not loaded opened screen %v", u.screen)
	}
}
