package guard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// A write inside <run dir>/tmp is allowed after the same checks as an item out folder:
// canonical path, hard links, and both always-denied lists.
func TestRunTempFolder(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cue := filepath.Join(root, "cue")
	run := filepath.Join(cue, "runs", "r1")
	tmp := filepath.Join(run, "tmp")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, d := range []string{filepath.Join(home, ".ssh"), tmp, filepath.Join(tmp, "x"), elsewhere} {
		os.MkdirAll(d, 0o755)
	}
	secret := filepath.Join(home, ".bashrc")
	os.WriteFile(secret, []byte("x"), 0o600)
	os.Symlink(secret, filepath.Join(tmp, "link"))
	os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(tmp, "dirlink"))
	os.Link(secret, filepath.Join(tmp, "hard"))
	cx := func() *Context {
		return &Context{
			Policy: job.Policy{Read: []string{"./**"}, Write: []string{"./out/**"}, Commands: []string{"ls"}},
			Cwd:    elsewhere, Home: home, RunDir: run, CueHome: cue, Items: 1, NewGrantID: func() string { return "g1" },
		}
	}
	write := func(p string) Call { return Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}} }
	for _, c := range []struct {
		name string
		call Call
	}{
		{"a link in the folder to a file outside", write(filepath.Join(tmp, "link"))},
		{"a link to a folder outside", write(filepath.Join(tmp, "dirlink", "y"))},
		{"a second hard link", write(filepath.Join(tmp, "hard"))},
		{".gitconfig in the folder", write(filepath.Join(tmp, "x", ".gitconfig"))},
		{"a git hook in the folder", write(filepath.Join(tmp, "x", ".git", "hooks", "pre-commit"))},
		{".claude settings in the folder", write(filepath.Join(tmp, "x", ".claude", "settings.json"))},
		{"the run folder outside tmp", write(filepath.Join(run, "settings.json"))},
		{"a sibling of tmp", write(filepath.Join(run, "tmp2", "x"))},
		{"a redirect outside tmp", bash("ls > " + filepath.Join(run, "settings.json"))},
	} {
		if d := Decide(c.call, cx()); d.Allow {
			t.Errorf("%s: allowed", c.name)
		}
	}
	for _, c := range []struct {
		name string
		call Call
	}{
		{"a new file in the folder", write(filepath.Join(tmp, "x"+"-new"))},
		{"a file in a folder inside", write(filepath.Join(tmp, "x", "y.txt"))},
		{"a redirect into the folder", bash("ls > " + filepath.Join(tmp, "out.txt"))},
	} {
		if d := Decide(c.call, cx()); !d.Allow {
			t.Errorf("%s: denied (%s: %s)", c.name, d.Rule, d.Reason)
		}
	}
}
