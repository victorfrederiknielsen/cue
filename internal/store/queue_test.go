package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func commitQ(t *testing.T, s *Store, cursor string, items []GateItem, gone []string, maxQueue int) CommitResult {
	t.Helper()
	_, v := s.Cursor("j")
	res, err := s.CommitGateQueue("j", v, json.RawMessage(cursor), items, gone, "k", maxQueue)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func ids(n int, prefix string) []GateItem {
	var out []GateItem
	for i := 0; i < n; i++ {
		out = append(out, GateItem{ID: prefix + string(rune('a'+i))})
	}
	return out
}

func TestQueueFullHoldsTheCursor(t *testing.T) {
	s := open(t)
	// Room for 3: the first 3 items are stored, 2 are deferred, the cursor stays.
	r := commitQ(t, s, `{"n":5}`, ids(5, "x"), nil, 3)
	if r.New != 3 || r.Deferred != 2 {
		t.Fatalf("got %+v", r)
	}
	if c, v := s.Cursor("j"); string(c) != "{}" || v != 1 {
		t.Fatalf("cursor advanced on overflow: %s v%d", c, v)
	}
	for _, id := range []string{"xa", "xb", "xc"} {
		if it := status(t, s, id); it.Status != Ready {
			t.Errorf("%s = %s", id, it.Status)
		}
	}
	if _, err := s.ItemBySource("j", "xd"); err == nil {
		t.Fatal("a deferred item was stored")
	}
	// The same report again while the queue is full: nothing new, the cursor still holds.
	r = commitQ(t, s, `{"n":5}`, ids(5, "x"), nil, 3)
	if r.New != 0 || r.Ignored != 3 || r.Deferred != 2 {
		t.Fatalf("full queue: %+v", r)
	}
	if c, _ := s.Cursor("j"); string(c) != "{}" {
		t.Fatalf("cursor advanced on a full queue: %s", c)
	}
	// Two items leave the queue; the gate reports the rest again, and they all fit.
	claimN(t, s, "r1", 2)
	r = commitQ(t, s, `{"n":5}`, ids(5, "x"), nil, 3)
	if r.New != 2 || r.Deferred != 0 {
		t.Fatalf("after room: %+v", r)
	}
	if c, _ := s.Cursor("j"); string(c) != `{"n":5}` {
		t.Fatalf("cursor did not advance once everything fit: %s", c)
	}
}

func TestQueueFullStillAppliesGoneAndCountsReopen(t *testing.T) {
	s := open(t)
	commitQ(t, s, `{"n":1}`, []GateItem{{ID: "a"}, {ID: "b"}}, nil, 2)
	ids := claim(t, s, "r1")
	tx(t, s, func(tx *sql.Tx) error {
		ReportItem(tx, "r1", ids[0], "done", "", lim)
		return ReportItem(tx, "r1", ids[1], "done", "", lim)
	})
	commitQ(t, s, `{"n":2}`, []GateItem{{ID: "c"}, {ID: "d"}}, nil, 2)
	// The queue is full: a reopen is deferred like a new item, a gone item still goes.
	r := commitQ(t, s, `{"n":3}`, []GateItem{{ID: "a", Reopen: true}}, []string{"c"}, 2)
	if r.Reopened != 0 || r.Deferred != 1 || r.Gone != 1 {
		t.Fatalf("got %+v", r)
	}
	if it := status(t, s, "a"); it.Status != Done {
		t.Errorf("deferred reopen changed the item: %s", it.Status)
	}
	if it := status(t, s, "c"); it.Status != Gone {
		t.Errorf("c = %s", it.Status)
	}
	if c, _ := s.Cursor("j"); string(c) != `{"n":2}` {
		t.Errorf("cursor = %s", c)
	}
	// With room again, the reopen applies and the cursor moves.
	r = commitQ(t, s, `{"n":3}`, []GateItem{{ID: "a", Reopen: true}}, nil, 2)
	if r.Reopened != 1 || r.Deferred != 0 {
		t.Fatalf("got %+v", r)
	}
	if c, _ := s.Cursor("j"); string(c) != `{"n":3}` {
		t.Errorf("cursor = %s", c)
	}
}

func TestReadyQueueOrder(t *testing.T) {
	s := open(t)
	defer func(f func() time.Time) { Now = f }(Now)
	base := time.Unix(1_800_000_000, 0)
	at := func(sec int) { Now = func() time.Time { return base.Add(time.Duration(sec) * time.Second) } }
	at(0)
	commit(t, s, []GateItem{{ID: "a1", Key: "a"}}, nil)
	at(10)
	commit(t, s, []GateItem{{ID: "b1", Key: "b"}, {ID: "a2", Key: "a"}}, nil)
	at(20)
	commit(t, s, []GateItem{{ID: "c1", Key: "c", Manual: ManualOnce}}, nil)
	at(30)
	q, err := s.ReadyQueue("j")
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 3 || q[0].Key != "a" || q[1].Key != "b" || q[2].Key != "c" {
		t.Fatalf("order = %+v", q)
	}
	if q[0].Items != 2 || q[0].Since != base.Unix() {
		t.Errorf("a = %+v", q[0])
	}
	if q[2].Manual != ManualOnce || q[2].ManualSince != base.Unix()+20 {
		t.Errorf("c = %+v", q[2])
	}
	// A retried item queues from the time of the retry, not from when it was created.
	it := status(t, s, "a1")
	s.DB.Exec(`UPDATE items SET status=? WHERE id=?`, Stuck, it.ID)
	s.DB.Exec(`UPDATE items SET status=? WHERE source_id='a2'`, Done)
	at(40)
	if err := s.RetryItem(it.ID, false); err != nil {
		t.Fatal(err)
	}
	at(41)
	q, _ = s.ReadyQueue("j")
	if q[len(q)-1].Key != "a" || q[len(q)-1].Since != base.Unix()+40 {
		t.Errorf("retried item is not last: %+v", q)
	}
	// A claim keeps a manual run ahead of gate items but drops the once flag.
	at(50)
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: "r9", Job: "j", Key: "c", Kind: KindRun}); err != nil {
			return err
		}
		_, err := ClaimItems(tx, "j", "c", "r9", 5)
		return err
	})
	if it := status(t, s, "c1"); it.Manual != ManualRun {
		t.Errorf("claimed manual = %d", it.Manual)
	}
}

func TestAddColumnsUpgradesAnOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	// The items table as version 1 created it, without the manual column.
	if _, err := db.Exec(`CREATE TABLE items (id TEXT PRIMARY KEY, job TEXT NOT NULL, source_id TEXT NOT NULL, key TEXT NOT NULL,
		title TEXT NOT NULL DEFAULT '', data TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
		requeues INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0, run_id TEXT NOT NULL DEFAULT '',
		prior_status TEXT NOT NULL DEFAULT '', question TEXT NOT NULL DEFAULT '', answer TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '', gone INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, updated INTEGER NOT NULL,
		ended INTEGER NOT NULL DEFAULT 0, UNIQUE(job, source_id));
		INSERT INTO items(id,job,source_id,key,status,created,updated) VALUES('i1','j','old','k','ready',1,1);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	it, err := s.ItemBySource("j", "old")
	s.Close()
	if err != nil || it.Manual != ManualNone {
		t.Fatalf("old item: %+v %v", it, err)
	}
	if s, err = Open(path); err != nil {
		t.Fatalf("second open: %v", err)
	}
	s.Close()
}

func claimN(t *testing.T, s *Store, run string, n int) {
	t.Helper()
	tx(t, s, func(tx *sql.Tx) error {
		if err := InsertRun(tx, Run{ID: run, Job: "j", Key: "k", Kind: KindRun}); err != nil {
			return err
		}
		_, err := ClaimItems(tx, "j", "k", run, n)
		return err
	})
}
