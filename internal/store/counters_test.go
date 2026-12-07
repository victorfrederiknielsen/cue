package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixItem(id string, scope string, names ...string) GateItem {
	g := GateItem{ID: id, Title: id}
	for _, n := range names {
		g.Count = append(g.Count, CounterRef{Scope: scope, Name: n})
	}
	return g
}

func commitCounters(t *testing.T, s *Store, limits map[string]int, maxQueue int, items ...GateItem) CommitResult {
	t.Helper()
	_, v, _, _ := s.CursorState("j")
	res, err := s.CommitGate2("j", v, CommitOptions{KeepCursor: true, Types: "h1", Limits: limits}, items, nil, "k", maxQueue)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func counterValue(t *testing.T, s *Store, scope, name string) int {
	t.Helper()
	all, err := s.Counters("j")
	if err != nil {
		t.Fatal(err)
	}
	return all[scope][name]
}

func TestANewItemWithCountRaisesTheCounterByOne(t *testing.T) {
	s := open(t)
	commitCounters(t, s, nil, 0, fixItem("a", "CUE-1#5", "fixes"))
	if got := counterValue(t, s, "CUE-1#5", "fixes"); got != 1 {
		t.Fatalf("fixes = %d, want 1", got)
	}
	it := get(t, s, "a")
	if it.Scope != "CUE-1#5" || it.Status != Ready {
		t.Fatalf("item = scope %q status %s", it.Scope, it.Status)
	}
	// Two names in one item raise both; a name twice raises once.
	commitCounters(t, s, nil, 0, fixItem("b", "CUE-1#5", "fixes", "merges", "merges"))
	all, _ := s.Counters("j")
	if want := map[string]map[string]int{"CUE-1#5": {"fixes": 2, "merges": 1}}; !reflect.DeepEqual(all, want) {
		t.Fatalf("counters = %v, want %v", all, want)
	}
	// An item without count raises nothing, and another job has its own counters.
	commitCounters(t, s, nil, 0, GateItem{ID: "c", Title: "c"})
	if all, _ = s.Counters("j"); len(all) != 1 {
		t.Fatalf("counters = %v", all)
	}
	if other, _ := s.Counters("other"); len(other) != 0 {
		t.Fatalf("other job has counters: %v", other)
	}
}

func TestARepeatedCheckRaisesNothing(t *testing.T) {
	s := open(t)
	for i := 0; i < 3; i++ {
		res := commitCounters(t, s, nil, 0, fixItem("a", "CUE-1#5", "fixes"))
		if i > 0 && res.Ignored != 1 {
			t.Fatalf("check %d: %+v", i, res)
		}
	}
	if got := counterValue(t, s, "CUE-1#5", "fixes"); got != 1 {
		t.Fatalf("fixes = %d, want 1", got)
	}
}

func TestAReopenRaisesTheCounterAgain(t *testing.T) {
	s := open(t)
	commitCounters(t, s, nil, 0, fixItem("a", "CUE-1#5", "fixes"))
	id := claim(t, s, "r1")[0]
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "done", "", lim) })
	re := fixItem("a", "CUE-1#5", "fixes")
	re.Reopen = true
	if res := commitCounters(t, s, nil, 0, re); res.Reopened != 1 {
		t.Fatalf("reopen = %+v", res)
	}
	if got := counterValue(t, s, "CUE-1#5", "fixes"); got != 2 {
		t.Fatalf("fixes = %d, want 2", got)
	}
	// A reopen that the gate repeats while the item is ready raises nothing.
	commitCounters(t, s, nil, 0, re)
	if got := counterValue(t, s, "CUE-1#5", "fixes"); got != 2 {
		t.Fatalf("fixes = %d, want 2", got)
	}
}

func TestADeferredItemRaisesNothing(t *testing.T) {
	s := open(t)
	res := commitCounters(t, s, nil, 1, fixItem("a", "CUE-1#5", "fixes"), fixItem("b", "CUE-1#6", "fixes"))
	if res.New != 1 || res.Deferred != 1 {
		t.Fatalf("result = %+v", res)
	}
	all, _ := s.Counters("j")
	if len(all) != 1 || all["CUE-1#5"]["fixes"] != 1 {
		t.Fatalf("counters = %v", all)
	}
}

func TestARaisePastTheLimitMakesTheItemStuck(t *testing.T) {
	s := open(t)
	limits := map[string]int{"fixes": 2}
	commitCounters(t, s, limits, 0, fixItem("a", "CUE-1#5", "fixes"))
	commitCounters(t, s, limits, 0, fixItem("b", "CUE-1#5", "fixes"))
	if it := get(t, s, "b"); it.Status != Ready || it.Error != "" {
		t.Fatalf("at the limit: %s %q", it.Status, it.Error)
	}
	commitCounters(t, s, limits, 0, fixItem("c", "CUE-1#5", "fixes"))
	it := get(t, s, "c")
	if it.Status != Stuck || it.Error != "counter fixes for CUE-1#5 reached 2" {
		t.Fatalf("past the limit: %s %q", it.Status, it.Error)
	}
	if got := counterValue(t, s, "CUE-1#5", "fixes"); got != 3 {
		t.Fatalf("the value goes up past the limit: %d, want 3", got)
	}
	// A counter without a limit never makes an item stuck; another scope starts at 0.
	commitCounters(t, s, limits, 0, fixItem("d", "CUE-1#5", "merges"), fixItem("e", "CUE-1#6", "fixes"))
	if get(t, s, "d").Status != Ready || get(t, s, "e").Status != Ready {
		t.Fatal("an item without a limit, or in a new scope, is not ready")
	}
	// A stuck item with hooks does not become preparing.
	h := open(t)
	_, v, _, _ := h.CursorState("j")
	opts := CommitOptions{KeepCursor: true, Types: "h1", Hooks: both, Limits: map[string]int{"fixes": 1}}
	items := []GateItem{fixItem("x", "S", "fixes"), fixItem("y", "S", "fixes")}
	if _, err := h.CommitGate2("j", v, opts, items, nil, "k", 0); err != nil {
		t.Fatal(err)
	}
	if x, y := get(t, h, "x"), get(t, h, "y"); x.Status != Preparing || y.Status != Stuck || y.Hook != "" {
		t.Fatalf("x = %s %q, y = %s %q", x.Status, x.Hook, y.Status, y.Hook)
	}
}

func TestAReopenPastTheLimitIsStuck(t *testing.T) {
	s := open(t)
	limits := map[string]int{"fixes": 1}
	commitCounters(t, s, limits, 0, fixItem("a", "S", "fixes"))
	id := claim(t, s, "r1")[0]
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "done", "", lim) })
	re := fixItem("a", "S", "fixes")
	re.Reopen = true
	commitCounters(t, s, limits, 0, re)
	it := get(t, s, "a")
	if it.Status != Stuck || !strings.Contains(it.Error, "counter fixes for S reached 1") {
		t.Fatalf("item = %s %q", it.Status, it.Error)
	}
}

func TestACountWithABadFormRaisesNothing(t *testing.T) {
	s := open(t)
	bad := []GateItem{
		{ID: "1", Title: "t", Count: []CounterRef{{Scope: "a b", Name: "n"}}},
		{ID: "2", Title: "t", Count: []CounterRef{{Scope: "a", Name: "Bad"}}},
		{ID: "3", Title: "t", Count: []CounterRef{{Scope: "a", Name: "n"}, {Scope: "b", Name: "n"}}},
	}
	commitCounters(t, s, nil, 0, bad...)
	if all, _ := s.Counters("j"); len(all) != 0 {
		t.Fatalf("counters = %v", all)
	}
}

func TestAProtocol1CommitIgnoresCount(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{fixItem("a", "S", "fixes")}, nil)
	if all, _ := s.Counters("j"); len(all) != 0 {
		t.Fatalf("counters = %v", all)
	}
}

func TestCheckCount(t *testing.T) {
	five := fixItem("a", "s", "a", "b", "c", "d", "e")
	long := fixItem("a", strings.Repeat("x", 101), "n")
	ok := []GateItem{fixItem("a", "CUE-33#212", "fixes"), fixItem("a", "a.b_c:d@e-f#1", "n1", "n_2"), {ID: "a"}, fixItem("a", strings.Repeat("x", 100), "n")}
	for _, g := range ok {
		if err := g.CheckCount(); err != nil {
			t.Errorf("%v: %v", g.Count, err)
		}
	}
	bad := map[string]GateItem{
		"5 entries":  five,
		"two scopes": {Count: []CounterRef{{Scope: "a", Name: "n"}, {Scope: "b", Name: "n"}}},
		"bad scope":  fixItem("a", "a b", "n"),
		"newline":    fixItem("a", "a\nb", "n"),
		"no scope":   fixItem("a", "", "n"),
		"long scope": long,
		"upper name": fixItem("a", "s", "Fixes"),
		"digit name": fixItem("a", "s", "1fixes"),
		"long name":  fixItem("a", "s", strings.Repeat("n", 33)),
		"empty name": fixItem("a", "s", ""),
	}
	for name, g := range bad {
		if err := g.CheckCount(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestACountReadsFromJSON(t *testing.T) {
	var g GateItem
	if err := json.Unmarshal([]byte(`{"id":"a","title":"t","count":[{"scope":"S","name":"fixes"}]}`), &g); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.Count, []CounterRef{{Scope: "S", Name: "fixes"}}) {
		t.Fatalf("count = %v", g.Count)
	}
	// A count has no value field, so a reply cannot set or lower a count. A name that is not a string is refused.
	if err := json.Unmarshal([]byte(`{"id":"a","title":"t","count":[{"scope":"S","name":1.5}]}`), &g); err == nil {
		t.Fatal("a non-string name is accepted")
	}
}

func TestPruneKeepsACounterWhoseScopeHasAnItem(t *testing.T) {
	s := open(t)
	commitCounters(t, s, nil, 0, fixItem("a", "S1", "fixes"), fixItem("b", "S2", "fixes"))
	ids := claim(t, s, "r1")
	if len(ids) != 2 {
		t.Fatalf("claimed %d", len(ids))
	}
	// S1 ends and is old enough to prune; S2 stays open.
	a := get(t, s, "a")
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", a.ID, "done", "", lim) })
	if err := s.PruneEnded(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Counters("j")
	if _, ok := all["S1"]; ok {
		t.Fatalf("the counter of a pruned scope stays: %v", all)
	}
	if all["S2"]["fixes"] != 1 {
		t.Fatalf("the counter of an open scope is gone: %v", all)
	}
	// An ended item that is not old enough keeps its counter.
	commitCounters(t, s, nil, 0, fixItem("c", "S3", "fixes"))
	c := get(t, s, "c")
	if err := s.DismissItem(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneEnded(time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := counterValue(t, s, "S3", "fixes"); got != 1 {
		t.Fatalf("S3 = %d, want 1", got)
	}
}

func TestCounterLines(t *testing.T) {
	it := Item{Scope: "CUE-1#5", Counters: []ItemCounter{{Name: "fixes", Value: 2, Limit: 3}, {Name: "merges", Value: 1}}}
	want := []string{"CUE-1#5 fixes 2/3", "CUE-1#5 merges 1"}
	if got := it.CounterLines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines = %v, want %v", got, want)
	}
	if got := (Item{}).CounterLines(); len(got) != 0 {
		t.Fatalf("lines = %v", got)
	}
}

// A database from before counters has no counters table and no items.scope. Open adds both,
// and an open item of the old database finishes.
func TestCountersUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureJob("j"); err != nil {
		t.Fatal(err)
	}
	_, v := s.Cursor("j")
	if _, err := s.CommitGate("j", v, json.RawMessage(`{}`), []GateItem{{ID: "old", Title: "old"}}, nil, "k"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`DROP TABLE counters`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`ALTER TABLE items DROP COLUMN scope`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`SELECT COUNT(*) FROM pragma_table_info('items') WHERE name='scope'`,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='counters'`,
	} {
		var n int
		if err := s.DB.QueryRow(q).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s = %d, %v", q, n, err)
		}
	}
	it := get(t, s, "old")
	if it.Scope != "" || it.Status != Ready {
		t.Fatalf("item = scope %q, status %s", it.Scope, it.Status)
	}
	id := claim(t, s, "r1")[0]
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "done", "", lim) })
	if got := get(t, s, "old"); got.Status != Done {
		t.Fatalf("status = %s, want done", got.Status)
	}
}
