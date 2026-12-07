package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

const gapStream = `{"type":"assistant","timestamp":"2026-11-04T20:00:00Z","message":{"content":[{"type":"tool_use"}]}}
{"type":"user","timestamp":"2026-11-04T20:00:01Z","message":{"content":[{"type":"tool_result","content":"ok"}]}}
{"type":"assistant","timestamp":"2026-11-04T20:00:05Z","message":{"content":[{"type":"text","text":"First I read the cards."}]}}
{"type":"assistant","timestamp":"2026-11-04T20:00:06Z","message":{"content":[{"type":"tool_use"},{"type":"tool_use"}]}}
{"type":"user","timestamp":"2026-11-04T20:00:07Z","message":{"content":[{"type":"tool_result","is_error":true,"content":"cue guard refused (mcp): not in the policy"}]}}
{"type":"user","timestamp":"2026-11-04T20:00:08Z","message":{"content":[{"type":"tool_result","is_error":true,"content":[{"type":"text","text":"Exit code 1"}]}]}}
{"type":"assistant","timestamp":"2026-11-04T20:02:15Z","message":{"content":[{"type":"text","text":"The board page works."}]}}
{"type":"assistant","timestamp":"2026-11-04T20:02:16Z","message":{"content":[{"type":"text","text":"Right after."}]}}
{"type":"assistant","timestamp":"2026-11-04T20:02:20Z","message":{"content":[{"type":"tool_use"}]}}
{"type":"assistant","timestamp":"2026-11-04T20:02:30Z","message":{"content":[{"type":"text","text":"Done: no bugs."}]}}
{"type":"result","timestamp":"2026-11-04T20:02:31Z","result":"Done: no bugs."}
`

func TestGapsBetweenMessages(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(gapStream), 0o644)
	ev := readRunEvents(dir)
	if len(ev.Notes) != 3 || ev.Result != "Done: no bugs." {
		t.Fatalf("notes %q, result %q", ev.Notes, ev.Result)
	}
	want := []gap{{Calls: 1, Took: 5e9}, {Calls: 2, Refused: 1, Took: 130e9}, {Took: 1e9}}
	for i, g := range want {
		if ev.Gaps[i] != g {
			t.Errorf("gap %d = %+v, want %+v", i, ev.Gaps[i], g)
		}
	}
	// The result repeats the last note: the work before that note goes in front of it.
	if ev.Tail != (gap{Calls: 1, Took: 14e9}) {
		t.Errorf("tail = %+v", ev.Tail)
	}

	m := fixture()
	m.w, m.h = 100, 40
	m.screen = scRun
	m.data.run = &runDetail{Run: store.Run{ID: "r1", Job: "qa", Kind: store.KindRun, Status: store.RunDone}}
	m.data.msg = ev
	var lines []string
	for _, l := range m.messageLines() {
		lines = append(lines, strings.TrimSpace(ansi.Strip(l)))
	}
	got := strings.Join(lines, "\n")
	// Each message, then a blank line, a divider and a blank line before the next one.
	wantLines := []string{
		"── 1 tool call · 5s ──", "", "First I read the cards.",
		"", "── 2 tool calls · 1 refused · 2m10s ──", "", "The board page works.",
		"", "── 1s ──", "", "Right after.",
		"", "── 1 tool call · 14s ──", "", "Done: no bugs.",
	}
	if len(lines) != len(wantLines) {
		t.Fatalf("message pane has %d lines, want %d:\n%s", len(lines), len(wantLines), got)
	}
	for i, w := range wantLines {
		if l := lines[i]; w == "" && l != "" || w != "" && !strings.Contains(l, w) {
			t.Errorf("line %d = %q, want %q", i, l, w)
		}
	}
	// The divider's text is in the middle of its rule.
	div := ansi.Strip(gapLine(gap{Calls: 3, Took: 3e9}, 80))
	l, r := strings.Index(div, " 3"), strings.LastIndex(div, "s ")
	if left, right := strings.Count(div[:l], "─"), strings.Count(div[r:], "─"); left < 10 || left-right > 1 || right-left > 1 {
		t.Errorf("divider not centred: %q (%d left, %d right)", div, left, right)
	}
	if w := ansi.StringWidth(div); w != 80 {
		t.Errorf("divider is %d wide, want 80", w)
	}
}

func TestNoGapLineForNothing(t *testing.T) {
	if l := gapLine(gap{Took: 400e6}, 80); l != "" {
		t.Errorf("a gap under a second with no calls = %q, want nothing", l)
	}
}
