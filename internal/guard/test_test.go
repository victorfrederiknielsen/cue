package guard

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

const testPrefix = "go test -count=1 -timeout 7m"

func testRule(max int) *job.TestRule {
	return &job.TestRule{Commands: []string{testPrefix}, Timeout: job.Duration(8 * time.Minute), Max: max}
}

// testCtx is a context of a job with policy.test whose working folder is the checkout in
// out/wt of item A.
func (f spikeFixture) testCtx(rule *job.TestRule) *Context {
	wt := filepath.Join(f.a, "out", "wt")
	os.MkdirAll(wt, 0o755)
	c := f.ctx(nil)
	c.Policy.Test = rule
	c.Cwd = wt
	return c
}

// Each allowed form becomes one cue exec --test call, with the Bash call limit of the
// time limit and 15 seconds.
func TestTestAllowRewritesTheCall(t *testing.T) {
	f := newSpikeFixture(t)
	for call, words := range map[string]string{
		testPrefix:            testPrefix,
		testPrefix + " ./...": testPrefix + " ./...",
		testPrefix + " .":     testPrefix + " .",
		testPrefix + " ./internal/guard ./internal/job": testPrefix + " ./internal/guard ./internal/job",
		"go  test  -count=1  -timeout  7m  ./...":       testPrefix + " ./...",
	} {
		d := Decide(bash(call), f.testCtx(testRule(4)))
		if !d.Allow || d.Rule != "test" {
			t.Fatalf("%q: allow=%v rule=%s reason=%s", call, d.Allow, d.Rule, d.Reason)
		}
		want := "/usr/local/bin/cue exec --test 8m0s -- " + words
		if got, _ := d.Rewrite["command"].(string); got != want {
			t.Errorf("%q: rewrite = %q, want %q", call, got, want)
		}
		if ms, _ := d.Rewrite["timeout"].(int); ms != 495000 {
			t.Errorf("%q: Bash timeout = %v, want 495000", call, d.Rewrite["timeout"])
		}
	}
	// The longest time limit gets the time limit and 15 seconds, below the Bash tool maximum.
	long := &job.TestRule{Commands: []string{testPrefix}, Timeout: job.Duration(job.MaxSpikeTimeout), Max: 1}
	if d := Decide(bash(testPrefix+" ./..."), f.testCtx(long)); !d.Allow || d.Rewrite["timeout"] != 585000 {
		t.Errorf("long limit: %+v", d)
	}
	// The model never types cue exec.
	if d := Decide(bash("cue exec --test 8m -- "+testPrefix+" ./..."), f.testCtx(testRule(4))); d.Allow {
		t.Error("allowed cue exec typed by the model")
	}
}

// The count of test calls reads the pid files, so a new Context (a restart) keeps it.
func TestTestCountSurvivesANewContext(t *testing.T) {
	f := newSpikeFixture(t)
	if d := Decide(bash(testPrefix+" ./..."), f.testCtx(testRule(1))); !d.Allow {
		t.Fatalf("first call denied: %s", d.Reason)
	}
	os.MkdirAll(filepath.Join(f.a, "out", "tests", "1"), 0o755)
	os.WriteFile(filepath.Join(f.a, "out", "tests", "1", "pid"), []byte("1 1\n"), 0o600)
	if d := Decide(bash(testPrefix+" ./..."), f.testCtx(testRule(1))); d.Allow {
		t.Error("a new context forgot the started test call")
	}
	// A folder without a pid file has not started.
	os.MkdirAll(filepath.Join(f.a, "out", "tests", "2"), 0o755)
	if d := Decide(bash(testPrefix+" ./..."), f.testCtx(testRule(2))); !d.Allow {
		t.Errorf("a folder with no pid file counted: %s", d.Reason)
	}
}

func TestTestItemOfAWorkingFolder(t *testing.T) {
	for cwd, want := range map[string]string{
		"/s/items/job/i_a-1/out/wt":             "/s/items/job/i_a-1",
		"/s/items/job/i_a-1/out":                "/s/items/job/i_a-1",
		"/s/items/job/i_a-1/out/wt/out/x":       "/s/items/job/i_a-1",
		"/s/items/job/i_a-1/out/tests/1/out/wt": "/s/items/job/i_a-1",
		"/s/items/job/i_a-1":                    "",
		"/out":                                  "",
		"/":                                     "",
	} {
		if got := TestItem(cwd); got != want {
			t.Errorf("TestItem(%q) = %q, want %q", cwd, got, want)
		}
	}
}
