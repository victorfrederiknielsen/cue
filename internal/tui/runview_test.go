package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

func runningFixture() model {
	now := time.Now().Unix()
	m := fixture()
	m.w, m.h = 100, 30
	m.screen = scRun
	m.runTab, m.toolsFollow = runMessage, true
	m.data.run = &runDetail{
		Run:   store.Run{ID: "r1", Job: "qa", Kind: store.KindRun, Status: store.RunRunning, Probe: true, Started: now - 60},
		Items: []store.Item{{ID: "i1", Status: store.Started, Title: "QA deploy-7", SourceID: "deploy:abc"}},
	}
	m.data.msg = runEvents{Notes: []string{"I'm QA-ing deploy-7.", "Card 9001 renders."}}
	for i := 1; i <= 5; i++ {
		m.data.run.Audit = append(m.data.run.Audit, store.Egress{ID: int64(i), At: now, Tool: "mcp__playwright__browser_navigate",
			Decision: "allow", Input: fmt.Sprintf(`{"url":"http://127.0.0.1:7471/card/%d"}`, i)})
	}
	return m
}

// paneLines are the screen lines of the Message pane: from the tab rule to the status lines.
func paneLines(view string) []string {
	lines := strings.Split(ansi.Strip(view), "\n")
	for i, l := range lines {
		if strings.Contains(l, "[Message]") {
			return lines[i+2:]
		}
	}
	return nil
}

func TestMessagePaneHoldsStill(t *testing.T) {
	m := runningFixture()
	before := paneLines(m.View())
	// The run goes on: more notes, more calls.
	for i := 0; i < 40; i++ {
		m.data.msg.Notes = append(m.data.msg.Notes, fmt.Sprintf("Card %d renders; checked %d pages so far.", 9000+i, i))
		m.data.run.Audit = append(m.data.run.Audit, store.Egress{ID: int64(100 + i), At: time.Now().Unix(), Tool: "Bash", Decision: "allow",
			Input: `{"command":"ls"}`})
	}
	after := paneLines(m.View())
	for _, want := range []string{"I'm QA-ing deploy-7.", "Card 9001 renders."} {
		i := slices.IndexFunc(before, func(l string) bool { return strings.Contains(l, want) })
		if i < 0 || before[i] != after[i] {
			t.Errorf("the line with %q moved or is missing: before %q, after %q", want, before, after)
		}
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "more lines") || !strings.Contains(view, "latest note Card 9039 renders") {
		t.Errorf("a full pane shows neither the hidden count nor the latest note:\n%s", view)
	}
	// Scrolling moves the pane by its top line; nothing else does.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if got := paneLines(nm.(model).View()); got[0] == after[0] {
		t.Errorf("j did not scroll the pane")
	}
}

func TestToolsFollowAndHold(t *testing.T) {
	m := runningFixture()
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	if m.runTab != runTools || m.cur() != 4 || !m.toolsFollow {
		t.Fatalf("tools tab of a running run: tab %d cursor %d follow %v, want the newest row and follow", m.runTab, m.cur(), m.toolsFollow)
	}
	more := func(m model) model {
		d := m.data
		run := *d.run
		run.Audit = append(append([]store.Egress(nil), run.Audit...), store.Egress{ID: 50, At: time.Now().Unix(), Tool: "Bash", Decision: "deny",
			Input: `{"command":"curl x"}`, Rule: "commands", Reason: "curl is not in the policy"})
		d.run = &run
		nm, _ := m.Update(d)
		return nm.(model)
	}
	if m = more(m); m.cur() != 5 {
		t.Errorf("following: cursor %d after a new call, want 5", m.cur())
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	m = nm.(model)
	held := m.cur()
	if m = more(m); m.cur() != held || m.toolsFollow {
		t.Errorf("held: cursor %d after a new call, want %d", m.cur(), held)
	}
}

func TestToolsTabOfFinishedRunOpensOnRefusal(t *testing.T) {
	m := runningFixture()
	m.data.run.Run.Status = store.RunDone
	m.data.run.Audit[2].Decision, m.data.run.Audit[2].Reason = "deny", "not in the policy"
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	if m.cur() != 2 || m.toolsFollow {
		t.Errorf("finished run: cursor %d follow %v, want the first refusal (2) and no follow", m.cur(), m.toolsFollow)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"✗ refused", "not in the policy", "browser navigate"} {
		if !strings.Contains(view, want) {
			t.Errorf("tools view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "mcp__playwright__browser_navigate ") && !strings.Contains(view, "✗ refused") {
		t.Errorf("rows show the raw MCP name")
	}
}

func TestMessageMarkdownAndQuestion(t *testing.T) {
	m := runningFixture()
	m.data.run.Run.Status, m.data.run.Run.NeedsYou = store.RunDone, true
	m.data.run.Items[0].Status, m.data.run.Items[0].Question = store.Waiting, "Should the gate copy bin/board into the QA folder, then I retest the moves on every page of the board?"
	m.data.msg = runEvents{Result: "**Passed**\n- Board page: four sections in the order inbox, ready, review, done, with counts in the headings.\n- `cue report done` is recorded."}
	m.w = 70
	lines := paneLines(m.View())
	text := strings.Join(lines, "\n")
	if !strings.HasPrefix(strings.TrimSpace(lines[0]), "? Should the gate") {
		t.Errorf("the question is not first:\n%s", text)
	}
	if !strings.HasPrefix(lines[1], "    ") || strings.HasPrefix(lines[1], "     ") {
		t.Errorf("the question's second line does not align under its first word: %q", lines[1])
	}
	for _, want := range []string{"  Passed", "  • Board page:", "    done, with counts", "  • cue report done is recorded."} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "**") || strings.Contains(text, "`") {
		t.Errorf("markdown marks left in the message:\n%s", text)
	}
}

func TestToolsFilter(t *testing.T) {
	m := runningFixture()
	m.data.run.Run.Status = store.RunDone
	m.data.run.Audit[3].Decision, m.data.run.Audit[3].Reason = "deny", "curl is not in the policy"
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	nm, _ = m.Update(filterMsg("refused"))
	m = nm.(model)
	if got := len(m.toolsShown()); got != 1 {
		t.Fatalf("filter refused: %d rows, want 1", got)
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "[Tools 5 · 1 refused]") || !strings.Contains(view, "filter refused") || !strings.Contains(view, "/ filter") {
		t.Errorf("the tab line or the keys do not show the filter:\n%s", view)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if nm.(model).filter != "" {
		t.Errorf("the filter outlived its tab")
	}
}

// The first frame after ⏎ on a run, or a TUI that starts on a saved Run view, comes before
// the run's data. Every tab and key must render it without the data.
func TestRunViewBeforeDataLoads(t *testing.T) {
	m := fixture()
	m.w, m.h = 100, 30
	m.screen, m.runID = scRun, "r9"
	m.data.run = nil
	for _, tab := range []int{runMessage, runTools} {
		m.runTab = tab
		view := ansi.Strip(m.View())
		if !strings.Contains(view, "loading") {
			t.Errorf("tab %d before data: %q", tab, view)
		}
		for _, k := range []string{"j", "k", "/", "tab"} {
			nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
			_ = nm.(model).View()
		}
	}
}
