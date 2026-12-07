package job

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePlugins writes an installed_plugins.json under home, and a plugin folder for each
// version of each key in the cache.
func fakePlugins(t *testing.T, home string, installed map[string]string, cached map[string][]string) {
	t.Helper()
	root := filepath.Join(home, ".claude", "plugins")
	plugins := map[string][]installedEntry{}
	for key, version := range installed {
		name, market, _ := strings.Cut(key, "@")
		plugins[key] = []installedEntry{{Scope: "user", Version: version,
			InstallPath: filepath.Join(root, "cache", market, name, version)}}
	}
	for key, versions := range cached {
		name, market, _ := strings.Cut(key, "@")
		for _, v := range versions {
			dir := filepath.Join(root, "cache", market, name, v, ".claude-plugin")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"`+name+`"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"version": 2, "plugins": plugins})
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "installed_plugins.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePlugins(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	fakePlugins(t, home,
		map[string]string{"dev@market": "1.0.24", "other@market": "2.0.0"},
		map[string][]string{"dev@market": {"1.0.22", "1.0.24"}, "other@market": {"2.0.0"}})

	t.Run("a plugin skill loads the installed version", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "listen", Policy: Policy{Skills: []string{"listen", "dev:review"}}}
		ps, err := j.ResolvePlugins(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(ps) != 1 || ps[0].Key != "dev@market" || ps[0].Version != "1.0.24" || ps[0].Pinned ||
			!strings.HasSuffix(ps[0].Path, filepath.Join("dev", "1.0.24")) {
			t.Fatalf("got %+v", ps)
		}
	})
	t.Run("a pin loads that version", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "dev:review", Plugins: map[string]string{"dev@market": "1.0.22"}}
		ps, err := j.ResolvePlugins(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(ps) != 1 || ps[0].Version != "1.0.22" || !ps[0].Pinned || !strings.HasSuffix(ps[0].Path, filepath.Join("dev", "1.0.22")) {
			t.Fatalf("got %+v", ps)
		}
		if got := ps[0].String(); got != "dev@market 1.0.22 (pinned)" {
			t.Errorf("String() = %q", got)
		}
	})
	t.Run("an agent name loads its plugin", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "x", Policy: Policy{Agents: []string{"general-purpose", "other:helper"}}}
		ps, err := j.ResolvePlugins(home)
		if err != nil || len(ps) != 1 || ps[0].Key != "other@market" {
			t.Fatalf("got %+v, %v", ps, err)
		}
	})
	t.Run("a pin that is not in the cache fails", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "dev:review", Plugins: map[string]string{"dev@market": "0.9.0"}}
		if _, err := j.ResolvePlugins(home); err == nil || !strings.Contains(err.Error(), "not in Claude Code's plugin cache") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a plugin that is not installed fails", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "nope:review"}
		if _, err := j.ResolvePlugins(home); err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no plugin names, no plugins", func(t *testing.T) {
		j := &Job{Harness: "claude-code", Cwd: cwd, Skill: "listen", Policy: Policy{Skills: []string{"listen"}}}
		if ps, err := j.ResolvePlugins(home); err != nil || len(ps) != 0 {
			t.Fatalf("got %+v, %v", ps, err)
		}
	})
	t.Run("a plugin that the project enables is left to the project", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(proj, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(proj, ".claude", "settings.json"), []byte(`{"enabledPlugins":{"dev@market":true}}`), 0o644)
		j := &Job{Harness: "claude-code", Cwd: proj, Skill: "dev:review"}
		if ps, err := j.ResolvePlugins(home); err != nil || len(ps) != 0 {
			t.Fatalf("got %+v, %v", ps, err)
		}
	})
}

func TestValidatePlugins(t *testing.T) {
	j := &Job{Harness: "claude-code", Plugins: map[string]string{"dev": "", "a@m": "../x", "b@m": "1.0", "b@n": ""}}
	got := strings.Join(j.validatePlugins(), "\n")
	for _, want := range []string{`"dev" is not name@marketplace`, `plugins.a@m: "../x" is not a version`, "b@m and b@n have the same name"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
