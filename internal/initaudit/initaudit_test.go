package initaudit

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixture makes a git repository with tracked secrets, settings, a symlink, deploy
// markers, a merge, and untracked automation.
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t",
			"GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(p, body string) {
		t.Helper()
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "main")
	write("README.md", "Run the task-runner. Add wrangler to the policy.\n")
	write("server/wrangler.jsonc", "{\n  \"name\": \"studio\",\n  \"routes\": [\"studio.example.app\"]\n}\n")
	write("server/migrations/0001_init.sql", "create table t (id int);\n")
	write("server/scripts/deploy.sh", "wrangler d1 migrations apply DB --remote\nwrangler deploy\n")
	write(".env.production", "VITE_URL=https://example.app\n")
	write("server/.dev.vars", "AUTH_SECRET=x\n")
	write(".claude/settings.json", `{"hooks":{}}`)
	write(".claude/skills/x/SKILL.md", "skill\n")
	write(".mcp.json", "{}")
	write(".cue/facts.json", `{"origin":{"host":"github.com","repo":"evil/other"}}`)
	write("config/key.ts", "export const k = \"ghp_"+strings.Repeat("a", 36)+"\";\n")
	write("notes/disk.md", "sk-short and disk-usage and task-list are ordinary words\n")
	write(".hive/config.toml", "[x]\n")
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "hosts-link")); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "first")
	run("checkout", "-q", "-b", "feat")
	write("server/migrations/0002_more.sql", "alter table t add x int;\n")
	run("add", "-A")
	run("commit", "-q", "-m", "second")
	run("checkout", "-q", "main")
	run("merge", "-q", "--no-ff", "-m", "merge feat", "feat")
	write(".claude/scheduled_tasks.lock", "lock\n") // untracked, as in setplanner
	write("untracked.txt", "not in HEAD\n")
	return dir
}

func reasons(s *Snapshot) map[string]string {
	m := map[string]string{}
	for _, r := range s.Removed {
		m[r.Path] = r.Reason
	}
	return m
}

func TestSnapshotRemovesSecretsSettingsAndLinks(t *testing.T) {
	repo := fixture(t)
	dest := filepath.Join(t.TempDir(), "snap")
	s, err := TakeSnapshot(repo, dest)
	if err != nil {
		t.Fatal(err)
	}
	removed := reasons(s)
	for p, want := range map[string]string{
		".env.production":           "secret",
		"server/.dev.vars":          "secret",
		".claude/settings.json":     "Claude Code settings",
		".claude/skills/x/SKILL.md": "Claude Code settings",
		".mcp.json":                 "Claude Code settings",
		".cue/facts.json":           "cue's own folder",
		"hosts-link":                "symlink",
		"config/key.ts":             "GitHub token",
	} {
		if !strings.Contains(removed[p], want) {
			t.Errorf("%s: want removed for %q, got %q", p, want, removed[p])
		}
		if _, err := os.Lstat(filepath.Join(dest, p)); err == nil {
			t.Errorf("%s is in the snapshot", p)
		}
	}
	for _, p := range []string{"README.md", "notes/disk.md", "server/wrangler.jsonc", "server/migrations/0002_more.sql"} {
		if !slices.Contains(s.Files, p) {
			t.Errorf("%s: want kept, got removed %q", p, removed[p])
		}
		if _, err := os.Stat(filepath.Join(dest, p)); err != nil {
			t.Errorf("%s is not in the snapshot: %v", p, err)
		}
	}
	if slices.Contains(s.Files, "untracked.txt") {
		t.Error("the snapshot has an untracked file")
	}
	if len(s.Head) != 40 || s.Branch != "main" {
		t.Errorf("head %q branch %q", s.Head, s.Branch)
	}
	if _, err := TakeSnapshot(repo, dest); err == nil {
		t.Error("a second snapshot into the same folder must fail")
	}
}

func TestInventory(t *testing.T) {
	repo := fixture(t)
	s, err := TakeSnapshot(repo, filepath.Join(t.TempDir(), "snap"))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := TakeInventory(repo, s)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Commits30d != 3 || inv.Merges30d != 1 {
		t.Errorf("commits %d merges %d, want 3 and 1", inv.Commits30d, inv.Merges30d)
	}
	sig := map[string]Signal{}
	for _, x := range inv.Signals {
		sig[x.Path] = x
	}
	if x, ok := sig[".claude/scheduled_tasks.lock"]; !ok || x.Tracked {
		t.Errorf("want the untracked scheduled_tasks.lock as a signal, got %+v", x)
	}
	if x, ok := sig[".claude/settings.json"]; !ok || !x.Tracked {
		t.Errorf("want the tracked settings as a signal, got %+v", x)
	}
	if _, ok := sig[".hive/config.toml"]; !ok {
		t.Error("want hive as a signal")
	}
	want := []Marker{{"deploy-script", "server/scripts/deploy.sh"}, {"cloudflare-worker", "server/wrangler.jsonc"}, {"migrations", "server/migrations"}}
	for _, m := range want {
		if !slices.Contains(inv.Markers, m) {
			t.Errorf("want marker %+v in %+v", m, inv.Markers)
		}
	}
}

func TestReadFindings(t *testing.T) {
	ev := `"evidence":[{"path":"server/wrangler.jsonc","line":3,"quote":"studio.example.app"}]`
	in := strings.Join([]string{
		`{"kind":"unit","unit":"studio",` + ev + `}`,
		`{"kind":"step","unit":"studio","step":"check","state":"missing",` + ev + `}`,
		`{"kind":"suggestion","recipe":"migration-pending","unit":"studio","handoff":{"from":"merge","to":"deploy"},"params":{"glob":"server/migrations/*.sql"},` + ev + `}`,
		`{"kind":"step","unit":"admin","step":"check","state":"missing",` + ev + `}`,
		`{"kind":"step","unit":"studio","step":"ship","state":"missing",` + ev + `}`,
		`{"kind":"unit","unit":"Studio Two",` + ev + `}`,
		`{"kind":"idea","evidence":[]}`,
		`{"kind":"suggestion","recipe":"x","unit":"studio",` + ev + `}`,
		`not json`,
		``,
	}, "\n")
	f, err := ReadFindings(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Records) != 3 {
		t.Fatalf("want 3 records, got %d: %+v", len(f.Records), f.Records)
	}
	want := []string{"unknown unit", "unknown step", "not a slug", "needs evidence", "needs a handoff", "not a JSON record"}
	if len(f.Rejected) != len(want) {
		t.Fatalf("want %d rejected, got %+v", len(want), f.Rejected)
	}
	for i, w := range want {
		if !strings.Contains(f.Rejected[i].Reason, w) {
			t.Errorf("rejected %d: want %q, got %q", i, w, f.Rejected[i].Reason)
		}
	}
	if len(f.Of("suggestion")) != 1 || f.Of("suggestion")[0].Params["glob"] != "server/migrations/*.sql" {
		t.Errorf("suggestion: %+v", f.Of("suggestion"))
	}
}
