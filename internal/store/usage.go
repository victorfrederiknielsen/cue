package store

import (
	"database/sql"

	"github.com/victorfrederiknielsen/cue/internal/usage"
)

// SetUsage stores the token use of a run. A run without a record of its use gets source "none".
func (s *Store) SetUsage(run string, u usage.Usage) error {
	return s.Tx(func(tx *sql.Tx) error { return InsertUsage(tx, run, u) })
}

// InsertUsage stores the token use of a run in a transaction. A run without a record of
// its use gets source "none".
func InsertUsage(tx *sql.Tx, run string, u usage.Usage) error {
	if u.Source == "" {
		u.Source = "none"
	}
	_, err := tx.Exec(`INSERT INTO run_usage(run,input,cache_write,cache_read,output,turns,tools,startup,startup_cost,cost,model,source)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(run) DO UPDATE SET input=excluded.input, cache_write=excluded.cache_write,
		cache_read=excluded.cache_read, output=excluded.output, turns=excluded.turns, tools=excluded.tools, startup=excluded.startup,
		startup_cost=excluded.startup_cost, cost=excluded.cost, model=excluded.model, source=excluded.source`,
		run, u.Input, u.CacheWrite, u.CacheRead, u.Output, u.Turns, u.Tools, u.Startup, u.StartupCost, u.Cost, u.Model, u.Source)
	return err
}

// Usage reads the token use of a run. It returns nil with no error when the run has no record.
func (s *Store) Usage(run string) (*usage.Usage, error) {
	var u usage.Usage
	err := s.DB.QueryRow(`SELECT input,cache_write,cache_read,output,turns,tools,startup,startup_cost,cost,model,source
		FROM run_usage WHERE run=?`, run).Scan(&u.Input, &u.CacheWrite, &u.CacheRead, &u.Output, &u.Turns, &u.Tools,
		&u.Startup, &u.StartupCost, &u.Cost, &u.Model, &u.Source)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// RunsWithoutUsage lists the ended runs that have no usage record, oldest first.
func (s *Store) RunsWithoutUsage() ([]Run, error) {
	rows, err := s.DB.Query(`SELECT ` + runCols + ` FROM runs WHERE status != 'running' AND id NOT IN (SELECT run FROM run_usage) ORDER BY started`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
