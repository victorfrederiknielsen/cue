package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Progress row kinds and states. A run writes body and step rows with
// `cue report progress`; the trigger items_progress_status writes status rows.
const (
	ProgressBody   = "body"
	ProgressStep   = "step"
	ProgressStatus = "status"

	ProgressPending = "pending"
	ProgressSentRow = "sent"
	ProgressDropped = "dropped"
)

// ProgressEvery is the shortest time between two progress hooks of one item.
const ProgressEvery = time.Minute

// progressDue is the condition on items for an item whose progress hook is due: the gate
// has the progress hook, no prepare or ended hook is pending, the ended hook of the
// generation has not run, the backoff has passed, and a row of the generation waits.
const progressDue = `hooks & 4 != 0 AND hook = '' AND ended_gen < gen AND progress_next_at <= ?
	AND EXISTS (SELECT 1 FROM progress p WHERE p.item = items.id AND p.gen = items.gen AND p.state = 'pending')`

// ProgressRow is one row of the progress table.
type ProgressRow struct {
	Seq    int64  `json:"seq"`
	Gen    int    `json:"gen"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Status string `json:"status,omitempty"`
	Run    string `json:"run,omitempty"`
	At     int64  `json:"at"`
}

// Progress is the newest progress text of an item or a run.
type Progress struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
	Step bool   `json:"step,omitempty"`
}

// AddProgress stores one progress report of a run for the item's current generation. A
// report after the ended hook of the generation is queued or has run, or for an item of a
// gate without the progress hook, is stored as dropped: cue shows it, and sends nothing.
func AddProgress(tx *sql.Tx, run, itemID, text string, step bool) error {
	var gen, endedGen, hooks int
	var hook, itemRun string
	if err := tx.QueryRow(`SELECT gen, ended_gen, hooks, hook, run_id FROM items WHERE id=?`, itemID).Scan(&gen, &endedGen, &hooks, &hook, &itemRun); err != nil {
		return fmt.Errorf("item %s: %w", itemID, err)
	}
	if itemRun != run {
		return fmt.Errorf("item %s does not belong to run %s", itemID, run)
	}
	kind := ProgressBody
	if step {
		kind = ProgressStep
	}
	state := ProgressPending
	if hook == "ended" || endedGen >= gen || hooks&HookProgress == 0 {
		state = ProgressDropped
	}
	_, err := tx.Exec(`INSERT INTO progress(item, gen, seq, kind, text, run, at, state)
		VALUES(?, ?, COALESCE((SELECT MAX(seq) FROM progress WHERE item=?), 0) + 1, ?, ?, ?, ?, ?)`,
		itemID, gen, itemID, kind, Clean(text), run, now(), state)
	return err
}

// NextProgress returns the item of a job whose progress hook is due, with its pending
// rows, oldest first. Of the due items, the one whose oldest pending row is the oldest
// goes first.
func (s *Store) NextProgress(job string) (Item, []ProgressRow, bool) {
	it, err := scanItem(s.DB.QueryRow(`SELECT `+itemCols+` FROM items WHERE job=? AND `+progressDue+`
		ORDER BY (SELECT MIN(p.at) FROM progress p WHERE p.item = items.id AND p.gen = items.gen AND p.state = 'pending'), created LIMIT 1`, job, now()))
	if err != nil {
		return Item{}, nil, false
	}
	rows, err := s.progressRows(`WHERE item=? AND gen=? AND state='pending' ORDER BY seq`, it.ID, it.Gen)
	if err != nil || len(rows) == 0 {
		return Item{}, nil, false
	}
	return it, rows, true
}

func (s *Store) progressRows(where string, args ...any) ([]ProgressRow, error) {
	rows, err := s.DB.Query(`SELECT seq, gen, kind, text, status, run, at FROM progress `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProgressRow
	for rows.Next() {
		var r ProgressRow
		if err := rows.Scan(&r.Seq, &r.Gen, &r.Kind, &r.Text, &r.Status, &r.Run, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DropProgress marks the pending rows of an item's generation as dropped.
func (s *Store) DropProgress(item string, gen int) error {
	_, err := s.DB.Exec(`UPDATE progress SET state='dropped' WHERE item=? AND gen=? AND state='pending'`, item, gen)
	return err
}

// SentSteps counts the step rows of an item that cue sent, over all generations.
func (s *Store) SentSteps(item string) int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM progress WHERE item=? AND kind=? AND state=?`, item, ProgressStep, ProgressSentRow).Scan(&n)
	return n
}

// ProgressSent records a successful progress hook: it marks the rows in sent as sent, and
// the rows in combined and limited as dropped. It stores the PR link when the reply gave
// one, and makes the next hook wait ProgressEvery, unless a status row came in meanwhile.
func (s *Store) ProgressSent(item string, gen int, sent, combined, limited []int64, link string) error {
	return s.Tx(func(tx *sql.Tx) error {
		mark := func(seqs []int64, state string) error {
			for _, q := range seqs {
				if _, err := tx.Exec(`UPDATE progress SET state=? WHERE item=? AND seq=? AND state='pending'`, state, item, q); err != nil {
					return err
				}
			}
			return nil
		}
		if err := mark(sent, ProgressSentRow); err != nil {
			return err
		}
		if err := mark(combined, ProgressDropped); err != nil {
			return err
		}
		if err := mark(limited, ProgressDropped); err != nil {
			return err
		}
		t := now()
		next := t + int64(ProgressEvery.Seconds())
		var status int
		tx.QueryRow(`SELECT COUNT(*) FROM progress WHERE item=? AND gen=? AND kind=? AND state='pending'`, item, gen, ProgressStatus).Scan(&status)
		if status > 0 {
			next = 0
		}
		_, err := tx.Exec(`UPDATE items SET pr_at=?, pr_link=CASE WHEN ?<>'' THEN ? ELSE pr_link END, progress_next_at=?, progress_fails=0
			WHERE id=? AND gen=?`, t, link, link, next, item, gen)
		return err
	})
}

// ProgressBackoff returns the wait after the nth progress hook failure in a row: 1, 2, 4,
// then 8 minutes.
func ProgressBackoff(fails int) time.Duration {
	return time.Minute << min(max(fails-1, 0), 3)
}

// ProgressFailed records a failed progress hook with backoff. It never changes the item's
// status or attempts. At MaxEndedTries failures in a row it drops the pending rows of the
// generation, and gaveUp is true once, at the failure that reached the limit.
func (s *Store) ProgressFailed(item string, gen int, why string) (gaveUp bool, err error) {
	err = s.Tx(func(tx *sql.Tx) error {
		var fails int
		if err := tx.QueryRow(`SELECT progress_fails FROM items WHERE id=? AND gen=?`, item, gen).Scan(&fails); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		fails++
		if fails >= MaxEndedTries {
			gaveUp = fails == MaxEndedTries
			if _, err := tx.Exec(`UPDATE progress SET state='dropped' WHERE item=? AND gen=? AND state='pending'`, item, gen); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`UPDATE items SET progress_fails=?, progress_next_at=? WHERE id=? AND gen=?`,
			fails, now()+int64(ProgressBackoff(fails).Seconds()), item, gen)
		return err
	})
	return gaveUp, err
}

// LatestProgress returns the newest body or step text of the item's current generation.
func (s *Store) LatestProgress(item string) (Progress, bool) {
	var p Progress
	var kind string
	err := s.DB.QueryRow(`SELECT p.text, p.at, p.kind FROM progress p JOIN items i ON i.id = p.item AND i.gen = p.gen
		WHERE p.item=? AND p.kind IN (?,?) ORDER BY p.seq DESC LIMIT 1`, item, ProgressBody, ProgressStep).Scan(&p.Text, &p.At, &kind)
	p.Step = kind == ProgressStep
	return p, err == nil
}

// runProgress fills the progress fields of a run: the newest progress text of its items,
// the PR of an item, and the state of the item's progress hook.
func (s *Store) runProgress(ctx context.Context, r *Run) {
	var kind string
	if s.DB.QueryRowContext(ctx, `SELECT text, at, kind FROM progress WHERE run=? AND kind IN (?,?) ORDER BY at DESC, seq DESC LIMIT 1`,
		r.ID, ProgressBody, ProgressStep).Scan(&r.Progress, &r.ProgressAt, &kind) != nil {
		r.Progress, r.ProgressAt = "", 0
	}
	// An item leaves its run when an attempt fails, so the progress rows also find it.
	rows, err := s.DB.QueryContext(ctx, `SELECT id, status, next_at, pr_link, pr_at, progress_fails, progress_next_at FROM items
		WHERE run_id=? OR id IN (SELECT item FROM progress WHERE run=?) ORDER BY created`, r.ID, r.ID)
	if err != nil {
		return
	}
	type itemState struct {
		id, status, link    string
		nextAt, prAt, retry int64
		fails               int
	}
	var its []itemState
	for rows.Next() {
		var x itemState
		rows.Scan(&x.id, &x.status, &x.nextAt, &x.link, &x.prAt, &x.fails, &x.retry)
		its = append(its, x)
	}
	rows.Close()
	for _, x := range its {
		if r.Status == RunFailed && x.status == Ready && r.NextAttempt == 0 {
			r.NextAttempt = x.nextAt
		}
		if x.link == "" || r.PRLink != "" {
			continue
		}
		r.PRLink, r.PRAt = x.link, x.prAt
	}
	for _, x := range its {
		var result, errText string
		if s.DB.QueryRowContext(ctx, `SELECT result, error FROM gate_checks WHERE item=? AND hook='progress' ORDER BY id DESC LIMIT 1`, x.id).Scan(&result, &errText) != nil {
			continue
		}
		if result == "failed" {
			r.UpdateFailed = firstLine(errText)
			if x.fails > 0 {
				r.NextUpdate = x.retry
			}
			break
		}
	}
}

func firstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}
