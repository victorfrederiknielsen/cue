package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/usage"
)

type itemRunRow struct {
	run string
	gen int
}

func itemRunRows(t *testing.T, s *Store, item string) []itemRunRow {
	t.Helper()
	rows, err := s.DB.Query(`SELECT run, gen FROM item_runs WHERE item=? ORDER BY rowid`, item)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []itemRunRow
	for rows.Next() {
		var r itemRunRow
		rows.Scan(&r.run, &r.gen)
		out = append(out, r)
	}
	return out
}

func endRun(t *testing.T, s *Store, run string) {
	t.Helper()
	tx(t, s, func(tx *sql.Tx) error { return EndRun(tx, run, RunDone, "", "") })
}

func TestItemRunsRecordEveryRunThatTakesTheItem(t *testing.T) {
	s := open(t)
	commit2(t, s, HookEnded, []GateItem{{ID: "a", Data: json.RawMessage(`{}`)}}, nil)
	id := get(t, s, "a").ID
	// A claim, a failed report, and a second claim in the same generation.
	claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "failed", "x", lim) })
	endRun(t, s, "r1")
	s.DB.Exec(`UPDATE items SET next_at=0 WHERE id=?`, id)
	claim(t, s, "r2")
	// An answer gives the item to the reply run.
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r2", id, "needs-input", "which?", lim) })
	endRun(t, s, "r2")
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: "r3", Job: "j", Key: "k", Kind: KindReply, Parent: "r2"}); err != nil {
			return err
		}
		return AnswerItems(tx, map[string]string{id: "this"}, "r3")
	})
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r3", id, "done", "", lim) })
	endRun(t, s, "r3")
	// A reopen after ended starts generation 2.
	if err := s.EndedDone(id, 1); err != nil {
		t.Fatal(err)
	}
	commit2(t, s, HookEnded, []GateItem{{ID: "a", Reopen: true, Data: json.RawMessage(`{}`)}}, nil)
	want(t, get(t, s, "a"), Ready, "", "", 2, 1)
	claim(t, s, "r4")
	got := itemRunRows(t, s, id)
	exp := []itemRunRow{{"r1", 1}, {"r2", 1}, {"r3", 1}, {"r4", 2}}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("item_runs = %v, want %v", got, exp)
	}
	runs, err := s.ItemRuns(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	if !reflect.DeepEqual(ids, []string{"r1", "r2", "r3"}) {
		t.Fatalf("ItemRuns(gen 1) = %v", ids)
	}
	if runs, _ := s.ItemRuns(id, 2); len(runs) != 1 || runs[0].ID != "r4" || runs[0].Status != RunRunning {
		t.Fatalf("ItemRuns(gen 2) = %+v", runs)
	}
	// An item with no runs gives an empty list, not nil.
	if runs, err := s.ItemRuns("none", 1); err != nil || runs == nil || len(runs) != 0 {
		t.Fatalf("no runs = %#v, %v", runs, err)
	}
}

func TestUsageRead(t *testing.T) {
	s := open(t)
	want := usage.Usage{Input: 1, CacheWrite: 2, CacheRead: 3, Output: 4, Turns: 5, Tools: 6, Startup: 7120,
		StartupCost: 0.0431, Cost: 0.153, Model: "haiku", Source: "events"}
	if err := s.SetUsage("r1", want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Usage("r1")
	if err != nil || got == nil || *got != want {
		t.Fatalf("Usage = %+v, %v; want %+v", got, err, want)
	}
	if got, err := s.Usage("none"); err != nil || got != nil {
		t.Fatalf("a run with no row: %+v, %v; want nil", got, err)
	}
}

func TestItemRunsOrderAndCost(t *testing.T) {
	s := open(t)
	cost := func(v float64) *float64 { return &v }
	cases := []struct {
		run     string
		runCost float64
		usage   *usage.Usage
		want    *float64
	}{
		// Claimed first, with an ID that sorts last: claim order wins over the ID.
		{"rz", 1.87, &usage.Usage{Source: "events", Cost: 1.5}, cost(1.87)},
		{"ry", 0, &usage.Usage{Source: "events", Cost: 0}, cost(0)},
		{"rx", 0, &usage.Usage{Source: "events", Cost: 1.20}, cost(1.20)},
		{"rw", 0, nil, nil},
		{"rv", 0, &usage.Usage{Source: "none", Cost: 3}, nil},
	}
	for _, c := range cases {
		tx(t, s, func(tx *sql.Tx) error {
			if err := InsertRun(tx, Run{ID: c.run, Job: "j", Key: "k" + c.run, Kind: KindRun}); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO item_runs(item, gen, run) VALUES('i1', 1, ?)`, c.run)
			return err
		})
		// Every run started in the same second.
		s.DB.Exec(`UPDATE runs SET started=1000, cost=? WHERE id=?`, c.runCost, c.run)
		endRun(t, s, c.run)
		if c.usage != nil {
			if err := s.SetUsage(c.run, *c.usage); err != nil {
				t.Fatal(err)
			}
		}
	}
	runs, err := s.ItemRuns("i1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != len(cases) {
		t.Fatalf("got %d runs", len(runs))
	}
	for i, c := range cases {
		r := runs[i]
		if r.ID != c.run || r.Status != RunDone {
			t.Fatalf("runs[%d] = %+v, want %s", i, r, c.run)
		}
		if (r.Cost == nil) != (c.want == nil) || r.Cost != nil && *r.Cost != *c.want {
			t.Errorf("%s: cost %v, want %v", c.run, r.Cost, c.want)
		}
	}
}

func TestItemRunsReturnsTheOutcome(t *testing.T) {
	s := open(t)
	for _, c := range []struct{ run, summary string }{{"ra", "Wrote the spec\nresult: u"}, {"rb", ""}} {
		tx(t, s, func(tx *sql.Tx) error {
			if err := InsertRun(tx, Run{ID: c.run, Job: "j", Key: "k" + c.run, Kind: KindRun}); err != nil {
				return err
			}
			if err := SetRunField(tx, c.run, "summary", c.summary); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO item_runs(item, gen, run) VALUES('i1', 1, ?)`, c.run)
			return err
		})
		s.DB.Exec(`UPDATE runs SET started=? WHERE id=?`, 1000+len(c.run)+int(c.run[1]), c.run)
	}
	runs, err := s.ItemRuns("i1", 1)
	if err != nil || len(runs) != 2 {
		t.Fatalf("ItemRuns = %+v, %v", runs, err)
	}
	if runs[0].Outcome != "Wrote the spec\nresult: u" || runs[1].Outcome != "" {
		t.Fatalf("outcomes = %q, %q", runs[0].Outcome, runs[1].Outcome)
	}
}

func TestNextHookHoldsEndedWhileARunOfTheGenerationRuns(t *testing.T) {
	s := open(t)
	commit2(t, s, HookEnded, []GateItem{{ID: "a"}}, nil)
	id := get(t, s, "a").ID
	claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "needs-input", "which?", lim) })
	// The reply run takes the item while r1 still runs, so run_id no longer names r1.
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: "r2", Job: "j", Key: "k2", Kind: KindReply, Parent: "r1"}); err != nil {
			return err
		}
		return AnswerItems(tx, map[string]string{id: "this"}, "r2")
	})
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r2", id, "done", "", lim) })
	want(t, get(t, s, "a"), Done, "ended", "done", 1, 0)
	if _, ok := s.NextHook("j", true); ok {
		t.Fatal("ended is due while both runs run")
	}
	endRun(t, s, "r2")
	if get(t, s, "a").RunID != "r2" {
		t.Fatal("run_id is not r2")
	}
	if _, ok := s.NextHook("j", true); ok {
		t.Fatal("ended is due while r1 runs")
	}
	endRun(t, s, "r1")
	if it, ok := s.NextHook("j", true); !ok || it.ID != id {
		t.Fatalf("ended is not due after the runs ended: %+v %v", it, ok)
	}
}

func TestNextHookDoesNotHoldAPrepare(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "p"}}, nil)
	p := get(t, s, "p")
	want(t, p, Preparing, "prepare", "", 1, 0)
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: "r1", Job: "j", Key: "k", Kind: KindRun}); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO item_runs(item, gen, run) VALUES(?, 1, 'r1')`, p.ID)
		return err
	})
	if it, ok := s.NextHook("j", true); !ok || it.ID != p.ID {
		t.Fatalf("prepare is held: %+v %v", it, ok)
	}
}

func TestOpenAddsTheItemRunsOfOlderItemsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.EnsureJob("j")
	commit(t, s, []GateItem{{ID: "a"}, {ID: "b"}}, nil)
	claim(t, s, "r1")
	// An older database has no item_runs rows.
	s.DB.Exec(`DELETE FROM item_runs`)
	s.Close()
	count := func(s *Store) int {
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM item_runs`).Scan(&n)
		return n
	}
	for i := 0; i < 2; i++ {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if n := count(s); n != 2 {
			t.Fatalf("open %d: %d rows, want 2", i+1, n)
		}
		if got := itemRunRows(t, s, status(t, s, "a").ID); len(got) != 1 || got[0] != (itemRunRow{"r1", 1}) {
			t.Fatalf("open %d: rows of a = %v", i+1, got)
		}
		s.Close()
	}
}

func TestPruneEndedDeletesTheItemRuns(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "a"}}, nil)
	id := claim(t, s, "r1")[0]
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", id, "done", "", lim) })
	if len(itemRunRows(t, s, id)) != 1 {
		t.Fatal("no item_runs row")
	}
	if err := s.PruneEnded(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Item(id); err == nil {
		t.Fatal("the item was not pruned")
	}
	if got := itemRunRows(t, s, id); len(got) != 0 {
		t.Fatalf("item_runs rows stayed: %v", got)
	}
}

func TestInsertUsageAndAddJobCostCommitWithTheTransaction(t *testing.T) {
	s := open(t)
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertUsage(tx, "r1", usage.Usage{Cost: 0.5}); err != nil {
			return err
		}
		return AddJobCost(tx, "j", 0.5)
	})
	var source string
	s.DB.QueryRow(`SELECT source FROM run_usage WHERE run='r1'`).Scan(&source)
	if source != "none" || s.CostToday("j") != 0.5 {
		t.Fatalf("source %q cost %v", source, s.CostToday("j"))
	}
	// A rolled-back transaction writes neither.
	s.Tx(func(tx *sql.Tx) error {
		InsertUsage(tx, "r2", usage.Usage{Source: "events"})
		AddJobCost(tx, "j", 1)
		return sql.ErrTxDone
	})
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM run_usage WHERE run='r2'`).Scan(&n)
	if n != 0 || s.CostToday("j") != 0.5 {
		t.Fatalf("rollback kept %d rows, cost %v", n, s.CostToday("j"))
	}
}
