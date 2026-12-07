package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func statsFixture() model {
	m := fixture()
	now := time.Now()
	from := dayStart(now.AddDate(0, 0, -29))
	daily := make([]float64, 30)
	daily[29], daily[20], daily[10] = 0.6, 0.3, 0.1
	runs := []stats.Run{
		{ID: "r2", Job: "build", Kind: "run", Status: store.RunDone, Key: "card:1", Title: "Card one", Started: now.Unix() - 60, Ended: now.Unix(), Seconds: 60,
			Cost: 0.35, Startup: 35000, StartupCost: 0.14, Output: 6000, Turns: 20, Tools: 18, Source: "events"},
		{ID: "r1", Job: "build", Kind: "run", Status: store.RunFailed, Reason: "the PR is a draft", Key: "card:1", Title: "Card one",
			Started: now.Unix() - 3600, Seconds: 30, Cost: 0.2, Startup: 30000, StartupCost: 0.12, Turns: 3, Refused: 3, Source: "events",
			Denied: []stats.Count{{Call: "Bash git commit", N: 2}, {Call: "Bash curl", N: 1}}},
		{ID: "a1", Job: "build", Kind: "attach", Status: store.RunDone, Key: "card:1", Started: now.Unix() - 30, Source: "none"},
	}
	m.data.stats = &stats.Report{
		From: from.Unix(), Until: now.Unix(), Daily: daily,
		Total: stats.Sum{Runs: 3, Failed: 1, FailedCost: 0.2, Refused: 3, Cost: 0.55, StartupCost: 0.26, Startup: 65000},
		Jobs: []stats.Job{{Job: "build", Sum: stats.Sum{Runs: 3, Failed: 1, Cost: 0.55, StartupCost: 0.26, Refused: 3}, Daily: daily,
			MostRefused: []stats.Count{{Call: "Bash git commit", N: 2}}}},
		Items: []stats.Item{{Key: "card:1", Title: "Card one", Status: store.Waiting, Jobs: []string{"build"}, Retries: 1,
			Sum: stats.Sum{Runs: 3, Cost: 0.55, Refused: 3}}},
		Days: []stats.Day{{Day: now.Format("2006-01-02"), Start: dayStart(now).Unix(), Sum: stats.Sum{Runs: 3, Cost: 0.55}}},
		Runs: runs,
	}
	m.screen = scStats
	m.back = []screen{scJobs}
	return m
}

func key1(m model, k string) model {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	nm, _ := m.Update(msg)
	return nm.(model)
}

func TestStatsPage(t *testing.T) {
	m := statsFixture()
	view := ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"Stats  by [job] item day run", "last 30 days", "$0.55 in 3 runs", "start-up 47% of the cost",
		"1 failed", "3 refused", "cost a day", "max $0.60", "START-UP", "COST A DAY", "refused most  ×2 Bash git commit",
		"[⏎] items", "[tab] by item", "f period"} {
		if !strings.Contains(view, want) {
			t.Errorf("by job: no %q in\n%s", want, view)
		}
	}
	m = key1(m, "tab")
	view = ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"[item]", "card:1", "Card one", "RETRIES", "open", "[⏎] runs"} {
		if !strings.Contains(view, want) {
			t.Errorf("by item: no %q", want)
		}
	}
	m = key1(m, "tab")
	m = key1(m, "tab")
	view = ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"[run]", "r2", "attach", "1m00s", "$0.35", "35.0k", "[⏎] open run"} {
		if !strings.Contains(view, want) {
			t.Errorf("by run: no %q", want)
		}
	}
	// The failed run: its reason, its token use, and its refusals counted once each.
	m.cursor[scStats] = 1
	view = ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"✗ failed · the PR is a draft", "denied  ×2 Bash git commit", "denied  Bash curl"} {
		if !strings.Contains(view, want) {
			t.Errorf("failed run detail: no %q in\n%s", want, view)
		}
	}
	// A run without a record shows a right-aligned n/a, not zeros, at 110 and 80 columns.
	for _, w := range []int{110, 80} {
		m.w = w
		for _, l := range strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n") {
			if strings.Contains(l, " a1 ") && (!strings.Contains(l, "   n/a") || strings.Contains(l, "$0.00")) {
				t.Errorf("w=%d: the attach row without a record: %q", w, l)
			}
		}
	}
	m.w = 120
	m.cursor[scStats] = 2
	if view = ansiRe.ReplaceAllString(m.View(), ""); !strings.Contains(view, "cue recorded no token use") {
		t.Errorf("attach detail:\n%s", view)
	}
}

func TestStatsDrill(t *testing.T) {
	m := statsFixture()
	m = key1(m, "enter")
	if m.sv.Job != "build" || m.sv.Pivot != pvItem || len(m.sback) != 1 {
		t.Fatalf("enter on a job: %+v", m.sv)
	}
	// Inside a job, tab offers the pivots below it only.
	if got := m.sv.pivots(); len(got) != 3 || got[0] != pvItem {
		t.Fatalf("pivots in a job = %v", got)
	}
	m.data.stats = statsFixture().data.stats
	if !strings.Contains(ansiRe.ReplaceAllString(m.View(), ""), "Stats  build › by [item] day run") {
		t.Errorf("title in a job:\n%s", m.View())
	}
	m = key1(m, "enter")
	if m.sv.Item != "card:1" || m.sv.Pivot != pvRun {
		t.Fatalf("enter on an item: %+v", m.sv)
	}
	m.data.stats = statsFixture().data.stats
	if keys := strings.Join(m.footer(), " "); strings.Contains(keys, "[tab]") {
		t.Errorf("an item has only runs, yet tab is offered: %q", keys)
	}
	m = key1(m, "enter")
	if m.screen != scRun || m.runID != "r2" {
		t.Fatalf("enter on a run: screen %v run %q", m.screen, m.runID)
	}
	m = key1(m, "esc")
	m = key1(m, "esc")
	m = key1(m, "esc")
	if m.screen != scStats || m.sv.Job != "" || m.sv.Pivot != pvJob || len(m.sback) != 0 {
		t.Fatalf("esc did not go back up: %v %+v", m.screen, m.sv)
	}
	m = key1(m, "f")
	if m.period != 1 || periodWords(m.period) != "last 7 days" {
		t.Fatalf("f: period %d", m.period)
	}
}

// The strip follows the filter, and the key bar keeps one line at narrow widths.
func TestStatsFilterAndNarrow(t *testing.T) {
	m := statsFixture()
	m.sv.Pivot = pvRun
	m.filter = "r2"
	view := ansiRe.ReplaceAllString(m.View(), "")
	if !strings.Contains(view, "$0.35 in 1 run") {
		t.Errorf("the strip ignores the filter:\n%s", view)
	}
	m.filter = ""
	for _, w := range []int{50, 64, 80, 110} {
		m.w, m.h = w, 16
		if keys := m.footer(); len(keys) != 1 || !strings.Contains(keys[0], "? keys") {
			t.Errorf("w=%d: key bar %q", w, keys)
		}
		for _, l := range strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n") {
			if strings.HasSuffix(strings.TrimRight(l, " "), "·") || strings.HasSuffix(strings.TrimRight(l, " "), "· …") {
				t.Errorf("w=%d: a line ends in a separator: %q", w, l)
			}
		}
	}
}
