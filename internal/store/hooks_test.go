package store

import (
	"database/sql"
	"encoding/json"
	"testing"
)

const both = HookPrepare | HookEnded

func commit2(t *testing.T, s *Store, hooks int, items []GateItem, gone []string) CommitResult {
	t.Helper()
	_, v, _, _ := s.CursorState("j")
	res, err := s.CommitGate2("j", v, CommitOptions{KeepCursor: true, Types: "h1", Hooks: hooks}, items, gone, "k", 0)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func get(t *testing.T, s *Store, src string) Item {
	t.Helper()
	it, err := s.ItemBySource("j", src)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func want(t *testing.T, it Item, status, hook, reason string, gen, endedGen int) {
	t.Helper()
	if it.Status != status || it.Hook != hook || it.HookReason != reason || it.Gen != gen || it.EndedGen != endedGen {
		t.Fatalf("item = status %s hook %q reason %q gen %d ended_gen %d; want %s %q %q %d %d",
			it.Status, it.Hook, it.HookReason, it.Gen, it.EndedGen, status, hook, reason, gen, endedGen)
	}
}

func TestTheLifeCycleOfAnItemWithHooks(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "a", Title: "A", Data: json.RawMessage(`{"v":1}`)}}, nil)
	it := get(t, s, "a")
	want(t, it, Preparing, "prepare", "", 1, 0)
	if it.Hooks != both || it.Types != "h1" {
		t.Fatalf("hooks %d types %q", it.Hooks, it.Types)
	}
	if ok, _ := s.PrepareDone(it.ID, it.Gen, it.HookSeq, json.RawMessage(`{"wt":"wt"}`)); !ok {
		t.Fatal("prepare lost its swap")
	}
	it = get(t, s, "a")
	want(t, it, Ready, "", "", 1, 0)
	if string(it.Prepared) != `{"wt":"wt"}` {
		t.Fatalf("prepared = %s", it.Prepared)
	}
	// The run reports done: the trigger queues ended.
	ids := claim(t, s, "r1")
	if len(ids) != 1 {
		t.Fatalf("claimed %v", ids)
	}
	s.Tx(func(tx *sql.Tx) error { return ReportItem(tx, "r1", ids[0], "done", "", lim) })
	want(t, get(t, s, "a"), Done, "ended", "done", 1, 0)
	// ended waits until the run ends.
	if _, ok := s.NextHook("j", false); ok {
		t.Fatal("ended is due while the run runs")
	}
	tx(t, s, func(tx *sql.Tx) error { return EndRun(tx, "r1", RunDone, "", "") })
	if _, ok := s.NextHook("j", false); !ok {
		t.Fatal("ended is not due")
	}
	if err := s.EndedDone(it.ID, 1); err != nil {
		t.Fatal(err)
	}
	want(t, get(t, s, "a"), Done, "", "", 1, 1)
	// A reopen after ended makes generation 2 at once.
	commit2(t, s, both, []GateItem{{ID: "a", Title: "A2", Reopen: true, Data: json.RawMessage(`{"v":2}`)}}, nil)
	it = get(t, s, "a")
	want(t, it, Preparing, "prepare", "", 2, 1)
	if string(it.Data) != `{"v":2}` || it.Prepared != nil {
		t.Fatalf("gen 2 = %s / %s", it.Data, it.Prepared)
	}
}

func TestAReopenWaitsForEnded(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "a", Title: "A", Data: json.RawMessage(`{"v":1}`)}}, nil)
	it := get(t, s, "a")
	s.DismissItem(it.ID)
	want(t, get(t, s, "a"), Dismissed, "ended", "dismissed", 1, 0)
	// The reopen arrives before ended ran: it waits, and the status stays.
	if res := commit2(t, s, both, []GateItem{{ID: "a", Title: "A2", Reopen: true, Data: json.RawMessage(`{"v":2}`)}}, nil); res.Reopened != 1 {
		t.Fatalf("commit = %+v", res)
	}
	it = get(t, s, "a")
	want(t, it, Dismissed, "ended", "reopened", 1, 0)
	if string(it.Data) != `{"v":1}` {
		t.Fatalf("the reopen replaced the data at once: %s", it.Data)
	}
	// ended succeeds: generation 2 starts as preparing, with the new data.
	s.EndedDone(it.ID, 1)
	it = get(t, s, "a")
	want(t, it, Preparing, "prepare", "", 2, 1)
	if string(it.Data) != `{"v":2}` || it.Title != "A2" {
		t.Fatalf("gen 2 = %s %s", it.Title, it.Data)
	}
}

func TestGoneOrDismissClearsAReopenThatWaits(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "a"}, {ID: "b"}}, nil)
	for _, src := range []string{"a", "b"} {
		it := get(t, s, src)
		s.PrepareDone(it.ID, 1, it.HookSeq, nil)
	}
	for _, id := range claim(t, s, "r1") {
		s.Tx(func(tx *sql.Tx) error {
			return ReportItem(tx, "r1", id, "failed", "x", Limits{MaxAttempts: 1, MaxRequeues: 5})
		})
	}
	want(t, get(t, s, "a"), Stuck, "", "", 1, 0)
	commit2(t, s, both, []GateItem{{ID: "a", Reopen: true}, {ID: "b", Reopen: true}}, nil)
	want(t, get(t, s, "a"), Stuck, "ended", "reopened", 1, 0)
	// a: the gate reports it gone. b: you dismiss it.
	commit2(t, s, both, nil, []string{"a"})
	a := get(t, s, "a")
	want(t, a, Stuck, "ended", "gone", 1, 0)
	s.DismissItem(get(t, s, "b").ID)
	want(t, get(t, s, "b"), Dismissed, "ended", "dismissed", 1, 0)
	s.EndedDone(a.ID, 1)
	want(t, get(t, s, "a"), Stuck, "", "", 1, 1)
}

func TestAHookResultLosesToALaterWrite(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "a"}}, nil)
	it := get(t, s, "a")
	// You dismiss the item while prepare runs; prepare then finishes.
	s.DismissItem(it.ID)
	if ok, _ := s.PrepareDone(it.ID, it.Gen, it.HookSeq, json.RawMessage(`{}`)); ok {
		t.Fatal("prepare wrote ready over dismissed")
	}
	want(t, get(t, s, "a"), Dismissed, "ended", "dismissed", 1, 0)
	// A failed prepare that lost its swap changes nothing either.
	if stuck, _ := s.PrepareFailed(it.ID, it.Gen, it.HookSeq, "boom", 1); stuck {
		t.Fatal("a stale failure made the item stuck")
	}
	// ended records its generation even when the item changed since it started.
	s.DB.Exec(`UPDATE items SET hook_reason='gone' WHERE id=?`, it.ID)
	s.EndedDone(it.ID, 1)
	want(t, get(t, s, "a"), Dismissed, "", "", 1, 1)
	// A second ended for the same generation is never queued.
	s.DB.Exec(`UPDATE items SET status='stuck' WHERE id=?`, it.ID)
	s.DB.Exec(`UPDATE items SET status='dismissed' WHERE id=?`, it.ID)
	if it := get(t, s, "a"); it.Hook != "" {
		t.Fatalf("ended queued again: %q", it.Hook)
	}
}

func TestPrepareFailuresEndInStuckAndEnded(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "a"}}, nil)
	for i := 1; i <= 2; i++ {
		it := get(t, s, "a")
		stuck, err := s.PrepareFailed(it.ID, it.Gen, it.HookSeq, "fetch failed", 2)
		if err != nil || stuck != (i == 2) {
			t.Fatalf("try %d: stuck %v, %v", i, stuck, err)
		}
	}
	it := get(t, s, "a")
	want(t, it, Stuck, "ended", "stuck", 1, 0)
	if it.Error != "prepare failed: fetch failed" || it.Attempts != 2 {
		t.Fatalf("error %q attempts %d", it.Error, it.Attempts)
	}
	// A retry while ended(stuck) is due waits as a reopen; after ended, gen 2 prepares.
	if err := s.RetryItem(it.ID, false); err != nil {
		t.Fatal(err)
	}
	want(t, get(t, s, "a"), Stuck, "ended", "stuck", 1, 0)
	s.EndedDone(it.ID, 1)
	want(t, get(t, s, "a"), Preparing, "prepare", "", 2, 1)
}

func TestRetryOfAnItemWithHooks(t *testing.T) {
	s := open(t)
	commit2(t, s, both, []GateItem{{ID: "p"}, {ID: "r"}, {ID: "e"}}, nil)
	// A preparing item: the retry clears its backoff.
	p := get(t, s, "p")
	s.PrepareFailed(p.ID, 1, p.HookSeq, "x", 3)
	if get(t, s, "p").HookNextAt == 0 {
		t.Fatal("no backoff")
	}
	s.RetryItem(p.ID, false)
	if it := get(t, s, "p"); it.HookNextAt != 0 || it.Status != Preparing {
		t.Fatalf("retry of preparing = %+v", it)
	}
	// A stuck item with a prepare result runs again in its generation.
	r := get(t, s, "r")
	s.PrepareDone(r.ID, 1, r.HookSeq, json.RawMessage(`{}`))
	s.DB.Exec(`UPDATE items SET status='stuck' WHERE id=?`, r.ID)
	s.RetryItem(r.ID, false)
	want(t, get(t, s, "r"), Ready, "", "", 1, 0)
	// An ended hook that failed 5 times waits for you; a retry runs it again.
	e := get(t, s, "e")
	s.DismissItem(e.ID)
	for i := 0; i < MaxEndedTries; i++ {
		s.EndedFailed(e.ID, 1, "rm failed")
	}
	if it, ok := s.NextHook("j", true); ok && it.ID == e.ID {
		t.Fatal("ended is still due after 5 failures")
	}
	s.RetryItem(e.ID, false)
	if it := get(t, s, "e"); it.HookAttempts != 0 || it.HookError != "" {
		t.Fatalf("retry of ended = %+v", it)
	}
}

func TestNextHookSkipsLiveRunsAndPausedPrepares(t *testing.T) {
	s := open(t)
	commit2(t, s, HookEnded, []GateItem{{ID: "a"}}, nil)
	want(t, get(t, s, "a"), Ready, "", "", 1, 0)
	ids := claim(t, s, "r1")
	// The gate reports the item gone while its run holds it: ended waits for the run.
	commit2(t, s, HookEnded, nil, []string{"a"})
	if _, ok := s.NextHook("j", true); ok {
		t.Fatal("a hook is due while the run holds the item")
	}
	s.Tx(func(tx *sql.Tx) error { return EndRunItems(tx, "r1", EndDone, lim) })
	want(t, get(t, s, "a"), Gone, "ended", "gone", 1, 0)
	tx(t, s, func(tx *sql.Tx) error { return EndRun(tx, "r1", RunDone, "", "") })
	_ = ids
	commit2(t, s, both, []GateItem{{ID: "b"}}, nil)
	if it, ok := s.NextHook("j", false); !ok || it.SourceID != "a" {
		t.Fatalf("without prepare: %+v %v", it, ok)
	}
}

func TestAJobMovesToAGateWithPrepare(t *testing.T) {
	s := open(t)
	commit(t, s, []GateItem{{ID: "old"}}, nil) // protocol 1: types ''
	commit2(t, s, 0, []GateItem{{ID: "new"}}, nil)
	if err := s.SetItemHooks("j", "h1", both); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.MarkUnprepared("j", "h1", both); n != 1 {
		t.Fatalf("moved %d items", n)
	}
	want(t, get(t, s, "new"), Preparing, "prepare", "", 1, 0)
	want(t, get(t, s, "old"), Ready, "", "", 1, 0)
}

func TestItemChecksGivesOnlyTheItemsRowsNewestFirst(t *testing.T) {
	s := open(t)
	for _, c := range []GateCheck{
		{Job: "j", Result: "ok"},
		{Job: "j", Result: "failed", Hook: "prepare", Item: "i1", Error: "one"},
		{Job: "j", Result: "failed", Hook: "prepare", Item: "i2", Error: "other"},
		{Job: "j", Result: "prepared", Hook: "prepare", Item: "i1"},
		{Job: "j", Result: "failed", Hook: "ended", Item: "i1", Error: "three"},
	} {
		if err := s.LogCheck(c); err != nil {
			t.Fatal(err)
		}
	}
	cs, err := s.ItemChecks("i1", 50)
	if err != nil || len(cs) != 3 || cs[0].Error != "three" || cs[1].Result != "prepared" || cs[2].Error != "one" {
		t.Fatalf("checks = %+v, %v", cs, err)
	}
	for _, c := range cs {
		if c.Item != "i1" {
			t.Fatalf("row of item %s", c.Item)
		}
	}
	if cs, _ := s.ItemChecks("i1", 2); len(cs) != 2 || cs[0].Error != "three" {
		t.Fatalf("limit 2 = %+v", cs)
	}
	if cs, _ := s.ItemChecks("none", 50); len(cs) != 0 {
		t.Fatalf("no rows = %+v", cs)
	}
}
