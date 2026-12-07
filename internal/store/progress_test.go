package store

import (
	"database/sql"
	"slices"
	"testing"
	"time"
)

const withProgress = HookEnded | HookProgress

// startItem makes one item of a gate with the progress hook, claims it for run, and
// reports it started.
func startItem(t *testing.T, s *Store, hooks int, src, run string) Item {
	t.Helper()
	commit2(t, s, hooks, []GateItem{{ID: src, Title: src}}, nil)
	it := get(t, s, src)
	// Every test item has the key k: end the runs before, so that the key is free.
	s.DB.Exec(`UPDATE runs SET status='done' WHERE status='running'`)
	ids := claim(t, s, run)
	if !slices.Contains(ids, it.ID) {
		t.Fatalf("claimed %v, not %s", ids, it.ID)
	}
	report(t, s, run, it.ID, "started", "", lim)
	return get(t, s, src)
}

func report(t *testing.T, s *Store, run, id, verb, text string, l Limits) {
	t.Helper()
	if err := s.Tx(func(tx *sql.Tx) error { return ReportItem(tx, run, id, verb, text, l) }); err != nil {
		t.Fatal(err)
	}
}

func addProgress(t *testing.T, s *Store, run, id, text string, step bool) {
	t.Helper()
	if err := s.Tx(func(tx *sql.Tx) error { return AddProgress(tx, run, id, text, step) }); err != nil {
		t.Fatal(err)
	}
}

// rowsOf lists every progress row of an item as kind:status:state, oldest first.
func rowsOf(t *testing.T, s *Store, id string) []string {
	t.Helper()
	rs, err := s.DB.Query(`SELECT kind, status, state FROM progress WHERE item=? ORDER BY seq`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var k, st, state string
		rs.Scan(&k, &st, &state)
		out = append(out, k+":"+st+":"+state)
	}
	return out
}

func wantRows(t *testing.T, s *Store, id string, want ...string) {
	t.Helper()
	if got := rowsOf(t, s, id); !slices.Equal(got, want) {
		t.Fatalf("rows = %v; want %v", got, want)
	}
}

func TestAddProgressKeepsEveryStep(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	addProgress(t, s, "r1", it.ID, "one", false)
	addProgress(t, s, "r1", it.ID, "step one", true)
	addProgress(t, s, "r1", it.ID, "step two", true)
	addProgress(t, s, "r1", it.ID, "two", false)
	wantRows(t, s, it.ID, "status:started:pending", "body::pending", "step::pending", "step::pending", "body::pending")
	got, rows, ok := s.NextProgress("j")
	if !ok || got.ID != it.ID || len(rows) != 5 {
		t.Fatalf("next = %v %d rows %v", got.ID, len(rows), ok)
	}
	if p, ok := s.LatestProgress(it.ID); !ok || p.Text != "two" || p.Step {
		t.Fatalf("latest = %+v %v", p, ok)
	}
	// A run reports only its own items.
	if err := s.Tx(func(tx *sql.Tx) error { return AddProgress(tx, "r2", it.ID, "x", false) }); err == nil {
		t.Fatal("another run's report was stored")
	}
}

func TestTheStatusTriggerWritesARowPerStatusChange(t *testing.T) {
	s := open(t)
	// waiting
	w := startItem(t, s, withProgress, "w", "r1")
	report(t, s, "r1", w.ID, "needs-input", "Ubuntu first?", lim)
	wantRows(t, s, w.ID, "status:started:pending", "status:waiting:pending")
	// ready after a failed attempt from started
	f := startItem(t, s, withProgress, "f", "r2")
	report(t, s, "r2", f.ID, "failed", "no doc", lim)
	wantRows(t, s, f.ID, "status:started:pending", "status:ready:pending")
	// stuck after the last attempt
	k := startItem(t, s, withProgress, "k", "r3")
	report(t, s, "r3", k.ID, "failed", "no doc", Limits{MaxAttempts: 1, MaxRequeues: 5})
	wantRows(t, s, k.ID, "status:started:pending", "status:stuck:pending")
	// unsure: the run ends while the item is started
	u := startItem(t, s, withProgress, "u", "r4")
	s.Tx(func(tx *sql.Tx) error { return EndRunItems(tx, "r4", EndDone, lim) })
	wantRows(t, s, u.ID, "status:started:pending", "status:unsure:pending")
	var text, run string
	s.DB.QueryRow(`SELECT text, run FROM progress WHERE item=? AND status='waiting'`, w.ID).Scan(&text, &run)
	if text != "Ubuntu first?" || run != "r1" {
		t.Fatalf("waiting row = %q run %q", text, run)
	}
	s.DB.QueryRow(`SELECT text, run FROM progress WHERE item=? AND status='ready'`, f.ID).Scan(&text, &run)
	if text != "no doc" || run != "r2" {
		t.Fatalf("ready row = %q run %q", text, run)
	}
}

func TestNoStatusRowBeforeStartedOrWithoutTheHook(t *testing.T) {
	s := open(t)
	// A failed attempt from in_flight, before started: no row.
	commit2(t, s, withProgress, []GateItem{{ID: "a"}}, nil)
	a := get(t, s, "a")
	claim(t, s, "r1")
	report(t, s, "r1", a.ID, "failed", "x", lim)
	wantRows(t, s, a.ID)
	// A gate without the progress hook gets no rows, and its reports are dropped.
	b := startItem(t, s, HookEnded, "b", "r2")
	wantRows(t, s, b.ID)
	addProgress(t, s, "r2", b.ID, "hello", false)
	wantRows(t, s, b.ID, "body::dropped")
	if _, _, ok := s.NextProgress("j"); ok {
		t.Fatal("progress is due for a gate without the hook")
	}
	// cue show and the TUI still see the text.
	if p, ok := s.LatestProgress(b.ID); !ok || p.Text != "hello" {
		t.Fatalf("latest = %+v %v", p, ok)
	}
}

func TestEndedDropsPendingRowsAndLaterReports(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	addProgress(t, s, "r1", it.ID, "one", false)
	report(t, s, "r1", it.ID, "done", "", lim)
	// ended is queued: a report now is dropped, and no progress hook is due.
	addProgress(t, s, "r1", it.ID, "late", false)
	wantRows(t, s, it.ID, "status:started:pending", "body::pending", "body::dropped")
	if _, _, ok := s.NextProgress("j"); ok {
		t.Fatal("progress is due while ended is queued")
	}
	if err := s.EndedDone(it.ID, 1); err != nil {
		t.Fatal(err)
	}
	wantRows(t, s, it.ID, "status:started:dropped", "body::dropped", "body::dropped")
}

func TestFiveFailuresDropTheRowsAndAStatusResetsTheCount(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	for i := 1; i <= MaxEndedTries; i++ {
		gaveUp, err := s.ProgressFailed(it.ID, it.Gen, "HTTP 403")
		if err != nil || gaveUp != (i == MaxEndedTries) {
			t.Fatalf("failure %d: gave up %v, %v", i, gaveUp, err)
		}
		if i == 1 {
			cur := get(t, s, "a")
			if cur.ProgressFails != 1 || cur.ProgressNextAt < time.Now().Unix()+50 {
				t.Fatalf("backoff = %d fails, next %d", cur.ProgressFails, cur.ProgressNextAt)
			}
		}
	}
	wantRows(t, s, it.ID, "status:started:dropped")
	if cur := get(t, s, "a"); cur.Status != Started || cur.Attempts != 0 {
		t.Fatalf("a failure changed the item: %s, %d attempts", cur.Status, cur.Attempts)
	}
	// A new status row resets the count and is due at once.
	report(t, s, "r1", it.ID, "needs-input", "q?", lim)
	cur := get(t, s, "a")
	if cur.ProgressFails != 0 || cur.ProgressNextAt != 0 {
		t.Fatalf("after a status: %d fails, next %d", cur.ProgressFails, cur.ProgressNextAt)
	}
	if _, rows, ok := s.NextProgress("j"); !ok || len(rows) != 1 || rows[0].Status != Waiting {
		t.Fatalf("next = %+v %v", rows, ok)
	}
	if ProgressBackoff(1) != time.Minute || ProgressBackoff(4) != 8*time.Minute || ProgressBackoff(9) != 8*time.Minute {
		t.Fatal("backoff is not 1, 2, 4, then 8 minutes")
	}
}

func TestProgressSentWaitsAMinuteAndKeepsTheLink(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	addProgress(t, s, "r1", it.ID, "one", false)
	addProgress(t, s, "r1", it.ID, "two", false)
	_, rows, _ := s.NextProgress("j")
	if err := s.ProgressSent(it.ID, it.Gen, []int64{rows[0].Seq, rows[2].Seq}, []int64{rows[1].Seq}, nil, "https://github.com/a/b/pull/1"); err != nil {
		t.Fatal(err)
	}
	wantRows(t, s, it.ID, "status:started:sent", "body::dropped", "body::sent")
	cur := get(t, s, "a")
	if cur.PRLink != "https://github.com/a/b/pull/1" || cur.PRAt == 0 || cur.ProgressNextAt < time.Now().Unix()+50 {
		t.Fatalf("after sent = %q %d %d", cur.PRLink, cur.PRAt, cur.ProgressNextAt)
	}
	// A body waits a minute; an empty link keeps the old one.
	addProgress(t, s, "r1", it.ID, "three", false)
	if _, _, ok := s.NextProgress("j"); ok {
		t.Fatal("a body is due within the minute")
	}
	s.ProgressSent(it.ID, it.Gen, nil, nil, nil, "")
	if get(t, s, "a").PRLink != "https://github.com/a/b/pull/1" {
		t.Fatal("an empty link cleared pr_link")
	}
}

func TestANewGenerationClearsThePRLink(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	s.ProgressSent(it.ID, it.Gen, nil, nil, nil, "https://github.com/a/b/pull/1")
	// A retry in the same generation keeps the link.
	report(t, s, "r1", it.ID, "failed", "x", lim)
	if get(t, s, "a").PRLink == "" {
		t.Fatal("a retry cleared pr_link")
	}
	s.DismissItem(it.ID)
	s.EndedDone(it.ID, 1)
	commit2(t, s, withProgress, []GateItem{{ID: "a", Reopen: true}}, nil)
	if cur := get(t, s, "a"); cur.Gen != 2 || cur.PRLink != "" || cur.PRAt != 0 {
		t.Fatalf("gen %d link %q at %d", cur.Gen, cur.PRLink, cur.PRAt)
	}
}

func TestAStoreFromTheOldSchemaGetsTheTrigger(t *testing.T) {
	s := open(t)
	path := ""
	s.DB.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&path)
	if _, err := s.DB.Exec(`DROP TRIGGER items_progress_status; DROP TRIGGER items_progress_gen`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var n int
	s2.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name IN ('items_progress_status','items_progress_gen')`).Scan(&n)
	if n != 2 {
		t.Fatalf("%d of 2 triggers after reopen", n)
	}
}

func TestPendingHookJobsListsAJobWithOnlyProgress(t *testing.T) {
	s := open(t)
	startItem(t, s, withProgress, "a", "r1")
	jobs, err := s.PendingHookJobs()
	if err != nil || !slices.Equal(jobs, []string{"j"}) {
		t.Fatalf("jobs = %v, %v", jobs, err)
	}
}

func TestPruneEndedDeletesTheProgressRows(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	addProgress(t, s, "r1", it.ID, "one", false)
	s.LogCheck(GateCheck{Job: "j", Result: "sent", Hook: "progress", Item: it.ID})
	s.LogCheck(GateCheck{Job: "j", Result: "ok"})
	report(t, s, "r1", it.ID, "done", "", lim)
	s.EndedDone(it.ID, 1)
	if err := s.PruneEnded(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	wantRows(t, s, it.ID)
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM gate_checks WHERE hook='progress'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d progress log rows left", n)
	}
	s.DB.QueryRow(`SELECT COUNT(*) FROM gate_checks`).Scan(&n)
	if n != 1 {
		t.Fatalf("the check row is gone too: %d rows", n)
	}
}

func TestMarkGoneByIDMarksOneItem(t *testing.T) {
	s := open(t)
	it := startItem(t, s, withProgress, "a", "r1")
	commit2(t, s, withProgress, []GateItem{{ID: "b"}}, nil)
	if err := s.MarkGoneByID(it.ID); err != nil {
		t.Fatal(err)
	}
	if cur := get(t, s, "a"); !cur.Gone || cur.Status != Started {
		t.Fatalf("a = gone %v %s", cur.Gone, cur.Status)
	}
	if b := get(t, s, "b"); b.Gone {
		t.Fatal("b is gone too")
	}
}
