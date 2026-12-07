package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// runsFixture is the top level on its Runs tab, with runs in every state, newest first
// as the daemon sends them.
func runsFixture() model {
	now := time.Now().Unix()
	m := fixture()
	m.started = true
	m.screen = scRuns
	m.data.runs = []store.Run{
		{ID: "r1", Job: "qa-stream", Kind: store.KindRun, Status: store.RunRunning, Started: now - 10, Title: "QA deploy-7: 0010, 0011"},
		{ID: "a2", Job: "qa-long", Kind: store.KindAttach, Status: store.RunRunning, Started: now - 20, Title: "QA deploy-5: 0008", Parent: "r6"},
		{ID: "r3", Job: "ask-open", Kind: store.KindRun, Status: store.RunDone, NeedsYou: true, Started: now - 40, Ended: now - 38, Cost: 0.10, Title: "QA deploy-8: 0011"},
		{ID: "r4", Job: "broken", Kind: store.KindRun, Status: store.RunFailed, Started: now - 50, Ended: now - 48, Cost: 0.09,
			Title: "Show the move count on the card page", Reason: "The build of card 0010 failed: TestServeMove expects 303 and gets 500."},
		{ID: "r5", Job: "ask", Kind: store.KindReply, Status: store.RunDone, Started: now - 60, Ended: now - 59, Cost: 0.12, Title: "QA deploy-6: 0009", Parent: "r7"},
		{ID: "r6", Job: "qa-long", Kind: store.KindRun, Status: store.RunDone, Started: now - 70, Ended: now - 67, Cost: 0.15, Title: "QA deploy-5: 0008", Summary: "6 checks, 0 cards filed"},
	}
	m.data.inbox = []daemon.InboxRow{{Kind: "needs_you", Ref: "run:r3", Run: "r3", Job: "ask-open",
		Questions: []daemon.InboxQuestion{{Question: "Should the gate copy `bin/board` into the QA folder?"}}}}
	return m
}

func lines(m model) []string { return strings.Split(ansi.Strip(m.View()), "\n") }

// A run with a four-line outcome shows only the first line, and an old plain summary shows
// on one line.
func TestRunDockShowsOnlyTheOutcomeLine(t *testing.T) {
	m := runsFixture()
	m.w, m.h = 110, 30
	outcome := "Wrote the spec for CUE-25\nresult: https://example.com/pull/9\nnot done: no screenshots\nwaits: refuse an empty outcome?"
	dock := strings.Join(m.runDock(store.Run{ID: "r8", Job: "spec", Kind: store.KindRun, Status: store.RunDone, Summary: outcome}), "\n")
	dock = ansi.Strip(dock)
	if !strings.Contains(dock, "Wrote the spec for CUE-25") {
		t.Fatalf("no outcome line:\n%s", dock)
	}
	for _, s := range []string{"result:", "not done:", "waits:", "no screenshots"} {
		if strings.Contains(dock, s) {
			t.Errorf("the dock shows %q:\n%s", s, dock)
		}
	}
	old := ansi.Strip(strings.Join(m.runDock(store.Run{ID: "r9", Job: "qa", Kind: store.KindRun, Status: store.RunDone, Summary: "6 checks\n0 cards filed"}), "\n"))
	if !strings.Contains(old, "6 checks 0 cards filed") {
		t.Fatalf("an old summary is not on one line:\n%s", old)
	}
}

func TestRunsTabListsEveryRunNewestFirst(t *testing.T) {
	for _, w := range []int{80, 110, 160} {
		m := runsFixture()
		m.w, m.h = w, 30
		ls := lines(m)
		at := func(s string) int {
			for i, l := range ls {
				if strings.Contains(l, s) {
					return i
				}
			}
			return -1
		}
		// Each row comes below the one before it.
		from := 0
		for _, s := range []string{"QA deploy-7", "attach · QA deploy-5", "QA deploy-8", "Show the move count", "reply · QA deploy-6", "QA deploy-5: 0008"} {
			i := from
			for i < len(ls) && !strings.Contains(ls[i], s) {
				i++
			}
			if i == len(ls) {
				t.Errorf("%d wide: %q is not below line %d:\n%s", w, s, from, strings.Join(ls, "\n"))
				break
			}
			from = i + 1
		}
		for _, s := range []string{"[Runs · 2 running]", "WHEN", "WHAT", "STATUS", "question", "failed", "running"} {
			if at(s) < 0 {
				t.Errorf("%d wide: no %q:\n%s", w, s, strings.Join(ls, "\n"))
			}
		}
		// No row is wider than the screen, and the cost is whole where it shows.
		for _, l := range ls {
			if lipgloss.Width(l) > w {
				t.Errorf("%d wide: a line is %d wide: %q", w, lipgloss.Width(l), l)
			}
			if strings.Contains(l, "$0.…") || strings.Contains(l, "CO…") {
				t.Errorf("%d wide: a cut cost: %q", w, l)
			}
		}
		if w >= 110 && at("$0.10") < 0 {
			t.Errorf("%d wide: the cost column is missing", w)
		}
	}
}

func TestRunsStatusColours(t *testing.T) {
	withColour(t)
	m := runsFixture()
	if got := runStatus(m.data.runs[2]); got != stAmber.Render("question") {
		t.Errorf("a question is %q, want amber", got)
	}
	if got := runStatus(m.data.runs[3]); got != stRed.Render("failed") {
		t.Errorf("a failure is %q, want red", got)
	}
	if got := runStatus(m.data.runs[5]); got != stDim.Render("done") {
		t.Errorf("a done run is %q, want dim", got)
	}
}

func TestRunsDock(t *testing.T) {
	m := runsFixture()
	m.cursor[scRuns] = 2
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "run r3 · ask-open") || !strings.Contains(view, "? Should the gate copy bin/board into the QA folder?") {
		t.Errorf("the dock of a question lacks the run or the question:\n%s", view)
	}
	if !strings.Contains(view, "[⏎] open  [r] reply") {
		t.Errorf("a question's keys are not ⏎ then r:\n%s", view)
	}
	m.cursor[scRuns] = 3
	if view := ansi.Strip(m.View()); !strings.Contains(view, "✗ The build of card 0010 failed") || !strings.Contains(view, "[R] retry") {
		t.Errorf("the dock of a failure lacks its reason or R:\n%s", view)
	}
	// An ended attach is not a failure: its reason has no ✗.
	m.data.runs[1].Status, m.data.runs[1].Reason, m.data.runs[1].Ended = store.RunDone, "claude exited without a result", time.Now().Unix()
	m.cursor[scRuns] = 1
	if view := ansi.Strip(m.View()); !strings.Contains(view, "claude exited without a result") || strings.Contains(view, "✗ claude exited") {
		t.Errorf("an ended attach shows its reason as a failure:\n%s", view)
	}
}

func TestRunsEnterOpensAndEscReturns(t *testing.T) {
	m := runsFixture()
	m.c = &client.Client{}
	m.cursor[scRuns] = 3
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = nm.(model)
	if m.screen != scRun || m.runID != "r4" {
		t.Fatalf("⏎ opened screen %v run %q, want the Run view of r4", m.screen, m.runID)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(model)
	if m.screen != scRuns || m.cur() != 3 {
		t.Errorf("esc went to screen %v row %d, want the Runs tab on row 3", m.screen, m.cur())
	}
}

func TestRunsFilterBelongsToTheList(t *testing.T) {
	m := runsFixture()
	nm, _ := m.Update(filterMsg("failed"))
	m = nm.(model)
	if n := len(m.runList()); n != 1 {
		t.Fatalf("the filter failed leaves %d runs, want 1", n)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = nm.(model)
	if m.screen != scRun || m.filter != "" {
		t.Fatalf("the Run view kept the list's filter %q", m.filter)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(model)
	if m.screen != scRuns || m.filter != "failed" {
		t.Errorf("one esc went to screen %v with filter %q, want the Runs tab with its filter back", m.screen, m.filter)
	}
	for _, f := range []string{"ask-open", "reply", "QA deploy-6", "r4"} {
		m.filter = f
		if len(m.runList()) == 0 {
			t.Errorf("the filter %q matches no run", f)
		}
	}
}

func TestRunsSelectionHoldsWhenRunsArrive(t *testing.T) {
	m := runsFixture()
	m.cursor[scRuns] = 3 // r4
	d := m.data
	d.runs = append([]store.Run{{ID: "r0", Job: "qa-long", Kind: store.KindRun, Status: store.RunRunning, Started: time.Now().Unix()}}, d.runs...)
	nm, _ := m.Update(d)
	m = nm.(model)
	if rs := m.runList(); rs[m.cur()].ID != "r4" {
		t.Errorf("a new run at the top moved the selection to %s, want r4", rs[m.cur()].ID)
	}
}

func TestRunsBeforeDataLoads(t *testing.T) {
	m := newModel(nil, nil)
	m.w, m.h = 100, 30
	m.screen = scRuns
	for _, k := range []string{"", "j", "k", "enter", "tab"} {
		if k != "" {
			nm, _ := m.Update(keyMsg(k))
			m = nm.(model)
			m.screen = scRuns
		}
		if view := ansi.Strip(m.View()); !strings.Contains(view, "Runs") {
			t.Errorf("after %q, the Runs tab before its data: %q", k, view)
		}
	}
	m.started = true
	if view := ansi.Strip(m.View()); !strings.Contains(view, "no runs yet") {
		t.Errorf("an empty Runs tab does not say so:\n%s", view)
	}
}

func TestTabSwitchesTheTopLevel(t *testing.T) {
	m := runsFixture()
	m.screen = scJobs
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	if m.screen != scRuns || len(m.back) != 0 {
		t.Fatalf("tab on Jobs went to %v with %d screens back, want Runs with none", m.screen, len(m.back))
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if nm.(model).screen != scJobs {
		t.Errorf("tab on Runs did not go back to Jobs")
	}
}

func TestJobsShowLastRunAndQuestion(t *testing.T) {
	m := runsFixture()
	m.screen = scJobs
	m.w = 140
	m.data.jobs = append(m.data.jobs,
		daemon.JobView{Name: "ask-open", Loaded: true, Trigger: "every 1h", Counts: map[string]int{store.Waiting: 1},
			State: store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}}},
		daemon.JobView{Name: "broken", Loaded: true, Trigger: "every 1h", Counts: map[string]int{},
			State: store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}}})
	view := ansi.Strip(m.View())
	for _, want := range []string{"[Jobs]", "LAST RUN", "? ask-open", "waits for you", "✗ 50s ago"} {
		if !strings.Contains(view, want) {
			t.Errorf("the Jobs tab lacks %q:\n%s", want, view)
		}
	}
}

func TestRunListKeysAndWidths(t *testing.T) {
	m := runsFixture()
	// A running attach: open and cancel, no take over.
	m.cursor[scRuns] = 1
	if keys := strings.Join(m.footer(), " "); !strings.Contains(keys, "[⏎] open  [x] cancel") || strings.Contains(keys, "take over") {
		t.Errorf("a running attach offers %q", keys)
	}
	// The Job screen's run list puts ⏎ first, as the top Runs tab does.
	m.screen, m.tab, m.job = scJob, tabRuns, "broken"
	m.data.runs = m.data.runs[3:4]
	m.cursor[scJob] = 0
	if keys := strings.Join(m.footer(), " "); !strings.HasPrefix(ansi.Strip(keys), "[⏎] open  [R] retry") {
		t.Errorf("the Job screen's run keys are %q, want ⏎ first", ansi.Strip(keys))
	}
	// On a wide screen WHAT stops at 72 columns, so the status stays near the title.
	m = runsFixture()
	m.w = 200
	for _, l := range lines(m) {
		if i, j := strings.Index(l, "Show the move count"), strings.Index(l, "failed"); i >= 0 && j-i > 76 {
			t.Errorf("the status is %d columns after the title: %q", j-i, l)
		}
	}
	// The key bars of the top level fit on one line at 80 columns.
	for _, scr := range []screen{scJobs, scRuns} {
		m = runsFixture()
		m.w, m.screen = 80, scr
		m.cursor[scRuns] = 3
		if f := m.footer(); len(f) != 1 {
			t.Errorf("screen %v at 80 columns: the key bar takes %d lines: %q", scr, len(f), f)
		}
	}
}

func TestLastRunIsTheNewestEndedRun(t *testing.T) {
	m := runsFixture()
	// qa-long's newest run is a running attach: LAST RUN is the done run below it.
	if got := ansi.Strip(m.lastRun("qa-long")); !strings.HasPrefix(got, "✓ ") {
		t.Errorf("qa-long's last run = %q, want the done run", got)
	}
	if got := m.lastRun("qa-stream"); got != "" {
		t.Errorf("a job with only a running run has last run %q, want none", got)
	}
}

func TestRunsTooltipAndQuietLastRun(t *testing.T) {
	m := runsFixture()
	m.cursor[scRuns] = 2 // the question
	if h := m.hint(); !strings.Contains(h, "inbox too") || !strings.Contains(h, "r replies") {
		t.Errorf("a question's tooltip is %q", h)
	}
	m.cursor[scRuns] = 5 // a done run: the key bar says ⏎ open already
	if h := m.hint(); h != "" {
		t.Errorf("a done run's tooltip is %q, want none", h)
	}
	withColour(t)
	if got := m.lastRun("broken"); strings.Contains(got, stRed.Render("✗")) || !strings.HasPrefix(ansi.Strip(got), "✗ ") {
		t.Errorf("LAST RUN = %q, want a plain ✗", got)
	}
	m.screen, m.tab = scJob, tabRuns
	if first := strings.Split(m.View(), "\n")[2]; strings.HasSuffix(ansi.Strip(first), " ") {
		t.Errorf("the Job screen's tab line ends in spaces: %q", ansi.Strip(first))
	}
}
