package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// A job file whose header names a changed source gets the condition stale. The job stays
// loaded. The check runs when only the source changes, and a matching hash clears it.
func TestStaleHeaderSetsAndClearsTheCondition(t *testing.T) {
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_HOME", t.TempDir())
	if err := os.MkdirAll(paths.JobsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(paths.JobsDir(), "x.job.ts")
	os.WriteFile(src, []byte("export default {};\n"), 0o644)
	sum, _ := job.HashFile(src)
	body := job.Header([]job.Source{{Path: "x.job.ts", Sum: sum}}) +
		`{ "version": 1, "skill": "x", "trigger": { "every": "3m" }, "policy": { "commands": ["ls"] } }` + "\n"
	os.WriteFile(filepath.Join(paths.JobsDir(), "x.yaml"), []byte(body), 0o644)

	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20})
	stale := func() string {
		js, err := d.Store.Job("x")
		if err != nil {
			t.Fatal(err)
		}
		return js.Conditions["stale"]
	}

	d.reloadJobs()
	if _, ok := d.Job("x"); !ok || stale() != "" {
		t.Fatalf("fresh: loaded %v, stale %q", ok, stale())
	}

	// Only the source changes; the job file keeps its modification time.
	os.WriteFile(src, []byte("export default { a: 1 };\n"), 0o644)
	d.reloadJobs()
	if _, ok := d.Job("x"); !ok {
		t.Fatal("a stale job left the daemon")
	}
	if got := stale(); got != "x.job.ts changed; run cue job render" {
		t.Fatalf("stale = %q", got)
	}

	// The source returns to the hashed content: the condition goes.
	os.WriteFile(src, []byte("export default {};\n"), 0o644)
	d.reloadJobs()
	if got := stale(); got != "" {
		t.Fatalf("stale after the fix = %q", got)
	}

	// A job file that a person wrote has no header and never gets the condition.
	os.WriteFile(filepath.Join(paths.JobsDir(), "x.yaml"), []byte(strings.TrimPrefix(body, job.Header([]job.Source{{Path: "x.job.ts", Sum: sum}}))), 0o644)
	os.WriteFile(src, []byte("changed\n"), 0o644)
	d.reloadJobs()
	if got := stale(); got != "" {
		t.Fatalf("a hand-written job file is stale: %q", got)
	}
}
