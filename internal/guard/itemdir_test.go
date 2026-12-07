package guard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// A run of a protocol 2 gate reads its item folders and writes only their out folders.
// The policy here allows reads and writes everywhere under the test folder, so each
// refusal comes from the item folder rules, not from the policy.
func TestItemFolders(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cue := filepath.Join(root, "cue")
	a := filepath.Join(cue, "items", "job", "i_a-1")
	b := filepath.Join(cue, "items", "job", "i_b-1")
	run := filepath.Join(cue, "runs", "r1")
	for _, d := range []string{filepath.Join(home, ".ssh"), filepath.Join(a, "out"), filepath.Join(a, "wt"), filepath.Join(b, "out"), run,
		filepath.Join(root, "elsewhere")} {
		os.MkdirAll(d, 0o755)
	}
	write := func(p, s string) { os.WriteFile(p, []byte(s), 0o600) }
	write(filepath.Join(home, ".ssh", "id_ed25519"), "KEY")
	write(filepath.Join(a, "prepared.json"), "{}")
	write(filepath.Join(a, "diff.patch"), "diff")
	write(filepath.Join(b, "x"), "other item")
	write(filepath.Join(run, "input.json"), "{}")
	write(filepath.Join(cue, "cue.db"), "")
	write(filepath.Join(a, "wt", ".env"), "SECRET=1")
	os.Symlink(filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(a, "wt", "k"))
	os.Symlink(filepath.Join(b, "x"), filepath.Join(a, "wt", "s"))
	os.Link(filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(a, "out", "h"))
	// A second item whose out folder the run replaced with a link to the run folder.
	c := filepath.Join(cue, "items", "job", "i_c-1")
	os.MkdirAll(c, 0o755)
	os.Symlink(run, filepath.Join(c, "out"))

	cx := func() *Context {
		return &Context{
			Policy: job.Policy{Read: []string{root + "/**"}, Write: []string{root + "/**"}, Commands: []string{"cat", "ls"}},
			Cwd:    filepath.Join(root, "elsewhere"), Home: home, RunDir: run, CueHome: cue, ItemDirs: []string{a, c},
			Items: 1, NewGrantID: func() string { return "g1" },
		}
	}
	read := func(p string) Call { return Call{Tool: "Read", Input: map[string]any{"file_path": p}} }
	wr := func(p string) Call { return Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}} }
	glob := func(path, pat string) Call {
		return Call{Tool: "Glob", Input: map[string]any{"path": path, "pattern": pat}}
	}
	bash := func(cmd string) Call { return Call{Tool: "Bash", Input: map[string]any{"command": cmd}} }

	for _, c := range []struct {
		name  string
		call  Call
		allow bool
	}{
		{"read this item's file", read(filepath.Join(a, "prepared.json")), true},
		{"glob this item", glob(a, "*.patch"), true},
		{"write this item's out", wr(filepath.Join(a, "out", "review.md")), true},
		{"read the run folder", read(filepath.Join(run, "input.json")), true},
		{"bash reads this item", bash("cat " + filepath.Join(a, "diff.patch")), true},

		{"read a sibling item", read(filepath.Join(b, "x")), false},
		{"read a sibling through ..", read(filepath.Join(a, "..", "i_b-1", "x")), false},
		{"list the items folder", read(filepath.Join(cue, "items", "job")), false},
		{"read the database", read(filepath.Join(cue, "cue.db")), false},
		{"write outside out", wr(filepath.Join(a, "wt", "x")), false},
		{"write the item folder", wr(filepath.Join(a, "prepared.json")), false},
		{"plant a .git file in out", wr(filepath.Join(a, "out", ".git")), false},
		{"plant git config in out", wr(filepath.Join(a, "out", "sub", ".git", "config")), false},
		{"read a link to a key", read(filepath.Join(a, "wt", "k")), false},
		{"read a link to a sibling", read(filepath.Join(a, "wt", "s")), false},
		{"bash reads a link to a key", bash("cat " + filepath.Join(a, "wt", "k")), false},
		{"read a hard link in out", read(filepath.Join(a, "out", "h")), false},
		{"read .env in a worktree", read(filepath.Join(a, "wt", ".env")), false},
		{"write through an out folder that is a link", wr(filepath.Join(c, "out", "x")), false},
		{"glob leaves the item with ..", glob(a, "../*/x"), false},
		{"glob with an absolute pattern", glob(a, "/etc/*"), false},
		{"glob with a home pattern", glob(a, "~/.ssh/*"), false},
		{"write the run folder", wr(filepath.Join(run, "input.json")), false},
	} {
		d := Decide(c.call, cx())
		if d.Allow != c.allow {
			t.Errorf("%s: allow=%v (%s: %s), want %v", c.name, d.Allow, d.Rule, d.Reason, c.allow)
		}
	}
}

// Without CueHome, as for a protocol 1 job, the guard keeps its old rules.
func TestNoCueHomeKeepsTheOldRules(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o600)
	d := Decide(Call{Tool: "Read", Input: map[string]any{"file_path": filepath.Join(root, "f")}},
		&Context{Policy: job.Policy{Read: []string{root + "/**"}}, Cwd: root, Home: root, Items: 1})
	if !d.Allow {
		t.Fatalf("denied: %s", d.Reason)
	}
}
