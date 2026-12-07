package daemon

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

func TestOpenLogWritesToStderrWithoutTime(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	lg, err := openLog()
	os.Stderr = old
	if err != nil {
		t.Fatal(err)
	}
	lg.Printf("%shello", AlertPrefix())
	w.Close()
	b, _ := io.ReadAll(r)
	if string(b) != "<4>hello\n" {
		t.Fatalf("stderr = %q", b)
	}
	if ents, _ := os.ReadDir(paths.Root()); len(ents) != 0 {
		t.Fatalf("openLog created %d entries in %s", len(ents), paths.Root())
	}
	if !strings.HasPrefix(AlertPrefix(), "<4>") || LogTarget() != "stderr" {
		t.Fatalf("AlertPrefix %q, LogTarget %q", AlertPrefix(), LogTarget())
	}
}
