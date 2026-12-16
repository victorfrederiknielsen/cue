package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

var lim = Limits{MaxAttempts: 3, MaxRequeues: 5, Unreported: "ready"}

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.EnsureJob("j"); err != nil {
		t.Fatal(err)
	}
	return s
}

func commit(t *testing.T, s *Store, items []GateItem, gone []string) CommitResult {
	t.Helper()
	_, v := s.Cursor("j")
	res, err := s.CommitGate("j", v, json.RawMessage(`{"c":1}`), items, gone, "k")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func claim(t *testing.T, s *Store, run string) []string {
	t.Helper()
	var ids []string
	err := s.Tx(func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: run, Job: "j", Key: "k", Kind: KindRun}); err != nil {
			return err
		}
		var err error
		ids, err = ClaimItems(tx, "j", "k", run, 20)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func status(t *testing.T, s *Store, src string) Item {
	t.Helper()
	it, err := s.ItemBySource("j", src)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func tx(t *testing.T, s *Store, fn func(*sql.Tx) error) {
	t.Helper()
	if err := s.Tx(fn); err != nil {
		t.Fatal(err)
	}
}

func TestDedupAndCAS(t *testing.T) {
	s := open(t)
	r := commit(t, s, []GateItem{{ID: "a"}, {ID: "b"}}, nil)
	if r.New != 2 {
		t.Fatalf("new = %d", r.New)
	}
	claim(t, s, "r1")
	r = commit(t, s, []GateItem{{ID: "a"}, {ID: "c"}}, nil)
	if r.New != 1 || r.Ignored != 1 {
		t.Fatalf("got %+v", r)
	}
	if _, err := s.CommitGate("j", 0, nil, []GateItem{{ID: "z"}}, nil, "k"); !errors.Is(err, ErrCursorMoved) {
		t.Fatalf("stale version committed: %v", err)
	}
	if _, err := s.ItemBySource("j", "z"); err == nil {
		t.Fatal("item from a lost compare-and-swap was stored")
	}
}

func TestEndRunOutcomes(t *testing.T) {
	cases := []struct {
		outcome      string
		started      bool
		want         string
		wantAttempts int
		wantRequeues int
	}{
		{EndDone, false, Ready, 1, 0},
		{EndDone, true, Unsure, 0, 0},
		{EndFailed, false, Ready, 1, 0},
		{EndCanceled, false, Ready, 0, 1},
		{EndHarness, false, Ready, 0, 1},
		{EndLost, false, Unsure, 0, 0},
		{EndCanceled, true, Unsure, 0, 0},
	}
	for _, c := range cases {
		s := open(t)
		commit(t, s, []GateItem{{ID: "a"}}, nil)
		ids := claim(t, s, "r1")
		if c.started {
			tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", ids[0], "started", "", lim) })
		}
		tx(t, s, func(tx *sql.Tx) error { return EndRunItems(tx, "r1", c.outcome, lim) })
		it := status(t, s, "a")
		if it.Status != c.want || it.Attempts != c.wantAttempts || it.Requeues != c.wantRequeues {
			t.Errorf("%s started=%v: got %s a=%d r=%d", c.outcome, c.started, it.Status, it.Attempts, it.Requeues)
		}
	}
}

func TestReportsAndStuck(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "a"}, {ID: "b"}, {ID: "c"}}, nil)
	ids := claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error {
		if err := ReportItem(tx, "r1", ids[0], "done", "", lim); err != nil {
			return err
		}
		if err := ReportItem(tx, "r1", ids[1], "failed", "boom", lim); err != nil {
			return err
		}
		return ReportItem(tx, "r1", ids[2], "needs-input", "ok?", lim)
	})
	tx(t, s, func(tx *sql.Tx) error { return EndRunItems(tx, "r1", EndFailed, lim) })
	if it := status(t, s, "a"); it.Status != Done {
		t.Errorf("a = %s", it.Status)
	}
	if it := status(t, s, "b"); it.Status != Ready || it.Attempts != 1 || it.Error != "boom" || it.NextAt == 0 {
		t.Errorf("b = %+v", it)
	}
	if it := status(t, s, "c"); it.Status != Waiting || it.Question != "ok?" {
		t.Errorf("c = %+v", it)
	}
	if err := s.Tx(func(tx *sql.Tx) error { return ReportItem(tx, "r2", ids[0], "done", "", lim) }); err == nil {
		t.Error("a report from another run was accepted")
	}
	// Three item failures make it stuck.
	s2 := open(t)
	commit(t, s2, []GateItem{{ID: "x"}}, nil)
	for i := 0; i < 3; i++ {
		s2.DB.Exec(`UPDATE items SET next_at=0`)
		run := NewID("r")
		claim(t, s2, run)
		tx(t, s2, func(tx *sql.Tx) error {
			if err := EndRunItems(tx, run, EndFailed, lim); err != nil {
				return err
			}
			return EndRun(tx, run, RunFailed, "item", "")
		})
	}
	if it := status(t, s2, "x"); it.Status != Stuck || it.Attempts != 3 {
		t.Errorf("x = %s a=%d", it.Status, it.Attempts)
	}
}

func TestGoneAndReopen(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "ready"}, {ID: "run"}, {ID: "wait"}}, nil)
	ids := claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error {
		ReportItem(tx, "r1", ids[2], "needs-input", "q", lim)
		return nil
	})
	commit(t, s, []GateItem{{ID: "ready2"}}, nil)
	commit(t, s, nil, []string{"ready2", "run", "wait"})
	if it := status(t, s, "ready2"); it.Status != Gone {
		t.Errorf("ready2 = %s", it.Status)
	}
	if it := status(t, s, "wait"); it.Status != Gone {
		t.Errorf("wait = %s", it.Status)
	}
	if it := status(t, s, "run"); it.Status != InFlight || !it.Gone {
		t.Errorf("run = %s gone=%v", it.Status, it.Gone)
	}
	tx(t, s, func(tx *sql.Tx) error { return EndRunItems(tx, "r1", EndDone, lim) })
	if it := status(t, s, "run"); it.Status != Gone {
		t.Errorf("run after end = %s", it.Status)
	}
	// Reopen makes a gone item ready with fresh counters.
	r := commit(t, s, []GateItem{{ID: "run", Reopen: true}}, nil)
	if r.Reopened != 1 {
		t.Fatalf("got %+v", r)
	}
	if it := status(t, s, "run"); it.Status != Ready || it.Gone || it.PriorStatus != Gone {
		t.Errorf("reopened = %+v", it)
	}
}

func TestGoneKeepsUnsure(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "a"}}, nil)
	ids := claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error { return ReportItem(tx, "r1", ids[0], "started", "", lim) })
	tx(t, s, func(tx *sql.Tx) error { return EndRunItems(tx, "r1", EndCanceled, lim) })
	commit(t, s, nil, []string{"a"})
	if it := status(t, s, "a"); it.Status != Unsure || !it.Gone {
		t.Errorf("a = %s gone=%v", it.Status, it.Gone)
	}
}

func TestCleanStripsEscapes(t *testing.T) {
	if got := Clean("hi\x1b[31mred\x07\nok"); got != "hi[31mred\nok" {
		t.Errorf("got %q", got)
	}
	if got := Line("hi\x1b[31mred\x07\nok\r\n\tx\x08\u0085é"); got != "hi[31mred ok   xé" {
		t.Errorf("Line: got %q", got)
	}
}

func TestOneRunPerKey(t *testing.T) {
	s := open(t)
	tx(t, s, func(tx *sql.Tx) error { return InsertRun(tx, Run{ID: "r1", Job: "j", Key: "k", Kind: KindRun}) })
	err := s.Tx(func(tx *sql.Tx) error { return InsertRun(tx, Run{ID: "r2", Job: "j", Key: "k", Kind: KindRun}) })
	if !errors.Is(err, ErrKeyBusy) {
		t.Fatalf("second run on a busy key: %v", err)
	}
	tx(t, s, func(tx *sql.Tx) error { return EndRun(tx, "r1", RunDone, "item", "") })
	tx(t, s, func(tx *sql.Tx) error { return InsertRun(tx, Run{ID: "r3", Job: "j", Key: "k", Kind: KindRun}) })
}
