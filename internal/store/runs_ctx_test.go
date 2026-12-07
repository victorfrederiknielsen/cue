package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// A run listing for an API client that gave up stops, so it does not keep the store's one
// connection from the daemon's own work.
func TestRunsContextStopsWhenTheClientGivesUp(t *testing.T) {
	s := open(t)
	for _, id := range []string{"r1", "r2"} {
		tx(t, s, func(tx *sql.Tx) error { return InsertRun(tx, Run{ID: id, Job: "j", Key: "k" + id, Kind: KindRun}) })
	}
	runs, err := s.RunsContext(context.Background(), "", nil, 10)
	if err != nil || len(runs) != 2 {
		t.Fatalf("live listing: %d runs, %v", len(runs), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.RunsContext(ctx, "", nil, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("listing after cancel: err %v, want context.Canceled", err)
	}
	if _, err := s.RunContext(ctx, "r1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("one run after cancel: err %v, want context.Canceled", err)
	}
}

// The indexes that keep a run listing from scanning the gate log exist on a new database.
func TestRunListingIndexes(t *testing.T) {
	s := open(t)
	for _, name := range []string{"gate_checks_item", "gate_checks_job", "items_run", "runs_parent"} {
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, name).Scan(&n)
		if n != 1 {
			t.Errorf("index %s is missing", name)
		}
	}
}
