// Package store keeps cue's state in SQLite.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the database.
type Store struct {
	DB *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS jobs (
  name TEXT PRIMARY KEY,
  paused INTEGER NOT NULL DEFAULT 1,
  holds TEXT NOT NULL DEFAULT '{}',
  conditions TEXT NOT NULL DEFAULT '{}',
  failed_runs INTEGER NOT NULL DEFAULT 0,
  failed_checks INTEGER NOT NULL DEFAULT 0,
  next_check INTEGER NOT NULL DEFAULT 0,
  last_check INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS cursors (job TEXT PRIMARY KEY, cursor TEXT NOT NULL, version INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS items (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  source_id TEXT NOT NULL,
  key TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  requeues INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  run_id TEXT NOT NULL DEFAULT '',
  prior_status TEXT NOT NULL DEFAULT '',
  question TEXT NOT NULL DEFAULT '',
  answer TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  gone INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL,
  ended INTEGER NOT NULL DEFAULT 0,
  manual INTEGER NOT NULL DEFAULT 0,
  UNIQUE(job, source_id)
);
CREATE INDEX IF NOT EXISTS items_status ON items(job, status);
CREATE TABLE IF NOT EXISTS gate_checks (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job TEXT NOT NULL, at INTEGER NOT NULL, result TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '', cost REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '',
  dry INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS runs (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  key TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'run',
  status TEXT NOT NULL,
  failure TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  leaked INTEGER NOT NULL DEFAULT 0,
  prompt TEXT NOT NULL DEFAULT '',
  session TEXT NOT NULL DEFAULT '',
  parent TEXT NOT NULL DEFAULT '',
  shim_pid INTEGER NOT NULL DEFAULT 0,
  shim_start INTEGER NOT NULL DEFAULT 0,
  harness_version TEXT NOT NULL DEFAULT '',
  journal_seq INTEGER NOT NULL DEFAULT 0,
  probe INTEGER NOT NULL DEFAULT 0,
  cost REAL NOT NULL DEFAULT 0,
  summary TEXT NOT NULL DEFAULT '',
  started INTEGER NOT NULL,
  ended INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS runs_status ON runs(status);
CREATE UNIQUE INDEX IF NOT EXISTS runs_one_per_key ON runs(job, key) WHERE status = 'running';
CREATE TABLE IF NOT EXISTS pending_replies (
  run TEXT PRIMARY KEY, job TEXT NOT NULL, key TEXT NOT NULL, answers TEXT NOT NULL DEFAULT '{}',
  message TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS processes (
  run TEXT NOT NULL, pid INTEGER NOT NULL, start INTEGER NOT NULL, cmd TEXT NOT NULL DEFAULT '',
  last_seen INTEGER NOT NULL, PRIMARY KEY (run, pid, start)
);
CREATE TABLE IF NOT EXISTS egress_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run TEXT NOT NULL, item TEXT NOT NULL DEFAULT '', agent TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL, tool TEXT NOT NULL, input TEXT NOT NULL,
  decision TEXT NOT NULL, rule TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS costs (job TEXT NOT NULL, day TEXT NOT NULL, cost REAL NOT NULL DEFAULT 0, PRIMARY KEY (job, day));
CREATE TABLE IF NOT EXISTS dismissed (ref TEXT PRIMARY KEY, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS run_usage (
  run TEXT PRIMARY KEY,
  input INTEGER NOT NULL DEFAULT 0,
  cache_write INTEGER NOT NULL DEFAULT 0,
  cache_read INTEGER NOT NULL DEFAULT 0,
  output INTEGER NOT NULL DEFAULT 0,
  turns INTEGER NOT NULL DEFAULT 0,
  tools INTEGER NOT NULL DEFAULT 0,
  startup INTEGER NOT NULL DEFAULT 0,
  startup_cost REAL NOT NULL DEFAULT 0,
  cost REAL NOT NULL DEFAULT 0,
  model TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS progress (
  item   TEXT    NOT NULL,                   -- items.id
  gen    INTEGER NOT NULL,
  seq    INTEGER NOT NULL,                   -- per item, increasing
  kind   TEXT    NOT NULL,                   -- body | step | status
  text   TEXT    NOT NULL DEFAULT '',
  status TEXT    NOT NULL DEFAULT '',        -- for kind = status
  run    TEXT    NOT NULL DEFAULT '',
  at     INTEGER NOT NULL,
  state  TEXT    NOT NULL DEFAULT 'pending', -- pending | sent | dropped
  PRIMARY KEY (item, seq)
);
CREATE INDEX IF NOT EXISTS progress_state ON progress(state, item);
CREATE INDEX IF NOT EXISTS progress_run ON progress(run);
-- Each run that took an item, in the item's generation at that time.
CREATE TABLE IF NOT EXISTS item_runs (
  item TEXT NOT NULL,
  gen INTEGER NOT NULL,
  run TEXT NOT NULL,
  PRIMARY KEY (item, run)
);
-- A request for a revision, and what the store did with it. The key is the job and the
-- source ID, not the item's uid, so that a prune or a clean of the item cannot reset the
-- count. cue never deletes a row.
CREATE TABLE IF NOT EXISTS requests (
  job TEXT NOT NULL, source_id TEXT NOT NULL, request TEXT NOT NULL,
  scope TEXT NOT NULL, from_kind TEXT NOT NULL, by TEXT NOT NULL,
  state TEXT NOT NULL,         -- pending, used, refused
  reason TEXT NOT NULL DEFAULT '', gen INTEGER NOT NULL DEFAULT 0,
  imported INTEGER NOT NULL DEFAULT 0, noticed INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL, last_seen INTEGER NOT NULL,
  PRIMARY KEY (job, source_id, request)
);
-- Named counts of a gate, by job and scope. A check reply raises one through an item.
CREATE TABLE IF NOT EXISTS counters (
  job TEXT NOT NULL, scope TEXT NOT NULL, name TEXT NOT NULL,
  value INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL,
  PRIMARY KEY (job, scope, name)
);
`

// Open opens or creates the database.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema + deliverySchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := addColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	// The indexes need deliveries.repo and body_hash and gate_checks.item and hook, which addColumns adds to
	// an old database. The gate_checks indexes keep a run listing from scanning the whole gate
	// log once for each item.
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS deliveries_repo ON deliveries(repo, at);
CREATE INDEX IF NOT EXISTS deliveries_body ON deliveries(job, body_hash);
CREATE INDEX IF NOT EXISTS gate_checks_item ON gate_checks(item, hook, id);
CREATE INDEX IF NOT EXISTS gate_checks_job ON gate_checks(job, hook, id);
CREATE INDEX IF NOT EXISTS items_run ON items(run_id, created);
CREATE INDEX IF NOT EXISTS runs_parent ON runs(parent, kind, started)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	// An item claimed before item_runs existed keeps its newest run. The insert is idempotent.
	if _, err := db.Exec(`INSERT OR IGNORE INTO item_runs(item, gen, run) SELECT id, gen, run_id FROM items WHERE run_id != ''`); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if _, err := db.Exec(triggers); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := replaceProgressGen(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{DB: db}, nil
}

// progressGen is the trigger that gives a new generation a clean PR link. A revision keeps
// its PR: the UPDATE that bumps gen also sets request, so the trigger sees it.
const progressGen = `
CREATE TRIGGER items_progress_gen AFTER UPDATE OF gen ON items
WHEN NEW.gen != OLD.gen AND NEW.request = ''
BEGIN
  UPDATE items SET pr_link = '', pr_at = 0, progress_next_at = 0, progress_fails = 0 WHERE id = NEW.id;
END;`

// replaceProgressGen drops the trigger items_progress_gen and creates the current one in one
// transaction. CREATE TRIGGER IF NOT EXISTS alone would never update an existing database.
func replaceProgressGen(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TRIGGER IF EXISTS items_progress_gen`); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(progressGen); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// columns lists the columns that later versions added to a table, with their definitions.
var columns = []struct{ table, name, def string }{
	{"items", "manual", "INTEGER NOT NULL DEFAULT 0"},
	// The item life cycle of protocol 2 gates (docs/design.md, "Hooks").
	{"items", "gen", "INTEGER NOT NULL DEFAULT 1"},           // goes up on each reopen
	{"items", "ended_gen", "INTEGER NOT NULL DEFAULT 0"},     // the generation whose ended hook succeeded
	{"items", "prepared", "TEXT NOT NULL DEFAULT ''"},        // the prepare result as JSON; '' is none
	{"items", "hook", "TEXT NOT NULL DEFAULT ''"},            // the pending hook: '', 'prepare', or 'ended'
	{"items", "hook_reason", "TEXT NOT NULL DEFAULT ''"},     // the reason the pending ended hook gets
	{"items", "hook_seq", "INTEGER NOT NULL DEFAULT 0"},      // compare-and-swap key; the trigger items_hook_seq sets it
	{"items", "hook_attempts", "INTEGER NOT NULL DEFAULT 0"}, // failed tries of the pending hook
	{"items", "hook_next_at", "INTEGER NOT NULL DEFAULT 0"},  // when the pending hook may run again
	{"items", "hook_error", "TEXT NOT NULL DEFAULT ''"},      // the last failure of the pending hook
	{"items", "types", "TEXT NOT NULL DEFAULT ''"},           // the types hash the data was written with; '' is protocol 1
	{"items", "last_seen", "INTEGER NOT NULL DEFAULT 0"},     // the last check that reported the source ID
	{"items", "pending_title", "TEXT NOT NULL DEFAULT ''"},   // a reopen that waits for the ended hook
	{"items", "pending_data", "TEXT NOT NULL DEFAULT ''"},
	{"cursors", "types", "TEXT NOT NULL DEFAULT ''"},
	{"items", "hooks", "INTEGER NOT NULL DEFAULT 0"},    // HookPrepare | HookEnded: the item has a folder
	{"gate_checks", "hook", "TEXT NOT NULL DEFAULT ''"}, // '' for a check; prepare or ended for a hook
	{"gate_checks", "item", "TEXT NOT NULL DEFAULT ''"},
	// What a check measures (docs/design.md, "The gate check log").
	{"gate_checks", "trigger", "TEXT NOT NULL DEFAULT ''"},       // interval, webhook, manual, ...; '' before the upgrade
	{"gate_checks", "started_at", "INTEGER NOT NULL DEFAULT 0"},  // when the check began, Unix seconds
	{"gate_checks", "duration_ms", "INTEGER NOT NULL DEFAULT 0"}, // how long the check took
	{"gate_checks", "change_at", "INTEGER NOT NULL DEFAULT 0"},   // when the found work became known to cue, or an upper bound; 0 when unknown
	{"gate_checks", "announced", "INTEGER NOT NULL DEFAULT 0"},   // 1 when a webhook delivery was part of the check
	{"gate_checks", "waiting", "TEXT NOT NULL DEFAULT ''"},       // JSON list of WaitingEntry; '' when the reply had no field
	// The progress hook (docs/design.md, "Progress").
	{"items", "pr_link", "TEXT NOT NULL DEFAULT ''"},            // the PR URL that a progress reply gave; a new generation clears it
	{"items", "pr_at", "INTEGER NOT NULL DEFAULT 0"},            // the last successful progress hook
	{"items", "progress_next_at", "INTEGER NOT NULL DEFAULT 0"}, // when the progress hook may run again
	{"items", "progress_fails", "INTEGER NOT NULL DEFAULT 0"},   // failed progress hooks in a row
	// Who paused the job: "lifecycle:<name>", or '' for a pause by hand.
	{"jobs", "paused_by", "TEXT NOT NULL DEFAULT ''"},
	// Revisions (docs/design.md, "Revisions"). revision and request describe the current
	// generation: 0 and '' for a generation that no request started. The pending_ columns
	// belong to a reopen that waits for the ended hook.
	{"items", "revision", "INTEGER NOT NULL DEFAULT 0"},
	{"items", "request", "TEXT NOT NULL DEFAULT ''"},
	{"items", "pending_revision", "INTEGER NOT NULL DEFAULT 0"},
	{"items", "pending_request", "TEXT NOT NULL DEFAULT ''"},
	// The forward entry's repository of a delivery, from the config; '' for an old row or a job route.
	{"deliveries", "repo", "TEXT NOT NULL DEFAULT ''"},
	// The counter scope that the gate named for the item; '' is none.
	{"items", "scope", "TEXT NOT NULL DEFAULT ''"},
	// The hex SHA-256 of a signed delivery body; '' for a cue fire, a token delivery, or an old row.
	{"deliveries", "body_hash", "TEXT NOT NULL DEFAULT ''"},
}

// triggers keeps items.hook_seq current: every write to the status, the pending hook, or
// the pending reopen increments it, so a hook result can commit with a compare-and-swap.
// SQLite does not run a trigger from its own UPDATE, because recursive triggers are off.
const triggers = `
CREATE TRIGGER IF NOT EXISTS items_hook_seq AFTER UPDATE OF status, hook, hook_reason, pending_title, pending_data ON items
BEGIN
  UPDATE items SET hook_seq = OLD.hook_seq + 1 WHERE id = NEW.id;
END;
-- An item with a folder that reaches done, gone, or dismissed gets its ended hook, from
-- every path that ends an item. Gone and dismissed also clear a reopen that waits.
CREATE TRIGGER IF NOT EXISTS items_ended AFTER UPDATE OF status ON items
WHEN NEW.hooks != 0 AND NEW.status IN ('done','gone','dismissed') AND OLD.status NOT IN ('done','gone','dismissed') AND NEW.ended_gen < NEW.gen
BEGIN
  UPDATE items SET hook = 'ended', hook_reason = NEW.status, hook_attempts = 0, hook_next_at = 0, hook_error = '',
    pending_title = '', pending_data = '' WHERE id = NEW.id;
END;
-- An item of a gate with the progress hook gets a status row when its run starts, asks a
-- question, ends unsure or stuck, or fails an attempt. The row is due at once. A row other
-- than started needs a started row in the same generation.
CREATE TRIGGER IF NOT EXISTS items_progress_status AFTER UPDATE OF status ON items
WHEN NEW.hooks & 4 != 0 AND NEW.ended_gen < NEW.gen AND NEW.status != OLD.status
  AND (NEW.status IN ('started','waiting','unsure','stuck') OR (NEW.status = 'ready' AND OLD.status IN ('in_flight','started')))
  AND (NEW.status = 'started' OR EXISTS (SELECT 1 FROM progress p WHERE p.item = NEW.id AND p.gen = NEW.gen AND p.kind = 'status' AND p.status = 'started'))
BEGIN
  INSERT INTO progress(item, gen, seq, kind, text, status, run, at)
  VALUES (NEW.id, NEW.gen, COALESCE((SELECT MAX(p.seq) FROM progress p WHERE p.item = NEW.id), 0) + 1, 'status',
    CASE WHEN NEW.status = 'waiting' THEN NEW.question WHEN NEW.status IN ('ready','stuck') THEN NEW.error ELSE '' END,
    NEW.status, OLD.run_id, CAST(strftime('%s','now') AS INTEGER));
  UPDATE items SET progress_next_at = 0, progress_fails = 0 WHERE id = NEW.id;
END;
-- The trigger items_progress_gen is in progressGen: Open replaces it on every start.
-- Every run that takes an item (a claim, a reply) gets a row in item_runs.
CREATE TRIGGER IF NOT EXISTS items_run AFTER UPDATE OF run_id ON items
WHEN NEW.run_id != '' AND NEW.run_id != OLD.run_id
BEGIN
  INSERT OR IGNORE INTO item_runs(item, gen, run) VALUES (NEW.id, NEW.gen, NEW.run_id);
END;
-- A deleted item takes its item_runs rows with it.
CREATE TRIGGER IF NOT EXISTS items_runs_gone AFTER DELETE ON items
BEGIN
  DELETE FROM item_runs WHERE item = OLD.id;
END;`

// addColumns adds the columns that a database from an older version lacks.
func addColumns(db *sql.DB) error {
	for _, c := range columns {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, c.table, c.name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN "` + c.name + `" ` + c.def); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Tx runs fn in one transaction.
func (s *Store) Tx(fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Now is the clock. Tests replace it.
var Now = func() time.Time { return time.Now() }

func now() int64 { return Now().Unix() }

const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"

// NewID returns a short ID with a prefix letter, such as r7f3a.
func NewID(prefix string) string {
	b := make([]byte, 4)
	rand.Read(b)
	out := []byte(prefix)
	for _, c := range b {
		out = append(out, alphabet[int(c)%len(alphabet)])
	}
	return string(out)
}

func (s *Store) GetMeta(key string) string {
	var v string
	s.DB.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	return v
}

func (s *Store) SetMeta(key, value string) error {
	_, err := s.DB.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// JobState is the stored state of a job.
type JobState struct {
	Name         string            `json:"name"`
	Paused       bool              `json:"paused"`
	Holds        map[string]string `json:"holds"`
	Conditions   map[string]string `json:"conditions"`
	FailedRuns   int               `json:"failed_runs"`
	FailedChecks int               `json:"failed_checks"`
	NextCheck    int64             `json:"next_check"`
	LastCheck    int64             `json:"last_check"`
	// PausedBy is the reason of the pause, such as "lifecycle:dev-cue". It is empty for a
	// pause by hand.
	PausedBy string `json:"paused_by,omitempty"`
}

// Runnable reports whether the job may check and run. The condition lifecycle stops a job: its
// lifecycle file is broken, so its shared values are not known. The other conditions only
// display.
func (j JobState) Runnable() bool {
	return !j.Paused && len(j.Holds) == 0 && j.Conditions["lifecycle"] == ""
}

// EnsureJob creates the row for a job. A new job starts paused.
func (s *Store) EnsureJob(name string) error {
	_, err := s.DB.Exec(`INSERT OR IGNORE INTO jobs(name, paused) VALUES(?, 1)`, name)
	return err
}

func (s *Store) Job(name string) (JobState, error) {
	var js JobState
	var holds, conds string
	err := s.DB.QueryRow(`SELECT name, paused, holds, conditions, failed_runs, failed_checks, next_check, last_check, paused_by FROM jobs WHERE name=?`, name).
		Scan(&js.Name, &js.Paused, &holds, &conds, &js.FailedRuns, &js.FailedChecks, &js.NextCheck, &js.LastCheck, &js.PausedBy)
	if err != nil {
		return js, notFound(err, "job", name)
	}
	json.Unmarshal([]byte(holds), &js.Holds)
	json.Unmarshal([]byte(conds), &js.Conditions)
	if js.Holds == nil {
		js.Holds = map[string]string{}
	}
	if js.Conditions == nil {
		js.Conditions = map[string]string{}
	}
	return js, nil
}

func (s *Store) Jobs() ([]JobState, error) {
	rows, err := s.DB.Query(`SELECT name FROM jobs ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	var out []JobState
	for _, n := range names {
		js, err := s.Job(n)
		if err == nil {
			out = append(out, js)
		}
	}
	return out, nil
}

// SetPaused sets or clears a pause by hand. It clears the marker.
func (s *Store) SetPaused(name string, paused bool) error {
	_, err := s.DB.Exec(`UPDATE jobs SET paused=?, paused_by='' WHERE name=?`, paused, name)
	return err
}

// PauseFor pauses a job for a reason such as "lifecycle:dev-cue", in one statement.
func (s *Store) PauseFor(name, reason string) error {
	_, err := s.DB.Exec(`UPDATE jobs SET paused=1, paused_by=? WHERE name=?`, reason, name)
	return err
}

// SetHold adds a hold with a reason, or removes it when reason is empty.
func (s *Store) SetHold(name, hold, reason string) error {
	return s.updateSet(name, "holds", hold, reason)
}

// SetCondition adds a condition with a reason, or removes it when reason is empty.
func (s *Store) SetCondition(name, cond, reason string) error {
	return s.updateSet(name, "conditions", cond, reason)
}

func (s *Store) updateSet(name, col, key, reason string) error {
	js, err := s.Job(name)
	if err != nil {
		return err
	}
	m := js.Holds
	if col == "conditions" {
		m = js.Conditions
	}
	if reason == "" {
		delete(m, key)
	} else {
		m[key] = reason
	}
	b, _ := json.Marshal(m)
	_, err = s.DB.Exec(`UPDATE jobs SET `+col+`=? WHERE name=?`, string(b), name)
	return err
}

func (s *Store) SetJobCounters(name string, failedRuns, failedChecks int) error {
	_, err := s.DB.Exec(`UPDATE jobs SET failed_runs=?, failed_checks=? WHERE name=?`, failedRuns, failedChecks, name)
	return err
}

func (s *Store) SetNextCheck(name string, next, last int64) error {
	_, err := s.DB.Exec(`UPDATE jobs SET next_check=?, last_check=? WHERE name=?`, next, last, name)
	return err
}

// Cursor returns a job's gate cursor and its version.
func (s *Store) Cursor(job string) (json.RawMessage, int64) {
	var c string
	var v int64
	if err := s.DB.QueryRow(`SELECT cursor, version FROM cursors WHERE job=?`, job).Scan(&c, &v); err != nil {
		return json.RawMessage("{}"), 0
	}
	return json.RawMessage(c), v
}

func (s *Store) ResetCursor(job string) error {
	_, err := s.DB.Exec(`DELETE FROM cursors WHERE job=?`, job)
	return err
}

// AddCost adds cost to the job's total for today.
func (s *Store) AddCost(job string, cost float64) error {
	if cost == 0 {
		return nil
	}
	return s.Tx(func(tx *sql.Tx) error { return AddJobCost(tx, job, cost) })
}

// AddJobCost adds cost to the job's total for today, in a transaction.
func AddJobCost(tx *sql.Tx, job string, cost float64) error {
	if cost == 0 {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO costs(job,day,cost) VALUES(?,?,?) ON CONFLICT(job,day) DO UPDATE SET cost=cost+excluded.cost`, job, Today(), cost)
	return err
}

func Today() string { return Now().Format("2006-01-02") }

func (s *Store) CostToday(job string) float64 {
	var c float64
	if job == "" {
		s.DB.QueryRow(`SELECT COALESCE(SUM(cost),0) FROM costs WHERE day=?`, Today()).Scan(&c)
		return c
	}
	s.DB.QueryRow(`SELECT cost FROM costs WHERE job=? AND day=?`, job, Today()).Scan(&c)
	return c
}

// GateCheck is one row of the gate log.
type GateCheck struct {
	ID      int64   `json:"id"`
	Job     string  `json:"job"`
	At      int64   `json:"at"`
	Result  string  `json:"result"`
	Summary string  `json:"summary"`
	Cost    float64 `json:"cost"`
	Error   string  `json:"error"`
	Dry     bool    `json:"dry"`
	// Hook is "" for a check, or the hook (prepare, ended) that ran for Item.
	Hook string `json:"hook,omitempty"`
	Item string `json:"item,omitempty"`
	// Trigger is the kind that started the check. StartedAt is Unix seconds and DurationMS
	// is milliseconds. ChangeAt is when the work that the check found became known to cue,
	// or an upper bound for it; 0 when unknown. Announced is 1 when a webhook delivery was
	// part of the check. A hook row leaves all five at their defaults.
	Trigger    string `json:"trigger"`
	StartedAt  int64  `json:"started_at"`
	DurationMS int64  `json:"duration_ms"`
	ChangeAt   int64  `json:"change_at"`
	Announced  int    `json:"announced"`
	// Waiting is the list of work that the check saw and did not list. WaitingSet is true
	// when the reply had the field, even as an empty list; LogCheck stores the column only then.
	Waiting    []WaitingEntry `json:"waiting,omitempty"`
	WaitingSet bool           `json:"-"`
}

func (s *Store) LogCheck(c GateCheck) error {
	waiting := ""
	if c.WaitingSet {
		ws := c.Waiting
		if ws == nil {
			ws = []WaitingEntry{}
		}
		b, err := json.Marshal(ws)
		if err != nil {
			return err
		}
		waiting = string(b)
	}
	_, err := s.DB.Exec(`INSERT INTO gate_checks(job,at,result,summary,cost,error,dry,hook,item,"trigger",started_at,duration_ms,change_at,announced,waiting) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.Job, now(), c.Result, c.Summary, c.Cost, c.Error, c.Dry, c.Hook, c.Item, c.Trigger, c.StartedAt, c.DurationMS, c.ChangeAt, c.Announced, waiting)
	return err
}

// LastWaiting returns the list of the job's latest real check that set it, and when that check began.
func (s *Store) LastWaiting(job string) (ws []WaitingEntry, at int64, ok bool) {
	var raw string
	err := s.DB.QueryRow(`SELECT waiting, CASE WHEN started_at>0 THEN started_at ELSE at END FROM gate_checks WHERE job=? AND hook='' AND dry=0 AND waiting!='' ORDER BY id DESC LIMIT 1`, job).Scan(&raw, &at)
	if err != nil {
		return nil, 0, false
	}
	if json.Unmarshal([]byte(raw), &ws) != nil {
		return nil, 0, false
	}
	return ws, at, true
}

// LastCheckStart returns when the job's latest check that was not a dry run began, in
// Unix seconds. It returns 0 when no such check has a start time.
func (s *Store) LastCheckStart(job string) int64 {
	var at int64
	s.DB.QueryRow(`SELECT started_at FROM gate_checks WHERE job=? AND hook='' AND dry=0 AND started_at>0 ORDER BY id DESC LIMIT 1`, job).Scan(&at)
	return at
}

// LastCheckStartOf returns when the job's latest check with the given trigger kind began,
// in Unix seconds. It skips dry rows and hook rows, and returns 0 when there is none.
func (s *Store) LastCheckStartOf(job, trigger string) int64 {
	var at sql.NullInt64
	s.DB.QueryRow(`SELECT MAX(started_at) FROM gate_checks WHERE job=? AND hook='' AND dry=0 AND "trigger"=?`, job, trigger).Scan(&at)
	return at.Int64
}

// CountChecks counts the job's checks with the given trigger kind that started at or after
// since (Unix seconds). It skips dry rows and hook rows.
func (s *Store) CountChecks(job, trigger string, since int64) int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM gate_checks WHERE job=? AND hook='' AND dry=0 AND "trigger"=? AND started_at>=?`, job, trigger, since).Scan(&n)
	return n
}

func (s *Store) Checks(job string, limit int) ([]GateCheck, error) {
	return s.checks(`WHERE job=?`, job, limit)
}

// ItemChecks returns the gate log rows of one item's hooks, newest first.
func (s *Store) ItemChecks(item string, limit int) ([]GateCheck, error) {
	return s.checks(`WHERE item=?`, item, limit)
}

func (s *Store) checks(where, arg string, limit int) ([]GateCheck, error) {
	rows, err := s.DB.Query(`SELECT id,job,at,result,summary,cost,error,dry,hook,item,"trigger",started_at,duration_ms,change_at,announced,waiting FROM gate_checks `+where+` ORDER BY id DESC LIMIT ?`, arg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GateCheck
	for rows.Next() {
		var c GateCheck
		var waiting string
		rows.Scan(&c.ID, &c.Job, &c.At, &c.Result, &c.Summary, &c.Cost, &c.Error, &c.Dry, &c.Hook, &c.Item, &c.Trigger, &c.StartedAt, &c.DurationMS, &c.ChangeAt, &c.Announced, &waiting)
		if waiting != "" {
			c.WaitingSet = json.Unmarshal([]byte(waiting), &c.Waiting) == nil
		}
		out = append(out, c)
	}
	return out, nil
}

// Dismiss records that you dismissed an inbox row.
func (s *Store) Dismiss(ref string) error {
	_, err := s.DB.Exec(`INSERT OR REPLACE INTO dismissed(ref, at) VALUES(?,?)`, ref, now())
	return err
}

func (s *Store) Dismissed(ref string) bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM dismissed WHERE ref=?`, ref).Scan(&n)
	return n > 0
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
