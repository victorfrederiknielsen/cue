package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// A request asks for a revision: the next generation of the item that opened a PR. It holds
// IDs and a validated login, and never text from a third party.

// Request states.
const (
	ReqPending = "pending" // the item is busy: the request waits for the item to end
	ReqUsed    = "used"    // the request started a generation, or waits for the ended hook to start one
	ReqRefused = "refused" // the request did not start a generation
)

// Reasons that the store gives to a refused request. The prepare hook gives the others,
// from PrepareRefusals.
const (
	RefusedLimit = "limit" // the count of used requests is at max_revisions
	RefusedEnded = "ended" // the item is gone or dismissed, or its waiting reopen was dropped
)

// PrepareRefusals is the fixed list of reasons that a prepare reply can give for a refused
// request.
var PrepareRefusals = []string{"stopped", "stale", "not-writer", "bad-review", "bad-commit", "hand-push", "dismissed"}

// Request is a request for a revision, as a gate reports it. The gate package checks the
// fields before the commit.
type Request struct {
	ID    string `json:"id"`
	From  string `json:"from"`
	By    string `json:"by"`
	Scope string `json:"scope"`
	// Imported is "used" or "refused" for a record that an earlier release kept elsewhere.
	// An imported request reopens nothing.
	Imported string `json:"imported,omitempty"`
}

// UnmarshalJSON refuses a field that the request does not have.
func (r *Request) UnmarshalJSON(b []byte) error {
	type plain Request
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var p plain
	if err := dec.Decode(&p); err != nil {
		return fmt.Errorf("request: %w", err)
	}
	*r = Request(p)
	return nil
}

// RequestRow is one stored request.
type RequestRow struct {
	Job      string `json:"job"`
	SourceID string `json:"source_id"`
	ID       string `json:"request"`
	Scope    string `json:"scope"`
	From     string `json:"from"`
	By       string `json:"by"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	Gen      int    `json:"gen"`
	Imported bool   `json:"imported,omitempty"`
	At       int64  `json:"at"`
}

// Notice is a refused request that no gate has reported to the person yet.
type Notice struct {
	Source  string `json:"source"`
	Request string `json:"request"`
	Scope   string `json:"scope"`
	Reason  string `json:"reason"`
}

// MaxNotices is the most notices that one check gets.
const MaxNotices = 50

// Notices lists the refused requests of a job that no check has marked as noticed, oldest
// first.
func (s *Store) Notices(job string) ([]Notice, error) {
	rows, err := s.DB.Query(`SELECT source_id, request, scope, reason FROM requests WHERE job=? AND state=? AND noticed=0 ORDER BY at, rowid LIMIT ?`,
		job, ReqRefused, MaxNotices)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notice{}
	for rows.Next() {
		var n Notice
		if err := rows.Scan(&n.Source, &n.Request, &n.Scope, &n.Reason); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Requests lists the stored requests of one item, oldest first.
func (s *Store) Requests(job, source string) ([]RequestRow, error) {
	rows, err := s.DB.Query(`SELECT job, source_id, request, scope, from_kind, by, state, reason, gen, imported, at FROM requests WHERE job=? AND source_id=? ORDER BY at, rowid`, job, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RequestRow
	for rows.Next() {
		var r RequestRow
		if err := rows.Scan(&r.Job, &r.SourceID, &r.ID, &r.Scope, &r.From, &r.By, &r.State, &r.Reason, &r.Gen, &r.Imported, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RequestOf returns the request that started an item's current generation.
func (s *Store) RequestOf(it Item) (RequestRow, bool) {
	if it.Request == "" {
		return RequestRow{}, false
	}
	var r RequestRow
	err := s.DB.QueryRow(`SELECT job, source_id, request, scope, from_kind, by, state, reason, gen, imported, at FROM requests WHERE job=? AND source_id=? AND request=?`,
		it.Job, it.SourceID, it.Request).Scan(&r.Job, &r.SourceID, &r.ID, &r.Scope, &r.From, &r.By, &r.State, &r.Reason, &r.Gen, &r.Imported, &r.At)
	return r, err == nil
}

func insertRequest(tx *sql.Tx, job, source string, rq *Request, state, reason string, t int64) error {
	noticed := 1
	if state == ReqRefused && rq.Imported == "" {
		noticed = 0
	}
	_, err := tx.Exec(`INSERT INTO requests(job,source_id,request,scope,from_kind,by,state,reason,gen,imported,noticed,at,last_seen) VALUES(?,?,?,?,?,?,?,?,0,?,?,?,?)`,
		job, source, rq.ID, rq.Scope, rq.From, rq.By, state, reason, boolInt(rq.Imported != ""), noticed, t, t)
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// refuseRequest sets a stored request to refused. The person gets a notice.
func refuseRequest(tx *sql.Tx, job, source, request, reason string) error {
	_, err := tx.Exec(`UPDATE requests SET state=?, reason=?, noticed=0 WHERE job=? AND source_id=? AND request=?`, ReqRefused, reason, job, source, request)
	return err
}

func usedCount(tx *sql.Tx, job, source, scope string) (int, error) {
	var n int
	err := tx.QueryRow(`SELECT COUNT(*) FROM requests WHERE job=? AND source_id=? AND scope=? AND state=?`, job, source, scope, ReqUsed).Scan(&n)
	return n, err
}

// dropPendingRequest refuses the request that a waiting reopen holds, and clears the
// pending columns. It is for a reopen that will not start: the item is gone or dismissed.
func dropPendingRequest(tx *sql.Tx, id string) error {
	var job, source, request string
	err := tx.QueryRow(`SELECT job, source_id, pending_request FROM items WHERE id=?`, id).Scan(&job, &source, &request)
	if errors.Is(err, sql.ErrNoRows) || err == nil && request == "" {
		return nil
	}
	if err != nil {
		return err
	}
	if err := refuseRequest(tx, job, source, request, RefusedEnded); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE items SET pending_request='', pending_revision=0 WHERE id=?`, id)
	return err
}

// requestItem is the part of an item that a request needs.
type requestItem struct {
	id, status       string
	title, data, key string
	gen, endedGen    int
	hooks            int
	waiting          bool // a reopen waits for the ended hook
}

// open reports whether a generation of the item works or waits.
func (it requestItem) open() bool {
	return !Terminal(it.status) && it.status != Unsure && it.status != Stuck
}

// ready reports whether a request can start the next generation now.
func (it requestItem) ready() bool {
	return (it.status == Done || it.status == Unsure || it.status == Stuck) && !it.waiting
}

// commitRequest applies one request of a check by the six steps of the design: an old
// request, a full queue, a reopen, the limit, a dismissed or gone item, and a busy item.
func commitRequest(tx *sql.Tx, job string, gi GateItem, key, data string, opts CommitOptions, room *int, res *CommitResult, t int64) error {
	rq := gi.Request
	if rq.Imported != "" {
		// An imported record only adds to the store; the insert is safe to run twice.
		state, reason := ReqUsed, ""
		if rq.Imported == "refused" {
			state, reason = ReqRefused, "imported"
		}
		noticed := 1
		_, err := tx.Exec(`INSERT OR IGNORE INTO requests(job,source_id,request,scope,from_kind,by,state,reason,gen,imported,noticed,at,last_seen) VALUES(?,?,?,?,?,?,?,?,0,1,?,?,?)`,
			job, gi.ID, rq.ID, rq.Scope, rq.From, rq.By, state, reason, noticed, t, t)
		return err
	}
	// Step 1: an old request.
	r, err := tx.Exec(`UPDATE requests SET last_seen=? WHERE job=? AND source_id=? AND request=?`, t, job, gi.ID, rq.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n > 0 {
		res.Ignored++
		return nil
	}
	it, found, err := loadRequestItem(tx, job, gi.ID)
	if err != nil {
		return err
	}
	if !found {
		// The item is gone from the store, such as after a prune: nothing can start.
		res.Ignored++
		return insertRequest(tx, job, gi.ID, rq, ReqRefused, RefusedEnded, t)
	}
	if it.hooks == 0 && opts.Hooks == 0 {
		return errors.New("a request needs a gate with hooks")
	}
	switch {
	case it.ready():
		// Step 2: the item does not fit the queue. No row: the gate reports it again.
		if *room == 0 {
			res.Deferred++
			return nil
		}
		used, err := usedCount(tx, job, gi.ID, rq.Scope)
		if err != nil {
			return err
		}
		if used >= opts.MaxRevisions {
			// Step 4: the limit.
			res.Ignored++
			return insertRequest(tx, job, gi.ID, rq, ReqRefused, RefusedLimit, t)
		}
		// Step 3: the reopen.
		if *room > 0 {
			*room--
		}
		if err := insertRequest(tx, job, gi.ID, rq, ReqUsed, "", t); err != nil {
			return err
		}
		it.title, it.data, it.key = Clean(gi.Title), data, key
		if err := startRevision(tx, job, it, rq, used+1, opts, t); err != nil {
			return err
		}
		res.Reopened++
		return nil
	case it.status == Dismissed || it.status == Gone:
		// Step 5: a dismiss is the user's stop, so a request does not undo it.
		res.Ignored++
		return insertRequest(tx, job, gi.ID, rq, ReqRefused, RefusedEnded, t)
	default:
		// Step 6: the item is busy. The request waits for the item to end.
		res.Ignored++
		return insertRequest(tx, job, gi.ID, rq, ReqPending, "", t)
	}
}

func loadRequestItem(tx *sql.Tx, job, source string) (requestItem, bool, error) {
	var it requestItem
	var pendingData, pendingRequest string
	err := tx.QueryRow(`SELECT id, status, title, data, key, gen, ended_gen, hooks, pending_data, pending_request FROM items WHERE job=? AND source_id=?`, job, source).
		Scan(&it.id, &it.status, &it.title, &it.data, &it.key, &it.gen, &it.endedGen, &it.hooks, &pendingData, &pendingRequest)
	if errors.Is(err, sql.ErrNoRows) {
		return it, false, nil
	}
	it.waiting = pendingData != "" || pendingRequest != ""
	return it, err == nil, err
}

// startRevision reopens an item for a request that the store has recorded as used. The
// generation starts now, or after the ended hook of the current one. Either way the same
// UPDATE that sets the generation or the pending columns also sets the revision, so that
// no used row exists without one of them.
func startRevision(tx *sql.Tx, job string, it requestItem, rq *Request, n int, opts CommitOptions, t int64) error {
	if it.hooks != 0 && it.endedGen < it.gen {
		_, err := tx.Exec(`UPDATE items SET pending_title=?, pending_data=?, pending_request=?, pending_revision=?, hook='ended', hook_reason='reopened',
			hook_attempts=0, hook_next_at=0, hook_error='', key=?, last_seen=?, updated=? WHERE id=?`,
			it.title, it.data, rq.ID, n, it.key, t, t, it.id)
		return err
	}
	next, hook := Ready, ""
	if opts.Hooks&HookPrepare != 0 {
		next, hook = Preparing, "prepare"
	}
	hooks := opts.Hooks
	if hooks == 0 {
		hooks = it.hooks
	}
	gen := it.gen + 1
	_, err := tx.Exec(`UPDATE items SET status=?, attempts=0, requeues=0, next_at=?, run_id='', gone=0, error='', question='', answer='',
		prior_status=?, title=?, data=?, key=?, updated=?, ended=0, last_seen=?, types=?, gen=?, hooks=?, hook=?, hook_reason='',
		hook_attempts=0, hook_next_at=0, hook_error='', prepared='', request=?, revision=? WHERE id=?`,
		next, t, it.status, it.title, it.data, it.key, t, t, opts.Types, gen, hooks, hook, rq.ID, n, it.id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE requests SET gen=? WHERE job=? AND source_id=(SELECT source_id FROM items WHERE id=?) AND request=?`, gen, job, it.id, rq.ID)
	return err
}

// promoteRequests runs after the items of a check. For each item that is now done, unsure,
// or stuck, it takes the oldest pending request through the queue and limit steps. A
// request on an item that is now gone or dismissed is refused. A request that does not
// fit the queue stays pending.
func promoteRequests(tx *sql.Tx, job string, opts CommitOptions, room *int, res *CommitResult, t int64) error {
	if opts.MaxRevisions < 0 {
		// The caller does not know max_revisions: a later commit promotes the rows.
		return nil
	}
	rows, err := tx.Query(`SELECT source_id, request, scope, from_kind, by FROM requests WHERE job=? AND state=? ORDER BY at, rowid`, job, ReqPending)
	if err != nil {
		return err
	}
	var pending []RequestRow
	for rows.Next() {
		var r RequestRow
		if err := rows.Scan(&r.SourceID, &r.ID, &r.Scope, &r.From, &r.By); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	rows.Close()
	started := map[string]bool{}
	for _, r := range pending {
		it, found, err := loadRequestItem(tx, job, r.SourceID)
		if err != nil {
			return err
		}
		switch {
		case !found || it.status == Dismissed || it.status == Gone:
			if err := refuseRequest(tx, job, r.SourceID, r.ID, RefusedEnded); err != nil {
				return err
			}
		case started[it.id] || !it.ready():
		case *room == 0:
		default:
			used, err := usedCount(tx, job, r.SourceID, r.Scope)
			if err != nil {
				return err
			}
			if used >= opts.MaxRevisions {
				if err := refuseRequest(tx, job, r.SourceID, r.ID, RefusedLimit); err != nil {
					return err
				}
				continue
			}
			if *room > 0 {
				*room--
			}
			if _, err := tx.Exec(`UPDATE requests SET state=?, reason='' WHERE job=? AND source_id=? AND request=?`, ReqUsed, job, r.SourceID, r.ID); err != nil {
				return err
			}
			rq := &Request{ID: r.ID, From: r.From, By: r.By, Scope: r.Scope}
			if err := startRevision(tx, job, it, rq, used+1, opts, t); err != nil {
				return err
			}
			started[it.id] = true
			res.Reopened++
		}
	}
	return nil
}

// markNoticed sets noticed on the refused requests that a check reply reported.
func markNoticed(tx *sql.Tx, job string, ids []string) error {
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE requests SET noticed=1 WHERE job=? AND request=? AND state=?`, job, id, ReqRefused); err != nil {
			return err
		}
	}
	return nil
}

// PrepareRefused records that the prepare hook refused the request of an item's generation.
// It is not a failure: the row is refused, so it does not count against max_revisions, and
// the item goes back to done with the ended reason "refused". It keeps its PR link, and the
// attempt count does not change. It reports whether it won the compare-and-swap.
func (s *Store) PrepareRefused(id string, gen int, seq int64, reason string) (bool, error) {
	won := false
	err := s.Tx(func(tx *sql.Tx) error {
		var job, source, request string
		err := tx.QueryRow(`SELECT job, source_id, request FROM items WHERE id=? AND gen=? AND hook_seq=? AND hook='prepare'`, id, gen, seq).Scan(&job, &source, &request)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if request == "" {
			return fmt.Errorf("item %s: the prepare hook refused a generation that no request started", id)
		}
		t := now()
		if err := refuseRequest(tx, job, source, request, reason); err != nil {
			return err
		}
		// The trigger items_ended sets hook and its reason from the new status; the second
		// UPDATE gives the reason refused.
		if _, err := tx.Exec(`UPDATE items SET status=?, hook_error='', updated=?, ended=? WHERE id=?`, Done, t, t, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE items SET hook='ended', hook_reason='refused', hook_attempts=0, hook_next_at=0, hook_error='' WHERE id=?`, id); err != nil {
			return err
		}
		won = true
		return nil
	})
	return won, err
}
