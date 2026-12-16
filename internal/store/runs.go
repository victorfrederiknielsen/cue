package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

// Run statuses.
const (
	RunRunning  = "running"
	RunDone     = "done"
	RunFailed   = "failed"
	RunCanceled = "canceled"
)

// Run kinds.
const (
	KindRun    = "run"
	KindReply  = "reply"
	KindAttach = "attach"
)

// Run is one execution of a job, a reply, or an attach.
type Run struct {
	ID             string  `json:"id"`
	Job            string  `json:"job"`
	Key            string  `json:"key"`
	Kind           string  `json:"kind"`
	Status         string  `json:"status"`
	Failure        string  `json:"failure"`
	Reason         string  `json:"reason"`
	Leaked         bool    `json:"leaked"`
	Prompt         string  `json:"prompt"`
	Session        string  `json:"session"`
	Parent         string  `json:"parent"`
	ShimPID        int     `json:"shim_pid"`
	ShimStart      int64   `json:"shim_start"`
	HarnessVersion string  `json:"harness_version"`
	JournalSeq     int64   `json:"journal_seq"`
	Probe          bool    `json:"probe"`
	Cost           float64 `json:"cost"`
	Summary        string  `json:"summary"`
	Started        int64   `json:"started"`
	Ended          int64   `json:"ended"`
	NeedsYou       bool    `json:"needs_you"`
	// Title is what the run worked on: the title of its first item. Runs lists fill it.
	Title string `json:"title,omitempty"`
	// Progress is the newest `cue report progress` text of the run's items, and PRLink the
	// PR of an item that a progress hook gave. UpdateFailed is the reason of the item's
	// last progress hook when it failed, and NextUpdate is when cue tries it again.
	// NextAttempt is when a failed run's item runs again. Runs lists fill them.
	Progress     string `json:"progress,omitempty"`
	ProgressAt   int64  `json:"progress_at,omitempty"`
	PRLink       string `json:"pr_link,omitempty"`
	PRAt         int64  `json:"pr_at,omitempty"`
	UpdateFailed string `json:"update_failed,omitempty"`
	NextUpdate   int64  `json:"next_update,omitempty"`
	NextAttempt  int64  `json:"next_attempt,omitempty"`
}

const runCols = `id,job,key,kind,status,failure,reason,leaked,prompt,session,parent,shim_pid,shim_start,harness_version,journal_seq,probe,cost,summary,started,ended`

func scanRun(r scanner) (Run, error) {
	var x Run
	err := r.Scan(&x.ID, &x.Job, &x.Key, &x.Kind, &x.Status, &x.Failure, &x.Reason, &x.Leaked, &x.Prompt, &x.Session, &x.Parent,
		&x.ShimPID, &x.ShimStart, &x.HarnessVersion, &x.JournalSeq, &x.Probe, &x.Cost, &x.Summary, &x.Started, &x.Ended)
	return x, err
}

// ErrKeyBusy means a running run already holds the key.
var ErrKeyBusy = errors.New("the key is busy")

// InsertRun creates a run row. It returns ErrKeyBusy when a running run holds the key.
func InsertRun(tx *sql.Tx, r Run) error {
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM runs WHERE job=? AND key=? AND status=?`, r.Job, r.Key, RunRunning).Scan(&n)
	if n > 0 {
		return ErrKeyBusy
	}
	_, err := tx.Exec(`INSERT INTO runs(id,job,key,kind,status,prompt,parent,session,started) VALUES(?,?,?,?,?,?,?,?,?)`,
		r.ID, r.Job, r.Key, r.Kind, RunRunning, r.Prompt, r.Parent, r.Session, now())
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrKeyBusy
	}
	return err
}

// PendingReply is a reply that waits for its key.
type PendingReply struct {
	Run     string            `json:"run"`
	Job     string            `json:"job"`
	Key     string            `json:"key"`
	Answers map[string]string `json:"answers"`
	Message string            `json:"message"`
	Error   string            `json:"error"`
	At      int64             `json:"at"`
}

func (s *Store) AddPendingReply(p PendingReply) error {
	b, _ := json.Marshal(p.Answers)
	_, err := s.DB.Exec(`INSERT INTO pending_replies(run,job,key,answers,message,error,at) VALUES(?,?,?,?,?,'',?)
		ON CONFLICT(run) DO UPDATE SET answers=excluded.answers, message=excluded.message, error='', at=excluded.at`,
		p.Run, p.Job, p.Key, string(b), p.Message, now())
	return err
}

func (s *Store) PendingReplies() ([]PendingReply, error) {
	rows, err := s.DB.Query(`SELECT run,job,key,answers,message,error,at FROM pending_replies ORDER BY at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingReply
	for rows.Next() {
		var p PendingReply
		var a string
		rows.Scan(&p.Run, &p.Job, &p.Key, &a, &p.Message, &p.Error, &p.At)
		json.Unmarshal([]byte(a), &p.Answers)
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) DeletePendingReply(run string) error {
	_, err := s.DB.Exec(`DELETE FROM pending_replies WHERE run=?`, run)
	return err
}

func (s *Store) FailPendingReply(run, msg string) error {
	_, err := s.DB.Exec(`UPDATE pending_replies SET error=? WHERE run=?`, Clean(msg), run)
	return err
}

func (s *Store) Run(id string) (Run, error) { return s.RunContext(context.Background(), id) }

// RunContext is Run that stops when ctx ends, such as when an API client gives up.
func (s *Store) RunContext(ctx context.Context, id string) (Run, error) {
	r, err := scanRun(s.DB.QueryRowContext(ctx, `SELECT `+runCols+` FROM runs WHERE id=?`, id))
	if err == nil {
		r.NeedsYou = s.runNeedsYou(ctx, id)
		s.runProgress(ctx, &r)
	}
	return r, notFound(err, "run", id)
}

func (s *Store) runNeedsYou(ctx context.Context, id string) bool {
	var n int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM items WHERE run_id=? AND status=?`, id, Waiting).Scan(&n)
	return n > 0
}

// Runs lists runs, newest first.
func (s *Store) Runs(job string, statuses []string, limit int) ([]Run, error) {
	return s.RunsContext(context.Background(), job, statuses, limit)
}

// RunsContext is Runs that stops when ctx ends. A listing makes a few queries for each run,
// and the store has one connection, so a request that nobody waits for must not keep it.
func (s *Store) RunsContext(ctx context.Context, job string, statuses []string, limit int) ([]Run, error) {
	q := `SELECT ` + runCols + ` FROM runs WHERE 1=1`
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
	q += ` ORDER BY started DESC, id LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	for i := range out {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out[i].NeedsYou = s.runNeedsYou(ctx, out[i].ID)
		out[i].Title = s.runTitle(ctx, out[i])
		s.runProgress(ctx, &out[i])
	}
	return out, nil
}

// runTitle is the title of the item a run worked on. An item belongs to the newest run
// that took it, so a run whose items a reply took over finds them through the reply, and
// an attach through the run it opened.
func (s *Store) runTitle(ctx context.Context, r Run) string {
	title := func(run string) string {
		var t string
		s.DB.QueryRowContext(ctx, `SELECT CASE WHEN title<>'' THEN title ELSE source_id END FROM items WHERE run_id=? ORDER BY created LIMIT 1`, run).Scan(&t)
		return t
	}
	// The run, then the replies that resumed it, oldest first.
	chain := func(id string) string {
		for range 10 {
			if t := title(id); t != "" {
				return t
			}
			var child string
			if s.DB.QueryRowContext(ctx, `SELECT id FROM runs WHERE parent=? AND kind=? ORDER BY started LIMIT 1`, id, KindReply).Scan(&child) != nil {
				return ""
			}
			id = child
		}
		return ""
	}
	if t := chain(r.ID); t != "" || r.Parent == "" {
		return t
	}
	return chain(r.Parent)
}

// RunEnd reads only the status and end time of a run, for work that needs no more of it.
func (s *Store) RunEnd(id string) (Run, error) {
	r := Run{ID: id}
	err := s.DB.QueryRow(`SELECT status, ended FROM runs WHERE id=?`, id).Scan(&r.Status, &r.Ended)
	return r, err
}

// ActiveRuns lists runs that are still running.
func (s *Store) ActiveRuns() ([]Run, error) { return s.Runs("", []string{RunRunning}, 1000) }

// KeyBusy reports whether a running run holds the key.
func (s *Store) KeyBusy(job, key string) bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE job=? AND key=? AND status=?`, job, key, RunRunning).Scan(&n)
	return n > 0
}

func (s *Store) RunningCount(job string) int {
	var n int
	if job == "" {
		s.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE status=?`, RunRunning).Scan(&n)
	} else {
		s.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE job=? AND status=?`, job, RunRunning).Scan(&n)
	}
	return n
}

// RunsStartedSince counts the runs of kind run that started at or after t.
func (s *Store) RunsStartedSince(t int64) int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE kind=? AND started>=?`, KindRun, t).Scan(&n)
	return n
}

// RunningKeys maps each job and key that a running run holds, joined by a NUL byte, to that run.
func (s *Store) RunningKeys() map[string]string {
	out := map[string]string{}
	rows, err := s.DB.Query(`SELECT job, key, id FROM runs WHERE status=?`, RunRunning)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var j, k, id string
		rows.Scan(&j, &k, &id)
		out[j+"\x00"+k] = id
	}
	return out
}

func (s *Store) SetShim(id string, pid int, start int64, version string) error {
	_, err := s.DB.Exec(`UPDATE runs SET shim_pid=?, shim_start=?, harness_version=? WHERE id=?`, pid, start, version, id)
	return err
}

func SetRunField(tx *sql.Tx, id, col string, v any) error {
	_, err := tx.Exec(`UPDATE runs SET `+col+`=? WHERE id=?`, v, id)
	return err
}

// EndRun marks a run as ended.
func EndRun(tx *sql.Tx, id, status, failure, reason string) error {
	_, err := tx.Exec(`UPDATE runs SET status=?, failure=?, reason=?, ended=? WHERE id=? AND status=?`, status, failure, Clean(reason), now(), id, RunRunning)
	return err
}

// LatestInChain returns the newest run that continues the session chain of id.
func (s *Store) LatestInChain(id string) (Run, error) {
	cur, err := s.Run(id)
	if err != nil {
		return cur, err
	}
	for {
		var next string
		err := s.DB.QueryRow(`SELECT id FROM runs WHERE parent=? ORDER BY started DESC LIMIT 1`, cur.ID).Scan(&next)
		if err != nil {
			return cur, nil
		}
		n, err := s.Run(next)
		if err != nil {
			return cur, nil
		}
		cur = n
	}
}

// Chain returns the runs that continue id, oldest first.
func (s *Store) Chain(id string) ([]Run, error) {
	var out []Run
	cur := id
	for {
		rows, err := s.DB.Query(`SELECT `+runCols+` FROM runs WHERE parent=? ORDER BY started`, cur)
		if err != nil {
			return out, err
		}
		var kids []Run
		for rows.Next() {
			r, _ := scanRun(rows)
			kids = append(kids, r)
		}
		rows.Close()
		if len(kids) == 0 {
			return out, nil
		}
		out = append(out, kids...)
		cur = kids[len(kids)-1].ID
	}
}

// Process is one process that belongs to a run.
type Process struct {
	Run   string `json:"run"`
	PID   int    `json:"pid"`
	Start int64  `json:"start"`
	Cmd   string `json:"cmd"`
}

func UpsertProcess(tx *sql.Tx, p Process) error {
	_, err := tx.Exec(`INSERT INTO processes(run,pid,start,cmd,last_seen) VALUES(?,?,?,?,?) ON CONFLICT(run,pid,start) DO UPDATE SET last_seen=excluded.last_seen`,
		p.Run, p.PID, p.Start, p.Cmd, now())
	return err
}

func (s *Store) Processes(run string) ([]Process, error) {
	rows, err := s.DB.Query(`SELECT run,pid,start,cmd FROM processes WHERE run=?`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Process
	for rows.Next() {
		var p Process
		rows.Scan(&p.Run, &p.PID, &p.Start, &p.Cmd)
		out = append(out, p)
	}
	return out, nil
}

// Egress is one guard decision.
type Egress struct {
	ID       int64  `json:"id"`
	Run      string `json:"run"`
	Item     string `json:"item"`
	Agent    string `json:"agent"`
	At       int64  `json:"at"`
	Tool     string `json:"tool"`
	Input    string `json:"input"`
	Decision string `json:"decision"`
	Rule     string `json:"rule"`
	Reason   string `json:"reason"`
}

func LogEgress(tx *sql.Tx, e Egress) error {
	_, err := tx.Exec(`INSERT INTO egress_log(run,item,agent,at,tool,input,decision,rule,reason) VALUES(?,?,?,?,?,?,?,?,?)`,
		e.Run, e.Item, e.Agent, e.At, e.Tool, e.Input, e.Decision, e.Rule, e.Reason)
	return err
}

// DeleteEgress deletes the guard decisions of one run.
func (s *Store) DeleteEgress(run string) error {
	_, err := s.DB.Exec(`DELETE FROM egress_log WHERE run = ?`, run)
	return err
}

func (s *Store) Audit(job, run string, limit int) ([]Egress, error) {
	q := `SELECT e.id,e.run,e.item,e.agent,e.at,e.tool,e.input,e.decision,e.rule,e.reason FROM egress_log e JOIN runs r ON r.id=e.run WHERE 1=1`
	var args []any
	if job != "" {
		q += ` AND r.job=?`
		args = append(args, job)
	}
	if run != "" {
		q += ` AND e.run=?`
		args = append(args, run)
	}
	q += ` ORDER BY e.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Egress
	for rows.Next() {
		var e Egress
		rows.Scan(&e.ID, &e.Run, &e.Item, &e.Agent, &e.At, &e.Tool, &e.Input, &e.Decision, &e.Rule, &e.Reason)
		out = append(out, e)
	}
	return out, nil
}

// Clean removes control characters (terminal escapes among them), keeping newlines and tabs.
func Clean(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Line is Clean for a text on one line: it turns each line break, carriage return, and
// tab into a space, and removes the other control characters.
func Line(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}
