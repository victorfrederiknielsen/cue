package guard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// On Linux the shared /tmp is open to other users, so a run writes there only through
// its own <run dir>/tmp. A redirect to /tmp/x is refused even when TMPDIR is unset, and
// when /tmp/x is a link to a file that the run must not change.
func TestSharedTempIsNotWritable(t *testing.T) {
	t.Setenv("TMPDIR", "")
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cue := filepath.Join(root, "cue")
	run := filepath.Join(cue, "runs", "r1")
	cwd := filepath.Join(root, "work")
	for _, d := range []string{home, filepath.Join(run, "tmp"), cwd} {
		os.MkdirAll(d, 0o755)
	}
	bashrc := filepath.Join(home, ".bashrc")
	os.WriteFile(bashrc, []byte("x"), 0o600)
	link := filepath.Join(os.TempDir(), "cue-guard-link-test")
	os.Remove(link)
	if err := os.Symlink(bashrc, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
	cx := func() *Context {
		return &Context{
			Policy: job.Policy{Read: []string{"./**"}, Write: []string{"./out/**"}, Commands: []string{"ls"}},
			Cwd:    cwd, Home: home, RunDir: run, CueHome: cue, Items: 1, NewGrantID: func() string { return "g1" },
		}
	}
	for _, cmd := range []string{"ls > /tmp/x", "ls > " + link} {
		if d := Decide(bash(cmd), cx()); d.Allow {
			t.Errorf("allowed %q", cmd)
		}
	}
	for _, p := range []string{"/tmp/x", link} {
		if d := Decide(Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}}, cx()); d.Allow {
			t.Errorf("Write to %s was allowed", p)
		}
	}
	if d := Decide(bash("ls > "+filepath.Join(run, "tmp", "x")), cx()); !d.Allow {
		t.Errorf("a redirect into <run dir>/tmp was denied: %s", d.Reason)
	}
}
