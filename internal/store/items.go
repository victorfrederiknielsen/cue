package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Item statuses.
const (
	// Preparing is an item whose prepare hook has not succeeded yet. Dispatch skips it.
	Preparing = "preparing"
	Ready     = "ready"
	InFlight  = "in_flight"
	Started   = "started"
	Waiting   = "waiting"
	Unsure    = "unsure"
	Stuck     = "stuck"
	Done      = "done"
	Gone      = "gone"
	Dismissed = "dismissed"
)

// Terminal reports whether a status is final.
func Terminal(status string) bool {
	return status == Done || status == Gone || status == Dismissed
}

// Item is one unit of work.
type Item struct {
	ID          string          `json:"id"`
	Job         string          `json:"job"`
	SourceID    string          `json:"source_id"`
	Key         string          `json:"key"`
	Title       string          `json:"title"`
	Data        json.RawMessage `json:"data"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	Requeues    int             `json:"requeues"`
	NextAt      int64           `json:"next_at"`
	RunID       string          `json:"run_id"`
	PriorStatus string          `json:"prior_status"`
	Question    string          `json:"question"`
	Answer      string          `json:"answer"`
	Error       string          `json:"error"`
	Gone        bool            `json:"gone"`
	Created     int64           `json:"created"`
	Updated     int64           `json:"updated"`
	Ended       int64           `json:"ended"`
	// Manual is ManualNone for an item that a gate reported, ManualRun for an item that
	// you started, and ManualOnce for one that you started on a paused job.
	Manual int `json:"manual,omitempty"`

	// The life cycle of a protocol 2 gate. Gen goes up on each reopen; EndedGen is the
	// generation whose ended hook succeeded. Hook is the pending hook ("prepare" or
	// "ended"), and HookSeq is the compare-and-swap key for its result.
	Gen          int             `json:"gen"`
	EndedGen     int             `json:"ended_gen,omitempty"`
	Prepared     json.RawMessage `json:"prepared,omitempty"`
	Hook         string          `json:"hook,omitempty"`
	HookReason   string          `json:"hook_reason,omitempty"`
	HookSeq      int64           `json:"hook_seq"`
	HookAttempts int             `json:"hook_attempts,omitempty"`
	HookNextAt   int64           `json:"hook_next_at,omitempty"`
	HookError    string          `json:"hook_error,omitempty"`
	// Types is the hash of the gate types that the data was written with; "" for a protocol 1 gate.
	Types    string `json:"types,omitempty"`
	LastSeen int64  `json:"last_seen,omitempty"`
	// Hooks is HookPrepare | HookEnded for an item of a gate with item hooks: it has a folder.
	Hooks int `json:"hooks,omitempty"`

	// The progress hook. PRLink is the PR URL that a progress reply gave, and PRAt the time
	// of the last successful progress hook. ProgressFails counts failed progress hooks in a
	// row, and ProgressNextAt is when the hook may run again.
	PRLink         string `json:"pr_link,omitempty"`
	PRAt           int64  `json:"pr_at,omitempty"`
	ProgressNextAt int64  `json:"progress_next_at,omitempty"`
	ProgressFails  int    `json:"progress_fails,omitempty"`
	// Progress is the newest progress text of the item's generation. The control API
	// fills it for one item.
	Progress *Progress `json:"progress,omitempty"`

	// Revision is the number of the revision that the current generation is, and Request
	// the ID of the request that started it. Both are zero values for a generation that no
	// request started. PendingRevision and PendingRequest belong to a reopen that waits for
	// the ended hook.
	Revision        int    `json:"revision,omitempty"`
	Request         string `json:"request,omitempty"`
	PendingRevision int    `json:"-"`
	PendingRequest  string `json:"-"`

	// Scope is the counter scope that the gate named for the item; "" is none.
	Scope string `json:"scope,omitempty"`
	// Counters are the counters of the item's scope. The control API fills them for the
	// item list and for one item; the store does not.
	Counters []ItemCounter `json:"counters,omitempty"`
}

// ItemCounter is one counter of an item's scope. Limit is 0 when the job sets none.
type ItemCounter struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
	Limit int    `json:"limit,omitempty"`
}

// CounterLines gives one text for each counter of the item's scope: "<scope> <name> n/limit",
// or "<scope> <name> n" when the job sets no limit.
func (it Item) CounterLines() []string {
	var out []string
	for _, c := range it.Counters {
		l := fmt.Sprintf("%s %s %d", it.Scope, c.Name, c.Value)
		if c.Limit > 0 {
			l += fmt.Sprintf("/%d", c.Limit)
		}
		out = append(out, l)
	}
	return out
}

// Item origins.
const (
	ManualNone = 0
	ManualRun  = 1 // a manual run: it goes before gate items and ignores the failures hold
	ManualOnce = 2 // a manual run on a paused job: it also ignores the pause
)

const itemCols = `id,job,source_id,key,title,data,status,attempts,requeues,next_at,run_id,prior_status,question,answer,error,gone,created,updated,ended,manual,` +
	`gen,ended_gen,prepared,hook,hook_reason,hook_seq,hook_attempts,hook_next_at,hook_error,types,last_seen,hooks,` +
	`pr_link,pr_at,progress_next_at,progress_fails,revision,request,pending_revision,pending_request,scope`

type scanner interface{ Scan(...any) error }

func scanItem(r scanner) (Item, error) {
	var it Item
	var data, prepared string
	err := r.Scan(&it.ID, &it.Job, &it.SourceID, &it.Key, &it.Title, &data, &it.Status, &it.Attempts, &it.Requeues,
		&it.NextAt, &it.RunID, &it.PriorStatus, &it.Question, &it.Answer, &it.Error, &it.Gone, &it.Created, &it.Updated, &it.Ended, &it.Manual,
		&it.Gen, &it.EndedGen, &prepared, &it.Hook, &it.HookReason, &it.HookSeq, &it.HookAttempts, &it.HookNextAt, &it.HookError, &it.Types, &it.LastSeen, &it.Hooks,
		&it.PRLink, &it.PRAt, &it.ProgressNextAt, &it.ProgressFails, &it.Revision, &it.Request, &it.PendingRevision, &it.PendingRequest, &it.Scope)
	it.Data = json.RawMessage(data)
	if prepared != "" {
		it.Prepared = json.RawMessage(prepared)
	}
	return it, err
}

// Limits holds the per-job counters that end in stuck.
type Limits struct {
	MaxAttempts int
	MaxRequeues int
	Unreported  string
}

// Backoff returns the delay after the nth failure: 3m, 6m, 12m, up to 1h.
func Backoff(attempt int) time.Duration {
	d := 3 * time.Minute
	for i := 1; i < attempt; i++ {
		d *= 2
		if d >= time.Hour {
			return time.Hour
		}
	}
	return d
}

// GateItem is one item as a gate reports it.
type GateItem struct {
	ID     string          `json:"id"`
	Title  string          `json:"title"`
	Key    string          `json:"key"`
	Data   json.RawMessage `json:"data"`
	Reopen bool            `json:"reopen"`
	// Manual marks an item that you started; see Item.Manual.
	Manual int `json:"-"`
	// Request is a request for a revision of this item. The item must exist; the reply
	// carries one GateItem for each request. See requests.go.
	Request *Request `json:"request,omitempty"`
	// Count names the counters that the item's first report or its reopen raises by 1. All
	// entries have one scope. A reply that repeats a known item raises none.
	Count []CounterRef `json:"count,omitempty"`
}

// CounterRef names one counter of a gate item.
type CounterRef struct {
	Scope string `json:"scope"`
	Name  string `json:"name"`
}

// Counter names and scopes have a fixed form, so they carry no control characters.
var (
	counterScope = regexp.MustCompile(`^[A-Za-z0-9._#:@-]{1,100}$`)
	counterName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// MaxCount is the most counters that one gate item can raise.
const MaxCount = 4

// CheckCount refuses a count list with more than MaxCount entries, with two scopes, or with a
// scope or name of the wrong form.
func (g GateItem) CheckCount() error {
	if len(g.Count) > MaxCount {
		return fmt.Errorf("count: %d entries; the limit is %d", len(g.Count), MaxCount)
	}
	for i, c := range g.Count {
		switch {
		case !counterScope.MatchString(c.Scope):
			return fmt.Errorf("count[%d].scope: must match %s", i, counterScope)
		case !counterName.MatchString(c.Name):
			return fmt.Errorf("count[%d].name: must match %s", i, counterName)
		case c.Scope != g.Count[0].Scope:
			return fmt.Errorf("count[%d].scope: all entries of one item need the same scope", i)
		}
	}
	return nil
}

// scope is the counter scope of the item, or "" when it has no count or a bad one.
func (g GateItem) scope() string {
	if len(g.Count) == 0 || g.CheckCount() != nil {
		return ""
	}
	return g.Count[0].Scope
}

// WaitingEntry is work that a gate saw and did not list. The name is not Waiting,
// because that is the item status.
type WaitingEntry struct {
	ID     string `json:"id"`           // the source ID that the work would have
	Reason string `json:"reason"`       // one line for a person
	On     string `json:"on,omitempty"` // the ID of the item or task that it waits for, or ""
}

// CommitResult says what a gate commit changed. Deferred counts the new and reopened
// items that did not fit in the job's queue; when it is above zero, the cursor stays
// where it was, so the gate reports them again.
type CommitResult struct {
	New, Ignored, Reopened, Gone, Deferred int
}

// ErrCursorMoved means another check committed first.
var ErrCursorMoved = errors.New("cursor changed since the check read it")

// CommitGate stores a gate check's items, gone list, and cursor in one transaction,
// with a compare-and-swap on the cursor version. The job's queue has no limit.
func (s *Store) CommitGate(job string, readVersion int64, cursor json.RawMessage, items []GateItem, gone []string, defaultKey string) (CommitResult, error) {
	return s.CommitGateQueue(job, readVersion, cursor, items, gone, defaultKey, 0)
}

// CommitGateQueue is CommitGate with a limit on the job's ready items. A maxQueue of 0
// means no limit. New and reopened items fill the room that is left, in the order the
// gate sent them. When an item does not fit, the commit keeps the stored cursor and
// still bumps its version, so the next check reads the old cursor and the gate reports
// the rest again. The gone list always applies in full.
//
// It does not know the job's max_revisions, so it leaves pending requests as they are. A
// caller that knows the limit uses CommitGateQueueRevisions.
func (s *Store) CommitGateQueue(job string, readVersion int64, cursor json.RawMessage, items []GateItem, gone []string, defaultKey string, maxQueue int) (CommitResult, error) {
	return s.CommitGateQueueRevisions(job, readVersion, cursor, items, gone, defaultKey, maxQueue, NoRevisionLimit)
}

// NoRevisionLimit as MaxRevisions means that the caller does not know max_revisions: the
// commit promotes no pending request.
const NoRevisionLimit = -1

// CommitGateQueueRevisions is CommitGateQueue with the job's max_revisions, so that the
// commit promotes the oldest pending request of an item that has ended.
func (s *Store) CommitGateQueueRevisions(job string, readVersion int64, cursor json.RawMessage, items []GateItem, gone []string, defaultKey string, maxQueue, maxRevisions int) (CommitResult, error) {
	// A protocol 1 gate has no counters: its items carry no count.
	plain := make([]GateItem, len(items))
	for i, gi := range items {
		gi.Count = nil
		plain[i] = gi
	}
	return s.commitGate(job, readVersion, CommitOptions{Cursor: cursor, MaxRevisions: maxRevisions}, plain, gone, defaultKey, maxQueue)
}

// CommitOptions are the parts of a commit that differ for a protocol 2 gate.
type CommitOptions struct {
	Cursor json.RawMessage
	// KeepCursor keeps the stored cursor: the gate's reply had no cursor.
	KeepCursor bool
	// Types is the hash of the gate's types. New and reopened items and the cursor store it.
	Types string
	// Hooks says which item hooks the gate has (HookPrepare, HookEnded). An item of a gate
	// with hooks has a folder, starts as preparing when the gate has prepare, and reopens
	// only after the ended hook of its generation.
	Hooks int
	// MaxRevisions is the job's limit on used requests for one item and scope. 0 turns
	// revisions off.
	MaxRevisions int
	// Noticed lists the request IDs that the check reply reported as noticed.
	Noticed []string
	// Limits are the limit.counters of the job file: a raise that takes a counter above its
	// limit makes the new or reopened item stuck. A name without a limit has none.
	Limits map[string]int
}

// Item hooks of a protocol 2 gate, as a bit set in items.hooks.
const (
	HookPrepare  = 1
	HookEnded    = 2
	HookProgress = 4 // the trigger items_progress_status tests this bit as 4
)

// CommitGate2 commits the reply of a protocol 2 check, as CommitGateQueue does.
func (s *Store) CommitGate2(job string, readVersion int64, opts CommitOptions, items []GateItem, gone []string, defaultKey string, maxQueue int) (CommitResult, error) {
	return s.commitGate(job, readVersion, opts, items, gone, defaultKey, maxQueue)
}

func (s *Store) commitGate(job string, readVersion int64, opts CommitOptions, items []GateItem, gone []string, defaultKey string, maxQueue int) (CommitResult, error) {
	cursor := opts.Cursor
	var res CommitResult
	err := s.Tx(func(tx *sql.Tx) error {
		var v int64
		var stored string
		err := tx.QueryRow(`SELECT version, cursor FROM cursors WHERE job=?`, job).Scan(&v, &stored)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if v != readVersion {
			return ErrCursorMoved
		}
		room := -1
		if maxQueue > 0 {
			// A preparing item becomes ready without a check, so it takes room in the queue.
			var ready int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM items WHERE job=? AND status IN (?,?)`, job, Ready, Preparing).Scan(&ready); err != nil {
				return err
			}
			room = max(0, maxQueue-ready)
		}
		t := now()
		for _, gi := range items {
			if gi.ID == "" {
				continue
			}
			key := gi.Key
			if key == "" {
				key = defaultKey
			}
			data := string(gi.Data)
			if data == "" {
				data = "{}"
			}
			if gi.Request != nil {
				if err := commitRequest(tx, job, gi, key, data, opts, &room, &res, t); err != nil {
					return err
				}
				continue
			}
			var id, status string
			var gen, endedGen, hooks int
			err := tx.QueryRow(`SELECT id, status, gen, ended_gen, hooks FROM items WHERE job=? AND source_id=?`, job, gi.ID).Scan(&id, &status, &gen, &endedGen, &hooks)
			becomesReady := errors.Is(err, sql.ErrNoRows) || err == nil && gi.Reopen && (status == Unsure || status == Stuck || Terminal(status))
			if becomesReady && room == 0 {
				res.Deferred++
				continue
			}
			if becomesReady && room > 0 {
				room--
			}
			switch {
			case errors.Is(err, sql.ErrNoRows):
				status, hook := Ready, ""
				if opts.Hooks&HookPrepare != 0 {
					status, hook = Preparing, "prepare"
				}
				reason, err := raiseCounters(tx, job, gi, opts.Limits, t)
				if err != nil {
					return err
				}
				if reason != "" {
					status, hook = Stuck, ""
				}
				_, err = tx.Exec(`INSERT INTO items(id,job,source_id,key,title,data,status,created,updated,manual,last_seen,types,hooks,hook,scope,error) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
					NewID("i"), job, gi.ID, key, Clean(gi.Title), data, status, t, t, gi.Manual, t, opts.Types, opts.Hooks, hook, gi.scope(), reason)
				if err != nil {
					return err
				}
				res.New++
			case err != nil:
				return err
			case becomesReady && hooks != 0 && endedGen < gen:
				// The generation has a folder: the reopen waits for its ended hook. The raise
				// counts now; the limit check of a reopen that waits is the gate's.
				if _, err := raiseCounters(tx, job, gi, opts.Limits, t); err != nil {
					return err
				}
				_, err = tx.Exec(`UPDATE items SET pending_title=?, pending_data=?, hook='ended', hook_reason='reopened', hook_attempts=0, hook_next_at=0,
					hook_error='', key=?, scope=?, last_seen=?, updated=? WHERE id=?`, Clean(gi.Title), data, key, gi.scope(), t, t, id)
				if err != nil {
					return err
				}
				res.Reopened++
			case becomesReady:
				// next_at is the time the item became ready again; the queue orders by it.
				next, hook := Ready, ""
				if opts.Hooks&HookPrepare != 0 {
					next, hook = Preparing, "prepare"
				}
				nextGen := gen
				if hooks != 0 || opts.Hooks != 0 {
					nextGen = gen + 1
				}
				reason, err := raiseCounters(tx, job, gi, opts.Limits, t)
				if err != nil {
					return err
				}
				if reason != "" {
					next, hook = Stuck, ""
				}
				_, err = tx.Exec(`UPDATE items SET status=?, attempts=0, requeues=0, next_at=?, run_id='', gone=0, error=?, question='', answer='',
					prior_status=?, title=?, data=?, key=?, updated=?, ended=0, manual=?, last_seen=?, types=?, gen=?, hooks=?, hook=?, hook_reason='',
					hook_attempts=0, hook_next_at=0, hook_error='', prepared='', request='', revision=0, scope=? WHERE id=?`,
					next, t, reason, status, Clean(gi.Title), data, key, t, gi.Manual, t, opts.Types, nextGen, opts.Hooks, hook, gi.scope(), id)
				if err != nil {
					return err
				}
				res.Reopened++
			default:
				// The deduplication window of an ended item counts from its last report.
				if _, err := tx.Exec(`UPDATE items SET last_seen=? WHERE id=?`, t, id); err != nil {
					return err
				}
				res.Ignored++
			}
		}
		for _, src := range gone {
			var id, status, pending string
			err := tx.QueryRow(`SELECT id, status, pending_data FROM items WHERE job=? AND source_id=?`, job, src).Scan(&id, &status, &pending)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			counted, err := markGone(tx, id, status, pending, t)
			if err != nil {
				return err
			}
			if counted {
				res.Gone++
			}
		}
		// A request that waited for its item to end starts now, in this commit.
		if err := promoteRequests(tx, job, opts, &room, &res, t); err != nil {
			return err
		}
		if err := markNoticed(tx, job, opts.Noticed); err != nil {
			return err
		}
		cursorTypes := opts.Types
		if cursor == nil {
			cursor = json.RawMessage("{}")
		}
		if res.Deferred > 0 || opts.KeepCursor {
			// A protocol 2 gate starts from null, also when this commit keeps no cursor of its own.
			cursor = json.RawMessage("{}")
			if opts.Types != "" {
				cursor = json.RawMessage("null")
			}
			if stored != "" {
				cursor = json.RawMessage(stored)
				tx.QueryRow(`SELECT types FROM cursors WHERE job=?`, job).Scan(&cursorTypes)
			}
		}
		_, err = tx.Exec(`INSERT INTO cursors(job,cursor,version,types) VALUES(?,?,?,?) ON CONFLICT(job) DO UPDATE SET cursor=excluded.cursor, version=excluded.version, types=excluded.types`,
			job, string(cursor), readVersion+1, cursorTypes)
		return err
	})
	return res, err
}

// markGone applies a gone report to one item. A reopen that waits for the ended hook is
// gone before it starts. A ready, waiting, or preparing item is gone at once; a running
// one gets the gone mark, and its run stops it. It reports whether an open item changed.
func markGone(tx *sql.Tx, id, status, pending string, t int64) (bool, error) {
	if pending != "" {
		// The waiting reopen will not start. A request that it holds is refused.
		if err := dropPendingRequest(tx, id); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`UPDATE items SET pending_title='', pending_data='', hook_reason='gone', gone=1, updated=? WHERE id=?`, t, id); err != nil {
			return false, err
		}
	}
	if Terminal(status) {
		return false, nil
	}
	var err error
	switch status {
	case Ready, Waiting, Preparing:
		_, err = tx.Exec(`UPDATE items SET status=?, gone=1, updated=?, ended=? WHERE id=?`, Gone, t, t, id)
	default:
		_, err = tx.Exec(`UPDATE items SET gone=1, updated=? WHERE id=?`, t, id)
	}
	return err == nil, err
}

// MarkGoneByID applies a gone report to one item by its ID, as a check's gone list does.
func (s *Store) MarkGoneByID(id string) error {
	return s.Tx(func(tx *sql.Tx) error {
		var status, pending string
		err := tx.QueryRow(`SELECT status, pending_data FROM items WHERE id=?`, id).Scan(&status, &pending)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = markGone(tx, id, status, pending, now())
		return err
	})
}

// Item returns one item by ID.
func (s *Store) Item(id string) (Item, error) {
	it, err := scanItem(s.DB.QueryRow(`SELECT `+itemCols+` FROM items WHERE id=?`, id))
	return it, notFound(err, "item", id)
}

// ItemBySource returns one item by its source ID.
func (s *Store) ItemBySource(job, source string) (Item, error) {
	return scanItem(s.DB.QueryRow(`SELECT `+itemCols+` FROM items WHERE job=? AND source_id=?`, job, source))
}

// Items lists items, newest first. Empty filters match everything.
func (s *Store) Items(job string, statuses []string, limit int) ([]Item, error) {
	q := `SELECT ` + itemCols + ` FROM items WHERE 1=1`
	var args []any
	if job != "" {
		q += ` AND job=?`
		args = append(args, job)
	}
	if len(statuses) > 0 {
		q += ` AND status IN (` + placeholders(len(statuses)) + `)`
		for _, st := range statuses {
			args = append(args, st)
		}
	}
	q += ` ORDER BY updated DESC LIMIT ?`
	args = append(args, limit)
	return s.queryItems(q, args...)
}

// BoardItems returns the items of the jobs that are open, or that ended at or after since,
// newest first. A gone or dismissed item counts as ended at its last update. With since 0
// it returns every item of the jobs.
func (s *Store) BoardItems(jobs []string, since int64) ([]Item, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	q := `SELECT ` + itemCols + ` FROM items WHERE job IN (` + placeholders(len(jobs)) + `)`
	var args []any
	for _, j := range jobs {
		args = append(args, j)
	}
	if since > 0 {
		q += ` AND (status NOT IN (?,?,?) OR (CASE WHEN ended>0 THEN ended ELSE updated END)>=?)`
		args = append(args, Done, Gone, Dismissed, since)
	}
	q += ` ORDER BY updated DESC`
	return s.queryItems(q, args...)
}

// ItemsByKeys returns the items with one of the keys that are open, or that ended at or
// after since, newest first. With since 0 it returns every such item.
func (s *Store) ItemsByKeys(keys []string, since int64) ([]Item, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	q := `SELECT ` + itemCols + ` FROM items WHERE key IN (` + placeholders(len(keys)) + `)`
	var args []any
	for _, k := range keys {
		args = append(args, k)
	}
	if since > 0 {
		q += ` AND (status NOT IN (?,?,?) OR (CASE WHEN ended>0 THEN ended ELSE updated END)>=?)`
		args = append(args, Done, Gone, Dismissed, since)
	}
	q += ` ORDER BY updated DESC`
	return s.queryItems(q, args...)
}

func (s *Store) RunItems(run string) ([]Item, error) {
	return s.queryItems(`SELECT `+itemCols+` FROM items WHERE run_id=? ORDER BY created`, run)
}

func (s *Store) queryItems(q string, args ...any) ([]Item, error) {
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// OpenSources lists the source IDs of a job's items that are not terminal.
func (s *Store) OpenSources(job string) ([]string, error) {
	rows, err := s.DB.Query(`SELECT source_id FROM items WHERE job=? AND status NOT IN (?,?,?) ORDER BY created`, job, Done, Gone, Dismissed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		rows.Scan(&x)
		out = append(out, x)
	}
	return out, nil
}

// KeyQueue is the ready items of one key whose backoff has passed: the work of one run.
type KeyQueue struct {
	Job   string `json:"job"`
	Key   string `json:"key"`
	Items int    `json:"items"`
	// Item and Title are those of the oldest item; Since is when it became ready.
	Item  string `json:"item"`
	Title string `json:"title"`
	Since int64  `json:"since"`
	// Manual is the highest Item.Manual of the items; ManualSince is when the oldest
	// manual item became ready.
	Manual      int   `json:"manual,omitempty"`
	ManualSince int64 `json:"manual_since,omitempty"`
}

// ReadyQueue returns the keys that have ready items whose backoff has passed, the
// key with the oldest item first. An empty job means every job.
func (s *Store) ReadyQueue(job string) ([]KeyQueue, error) {
	q := `SELECT job, key, id, title, MAX(created, next_at) AS since, manual FROM items WHERE status=? AND next_at<=?`
	args := []any{Ready, now()}
	if job != "" {
		q += ` AND job=?`
		args = append(args, job)
	}
	rows, err := s.DB.Query(q+` ORDER BY since, created, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeyQueue
	at := map[string]int{}
	for rows.Next() {
		var j, k, id, title string
		var since int64
		var manual int
		if err := rows.Scan(&j, &k, &id, &title, &since, &manual); err != nil {
			return nil, err
		}
		i, ok := at[j+"\x00"+k]
		if !ok {
			i = len(out)
			at[j+"\x00"+k] = i
			out = append(out, KeyQueue{Job: j, Key: k, Item: id, Title: title, Since: since})
		}
		q := &out[i]
		q.Items++
		if manual > ManualNone && q.ManualSince == 0 {
			q.ManualSince = since
		}
		q.Manual = max(q.Manual, manual)
	}
	return out, rows.Err()
}

// ReadyCount returns the number of a job's ready items, with or without backoff.
func (s *Store) ReadyCount(job string) int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM items WHERE job=? AND status=?`, job, Ready).Scan(&n)
	return n
}

// ReadyCounts returns the number of ready items of every job that has some.
func (s *Store) ReadyCounts() map[string]int {
	out := map[string]int{}
	rows, err := s.DB.Query(`SELECT job, COUNT(*) FROM items WHERE status=? GROUP BY job`, Ready)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var j string
		var n int
		rows.Scan(&j, &n)
		out[j] = n
	}
	return out
}

// SetItemManual marks an item as one that you started.
func (s *Store) SetItemManual(id string, manual int) error {
	_, err := s.DB.Exec(`UPDATE items SET manual=? WHERE id=?`, manual, id)
	return err
}

// ClaimItems moves up to max ready items for a key to in_flight for a run.
func ClaimItems(tx *sql.Tx, job, key, run string, max int) ([]string, error) {
	rows, err := tx.Query(`SELECT id FROM items WHERE job=? AND key=? AND status=? AND next_at<=? ORDER BY created LIMIT ?`, job, key, Ready, now(), max)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		// A manual run on a paused job ignores the pause once: a retry of the item waits for resume.
		if _, err := tx.Exec(`UPDATE items SET status=?, run_id=?, updated=?, manual=MIN(manual, ?) WHERE id=?`, InFlight, run, now(), ManualRun, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// Report applies one report from a skill to an item of its run.
func ReportItem(tx *sql.Tx, run, itemID, verb, text string, lim Limits) error {
	var status, itemRun string
	var attempts int
	if err := tx.QueryRow(`SELECT status, run_id, attempts FROM items WHERE id=?`, itemID).Scan(&status, &itemRun, &attempts); err != nil {
		return fmt.Errorf("item %s: %w", itemID, err)
	}
	if itemRun != run {
		return fmt.Errorf("item %s does not belong to run %s", itemID, run)
	}
	t := now()
	switch verb {
	case "started":
		if status != InFlight {
			return fmt.Errorf("item %s is %s, not in_flight", itemID, status)
		}
		_, err := tx.Exec(`UPDATE items SET status=?, updated=? WHERE id=?`, Started, t, itemID)
		return err
	case "done":
		if status != InFlight && status != Started {
			return fmt.Errorf("item %s is %s", itemID, status)
		}
		_, err := tx.Exec(`UPDATE items SET status=?, updated=?, ended=? WHERE id=?`, Done, t, t, itemID)
		return err
	case "failed":
		if status != InFlight && status != Started {
			return fmt.Errorf("item %s is %s", itemID, status)
		}
		attempts++
		return setReadyOrStuck(tx, itemID, attempts, -1, lim, Clean(text), t+int64(Backoff(attempts).Seconds()))
	case "needs-input":
		if status != InFlight && status != Started {
			return fmt.Errorf("item %s is %s", itemID, status)
		}
		_, err := tx.Exec(`UPDATE items SET status=?, question=?, updated=? WHERE id=?`, Waiting, Clean(text), t, itemID)
		return err
	}
	return fmt.Errorf("unknown report %q", verb)
}

// setReadyOrStuck returns an item to ready, or to stuck when a counter passed its limit.
// A negative requeues leaves that counter alone.
func setReadyOrStuck(tx *sql.Tx, id string, attempts, requeues int, lim Limits, errText string, nextAt int64) error {
	t := now()
	var curReq int
	tx.QueryRow(`SELECT requeues FROM items WHERE id=?`, id).Scan(&curReq)
	if requeues < 0 {
		requeues = curReq
	}
	status := Ready
	if attempts >= lim.MaxAttempts || requeues >= lim.MaxRequeues {
		status = Stuck
	}
	_, err := tx.Exec(`UPDATE items SET status=?, attempts=?, requeues=?, next_at=?, run_id=CASE WHEN ?='ready' THEN '' ELSE run_id END,
		error=CASE WHEN ?<>'' THEN ? ELSE error END, updated=? WHERE id=?`, status, attempts, requeues, nextAt, status, errText, errText, t, id)
	return err
}

// Run end outcomes.
const (
	EndDone     = "done"
	EndFailed   = "failed"   // item-class failure
	EndCanceled = "canceled" // you, timeout, budget
	EndHarness  = "harness"  // harness failure
	EndLost     = "lost"     // shim lost or machine rebooted
)

// EndRunItems moves a run's items by the transition table.
func EndRunItems(tx *sql.Tx, run, outcome string, lim Limits) error {
	rows, err := tx.Query(`SELECT id, status, attempts, requeues, gone FROM items WHERE run_id=? AND status IN (?,?)`, run, InFlight, Started)
	if err != nil {
		return err
	}
	type row struct {
		id, status         string
		attempts, requeues int
		gone               bool
	}
	var rs []row
	for rows.Next() {
		var r row
		rows.Scan(&r.id, &r.status, &r.attempts, &r.requeues, &r.gone)
		rs = append(rs, r)
	}
	rows.Close()
	t := now()
	for _, r := range rs {
		if r.status == Started || outcome == EndLost {
			if _, err := tx.Exec(`UPDATE items SET status=?, updated=? WHERE id=?`, Unsure, t, r.id); err != nil {
				return err
			}
			continue
		}
		if r.gone {
			if _, err := tx.Exec(`UPDATE items SET status=?, updated=?, ended=? WHERE id=?`, Gone, t, t, r.id); err != nil {
				return err
			}
			continue
		}
		switch outcome {
		case EndDone:
			if lim.Unreported == "done" {
				_, err = tx.Exec(`UPDATE items SET status=?, updated=?, ended=? WHERE id=?`, Done, t, t, r.id)
			} else {
				a := r.attempts + 1
				err = setReadyOrStuck(tx, r.id, a, -1, lim, "the run ended without reporting this item", t+int64(Backoff(a).Seconds()))
			}
		case EndFailed:
			a := r.attempts + 1
			err = setReadyOrStuck(tx, r.id, a, -1, lim, "", t+int64(Backoff(a).Seconds()))
		default:
			err = setReadyOrStuck(tx, r.id, r.attempts, r.requeues+1, lim, "", t)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ExpireWaiting moves waiting items older than ttl to unsure.
func (s *Store) ExpireWaiting(job string, ttl time.Duration) (int64, error) {
	r, err := s.DB.Exec(`UPDATE items SET status=?, error='no answer before waiting_ttl', updated=? WHERE job=? AND status=? AND updated<?`,
		Unsure, now(), job, Waiting, now()-int64(ttl.Seconds()))
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// RetryItem sets an unsure or stuck item back to ready with fresh counters.
// With force, a done item is retried too.
func (s *Store) RetryItem(id string, force bool) error {
	it, err := s.Item(id)
	if err != nil {
		return err
	}
	if it.Hooks != 0 {
		return s.retryHooked(it, force)
	}
	if !(it.Status == Unsure || it.Status == Stuck || (force && Terminal(it.Status))) {
		return fmt.Errorf("item %s is %s; only unsure and stuck items can be retried", id, it.Status)
	}
	t := now()
	_, err = s.DB.Exec(`UPDATE items SET status=?, prior_status=?, attempts=0, requeues=0, next_at=?, run_id='', error='', updated=?, ended=0 WHERE id=?`,
		Ready, it.Status, t, t, id)
	return err
}

// DismissItem dismisses a waiting, unsure, stuck, ready, or preparing item.
func (s *Store) DismissItem(id string) error {
	it, err := s.Item(id)
	if err != nil {
		return err
	}
	switch it.Status {
	case Waiting, Unsure, Stuck, Ready, Preparing:
	default:
		return fmt.Errorf("item %s is %s and cannot be dismissed", id, it.Status)
	}
	t := now()
	return s.Tx(func(tx *sql.Tx) error {
		// A reopen that waits for the ended hook is dropped by the dismiss.
		if err := dropPendingRequest(tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE items SET status=?, updated=?, ended=? WHERE id=?`, Dismissed, t, t, id)
		return err
	})
}

// AnswerItems moves answered waiting items to in_flight for a new run.
func AnswerItems(tx *sql.Tx, answers map[string]string, newRun string) error {
	for id, a := range answers {
		r, err := tx.Exec(`UPDATE items SET status=?, answer=?, run_id=?, updated=? WHERE id=? AND status=?`, InFlight, Clean(a), newRun, now(), id, Waiting)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fmt.Errorf("item %s is not waiting", id)
		}
	}
	return nil
}

// PruneEnded deletes the items that ended and that no check reported since cutoff, so
// their source IDs are not deduplicated any more. It keeps an item while a hook is pending.
// It also deletes the item's progress rows and the gate log rows of its progress hooks.
func (s *Store) PruneEnded(cutoff time.Time) error {
	const pruned = `SELECT id FROM items WHERE ended>0 AND MAX(ended, last_seen)<? AND status IN (?,?,?) AND hook=''`
	args := []any{cutoff.Unix(), Done, Gone, Dismissed}
	return s.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM progress WHERE item IN (`+pruned+`)`, args...); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM gate_checks WHERE hook='progress' AND item IN (`+pruned+`)`, args...); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM items WHERE id IN (`+pruned+`)`, args...); err != nil {
			return err
		}
		// A counter lives as long as an item of its job has its scope.
		_, err := tx.Exec(`DELETE FROM counters WHERE NOT EXISTS (SELECT 1 FROM items WHERE items.job=counters.job AND items.scope=counters.scope)`)
		return err
	})
}

// Counters returns every counter of a job: scope, then name, then value.
func (s *Store) Counters(job string) (map[string]map[string]int, error) {
	rows, err := s.DB.Query(`SELECT scope, name, value FROM counters WHERE job=?`, job)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var scope, name string
		var v int
		if err := rows.Scan(&scope, &name, &v); err != nil {
			return nil, err
		}
		if out[scope] == nil {
			out[scope] = map[string]int{}
		}
		out[scope][name] = v
	}
	return out, rows.Err()
}

// raiseCounters adds 1 to each counter that a gate item names, in its scope. It returns
// the stuck reason when a raise takes a counter above its limit, and "" otherwise. The
// value goes up in both cases, so the limit stays a backstop.
func raiseCounters(tx *sql.Tx, job string, gi GateItem, limits map[string]int, t int64) (string, error) {
	if len(gi.Count) == 0 || gi.CheckCount() != nil {
		return "", nil
	}
	scope := gi.scope()
	var reason string
	seen := map[string]bool{}
	for _, c := range gi.Count {
		name := c.Name
		if seen[name] {
			continue
		}
		seen[name] = true
		var v int
		err := tx.QueryRow(`INSERT INTO counters(job,scope,name,value,updated) VALUES(?,?,?,1,?)
			ON CONFLICT(job,scope,name) DO UPDATE SET value=value+1, updated=excluded.updated RETURNING value`, job, scope, name, t).Scan(&v)
		if err != nil {
			return "", err
		}
		if lim, ok := limits[name]; ok && v > lim && reason == "" {
			reason = Clean(fmt.Sprintf("counter %s for %s reached %d", name, scope, lim))
		}
	}
	return reason, nil
}

// CursorState returns a job's cursor, its version, whether a check has committed one, and
// the types hash it was written with.
func (s *Store) CursorState(job string) (cursor json.RawMessage, version int64, exists bool, types string) {
	var c string
	if err := s.DB.QueryRow(`SELECT cursor, version, types FROM cursors WHERE job=?`, job).Scan(&c, &version, &types); err != nil {
		return json.RawMessage("null"), 0, false, ""
	}
	return json.RawMessage(c), version, true, types
}

// OpenItems returns a job's items that are not terminal, oldest first.
func (s *Store) OpenItems(job string) ([]Item, error) {
	return s.queryItems(`SELECT `+itemCols+` FROM items WHERE job=? AND status NOT IN (?,?,?) ORDER BY created`, job, Done, Gone, Dismissed)
}

// SetItemTypes records that an item's data passes the gate types with this hash.
func (s *Store) SetItemTypes(id, types string) error {
	_, err := s.DB.Exec(`UPDATE items SET types=? WHERE id=?`, types, id)
	return err
}

// retryHooked retries an item of a gate with hooks. A failed ended hook runs again. A
// preparing item runs prepare now. A stuck or unsure item with a prepare result runs
// again in the same generation. Otherwise the retry is a reopen: the next generation
// starts after the ended hook of this one.
func (s *Store) retryHooked(it Item, force bool) error {
	t := now()
	switch {
	case it.Hook == "ended" && it.HookAttempts >= MaxEndedTries:
		return s.RetryHook(it.ID)
	case it.Status == Preparing:
		_, err := s.DB.Exec(`UPDATE items SET hook_next_at=0, hook_error='' WHERE id=?`, it.ID)
		return err
	case (it.Status == Unsure || it.Status == Stuck) && (len(it.Prepared) > 0 || it.Hooks&HookPrepare == 0) && it.EndedGen < it.Gen && it.Hook == "":
		_, err := s.DB.Exec(`UPDATE items SET status=?, prior_status=?, attempts=0, requeues=0, next_at=?, run_id='', error='', updated=?, ended=0 WHERE id=?`,
			Ready, it.Status, t, t, it.ID)
		return err
	case it.Status == Unsure || it.Status == Stuck || force && Terminal(it.Status):
	default:
		return fmt.Errorf("item %s is %s; only unsure and stuck items can be retried", it.ID, it.Status)
	}
	if it.EndedGen < it.Gen {
		// The folder of this generation is still there: start the next one after ended.
		_, err := s.DB.Exec(`UPDATE items SET pending_title=?, pending_data=?, hook='ended',
			hook_reason=CASE WHEN hook='ended' THEN hook_reason ELSE 'reopened' END, hook_next_at=0, updated=? WHERE id=?`,
			it.Title, string(it.Data), t, it.ID)
		return err
	}
	next, hook := Ready, ""
	if it.Hooks&HookPrepare != 0 {
		next, hook = Preparing, "prepare"
	}
	_, err := s.DB.Exec(`UPDATE items SET gen=gen+1, status=?, prior_status=?, hook=?, hook_reason='', hook_attempts=0, hook_next_at=0, hook_error='',
		prepared='', attempts=0, requeues=0, next_at=?, run_id='', error='', gone=0, ended=0, updated=?, request='', revision=0 WHERE id=?`,
		next, it.Status, hook, t, t, it.ID)
	return err
}
