package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// An old database has a gate_checks table without the measurement columns. Open adds
// them, old rows keep the defaults, and a new row stores and returns every field.
func TestGateCheckMeasurementsUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE gate_checks (
	  id INTEGER PRIMARY KEY AUTOINCREMENT,
	  job TEXT NOT NULL, at INTEGER NOT NULL, result TEXT NOT NULL,
	  summary TEXT NOT NULL DEFAULT '', cost REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
	  dry INTEGER NOT NULL DEFAULT 0);
	INSERT INTO gate_checks(job, at, result) VALUES('j', 100, 'quiet')`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func(f func() time.Time) { Now = f }(Now)
	Now = func() time.Time { return time.Unix(500, 0) }
	if err := s.LogCheck(GateCheck{Job: "j", Result: "items", Trigger: "webhook", StartedAt: 490, DurationMS: 1234, ChangeAt: 480, Announced: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Checks("j", 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("checks = %+v, %v", got, err)
	}
	n, o := got[0], got[1] // newest first
	if n.Trigger != "webhook" || n.StartedAt != 490 || n.DurationMS != 1234 || n.ChangeAt != 480 || n.Announced != 1 || n.At != 500 {
		t.Errorf("new row = %+v", n)
	}
	if o.Trigger != "" || o.StartedAt != 0 || o.DurationMS != 0 || o.ChangeAt != 0 || o.Announced != 0 || o.At != 100 {
		t.Errorf("old row = %+v", o)
	}
}

// An old database has a deliveries table without repo. Open adds the column and the index,
// old rows keep ”, and a new row stores its repository.
func TestDeliveriesRepoUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE deliveries (
	  id INTEGER PRIMARY KEY AUTOINCREMENT,
	  job TEXT NOT NULL, at INTEGER NOT NULL,
	  delivery TEXT NOT NULL DEFAULT '', event TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
	  status TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '', item TEXT NOT NULL DEFAULT '',
	  code INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL DEFAULT '');
	INSERT INTO deliveries(job, at, status, code) VALUES('j', 100, 'pending', 202)`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='deliveries_repo'`).Scan(&n)
	if n != 1 {
		t.Error("the index deliveries_repo is missing")
	}
	if _, err := s.LogDelivery(Delivery{Job: "*", Status: DeliveryUnrouted, Repo: "kit/a", Code: 200}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Deliveries("j", 10)
	if err != nil || len(got) != 1 || got[0].Repo != "" || got[0].Status != DeliveryPending {
		t.Errorf("old row = %+v, %v", got, err)
	}
	got, err = s.Deliveries("*", 10)
	if err != nil || len(got) != 1 || got[0].Repo != "kit/a" || got[0].Status != DeliveryUnrouted {
		t.Errorf("new row = %+v, %v", got, err)
	}
}

// LastDeliveryAt counts the rows that reached a job, for one entry only.
func TestLastDeliveryAt(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	counted := []string{DeliveryPending, DeliveryGating, DeliveryAccepted, DeliveryFiltered, DeliveryUnrouted}
	skipped := []string{DeliveryKnown, DeliveryRejected, DeliveryQueueFull, DeliveryFailed, DeliveryDuplicate}
	at := int64(100)
	for _, st := range counted {
		s.LogDelivery(Delivery{Job: "j", Repo: "kit/a", Status: st, At: at, Code: 202})
		at += 10
	}
	newest := at - 10
	for _, st := range skipped {
		s.LogDelivery(Delivery{Job: "j", Repo: "kit/a", Status: st, At: at, Code: 202})
		at += 10
	}
	s.LogDelivery(Delivery{Job: "j", Repo: "kit/b", Status: DeliveryAccepted, At: 5000, Code: 202})
	s.LogDelivery(Delivery{Job: "j", Repo: "", Status: DeliveryAccepted, At: 6000, Code: 202})
	if got := s.LastDeliveryAt("kit/a"); got != newest {
		t.Errorf("kit/a = %d, want %d", got, newest)
	}
	if got := s.LastDeliveryAt("kit/b"); got != 5000 {
		t.Errorf("kit/b = %d, want 5000", got)
	}
	if got := s.LastDeliveryAt("kit/zzz"); got != 0 {
		t.Errorf("unknown = %d", got)
	}
	if got := s.LastDeliveryAt(""); got != 0 {
		t.Errorf("empty = %d", got)
	}
}

func TestDeleteEgress(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, run := range []string{"r1", "r1", "r2"} {
		err := s.Tx(func(tx *sql.Tx) error {
			return LogEgress(tx, Egress{Run: run, Tool: "Bash", Input: "{}", Decision: "deny"})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEgress("r1"); err != nil {
		t.Fatal(err)
	}
	count := func(run string) int {
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM egress_log WHERE run = ?`, run).Scan(&n)
		return n
	}
	if count("r1") != 0 || count("r2") != 1 {
		t.Errorf("rows left: r1 %d, r2 %d; want 0 and 1", count("r1"), count("r2"))
	}
}

func TestLastCheckStart(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.LastCheckStart("j"); got != 0 {
		t.Errorf("no checks: %d", got)
	}
	s.LogCheck(GateCheck{Job: "j", Result: "quiet", Trigger: "interval", StartedAt: 100})
	s.LogCheck(GateCheck{Job: "j", Result: "dry", Trigger: "manual", StartedAt: 200, Dry: true})
	s.LogCheck(GateCheck{Job: "j", Result: "sent", Hook: "progress", Item: "i", StartedAt: 300})
	s.LogCheck(GateCheck{Job: "other", Result: "quiet", Trigger: "interval", StartedAt: 400})
	if got := s.LastCheckStart("j"); got != 100 {
		t.Errorf("last start = %d, want 100 (dry, hook, and other jobs do not count)", got)
	}
}

// A database from before the waiting column opens, and LastWaiting reports no list.
func TestWaitingColumnUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE gate_checks (
	  id INTEGER PRIMARY KEY AUTOINCREMENT,
	  job TEXT NOT NULL, at INTEGER NOT NULL, result TEXT NOT NULL,
	  summary TEXT NOT NULL DEFAULT '', cost REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
	  dry INTEGER NOT NULL DEFAULT 0);
	INSERT INTO gate_checks(job, at, result) VALUES('j', 100, 'quiet')`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ws, at, ok := s.LastWaiting("j"); ok || ws != nil || at != 0 {
		t.Errorf("old database: %v, %d, %v", ws, at, ok)
	}
	got, _ := s.Checks("j", 5)
	if len(got) != 1 || got[0].WaitingSet || got[0].Waiting != nil {
		t.Errorf("old row = %+v", got)
	}
}

// The latest real check that set the column wins. A reply without the field, a failed check, a
// dry check, a hook row, and another job's check do not hide it; [] clears it.
func TestLastWaiting(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, ok := s.LastWaiting("j"); ok {
		t.Fatal("no checks: ok")
	}
	a := []WaitingEntry{{ID: "CUE-2:build", Reason: "CUE-1 is not Done", On: "CUE-1"}}
	b := []WaitingEntry{{ID: "x", Reason: "r1"}, {ID: "y", Reason: "r2"}}
	s.LogCheck(GateCheck{Job: "j", Result: "quiet", StartedAt: 100, Waiting: a, WaitingSet: true})
	if ws, at, ok := s.LastWaiting("j"); !ok || at != 100 || len(ws) != 1 || ws[0] != a[0] {
		t.Fatalf("set: %v, %d, %v", ws, at, ok)
	}
	// None of these writes the column.
	s.LogCheck(GateCheck{Job: "j", Result: "quiet", StartedAt: 110})
	s.LogCheck(GateCheck{Job: "j", Result: "failed", StartedAt: 120, Error: "boom"})
	s.LogCheck(GateCheck{Job: "j", Result: "dry", StartedAt: 130, Dry: true, Waiting: b, WaitingSet: true})
	s.LogCheck(GateCheck{Job: "j", Result: "sent", Hook: "progress", Item: "i", StartedAt: 140, Waiting: b, WaitingSet: true})
	s.LogCheck(GateCheck{Job: "other", Result: "quiet", StartedAt: 150, Waiting: b, WaitingSet: true})
	if ws, at, ok := s.LastWaiting("j"); !ok || at != 100 || len(ws) != 1 {
		t.Fatalf("after rows that do not count: %v, %d, %v", ws, at, ok)
	}
	// A newer list replaces it.
	s.LogCheck(GateCheck{Job: "j", Result: "quiet", StartedAt: 200, Waiting: b, WaitingSet: true})
	if ws, at, ok := s.LastWaiting("j"); !ok || at != 200 || len(ws) != 2 {
		t.Fatalf("replaced: %v, %d, %v", ws, at, ok)
	}
	// [] clears: the row is set, with no entries.
	s.LogCheck(GateCheck{Job: "j", Result: "quiet", StartedAt: 300, WaitingSet: true})
	if ws, at, ok := s.LastWaiting("j"); !ok || at != 300 || len(ws) != 0 {
		t.Fatalf("cleared: %v, %d, %v", ws, at, ok)
	}
	// The log shows the list of a row.
	got, _ := s.Checks("j", 20)
	if !got[0].WaitingSet || len(got[0].Waiting) != 0 {
		t.Errorf("cleared row: %+v", got[0])
	}
	if !got[1].WaitingSet || len(got[1].Waiting) != 2 {
		t.Errorf("replaced row: %+v", got[1])
	}
}

// A database from before paused_by gets the column, and its paused jobs have the marker ”.
func TestPausedByColumnUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cue.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE jobs (
	  name TEXT PRIMARY KEY,
	  paused INTEGER NOT NULL DEFAULT 1,
	  holds TEXT NOT NULL DEFAULT '{}',
	  conditions TEXT NOT NULL DEFAULT '{}',
	  failed_runs INTEGER NOT NULL DEFAULT 0,
	  failed_checks INTEGER NOT NULL DEFAULT 0,
	  next_check INTEGER NOT NULL DEFAULT 0,
	  last_check INTEGER NOT NULL DEFAULT 0);
	INSERT INTO jobs(name, paused) VALUES('j', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	js, err := s.Job("j")
	if err != nil || !js.Paused || js.PausedBy != "" {
		t.Fatalf("job = %+v, %v", js, err)
	}
}

// PauseFor pauses with a reason. SetPaused, in both directions, clears the reason.
func TestPauseForAndSetPaused(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.EnsureJob("j")
	s.SetPaused("j", false)
	if err := s.PauseFor("j", "lifecycle:dev-cue"); err != nil {
		t.Fatal(err)
	}
	if js, _ := s.Job("j"); !js.Paused || js.PausedBy != "lifecycle:dev-cue" {
		t.Errorf("after PauseFor: %+v", js)
	}
	s.SetPaused("j", true)
	if js, _ := s.Job("j"); !js.Paused || js.PausedBy != "" {
		t.Errorf("after SetPaused(true): %+v", js)
	}
	s.PauseFor("j", "lifecycle:dev-cue")
	s.SetPaused("j", false)
	if js, _ := s.Job("j"); js.Paused || js.PausedBy != "" {
		t.Errorf("after SetPaused(false): %+v", js)
	}
}

// The condition lifecycle stops a job. The conditions invalid, cwd, and failing only display.
func TestRunnableLifecycleCondition(t *testing.T) {
	run := func(conds map[string]string) bool {
		return JobState{Holds: map[string]string{}, Conditions: conds}.Runnable()
	}
	if !run(nil) {
		t.Fatal("a job with no condition does not run")
	}
	if run(map[string]string{"lifecycle": "lifecycle:x is broken"}) {
		t.Error("a job with the condition lifecycle runs")
	}
	for _, c := range []string{"invalid", "cwd", "failing"} {
		if !run(map[string]string{c: "why"}) {
			t.Errorf("the condition %s stops the job", c)
		}
	}
	if (JobState{Paused: true, Holds: map[string]string{}}).Runnable() {
		t.Error("a paused job runs")
	}
}
