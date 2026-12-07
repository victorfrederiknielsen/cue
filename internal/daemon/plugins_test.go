package daemon

import (
	"slices"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestWithPluginReads(t *testing.T) {
	j := &job.Job{Name: "j", Policy: job.Policy{Read: []string{"~/x/**"}}}
	if got := withPluginReads(j, nil); got != j {
		t.Error("withPluginReads without plugins returned a copy")
	}
	got := withPluginReads(j, []job.Plugin{{Key: "dev@m", Path: "/p/dev/1.0.24"}})
	if !slices.Equal(got.Policy.Read, []string{"~/x/**", "/p/dev/1.0.24/**"}) {
		t.Errorf("read = %v", got.Policy.Read)
	}
	if len(j.Policy.Read) != 1 {
		t.Errorf("withPluginReads changed the job: %v", j.Policy.Read)
	}
}

func TestRunVersion(t *testing.T) {
	ps := []job.Plugin{{Key: "dev@m", Version: "1.0.22", Pinned: true}}
	if got := runVersion("2.1.323 (Claude Code)", ps); got != "2.1.323 (Claude Code) · dev@m 1.0.22 (pinned)" {
		t.Errorf("runVersion = %q", got)
	}
	if got := runVersion("", ps); got != "dev@m 1.0.22 (pinned)" {
		t.Errorf("runVersion without a harness version = %q", got)
	}
}
