package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// A lookup of an unknown job, run, or item says "no <kind> <id>", and keeps sql.ErrNoRows
// for the callers that test for it.
func TestLookupsOfUnknownRefs(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, errJob := s.Job("nope")
	_, errRun := s.Run("nope")
	_, errItem := s.Item("nope")
	for want, err := range map[string]error{"no job nope": errJob, "no run nope": errRun, "no item nope": errItem} {
		if err == nil || err.Error() != want || !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("err = %v, want %q that wraps sql.ErrNoRows", err, want)
		}
	}
	if err := s.RetryItem("nope", false); err == nil || err.Error() != "no item nope" {
		t.Errorf("RetryItem: %v", err)
	}
	if err := s.DismissItem("nope"); err == nil || err.Error() != "no item nope" {
		t.Errorf("DismissItem: %v", err)
	}
}

func TestCheckStatuses(t *testing.T) {
	if err := CheckStatuses("item", []string{"ready", "done"}, ItemStatuses); err != nil {
		t.Fatal(err)
	}
	err := CheckStatuses("run", []string{"done", "bogus"}, RunStatuses)
	if err == nil || err.Error() != `unknown run status "bogus": use running, done, failed, canceled` {
		t.Fatalf("err = %v", err)
	}
}
