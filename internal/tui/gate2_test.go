package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func TestPreparingItemsAndHookRows(t *testing.T) {
	now := time.Now().Unix()
	m := fixture()
	m.screen, m.tab = scJob, tabItems
	m.data.items = []store.Item{
		{ID: "ip1", Status: store.Preparing, SourceID: "pr:acme/web#7", Title: "Review web#7", Hook: "prepare", Attempts: 1,
			HookError: "prepare failed: git fetch: timeout", HookNextAt: now + 40},
		{ID: "ir1", Status: store.Ready, SourceID: "pr:acme/web#8", Title: "Review web#8"},
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"◌", "preparing", "Review web#7"} {
		if !strings.Contains(view, want) {
			t.Errorf("items view lacks %q:\n%s", want, view)
		}
	}
	// Ready comes before preparing: the queue works on ready items first.
	if strings.Index(view, "Review web#8") > strings.Index(view, "Review web#7") {
		t.Error("a preparing item is above a ready one")
	}
	m.cursor[m.screen] = 1
	if h := m.hint(); !strings.Contains(h, "prepare failed: git fetch: timeout (try 1)") || !strings.Contains(h, "next try in ") ||
		!strings.HasSuffix(h, "cue logs item:ip1 shows the output") {
		t.Errorf("hint = %q", h)
	}
	for _, it := range []store.Item{
		{ID: "ie1", Status: store.Done, Hook: "ended", HookError: "ended failed: boom", HookAttempts: 1, HookNextAt: now + 40},
		{ID: "ie2", Status: store.Done, Hook: "ended", HookError: "ended failed: boom", HookAttempts: store.MaxEndedTries},
	} {
		if h := itemHint(it); !strings.HasPrefix(h, "ended failed: boom · ") || !strings.HasSuffix(h, "cue logs item:"+it.ID+" shows the output") {
			t.Errorf("ended hint = %q", h)
		}
	}
	if ks := itemKeys(m.data.items[0]); len(ks) != 2 || ks[0].k != "R" || ks[1].k != "d" {
		t.Errorf("keys = %+v", ks)
	}
	if !strings.Contains(strings.Join(helpLines(120), "\n"), "◌ preparing") {
		t.Error("the legend lacks preparing")
	}

	// The gate log shows hook runs with their hook and item.
	m.tab = tabChecks
	m.data.checks = []store.GateCheck{{At: now, Result: "prepared", Summary: "Review web#7", Hook: "prepare", Item: "ip1"},
		{At: now, Result: "failed", Error: "ended failed: rm: busy", Hook: "ended", Item: "ix9"}}
	view = ansi.Strip(m.View())
	for _, want := range []string{"prepare", "prepared", "item ip1", "ended", "ended failed: rm: busy"} {
		if !strings.Contains(view, want) {
			t.Errorf("gate log lacks %q:\n%s", want, view)
		}
	}

	// An ended hook that failed 5 times is an inbox row with R.
	m.screen = scInbox
	m.data.inbox = []daemon.InboxRow{{Kind: "ended_failed", Ref: "item:ix9", Job: "listen-team-review", Title: "Review web#5",
		Detail: "pr:acme/web#5 · the ended hook failed 5 times: rm: busy · retry runs it again; cue item clean item:ix9 removes the folder without it"}}
	m.cursor[scInbox] = 0
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "ended failed") || !strings.Contains(view, "[R] retry") {
		t.Errorf("inbox view:\n%s", view)
	}
	if h := m.hint(); !strings.Contains(h, "cue item clean item:ix9") {
		t.Errorf("inbox hint = %q", h)
	}
}

// The detail line of an item shows the counters of its scope as "scope name n/limit", or
// "scope name n" when the job sets no limit.
func TestItemDetailShowsTheCounters(t *testing.T) {
	m := fixture()
	m.screen, m.tab = scJob, tabItems
	m.data.items = []store.Item{
		{ID: "ic1", Status: store.Ready, SourceID: "CUE-1:fix@aaaa", Title: "CUE-1 fix CI, round 2", Scope: "CUE-1#5",
			Counters: []store.ItemCounter{{Name: "fixes", Value: 2, Limit: 3}, {Name: "merges", Value: 1}}},
		{ID: "ic2", Status: store.Stuck, SourceID: "CUE-2:fix@bbbb", Title: "CUE-2 fix CI", Scope: "CUE-2#6", Error: "counter fixes for CUE-2#6 reached 3",
			Counters: []store.ItemCounter{{Name: "fixes", Value: 4, Limit: 3}}},
		{ID: "ic3", Status: store.Ready, SourceID: "plain", Title: "No scope"},
	}
	items := m.filteredItems()
	pos := map[string]int{}
	for i, it := range items {
		pos[it.ID] = i
	}
	hintOf := func(id string) string {
		m.cursor[m.screen] = pos[id]
		return m.hint()
	}
	if h := hintOf("ic1"); h != "counters CUE-1#5 fixes 2/3, CUE-1#5 merges 1" {
		t.Errorf("ready item hint = %q", h)
	}
	if h := hintOf("ic2"); h != "cue does not retry it by itself · counters CUE-2#6 fixes 4/3" {
		t.Errorf("stuck item hint = %q", h)
	}
	if h := hintOf("ic3"); strings.Contains(h, "counters") {
		t.Errorf("an item with no scope has hint %q", h)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "CUE-1 fix CI, round 2") {
		t.Errorf("items view:\n%s", view)
	}
	m.cursor[m.screen] = pos["ic1"]
	if view := ansi.Strip(m.View()); !strings.Contains(view, "counters CUE-1#5 fixes 2/3") {
		t.Errorf("the detail block lacks the counters:\n%s", view)
	}
	for _, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		if w := ansi.StringWidth(line); w > m.w {
			t.Errorf("line is %d wide, screen is %d: %q", w, m.w, line)
		}
	}
}
