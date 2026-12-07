package shim

import (
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// A process below the harness (a spike script) that outlives its parent (the wrapper) dies
// at the end-of-run sweep, because the shim tracked it while its parent was alive.
func TestReapKillsAScriptThatOutlivesItsWrapper(t *testing.T) {
	jf, err := os.Create(filepath.Join(t.TempDir(), "journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer jf.Close()
	s := &shim{journal: jf, log: log.New(io.Discard, "", 0), tracked: map[int]protocol.Proc{}}
	// The stand-in for the wrapper starts the stand-in for the script and waits for it.
	cmd := exec.Command("/bin/sh", "-c", "sleep 300 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s.harness = cmd
	waited := make(chan struct{})
	go func() { cmd.Wait(); close(waited) }()
	t.Cleanup(func() { cmd.Process.Kill() })

	pid := 0
	for i := 0; i < 60 && pid == 0; i++ {
		s.refreshTree()
		s.mu.Lock()
		for p := range s.tracked {
			pid = p
		}
		s.mu.Unlock()
		if pid == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("the shim did not track the script")
	}
	// The wrapper dies and the script lives on.
	cmd.Process.Kill()
	<-waited
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the script died with its wrapper: %v", err)
	}
	s.reap()
	for i := 0; i < 100; i++ {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the script survived the sweep")
}

func TestAttachTakesTheTerminal(t *testing.T) {
	env := withTerminal([]string{"PATH=/bin", "TERM=dumb"}, []string{"TERM=xterm-ghostty", "COLORTERM=truecolor", "SECRET=x"})
	got := strings.Join(env, " ")
	if !strings.Contains(got, "TERM=xterm-ghostty") || strings.Contains(got, "TERM=dumb") || !strings.Contains(got, "COLORTERM=truecolor") || strings.Contains(got, "SECRET") {
		t.Fatalf("env = %v", env)
	}
}
