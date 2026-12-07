package daemon

import (
	"os"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

func TestOpenLogOpensDaemonLog(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	lg, err := openLog()
	if err != nil {
		t.Fatal(err)
	}
	lg.Printf("hello")
	info, err := os.Stat(paths.DaemonLog())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("daemon.log mode = %v", info.Mode().Perm())
	}
	if AlertPrefix() != "" || LogTarget() != paths.DaemonLog() {
		t.Fatalf("AlertPrefix %q, LogTarget %q", AlertPrefix(), LogTarget())
	}
}
