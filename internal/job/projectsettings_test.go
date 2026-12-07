package job

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSettings(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProjectSettingsWarnings(t *testing.T) {
	cases := []struct {
		name, file, body string
		want             []string // substrings; empty means no warning
	}{
		{"no settings", "", "", nil},
		{"permissions only", ".claude/settings.json", `{"permissions":{"allow":["Bash(curl:*)"]}}`, nil},
		{"hooks", ".claude/settings.json", `{"hooks":{"SessionStart":[]}}`, []string{".claude/settings.json", "hooks run commands", "outside the guard"}},
		{"local env and helper", ".claude/settings.local.json", `{"env":{"X":"1"},"apiKeyHelper":"x"}`, []string{".claude/settings.local.json", "apiKeyHelper runs a command, env sets"}},
		{"mcp servers", ".claude/settings.json", `{"enableAllProjectMcpServers":true}`, []string{"MCP servers"}},
		{"not json", ".claude/settings.json", `{hooks:`, []string{"not valid JSON"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.file != "" {
				writeSettings(t, dir, c.file, c.body)
			}
			got := strings.Join(ProjectSettingsWarnings(dir), "\n")
			if len(c.want) == 0 && got != "" {
				t.Fatalf("want no warning, got %q", got)
			}
			for _, s := range c.want {
				if !strings.Contains(got, s) {
					t.Errorf("want %q in %q", s, got)
				}
			}
		})
	}
}

func TestUserOnlyNameWarnings(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	writeSettings(t, home, ".claude/skills/mine/SKILL.md", "x")
	writeSettings(t, home, ".claude/skills/shared/SKILL.md", "x")
	writeSettings(t, cwd, ".claude/skills/shared/SKILL.md", "x")
	writeSettings(t, home, ".claude/agents/helper.md", "x")

	got := strings.Join(UserOnlyNameWarnings(home, cwd, []string{"mine"}, nil), "\n")
	if !strings.Contains(got, `policy.skills names "mine", which only ~/.claude provides; runs no longer load it. Copy it to `) {
		t.Errorf("home-only skill: %q", got)
	}
	if got := UserOnlyNameWarnings(home, cwd, []string{"shared"}, nil); len(got) != 0 {
		t.Errorf("skill in the project: %q", got)
	}
	got = strings.Join(UserOnlyNameWarnings(home, cwd, nil, []string{"helper"}), "\n")
	if !strings.Contains(got, `policy.agents names "helper"`) {
		t.Errorf("home-only agent: %q", got)
	}
	if got := UserOnlyNameWarnings(home, cwd, nil, []string{"general-purpose", "Explore"}); len(got) != 0 {
		t.Errorf("built-in agents: %q", got)
	}
	if got := UserOnlyNameWarnings(home, cwd, nil, nil); len(got) != 0 {
		t.Errorf("empty lists: %q", got)
	}
}

func TestWarningsIncludeProjectSettingsForClaudeCodeOnly(t *testing.T) {
	dir := t.TempDir()
	writeSettings(t, dir, ".claude/settings.json", `{"hooks":{}}`)
	j := &Job{Harness: "claude-code", Cwd: dir}
	if !strings.Contains(strings.Join(j.Warnings(), "\n"), "hooks run commands") {
		t.Fatalf("claude-code job: want the settings warning, got %q", j.Warnings())
	}
	j.Harness = "exec"
	if len(j.Warnings()) != 0 {
		t.Fatalf("exec job: want no warning, got %q", j.Warnings())
	}
}
