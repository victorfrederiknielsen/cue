package harness

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// On macOS the sandbox keeps the path list of Unix sockets, and a run has no temp folder
// of its own: the system gives each user a private one.
func TestDarwinKeepsTheSocketListAndTheSystemTemp(t *testing.T) {
	sb := sandboxOf(t, job.Policy{})
	network := sb["network"].(map[string]any)
	if got := network["allowUnixSockets"].([]string); !slices.Equal(got, []string{protocol.ReportSock("/tmp/cue-run")}) {
		t.Errorf("allowUnixSockets = %v", got)
	}
	if _, ok := network["allowAllUnixSockets"]; ok {
		t.Errorf("network = %v", network)
	}
	write := sb["filesystem"].(map[string]any)["allowWrite"].([]string)
	if slices.Contains(write, filepath.Join("/tmp/cue-run", "tmp")) {
		t.Errorf("allowWrite = %v", write)
	}
}

func TestDarwinRunEnvKeepsTMPDIR(t *testing.T) {
	env := RunEnv(Request{Job: &job.Job{Name: "j"}, RunID: "r", RunDir: t.TempDir(), BaseEnv: []string{"PATH=/bin", "TMPDIR=/var/folders/x/T/"}})
	if !slices.Contains(env, "TMPDIR=/var/folders/x/T/") {
		t.Errorf("env = %v", env)
	}
}
