package protocol

import (
	"path/filepath"
	"testing"
)

// The spec keeps the retry limits of the job, and a spec file from before they existed still
// decodes with zero values.
func TestSpecLimitsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.json")
	in := Spec{Version: 1, RunID: "r1", Job: "x", MaxAttempts: 2, MaxRequeues: 5, Unreported: "ready"}
	if err := WriteJSON(path, in, 0o600); err != nil {
		t.Fatal(err)
	}
	var out Spec
	if err := ReadJSON(path, &out); err != nil {
		t.Fatal(err)
	}
	if out.MaxAttempts != 2 || out.MaxRequeues != 5 || out.Unreported != "ready" {
		t.Errorf("limits = %d, %d, %q", out.MaxAttempts, out.MaxRequeues, out.Unreported)
	}

	if err := WriteJSON(path, Spec{Version: 1, RunID: "r1", Job: "x"}, 0o600); err != nil {
		t.Fatal(err)
	}
	var old Spec
	if err := ReadJSON(path, &old); err != nil {
		t.Fatal(err)
	}
	if old.MaxAttempts != 0 || old.MaxRequeues != 0 || old.Unreported != "" {
		t.Errorf("an old spec has limits: %+v", old)
	}
}
