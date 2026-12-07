package store

import (
	"path/filepath"
	"testing"
)

// CountChecks counts a job's checks by trigger kind and start time. It skips dry rows,
// hook rows, other jobs, and other kinds.
func TestCountChecks(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	add := func(c GateCheck) {
		t.Helper()
		if err := s.LogCheck(c); err != nil {
			t.Fatal(err)
		}
	}
	add(GateCheck{Job: "a", Result: "quiet", Trigger: "webhook", StartedAt: 1000})
	add(GateCheck{Job: "a", Result: "items", Trigger: "webhook", StartedAt: 2000})
	add(GateCheck{Job: "a", Result: "quiet", Trigger: "webhook", StartedAt: 3000})
	add(GateCheck{Job: "a", Result: "quiet", Trigger: "webhook", StartedAt: 3500, Dry: true})
	add(GateCheck{Job: "a", Result: "sent", Trigger: "webhook", StartedAt: 3600, Hook: "progress"})
	add(GateCheck{Job: "a", Result: "quiet", Trigger: "interval", StartedAt: 3000})
	add(GateCheck{Job: "b", Result: "quiet", Trigger: "webhook", StartedAt: 3000})
	for _, c := range []struct {
		job, trigger string
		since        int64
		want         int
	}{
		{"a", "webhook", 0, 3},
		{"a", "webhook", 2000, 2},
		{"a", "webhook", 3000, 1},
		{"a", "webhook", 3001, 0},
		{"a", "interval", 0, 1},
		{"a", "resync", 0, 0},
		{"b", "webhook", 0, 1},
		{"c", "webhook", 0, 0},
	} {
		if got := s.CountChecks(c.job, c.trigger, c.since); got != c.want {
			t.Errorf("CountChecks(%q, %q, %d) = %d, want %d", c.job, c.trigger, c.since, got, c.want)
		}
	}
}
