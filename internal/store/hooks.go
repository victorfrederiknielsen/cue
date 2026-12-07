package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// MaxEndedTries is how often cue tries an ended hook before it asks you.
const MaxEndedTries = 5

// NextHook returns the item of a job whose hook is due first. An ended hook waits while a
// run holds the item or a run of its generation still runs, and stops after
// MaxEndedTries failures. With prepare false, only ended hooks are due: a paused job
// still cleans up.
func (s *Store) NextHook(job string, prepare bool) (Item, bool) {
	q := `SELECT ` + itemCols + ` FROM items WHERE job=? AND hook!='' AND hook_next_at<=? AND status NOT IN (?,?)
		AND NOT (hook='ended' AND hook_attempts>=?)
		AND NOT (hook='ended' AND EXISTS (SELECT 1 FROM item_runs ir JOIN runs r ON r.id = ir.run
			WHERE ir.item = items.id AND ir.gen = items.gen AND r.status = ?))`
	args := []any{job, now(), InFlight, Started, MaxEndedTries, RunRunning}
	if !prepare {
		q += ` AND hook='ended'`
	}
	it, err := scanItem(s.DB.QueryRow(q+` ORDER BY hook_next_at, created LIMIT 1`, args...))
	return it, err == nil
}

// PendingHookJobs lists the jobs that have items with a pending hook or a due progress row.
func (s *Store) PendingHookJobs() ([]string, error) {
	rows, err := s.DB.Query(`SELECT DISTINCT job FROM items WHERE hook!=''
		UNION SELECT DISTINCT job FROM items WHERE `+progressDue, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var j string
		rows.Scan(&j)
		out = append(out, j)
	}
	return out, rows.Err()
}

// PrepareDone stores a prepare result and makes the item ready, if the item is still the
// one the hook started for: the same generation and hook_seq. It reports whether it won.
func (s *Store) PrepareDone(id string, gen int, seq int64, prepared json.RawMessage) (bool, error) {
	p := string(prepared)
	if p == "null" {
		p = ""
	}
	t := now()
	r, err := s.DB.Exec(`UPDATE items SET status=?, prepared=?, hook='', hook_reason='', hook_attempts=0, hook_next_at=0, hook_error='',
		attempts=0, next_at=?, error='', updated=? WHERE id=? AND gen=? AND hook_seq=? AND hook='prepare'`, Ready, p, t, t, id, gen, seq)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n == 1, nil
}

// PrepareFailed counts a failed prepare as an attempt of the item. After maxAttempts the
// item is stuck, and its ended hook runs with reason stuck to remove the folder.
func (s *Store) PrepareFailed(id string, gen int, seq int64, errText string, maxAttempts int) (stuck bool, err error) {
	err = s.Tx(func(tx *sql.Tx) error {
		var attempts int
		if err := tx.QueryRow(`SELECT attempts FROM items WHERE id=? AND gen=? AND hook_seq=? AND hook='prepare'`, id, gen, seq).Scan(&attempts); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil // the item moved on; the outbox holds what it needs now
			}
			return err
		}
		attempts++
		t := now()
		msg := Clean("prepare failed: " + errText)
		if attempts >= maxAttempts {
			stuck = true
			_, err := tx.Exec(`UPDATE items SET status=?, attempts=?, error=?, hook='ended', hook_reason='stuck', hook_attempts=0, hook_next_at=0,
				hook_error='', updated=? WHERE id=?`, Stuck, attempts, msg, t, id)
			return err
		}
		_, err := tx.Exec(`UPDATE items SET attempts=?, hook_error=?, hook_next_at=?, updated=? WHERE id=?`,
			attempts, msg, t+int64(Backoff(attempts).Seconds()), t, id)
		return err
	})
	return stuck, err
}

// StuckForTypes makes a preparing item stuck because its data does not fit the gate's
// new types. Its ended hook runs with reason stuck.
func (s *Store) StuckForTypes(id string, gen int, seq int64) error {
	_, err := s.DB.Exec(`UPDATE items SET status=?, error='types changed: the data does not fit the gate''s new types', hook='ended', hook_reason='stuck',
		hook_attempts=0, hook_next_at=0, updated=? WHERE id=? AND gen=? AND hook_seq=? AND hook='prepare'`, Stuck, now(), id, gen, seq)
	return err
}

// DeferHook moves a pending hook later without counting an attempt: the gate could not
// start (its types, its secrets, its runtime).
func (s *Store) DeferHook(id string, why string, d time.Duration) error {
	_, err := s.DB.Exec(`UPDATE items SET hook_error=?, hook_next_at=? WHERE id=?`, Clean(why), time.Now().Add(d).Unix(), id)
	return err
}

// EndedFailed records a failed ended hook, with backoff.
func (s *Store) EndedFailed(id string, gen int, errText string) error {
	var n int
	if err := s.DB.QueryRow(`SELECT hook_attempts FROM items WHERE id=? AND gen=? AND hook='ended'`, id, gen).Scan(&n); err != nil {
		return nil
	}
	n++
	_, err := s.DB.Exec(`UPDATE items SET hook_attempts=?, hook_next_at=?, hook_error=? WHERE id=? AND gen=? AND hook='ended'`,
		n, now()+int64(Backoff(n).Seconds()), Clean("ended failed: "+errText), id, gen)
	return err
}

// EndedDone records that the ended hook of a generation succeeded, and applies what the
// item waits for. It records the generation even when another write changed the item
// since the hook started, so cue never calls ended twice for one generation. It then
// applies the item's current state: a reopen that waits makes the next generation, as
// preparing (or ready when the gate has no prepare hook). The caller removes the folder
// of gen after the commit.
func (s *Store) EndedDone(id string, gen int) error {
	return s.Tx(func(tx *sql.Tx) error {
		var curGen, hooks, pendingRev int
		var status, pending, pendingTitle, pendingReq, job, source string
		err := tx.QueryRow(`SELECT gen, hooks, status, pending_data, pending_title, pending_request, pending_revision, job, source_id FROM items WHERE id=?`, id).
			Scan(&curGen, &hooks, &status, &pending, &pendingTitle, &pendingReq, &pendingRev, &job, &source)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if curGen != gen {
			return nil
		}
		// After ended, no progress hook runs for the generation.
		if _, err := tx.Exec(`UPDATE progress SET state='dropped' WHERE item=? AND gen=? AND state='pending'`, id, gen); err != nil {
			return err
		}
		t := now()
		if pending == "" {
			// A request that waited for a reopen that was dropped is refused.
			if err := dropPendingRequest(tx, id); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE items SET ended_gen=?, hook='', hook_reason='', hook_attempts=0, hook_next_at=0, hook_error='' WHERE id=?`, gen, id)
			return err
		}
		next, hook := Ready, ""
		if hooks&HookPrepare != 0 {
			next, hook = Preparing, "prepare"
		}
		_, err = tx.Exec(`UPDATE items SET ended_gen=?, gen=?, status=?, prior_status=?, title=?, data=?, pending_title='', pending_data='',
			hook=?, hook_reason='', hook_attempts=0, hook_next_at=0, hook_error='', prepared='',
			attempts=0, requeues=0, next_at=?, run_id='', gone=0, error='', question='', answer='', ended=0, updated=?,
			request=pending_request, revision=pending_revision, pending_request='', pending_revision=0 WHERE id=?`,
			gen, gen+1, next, status, pendingTitle, pending, hook, t, t, id)
		if err != nil || pendingReq == "" {
			return err
		}
		// The request that started this generation now has its generation.
		_, err = tx.Exec(`UPDATE requests SET gen=? WHERE job=? AND source_id=? AND request=?`, gen+1, job, source, pendingReq)
		return err
	})
}

// RetryHook makes a failed ended hook due again.
func (s *Store) RetryHook(id string) error {
	r, err := s.DB.Exec(`UPDATE items SET hook_attempts=0, hook_next_at=0, hook_error='' WHERE id=? AND hook!=''`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fmt.Errorf("item %s has no pending hook", id)
	}
	return nil
}

// MarkUnprepared moves the ready items of a gate with a prepare hook that have no prepare
// result, and whose data has the current types, to preparing. It runs when a job moves to
// a gate with a prepare hook.
func (s *Store) MarkUnprepared(job, types string, hooks int) (int64, error) {
	r, err := s.DB.Exec(`UPDATE items SET status=?, hook='prepare', hooks=?, hook_attempts=0, hook_next_at=0
		WHERE job=? AND status=? AND prepared='' AND hook='' AND types=? AND types!=''`, Preparing, hooks, job, Ready, types)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// SetItemHooks records the hooks of the gate on an open item that has the current types,
// so that a job that moves to a gate with hooks gives its open items folders.
func (s *Store) SetItemHooks(job, types string, hooks int) error {
	_, err := s.DB.Exec(`UPDATE items SET hooks=? WHERE job=? AND types=? AND hooks!=? AND status NOT IN (?,?,?)`,
		hooks, job, types, hooks, Done, Gone, Dismissed)
	return err
}

// ItemFolder is one generation of an item that may have a folder.
type ItemFolder struct {
	Job      string
	ID       string
	Gen      int
	EndedGen int
}

// ItemFolders lists the items whose current generation keeps a folder: a gate with hooks,
// and an ended hook that has not succeeded.
func (s *Store) ItemFolders() (map[string]ItemFolder, error) {
	rows, err := s.DB.Query(`SELECT job, id, gen, ended_gen FROM items WHERE hooks!=0 AND ended_gen<gen`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ItemFolder{}
	for rows.Next() {
		var f ItemFolder
		rows.Scan(&f.Job, &f.ID, &f.Gen, &f.EndedGen)
		out[f.Job+"/"+f.ID] = f
	}
	return out, rows.Err()
}

// EndedFailures lists the items whose ended hook failed MaxEndedTries times.
func (s *Store) EndedFailures() ([]Item, error) {
	return s.queryItems(`SELECT `+itemCols+` FROM items WHERE hook='ended' AND hook_attempts>=? ORDER BY updated DESC`, MaxEndedTries)
}
