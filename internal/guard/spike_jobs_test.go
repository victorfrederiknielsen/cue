package guard

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// ctxOf is the fixture's context with the policy of a real job file, and its spike rule.
func (f spikeFixture) ctxOf(j *job.Job) *Context {
	c := f.ctx(j.Policy.Spike)
	c.Policy = j.Policy
	return c
}

func loadDevCue(t *testing.T, file string) *job.Job {
	t.Helper()
	j, err := job.LoadNamed(filepath.Join("..", "..", "contrib", "dev-cue"), strings.TrimSuffix(file, ".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// Only council-engineering, council-ux, and build may run a spike (docs/specs/cue-13.2.md, and
// docs/specs/cue-21.md and cue-21.2.md for council-ux and build). The PRD council refuses the
// spike path. Each of the three others refuses everything but the path of one script, and
// refuses a spike past its max.
func TestDevCueSpikeJobs(t *testing.T) {
	good := "out/spikes/1/run.sh"

	prd := loadDevCue(t, "council-prd.yaml")
	if prd.Policy.Spike != nil {
		t.Fatal("council-prd has policy.spike")
	}
	pf := newSpikeFixture(t)
	for _, cmd := range []string{good, filepath.Join(pf.a, "out", "spikes", "1", "run.sh")} {
		if d := Decide(bash(cmd), pf.ctxOf(prd)); d.Allow {
			t.Errorf("council-prd allowed %q", cmd)
		}
	}

	for _, c := range []struct {
		file string
		max  int
	}{{"council-engineering.yaml", 3}, {"council-ux.yaml", 6}, {"build.yaml", 1}} {
		f := newSpikeFixture(t)
		j := loadDevCue(t, c.file)
		if j.Policy.Spike == nil || j.Policy.Spike.Max != c.max {
			t.Fatalf("%s policy.spike = %+v, want max %d", c.file, j.Policy.Spike, c.max)
		}
		if d := Decide(bash(good), f.ctxOf(j)); !d.Allow || d.Rule != "spike" {
			t.Fatalf("%s denied the spike path: %s: %s", c.file, d.Rule, d.Reason)
		}
		denied := []string{
			"sh out/spikes/1/run.sh", `bash -c "echo hi"`, "env sh", "python out/x.py",
			good + " arg", good + "; ls", "out/run.sh", "out/spikes/../run.sh", "out/spikes/1/../../run.sh",
			"out/spikes/1/other.sh",
			// What a build run may not run: tests, the program, the shot renderer, a shell, another renderer.
			"go test -run TestShots ./internal/tui", "go test -run '^TestShots$' -count=1 ./internal/tui",
			"go run ./cmd/cue", "cue shot --in x --out y", "out/wt/cue shot --probe",
			"sh out/spikes/1/run.sh", "out/spikes/1/run.sh/../../x.sh", "out/wt/run.sh",
			"freeze out.png", "vhs demo.tape", "chromium --headless",
			// cue report is every run's own reporting and stays allowed; the spike path changes it not.
			f.outside + "/x.sh", "go run .", "go test ./...", "cue report probe; " + good, "claude -p x",
		}
		for _, cmd := range denied {
			if d := Decide(bash(cmd), f.ctxOf(j)); d.Allow {
				t.Errorf("%s allowed %q (%s)", c.file, cmd, d.Rule)
			}
		}
		// A script that is a link to a file outside out/spikes is refused (spike 2 is a link).
		if d := Decide(bash("out/spikes/2/run.sh"), f.ctxOf(j)); d.Allow {
			t.Errorf("%s allowed a script that is a link", c.file)
		}
		// A spike past max is refused: max spikes have started.
		for n := 4; n < 4+c.max; n++ {
			dir := filepath.Join(f.a, "out", "spikes", strconv.Itoa(n))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "pid"), []byte("1 1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if d := Decide(bash(good), f.ctxOf(j)); d.Allow {
			t.Errorf("%s allowed spike %d, past its max of %d", c.file, c.max+1, c.max)
		}
	}
}
