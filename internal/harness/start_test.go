package harness

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// A start failure of the job's own cwd or command has class job, which holds only that job.
// A missing harness binary, or a start failure of the shim itself, has class harness.
func TestClassifyStartFailures(t *testing.T) {
	cases := []struct {
		name      string
		h         Harness
		reason    string
		stderr    string
		class     string
		reasonHas string
	}{
		{"exec cwd", Exec{}, protocol.ExitCwd, "start: cwd /gone does not exist", "job", "the job did not start: cwd /gone does not exist"},
		{"exec command", Exec{}, protocol.ExitCommand, "start: command /nonexistent/bin: no such file or directory", "job", "the job did not start: command /nonexistent/bin"},
		{"exec shim", Exec{}, protocol.ExitStart, "start: open events: permission denied", "harness", "the harness did not start: open events"},
		{"claude cwd", ClaudeCode{}, protocol.ExitCwd, "start: cwd /gone does not exist", "job", "the job did not start: cwd /gone"},
		{"claude binary", ClaudeCode{}, protocol.ExitCommand, `start: exec: "claude": executable file not found in $PATH`, "harness", "the harness did not start: exec: \"claude\""},
		{"claude shim", ClaudeCode{}, protocol.ExitStart, "start: empty command", "harness", "the harness did not start: empty command"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := c.h.Classify(protocol.Entry{Type: protocol.EExit, Status: -1, Reason: c.reason, Stderr: c.stderr}, nil)
			if o.Status != "canceled" || o.Class != c.class || !strings.Contains(o.Reason, c.reasonHas) {
				t.Errorf("outcome = %+v, want canceled, class %s, reason with %q", o, c.class, c.reasonHas)
			}
			if strings.Contains(o.Reason, "start: start") || strings.Contains(o.Reason, ": start: ") {
				t.Errorf("reason %q repeats the shim's prefix", o.Reason)
			}
		})
	}
}
