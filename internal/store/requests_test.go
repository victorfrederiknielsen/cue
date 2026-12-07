package store

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"
)

func req(id string) *Request {
	return &Request{ID: id, From: "writer", By: "vic", Scope: "pr:1"}
}

// commitReq commits items of a gate with the progress hook, with a limit on revisions and a
// queue of the given size (0 is no limit).
func commitReq(t *testing.T, s *Store, max, queue int, items ...GateItem) CommitResult {
	t.Helper()
	_, v, _, _ := s.CursorState("j")
	res, err := s.CommitGate2("j", v, CommitOptions{KeepCursor: true, Types: "h1", Hooks: withProgress, MaxRevisions: max}, items, nil, "k", queue)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func asked(id string) GateItem { return GateItem{ID: "a", Title: "a", Request: req(id)} }

// endRun ends the run of an item that reported done, without the ended hook.
func reportDone(t *testing.T, s *Store, run, id string) {
	t.Helper()
	report(t, s, run, id, "done", "", lim)
	tx(t, s, func(tx *sql.Tx) error { return EndRun(tx, run, RunDone, "", "") })
}

// finish ends the run of an item that reported done, and runs its ended hook.
func finish(t *testing.T, s *Store, it Item, run string) {
	t.Helper()
	reportDone(t, s, run, it.ID)
	if err := s.EndedDone(it.ID, it.Gen); err != nil {
		t.Fatal(err)
	}
}

func rows(t *testing.T, s *Store, src string) []RequestRow {
	t.Helper()
	r, err := s.Requests("j", src)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantRow(t *testing.T, r RequestRow, state, reason string, gen int) {
	t.Helper()
	if r.State != state || r.Reason != reason || r.Gen != gen {
		t.Fatalf("request %s = %s %q gen %d; want %s %q %d", r.ID, r.State, r.Reason, r.Gen, state, reason, gen)
	}
}

const link = "https://github.com/a/b/pull/1"

func TestARequestOnADoneItemStartsTheNextGeneration(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	s.ProgressSent(it.ID, it.Gen, nil, nil, nil, link)
	finish(t, s, it, "r1")
	if res := commitReq(t, s, 3, 0, asked("11")); res.Reopened != 1 {
		t.Fatalf("commit = %+v", res)
	}
	cur := get(t, s, "a")
	want(t, cur, Ready, "", "", 2, 1)
	if cur.Request != "11" || cur.Revision != 1 {
		t.Fatalf("request %q revision %d", cur.Request, cur.Revision)
	}
	if cur.PRLink != link {
		t.Fatalf("a revision cleared pr_link: %q", cur.PRLink)
	}
	r := rows(t, s, "a")
	if len(r) != 1 {
		t.Fatalf("rows = %v", r)
	}
	wantRow(t, r[0], ReqUsed, "", 2)
	if got, ok := s.RequestOf(cur); !ok || got.By != "vic" {
		t.Fatalf("RequestOf = %+v %v", got, ok)
	}
}

func TestTheSameRequestTwiceMakesOneRowAndOneGeneration(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	commitReq(t, s, 3, 0, asked("11"))
	if res := commitReq(t, s, 3, 0, asked("11")); res.Reopened != 0 || res.Ignored != 1 {
		t.Fatalf("second commit = %+v", res)
	}
	if cur := get(t, s, "a"); cur.Gen != 2 || len(rows(t, s, "a")) != 1 {
		t.Fatalf("gen %d rows %d", cur.Gen, len(rows(t, s, "a")))
	}
}

func TestARequestOverTheLimitIsRefused(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	commitReq(t, s, 1, 0, asked("11"))
	it = get(t, s, "a")
	claim(t, s, "r2")
	finish(t, s, it, "r2")
	commitReq(t, s, 1, 0, asked("12"))
	cur := get(t, s, "a")
	want(t, cur, Done, "", "", 2, 2)
	r := rows(t, s, "a")
	wantRow(t, r[1], ReqRefused, RefusedLimit, 0)
	if n, _ := s.Notices("j"); len(n) != 1 || n[0].Request != "12" || n[0].Reason != RefusedLimit {
		t.Fatalf("notices = %+v", n)
	}
	// A reply that reports the notice marks it.
	commitOpts := CommitOptions{KeepCursor: true, Types: "h1", Hooks: withProgress, MaxRevisions: 1, Noticed: []string{"12"}}
	_, v, _, _ := s.CursorState("j")
	if _, err := s.CommitGate2("j", v, commitOpts, nil, nil, "k", 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Notices("j"); len(n) != 0 {
		t.Fatalf("notices after noticed = %+v", n)
	}
}

func TestMaxRevisionsZeroTurnsRevisionsOff(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	commitReq(t, s, 0, 0, asked("11"))
	want(t, get(t, s, "a"), Done, "", "", 1, 1)
	wantRow(t, rows(t, s, "a")[0], ReqRefused, RefusedLimit, 0)
}

func TestAFullQueueWritesNoRow(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	commit2(t, s, withProgress, []GateItem{{ID: "b"}}, nil)
	if res := commitReq(t, s, 3, 1, asked("11")); res.Deferred != 1 {
		t.Fatalf("commit = %+v", res)
	}
	if len(rows(t, s, "a")) != 0 {
		t.Fatal("a deferred request wrote a row")
	}
	claim(t, s, "r2") // b leaves the queue
	if res := commitReq(t, s, 3, 1, asked("11")); res.Reopened != 1 {
		t.Fatalf("commit with room = %+v", res)
	}
	want(t, get(t, s, "a"), Ready, "", "", 2, 1)
}

func TestARequestOnABusyItemWaitsThenStarts(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	commitReq(t, s, 3, 0, asked("11"))
	wantRow(t, rows(t, s, "a")[0], ReqPending, "", 0)
	want(t, get(t, s, "a"), Started, "", "", 1, 0)
	finish(t, s, it, "r1")
	// The next commit of the job promotes it.
	commitReq(t, s, 3, 0)
	cur := get(t, s, "a")
	want(t, cur, Ready, "", "", 2, 1)
	if cur.Request != "11" || cur.Revision != 1 {
		t.Fatalf("request %q revision %d", cur.Request, cur.Revision)
	}
	wantRow(t, rows(t, s, "a")[0], ReqUsed, "", 2)
}

func TestACommitThatDoesNotKnowTheLimitKeepsAPendingRequest(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	commitReq(t, s, 3, 0, asked("11"))
	finish(t, s, it, "r1")
	// CommitGateQueue has no max_revisions: the row stays pending, not refused.
	_, v := s.Cursor("j")
	cur, _ := s.Cursor("j")
	if _, err := s.CommitGateQueue("j", v, cur, nil, nil, "k", 0); err != nil {
		t.Fatal(err)
	}
	wantRow(t, rows(t, s, "a")[0], ReqPending, "", 0)
	want(t, get(t, s, "a"), Done, "", "", 1, 1)
	// A commit with the limit promotes it.
	_, v = s.Cursor("j")
	cur, _ = s.Cursor("j")
	if _, err := s.CommitGateQueueRevisions("j", v, cur, nil, nil, "k", 0, 3); err != nil {
		t.Fatal(err)
	}
	wantRow(t, rows(t, s, "a")[0], ReqUsed, "", 2)
	want(t, get(t, s, "a"), Ready, "", "", 2, 1)
}

func TestARequestOnADismissedOrGoneItemIsRefused(t *testing.T) {
	s := open(t)
	commit2(t, s, withProgress, []GateItem{{ID: "a"}}, nil)
	it := get(t, s, "a")
	s.DismissItem(it.ID)
	s.EndedDone(it.ID, 1)
	commitReq(t, s, 3, 0, asked("11"))
	want(t, get(t, s, "a"), Dismissed, "", "", 1, 1)
	wantRow(t, rows(t, s, "a")[0], ReqRefused, RefusedEnded, 0)
	// An item that no longer exists refuses too.
	commitReq(t, s, 3, 0, GateItem{ID: "zz", Title: "zz", Request: req("12")})
	wantRow(t, rows(t, s, "zz")[0], ReqRefused, RefusedEnded, 0)
}

func TestARequestThatWaitsForEndedStartsAfterIt(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	reportDone(t, s, "r1", it.ID) // done; the ended hook has not run
	commitReq(t, s, 3, 0, asked("11"))
	cur := get(t, s, "a")
	want(t, cur, Done, "ended", "reopened", 1, 0)
	if cur.PendingRequest != "11" || cur.PendingRevision != 1 || cur.Request != "" {
		t.Fatalf("pending %q %d request %q", cur.PendingRequest, cur.PendingRevision, cur.Request)
	}
	wantRow(t, rows(t, s, "a")[0], ReqUsed, "", 0)
	// A second request does not overwrite the waiting one.
	commitReq(t, s, 3, 0, asked("12"))
	wantRow(t, rows(t, s, "a")[1], ReqPending, "", 0)
	if err := s.EndedDone(it.ID, 1); err != nil {
		t.Fatal(err)
	}
	cur = get(t, s, "a")
	want(t, cur, Ready, "", "", 2, 1)
	if cur.Request != "11" || cur.Revision != 1 || cur.PendingRequest != "" || cur.PendingRevision != 0 {
		t.Fatalf("request %q revision %d pending %q", cur.Request, cur.Revision, cur.PendingRequest)
	}
	wantRow(t, rows(t, s, "a")[0], ReqUsed, "", 2)
}

func TestAGoneReportBeforeEndedDoneRefusesAWaitingRequest(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	reportDone(t, s, "r1", it.ID)
	commitReq(t, s, 3, 0, asked("11"))
	_, v, _, _ := s.CursorState("j")
	opts := CommitOptions{KeepCursor: true, Types: "h1", Hooks: withProgress, MaxRevisions: 3}
	if _, err := s.CommitGate2("j", v, opts, nil, []string{"a"}, "k", 0); err != nil {
		t.Fatal(err)
	}
	wantRow(t, rows(t, s, "a")[0], ReqRefused, RefusedEnded, 0)
	s.EndedDone(it.ID, 1)
	cur := get(t, s, "a")
	if cur.Gen != 1 || cur.PendingRequest != "" || cur.Request != "" {
		t.Fatalf("gen %d pending %q request %q", cur.Gen, cur.PendingRequest, cur.Request)
	}
}

func TestADismissDropsAWaitingRequest(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	report(t, s, "r1", it.ID, "needs-input", "q?", lim)
	// The item is waiting: it is open, so the request is pending, not waiting for ended.
	commitReq(t, s, 3, 0, asked("11"))
	wantRow(t, rows(t, s, "a")[0], ReqPending, "", 0)
	if err := s.DismissItem(it.ID); err != nil {
		t.Fatal(err)
	}
	s.EndedDone(it.ID, 1)
	commitReq(t, s, 3, 0)
	wantRow(t, rows(t, s, "a")[0], ReqRefused, RefusedEnded, 0)
}

func TestARefusedPrepareKeepsTheCountAndThePRLink(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	s.ProgressSent(it.ID, it.Gen, nil, nil, nil, link)
	finish(t, s, it, "r1")
	// A gate with prepare: the revision generation starts as preparing.
	_, v, _, _ := s.CursorState("j")
	opts := CommitOptions{KeepCursor: true, Types: "h1", Hooks: both | HookProgress, MaxRevisions: 3}
	if _, err := s.CommitGate2("j", v, opts, []GateItem{asked("11")}, nil, "k", 0); err != nil {
		t.Fatal(err)
	}
	cur := get(t, s, "a")
	want(t, cur, Preparing, "prepare", "", 2, 1)
	if ok, err := s.PrepareRefused(cur.ID, cur.Gen, cur.HookSeq, "stale"); err != nil || !ok {
		t.Fatalf("PrepareRefused = %v, %v", ok, err)
	}
	cur = get(t, s, "a")
	want(t, cur, Done, "ended", "refused", 2, 1)
	if cur.PRLink != link || cur.Attempts != 0 {
		t.Fatalf("link %q attempts %d", cur.PRLink, cur.Attempts)
	}
	wantRow(t, rows(t, s, "a")[0], ReqRefused, "stale", 2)
	if n, _ := usedAfter(t, s); n != 0 {
		t.Fatalf("%d used rows count after a refusal", n)
	}
	// A stale swap loses.
	if ok, _ := s.PrepareRefused(cur.ID, cur.Gen, cur.HookSeq, "stale"); ok {
		t.Fatal("a second refusal won")
	}
}

func usedAfter(t *testing.T, s *Store) (int, error) {
	t.Helper()
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE job='j' AND source_id='a' AND state='used'`).Scan(&n)
	return n, err
}

func TestAPlainReopenClearsThePRLink(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	s.ProgressSent(it.ID, it.Gen, nil, nil, nil, link)
	finish(t, s, it, "r1")
	commit2(t, s, withProgress, []GateItem{{ID: "a", Reopen: true}}, nil)
	cur := get(t, s, "a")
	want(t, cur, Ready, "", "", 2, 1)
	if cur.PRLink != "" || cur.Request != "" || cur.Revision != 0 {
		t.Fatalf("link %q request %q revision %d", cur.PRLink, cur.Request, cur.Revision)
	}
	if len(rows(t, s, "a")) != 0 {
		t.Fatal("a plain reopen added a row")
	}
}

func TestAStoreFromTheOldTriggerGetsTheNewOne(t *testing.T) {
	s := open(t)
	path := ""
	s.DB.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&path)
	old := `CREATE TRIGGER items_progress_gen AFTER UPDATE OF gen ON items WHEN NEW.gen != OLD.gen
		BEGIN UPDATE items SET pr_link = '', pr_at = 0 WHERE id = NEW.id; END`
	if _, err := s.DB.Exec(`DROP TRIGGER items_progress_gen; ` + old); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var sqlText string
	s2.DB.QueryRow(`SELECT sql FROM sqlite_master WHERE type='trigger' AND name='items_progress_gen'`).Scan(&sqlText)
	if !contains(sqlText, "NEW.request = ''") {
		t.Fatalf("the trigger is still the old one: %s", sqlText)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestAPruneKeepsRequestRowsAndAnImportedRefusalDoesNotCount(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	imp := func(id, kind string) GateItem {
		return GateItem{ID: "a", Title: "a", Request: &Request{ID: id, From: "writer", Scope: "pr:1", Imported: kind}}
	}
	// Two imports; one used, one refused. Run twice: the insert is idempotent.
	for i := 0; i < 2; i++ {
		commitReq(t, s, 2, 0, imp("21", "used"), imp("22", "refused"))
	}
	if r := rows(t, s, "a"); len(r) != 2 {
		t.Fatalf("rows = %v", r)
	}
	want(t, get(t, s, "a"), Done, "", "", 1, 1)
	// One used row counts; the limit is 2, so one request starts, and the next is refused.
	commitReq(t, s, 2, 0, asked("31"))
	want(t, get(t, s, "a"), Ready, "", "", 2, 1)
	// Prune the item and the rows stay.
	s.DB.Exec(`UPDATE items SET status='done', ended=1, last_seen=1, hook='', ended_gen=gen WHERE id=?`, it.ID)
	if err := s.PruneEnded(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ItemBySource("j", "a"); err == nil {
		t.Fatal("the item was not pruned")
	}
	if r := rows(t, s, "a"); len(r) != 3 {
		t.Fatalf("rows after prune = %d", len(r))
	}
}

func TestARetryOfARevisionAddsNoRow(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	finish(t, s, it, "r1")
	commitReq(t, s, 3, 0, asked("11"))
	it = get(t, s, "a")
	claim(t, s, "r2")
	report(t, s, "r2", it.ID, "needs-input", "q", lim)
	s.DB.Exec(`UPDATE items SET status='stuck' WHERE id=?`, it.ID)
	if err := s.RetryItem(it.ID, false); err != nil {
		t.Fatal(err)
	}
	cur := get(t, s, "a")
	if cur.Request != "11" || cur.Revision != 1 || len(rows(t, s, "a")) != 1 {
		t.Fatalf("request %q revision %d rows %d", cur.Request, cur.Revision, len(rows(t, s, "a")))
	}
}

func TestRequestJSONRefusesAnUnknownField(t *testing.T) {
	var gi GateItem
	if err := json.Unmarshal([]byte(`{"id":"a","request":{"id":"1","from":"writer","by":"v","scope":"pr:1","text":"x"}}`), &gi); err == nil {
		t.Fatal("an unknown field passed")
	}
	if err := json.Unmarshal([]byte(`{"id":"a","request":{"id":"1","from":"writer","by":"v","scope":"pr:1"}}`), &gi); err != nil || gi.Request.ID != "1" {
		t.Fatalf("a valid request failed: %v", err)
	}
}
