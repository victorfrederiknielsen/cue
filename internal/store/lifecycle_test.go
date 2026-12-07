package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// The items and cursors tables as cue created them before protocol 2.
const oldSchema = `
CREATE TABLE cursors (job TEXT PRIMARY KEY, cursor TEXT NOT NULL, version INTEGER NOT NULL);
CREATE TABLE items (
  id TEXT PRIMARY KEY, job TEXT NOT NULL, source_id TEXT NOT NULL, key TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '', data TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0, requeues INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0,
  run_id TEXT NOT NULL DEFAULT '', prior_status TEXT NOT NULL DEFAULT '', question TEXT NOT NULL DEFAULT '',
  answer TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', gone INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL, updated INTEGER NOT NULL, ended INTEGER NOT NULL DEFAULT 0,
  manual INTEGER NOT NULL DEFAULT 0, UNIQUE(job, source_id));
INSERT INTO items(id,job,source_id,key,data,status,created,updated) VALUES('i_old','j','review:acme/web#7','k','{"clone":"x"}','waiting',1,1);
INSERT INTO cursors VALUES('j','{"since":"1"}',3);`

func TestAnOldDatabaseGetsTheLifeCycleColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	it, err := s.Item("i_old")
	if err != nil {
		t.Fatal(err)
	}
	if it.Gen != 1 || it.EndedGen != 0 || it.Types != "" || it.Hook != "" || it.Prepared != nil || it.Status != Waiting {
		t.Fatalf("old item = %+v", it)
	}
	var types string
	if err := s.DB.QueryRow(`SELECT types FROM cursors WHERE job='j'`).Scan(&types); err != nil || types != "" {
		t.Fatalf("cursors.types = %q, %v", types, err)
	}
	// Opening again changes nothing and does not fail on the trigger.
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
}

func seqOf(t *testing.T, s *Store, id string) int64 {
	t.Helper()
	it, err := s.Item(id)
	if err != nil {
		t.Fatal(err)
	}
	return it.HookSeq
}

func TestEveryWriteToStatusHookOrReopenBumpsHookSeq(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "a", Title: "A"}}, nil)
	it, _ := s.ItemBySource("j", "a")
	id := it.ID
	steps := []struct {
		sql  string
		bump bool
	}{
		{`UPDATE items SET status='stuck' WHERE id=?`, true},
		{`UPDATE items SET status='stuck' WHERE id=?`, true}, // the same value is still a write
		{`UPDATE items SET hook='ended' WHERE id=?`, true},
		{`UPDATE items SET hook_reason='gone' WHERE id=?`, true},
		{`UPDATE items SET pending_title='again' WHERE id=?`, true},
		{`UPDATE items SET pending_data='{}' WHERE id=?`, true},
		{`UPDATE items SET last_seen=99, hook_attempts=2, hook_error='x', updated=5 WHERE id=?`, false},
		{`UPDATE items SET prepared='{"wt":"wt"}', ended_gen=1 WHERE id=?`, false},
	}
	prev := seqOf(t, s, id)
	for _, st := range steps {
		if _, err := s.DB.Exec(st.sql, id); err != nil {
			t.Fatal(err)
		}
		got := seqOf(t, s, id)
		if want := prev + map[bool]int64{true: 1, false: 0}[st.bump]; got != want {
			t.Fatalf("%s: hook_seq %d, want %d", st.sql, got, want)
		}
		prev = got
	}
	// A compare-and-swap on a stale hook_seq writes nothing.
	r, _ := s.DB.Exec(`UPDATE items SET prepared='{}' WHERE id=? AND hook_seq=?`, id, prev-1)
	if n, _ := r.RowsAffected(); n != 0 {
		t.Fatal("a stale hook_seq matched")
	}
}

func TestPruneKeepsPendingHooksAndCountsFromTheLastReport(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "hooked"}, {ID: "seen"}, {ID: "old"}}, nil)
	old := time.Now().Add(-40 * 24 * time.Hour).Unix()
	for _, src := range []string{"hooked", "seen", "old"} {
		s.DB.Exec(`UPDATE items SET status='done', ended=?, last_seen=? WHERE source_id=?`, old, old, src)
	}
	s.DB.Exec(`UPDATE items SET hook='ended', hook_reason='done' WHERE source_id='hooked'`)
	// A check reports "seen" again: it stays ignored, and its window starts again.
	if res := commit(t, s, []GateItem{{ID: "seen"}}, nil); res.Ignored != 1 {
		t.Fatalf("commit = %+v", res)
	}
	if err := s.PruneEnded(time.Now().Add(-30 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	left, _ := s.Items("j", nil, 10)
	var srcs []string
	for _, it := range left {
		srcs = append(srcs, it.SourceID)
	}
	slices.Sort(srcs)
	if !slices.Equal(srcs, []string{"hooked", "seen"}) {
		t.Fatalf("after prune: %v", srcs)
	}
	s.DB.Exec(`UPDATE items SET hook='' WHERE source_id='hooked'`)
	s.PruneEnded(time.Now().Add(-30 * 24 * time.Hour))
	if _, err := s.ItemBySource("j", "hooked"); err == nil {
		t.Fatal("the item stayed after its hook cleared")
	}
}

func TestPreparingItemsAreOpenTakeQueueRoomAndAreNotDispatched(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "p"}}, nil)
	s.DB.Exec(`UPDATE items SET status=? WHERE source_id='p'`, Preparing)

	open, _ := s.OpenSources("j")
	if !slices.Equal(open, []string{"p"}) {
		t.Fatalf("open = %v", open)
	}
	if q, _ := s.ReadyQueue("j"); len(q) != 0 {
		t.Fatalf("a preparing item is in the queue: %+v", q)
	}
	if ids := claim(t, s, "r1"); len(ids) != 0 {
		t.Fatalf("a preparing item was claimed: %v", ids)
	}
	_, v := s.Cursor("j")
	res, err := s.CommitGateQueue("j", v, json.RawMessage(`{}`), []GateItem{{ID: "q"}}, nil, "k", 1)
	if err != nil || res.Deferred != 1 {
		t.Fatalf("the preparing item took no room: %+v %v", res, err)
	}
	it, _ := s.ItemBySource("j", "p")
	if err := s.DismissItem(it.ID); err != nil {
		t.Fatal(err)
	}
	if it, _ = s.Item(it.ID); it.Status != Dismissed {
		t.Fatalf("status = %s", it.Status)
	}
}

func TestANewItemStartsAtGenerationOneAndRecordsItsReport(t *testing.T) {
	s := open(t)
	before := time.Now().Unix()
	commit(t, s, []GateItem{{ID: "n"}}, nil)
	it, _ := s.ItemBySource("j", "n")
	if it.Gen != 1 || it.LastSeen < before || it.HookSeq != 0 {
		t.Fatalf("new item = %+v", it)
	}
}
