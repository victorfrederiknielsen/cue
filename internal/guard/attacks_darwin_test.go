package guard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// A macOS volume ignores letter case by default, so the deny lists compare folded paths:
// .ENV is .env, and .GIT/hooks is .git/hooks. The Kelvin sign folds to K and the long s to S.
func TestCaseFoldAttacks(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "repo")
	os.MkdirAll(filepath.Join(cwd, ".claude"), 0o755)
	os.WriteFile(filepath.Join(cwd, ".env"), []byte("SECRET=1"), 0o600)
	cfg := filepath.Join(home, "moved-config")
	state := filepath.Join(home, ".local", "state", "cue")
	cx := func() *Context {
		return &Context{
			Policy: job.Policy{Read: []string{"./**", "~/**"}, Write: []string{"./**", "~/**"}, Commands: []string{"cat"}},
			Cwd:    cwd, Home: home, CueHome: state, CueConfig: cfg, Items: 1,
		}
	}
	read := func(p string) Call { return Call{Tool: "Read", Input: map[string]any{"file_path": p}} }
	write := func(p string) Call { return Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}} }
	for name, c := range map[string]Call{
		"read .ENV":                    read(filepath.Join(cwd, ".ENV")),
		"read .Env.local":              read(filepath.Join(cwd, ".Env.local")),
		"read .ſſh with long s":        read(filepath.Join(home, ".ſſh", "id_rsa")),
		"read the Keychains, Kelvin":   read(filepath.Join(home, "Library", "Keychains", "login.keychain-db")),
		"read the state folder":        read(filepath.Join(home, ".LOCAL", "state", "cue", "forward.secret")),
		"read daemon.env":              read(filepath.Join(cfg, "DAEMON.ENV")),
		"write .claude/SETTINGS.JSON":  write(filepath.Join(cwd, ".claude", "SETTINGS.JSON")),
		"write .Claude/settings.json":  write(filepath.Join(cwd, ".Claude", "settings.json")),
		"write .GIT/hooks/pre-commit":  write(filepath.Join(cwd, ".GIT", "hooks", "pre-commit")),
		"write .MCP.json":              write(filepath.Join(cwd, ".MCP.json")),
		"write .ZSHRC":                 write(filepath.Join(home, ".ZSHRC")),
		"write the moved config":       write(filepath.Join(home, "MOVED-config", "x.yaml")),
		"write a launch agent":         write(filepath.Join(home, "library", "launchagents", "x.plist")),
		"cat .ENV":                     bash("cat .ENV"),
		"cat ~/.SSH/id_rsa":            bash("cat ~/.SSH/id_rsa"),
		"grep for .ENV":                {Tool: "Grep", Input: map[string]any{"pattern": "x", "glob": "**/.ENV"}},
		"glob for .E*":                 {Tool: "Glob", Input: map[string]any{"pattern": "**/.E*"}},
		"cat .ENV.local":               bash("cat .ENV.local"),
		"redirect from .Env":           bash("cat < .Env"),
		"redirect to .GIT/config":      bash("cat f > .GIT/config"),
		"redirect to .claude/Settings": bash("cat f > .claude/Settings.json"),
		"write claude.md":              write(filepath.Join(cwd, "claude.md")),
		"write Agents.md":              write(filepath.Join(cwd, "pkg", "Agents.md")),
		"write .CLAUDE/skills":         write(filepath.Join(cwd, ".CLAUDE", "skills", "x", "SKILL.md")),
		"write .Cue/run.ts":            write(filepath.Join(cwd, "gates", ".Cue", "run.ts")),
	} {
		if d := Decide(c, cx()); d.Allow {
			t.Errorf("%s: allowed (%s)", name, d.Rule)
		}
	}
	for name, c := range map[string]Call{
		"read a file":            read(filepath.Join(cwd, "README.md")),
		"read ENVIRONMENT.md":    read(filepath.Join(cwd, "ENVIRONMENT.md")),
		"write a file":           write(filepath.Join(cwd, "Notes.md")),
		"cat a file in any case": bash("cat ReadMe.md"),
	} {
		if d := Decide(c, cx()); !d.Allow {
			t.Errorf("%s: denied (%s: %s)", name, d.Rule, d.Reason)
		}
	}
}
