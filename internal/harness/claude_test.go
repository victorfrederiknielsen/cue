package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

func settingsOf(pol job.Policy) map[string]any {
	j := &job.Job{Name: "j", Harness: "claude-code", Permission: "auto", Policy: pol}
	return ClaudeCode{}.Settings(j, "/tmp/cue-run", "cue", "/tmp/cue-cwd")
}

func sandboxOf(t *testing.T, pol job.Policy) map[string]any {
	t.Helper()
	return settingsOf(pol)["sandbox"].(map[string]any)
}

func TestSettingsDenyTheCredentialVariables(t *testing.T) {
	sb := sandboxOf(t, job.Policy{Env: []string{"EXTRA_TOKEN"}})
	got := map[string]string{}
	for _, e := range sb["credentials"].(map[string]any)["envVars"].([]map[string]string) {
		got[e["name"]] = e["mode"]
	}
	for _, n := range []string{"GH_TOKEN", "DBUS_SESSION_BUS_ADDRESS", "SSH_AUTH_SOCK", "GNOME_KEYRING_CONTROL", "XDG_RUNTIME_DIR", "EXTRA_TOKEN"} {
		if got[n] != "deny" {
			t.Errorf("variable %s is not denied: %v", n, got)
		}
	}
}

// The permission layer repeats the guard's write list for the file tools.
func TestSettingsHaveEditRulesForEachAlwaysDeniedWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	deny := settingsOf(job.Policy{})["permissions"].(map[string]any)["deny"].([]string)
	for _, p := range job.AlwaysDeniedWrites {
		a := p
		if len(p) > 1 && p[:2] == "~/" {
			a = filepath.Join(home, p[2:])
		}
		want := "Edit(" + a + ")"
		if a[0] == '/' {
			want = "Edit(/" + a + ")"
		}
		if !slices.Contains(deny, want) {
			t.Errorf("no deny rule %s", want)
		}
	}
}

// filesystem.denyWrite holds the home paths of the guard's write list and the config
// folder, and filesystem.denyRead holds the credential stores and daemon.env.
func TestSettingsFilesystemLists(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CUE_CONFIG", filepath.Join(home, "moved-config"))
	fs := sandboxOf(t, job.Policy{})["filesystem"].(map[string]any)
	want := job.SandboxDenyWrites(home, filepath.Join(home, "moved-config"))
	if got := fs["denyWrite"].([]string); !slices.Equal(got, want) {
		t.Errorf("denyWrite = %v, want %v", got, want)
	}
	for _, p := range want {
		if p == filepath.Join(home, ".claude") {
			t.Errorf("denyWrite holds ~/.claude, which holds Claude Code's own state")
		}
	}
	for _, p := range []string{".local/share/cue", ".config/systemd/user", ".config/git", ".bashrc"} {
		if !slices.Contains(want, filepath.Join(home, p)) {
			t.Errorf("denyWrite lacks ~/%s", p)
		}
	}
	read := fs["denyRead"].([]string)
	for _, p := range []string{".ssh", ".gnupg", ".kube/config", ".local/share/keyrings", ".claude/.credentials.json", ".config/gh/hosts.yml", ".password-store"} {
		if !slices.Contains(read, filepath.Join(home, p)) {
			t.Errorf("denyRead lacks ~/%s: %v", p, read)
		}
	}
	if !slices.Contains(read, filepath.Join(home, "moved-config", "daemon.env")) {
		t.Errorf("denyRead lacks the daemon.env of the moved config folder: %v", read)
	}
	// The file tools run outside the sandbox: they get their own rules for it.
	deny := settingsOf(job.Policy{})["permissions"].(map[string]any)["deny"].([]string)
	for _, tool := range []string{"Read", "Grep", "Edit"} {
		r := tool + "(/" + filepath.Join(home, "moved-config", "daemon.env") + ")"
		if !slices.Contains(deny, r) {
			t.Errorf("deny lacks %s: %v", r, deny)
		}
	}
	// The transcripts of Claude Code sessions are denied to the file tools and the sandbox.
	if !slices.Contains(read, filepath.Join(home, ".claude", "projects")) {
		t.Errorf("denyRead lacks ~/.claude/projects: %v", read)
	}
	for _, tool := range []string{"Read", "Grep", "Edit"} {
		r := tool + "(/" + filepath.Join(home, ".claude", "projects") + "/**)"
		if !slices.Contains(deny, r) {
			t.Errorf("deny lacks %s: %v", r, deny)
		}
	}
}

// A job with policy.spike gets extra sandbox denials. Every job denies the state folder,
// except its run and item folders.
func TestSettingsForSpikes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := "/tmp/cue-state"
	runDir := filepath.Join(state, "runs", "r1")
	item := filepath.Join(state, "items", "job", "i_a-1")
	build := func(pol job.Policy) map[string]any {
		j := &job.Job{Name: "j", Harness: "claude-code", Permission: "auto", Policy: pol}
		return ClaudeCode{}.Settings(j, runDir, "cue", "/tmp/cue-cwd", item)["sandbox"].(map[string]any)["filesystem"].(map[string]any)
	}
	// Every job denies the state folder and the cwd's .env files, and reads its run folder
	// and item folders.
	plain := build(job.Policy{Read: []string{"./**"}})
	for _, want := range []string{state, "/tmp/cue-cwd/**/.env", "/tmp/cue-cwd/**/.env.*"} {
		if !slices.Contains(plain["denyRead"].([]string), want) {
			t.Errorf("a job without spike: denyRead lacks %s: %v", want, plain["denyRead"])
		}
	}
	if got := plain["allowRead"].([]string); !slices.Equal(got, []string{runDir, item}) {
		t.Errorf("a job without spike: allowRead = %v, want the run folder and the item folder", got)
	}
	if slices.Contains(plain["denyRead"].([]string), filepath.Join(home, ".config", "gh")) {
		t.Errorf("a job without spike denies ~/.config/gh")
	}
	// A job that builds Go reads its shared Go cache, which is in the state folder.
	goPlain := build(job.Policy{Read: []string{"./**"}, Commands: []string{"go build"}})
	if got := goPlain["allowRead"].([]string); !slices.Equal(got, []string{runDir, item, GoCache(runDir, "j")}) {
		t.Errorf("a job that builds Go: allowRead = %v, want the run folder, the item folder, and the shared Go cache", got)
	}
	for _, p := range plain["denyWrite"].([]string) {
		if strings.Contains(p, "doc.md") || strings.HasSuffix(p, "/out/council") {
			t.Errorf("a job without spike denies %s", p)
		}
	}
	// The settings of a job with an empty spike field differ only in the added entries.
	spike := build(job.Policy{Read: []string{"./**"}, Spike: &job.SpikeRule{}})
	for _, want := range []string{filepath.Join(home, ".ssh"), filepath.Join(home, ".config", "gh"), filepath.Join(home, "Library", "Keychains"), state, "/tmp/cue-cwd/**/.env"} {
		if !slices.Contains(spike["denyRead"].([]string), want) {
			t.Errorf("denyRead lacks %s: %v", want, spike["denyRead"])
		}
	}
	// The run's own folder stays readable: CUE_INPUT, report.sock, and the Linux temp folder.
	if got := spike["allowRead"].([]string); !slices.Equal(got, []string{runDir, item}) {
		t.Errorf("allowRead = %v, want the run folder and the item folder", got)
	}
	// A job that runs go build and spikes keeps its Go cache in the item folder: the shared
	// cache is neither readable nor writable for it.
	withGo := build(job.Policy{Read: []string{"./**"}, Commands: []string{"go build"}, Spike: &job.SpikeRule{}})
	if got := withGo["allowRead"].([]string); slices.Contains(got, GoCache(runDir, "j")) {
		t.Errorf("allowRead = %v, holds the shared Go cache", got)
	}
	if got := withGo["allowWrite"].([]string); slices.Contains(got, GoCache(runDir, "j")) || !slices.Contains(got, filepath.Join(item, "out")) {
		t.Errorf("allowWrite = %v, want the item's out folder and not the shared Go cache", got)
	}
	for _, want := range []string{filepath.Join(item, "out", "doc.md"), filepath.Join(item, "out", "summary.md"), filepath.Join(item, "out", "council")} {
		if !slices.Contains(spike["denyWrite"].([]string), want) {
			t.Errorf("denyWrite lacks %s", want)
		}
	}
	// The plain entries stay in the spike settings.
	for _, k := range []string{"denyRead", "denyWrite", "allowWrite"} {
		for _, p := range plain[k].([]string) {
			if !slices.Contains(spike[k].([]string), p) {
				t.Errorf("%s lost %s", k, p)
			}
		}
	}
}

// A job with only policy.test gets the sandbox rules of a spike, and no shared Go cache.
func TestSettingsForTests(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := "/tmp/cue-state"
	runDir := filepath.Join(state, "runs", "r1")
	item := filepath.Join(state, "items", "job", "i_a-1")
	build := func(pol job.Policy) map[string]any {
		j := &job.Job{Name: "j", Harness: "claude-code", Permission: "auto", Policy: pol}
		return ClaudeCode{}.Settings(j, runDir, "cue", "/tmp/cue-cwd", item)["sandbox"].(map[string]any)["filesystem"].(map[string]any)
	}
	test := build(job.Policy{Read: []string{"./**"}, Test: &job.TestRule{Commands: []string{"go test"}}})
	for _, want := range []string{filepath.Join(home, ".ssh"), filepath.Join(home, ".config", "gh"), state, "/tmp/cue-cwd/**/.env", "/tmp/cue-cwd/**/.env.*"} {
		if !slices.Contains(test["denyRead"].([]string), want) {
			t.Errorf("denyRead lacks %s: %v", want, test["denyRead"])
		}
	}
	if got := test["allowRead"].([]string); !slices.Equal(got, []string{runDir, item}) {
		t.Errorf("allowRead = %v, want the run folder and the item folder", got)
	}
	for _, want := range []string{filepath.Join(item, "out", "doc.md"), filepath.Join(item, "out", "summary.md"), filepath.Join(item, "out", "council")} {
		if !slices.Contains(test["denyWrite"].([]string), want) {
			t.Errorf("denyWrite lacks %s", want)
		}
	}
	if got := test["allowWrite"].([]string); slices.Contains(got, GoCache(runDir, "j")) || !slices.Contains(got, filepath.Join(item, "out")) {
		t.Errorf("allowWrite = %v, want the item's out folder and not the shared Go cache", got)
	}
}

// The Go cache of a run: the item's out/gocache for a job that runs code, the shared cache
// for a job that only builds, and none for a job that does not use Go.
func TestJobGoCache(t *testing.T) {
	runDir := "/tmp/cue-state/runs/r1"
	item := "/tmp/cue-state/items/job/i_a-1"
	shared := GoCache(runDir, "j")
	cases := []struct {
		name  string
		pol   job.Policy
		items []string
		want  string
	}{
		{"build only", job.Policy{Commands: []string{"go build"}}, []string{item}, shared},
		{"build and spike", job.Policy{Commands: []string{"go build"}, Spike: &job.SpikeRule{}}, []string{item}, filepath.Join(item, "out", "gocache")},
		{"test only", job.Policy{Test: &job.TestRule{}}, []string{item}, filepath.Join(item, "out", "gocache")},
		{"test without an item", job.Policy{Test: &job.TestRule{}}, nil, ""},
		{"spike without go", job.Policy{Commands: []string{"ls"}, Spike: &job.SpikeRule{}}, []string{item}, ""},
		{"neither", job.Policy{Commands: []string{"ls"}}, []string{item}, ""},
	}
	for _, c := range cases {
		if got := jobGoCache(c.pol, runDir, "j", c.items); got != c.want {
			t.Errorf("%s: cache = %q, want %q", c.name, got, c.want)
		}
	}
	env := strings.Join(GoEnvAt(filepath.Join(item, "out", "gocache")), "\n")
	for _, want := range []string{"GOCACHE=" + item + "/out/gocache", "GOTMPDIR=" + item + "/out/gocache/tmp", "GOPROXY=off"} {
		if !strings.Contains(env, want) {
			t.Errorf("GoEnvAt lacks %s: %s", want, env)
		}
	}
}

func TestClassifySandboxFailure(t *testing.T) {
	missing := "Error: sandbox required but unavailable: sandbox is enabled but dependencies are missing: bubblewrap (bwrap) not installed · install missing tools (e.g. apt install bubblewrap socat) or see https://code.claude.com/docs/en/sandboxing\n" +
		"  sandbox.failIfUnavailable is set — refusing to start without a working sandbox.\n"
	blocked := "bwrap: Creating new namespace failed: nesting depth or /proc/sys/user/max_*_namespaces exceeded (ENOSPC)\n"
	cases := []struct {
		name, stderr, want string
	}{
		{"missing tool", missing, "the sandbox did not start: sandbox is enabled but dependencies are missing: bubblewrap (bwrap) not installed. Run: cue doctor"},
		{"blocked namespaces", blocked, "the sandbox did not start: Creating new namespace failed: nesting depth or /proc/sys/user/max_*_namespaces exceeded (ENOSPC). Run: cue doctor"},
	}
	for _, c := range cases {
		o := ClaudeCode{}.Classify(protocol.Entry{Status: 1, Stderr: c.stderr}, nil)
		if o.Class != "harness" || o.Status != "canceled" || o.Reason != c.want {
			t.Errorf("%s, no result: %+v", c.name, o)
		}
		o = ClaudeCode{}.Classify(protocol.Entry{Status: 1, Stderr: c.stderr}, &protocol.Entry{IsError: true, Result: "failed"})
		if o.Class != "harness" || o.Reason != c.want {
			t.Errorf("%s, with a result: %+v", c.name, o)
		}
	}
	o := ClaudeCode{}.Classify(protocol.Entry{Status: 1, Stderr: "429 rate limit"}, nil)
	if o.Class != "harness" || o.Reason != "claude exited without a result: 429 rate limit" {
		t.Errorf("another harness failure changed: %+v", o)
	}
}

func TestIsModelLimit(t *testing.T) {
	for _, s := range []string{"You've hit your 5-hour limit", "Claude usage limit reached", "Rate limit exceeded", "rate_limit_error", "API Error: 429"} {
		if !isModelLimit(s) {
			t.Errorf("%q is not a model limit", s)
		}
	}
	for _, s := range []string{"authentication failed", "not logged in", "the sandbox did not start", ""} {
		if isModelLimit(s) {
			t.Errorf("%q is a model limit", s)
		}
	}
}

func TestClassifyTheFiveHourLimitAsAHarnessFailure(t *testing.T) {
	o := ClaudeCode{}.Classify(protocol.Entry{Status: 1}, &protocol.Entry{IsError: true, Result: "You've hit your 5-hour limit"})
	if o.Class != "harness" || o.Status != "canceled" || !isModelLimit(o.Reason) {
		t.Fatalf("outcome = %+v", o)
	}
}

func TestMCPArgs(t *testing.T) {
	declared := &job.Job{Policy: job.Policy{MCP: []string{"mcp__pw__browser_click"}},
		MCPServers: map[string]job.MCPServer{"pw": {Command: "npx", Args: []string{"-y", "@playwright/mcp@0.0.83"}}}}
	dir := t.TempDir()
	got, err := mcpArgs(declared, dir)
	if err != nil || !slices.Equal(got, []string{"--mcp-config", protocol.MCPConfig(dir), "--strict-mcp-config"}) {
		t.Fatalf("declared: %v %v", got, err)
	}
	var cfg map[string]map[string]map[string]any
	b, _ := os.ReadFile(protocol.MCPConfig(dir))
	if json.Unmarshal(b, &cfg) != nil || cfg["mcpServers"]["pw"]["command"] != "npx" {
		t.Errorf("mcp.json = %s", b)
	}
	if got, _ := mcpArgs(&job.Job{}, t.TempDir()); !slices.Equal(got, []string{"--strict-mcp-config"}) {
		t.Errorf("no MCP: %v, want only --strict-mcp-config", got)
	}
	own := &job.Job{Policy: job.Policy{MCP: []string{"mcp__claude_ai_Slack__send"}}}
	if got, _ := mcpArgs(own, t.TempDir()); len(got) != 0 {
		t.Errorf("own setup: %v, want no flags", got)
	}
}

// argAfter returns the element that follows flag, and whether flag is in argv.
func argAfter(argv []string, flag string) (string, bool) {
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		return "", false
	}
	return argv[i+1], true
}

func TestBuildPassesSettingSources(t *testing.T) {
	j := &job.Job{Name: "j", Cwd: t.TempDir(), Permission: "auto"}
	for _, mode := range []Mode{ModeRun, ModeReply, ModeAttach} {
		l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: t.TempDir(), Mode: mode, Prompt: "/x", Session: "s"})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := argAfter(l.Argv, "--setting-sources")
		if mode == ModeAttach {
			if ok || slices.Contains(l.Argv, "project,local") {
				t.Errorf("attach: argv %v has a setting-sources flag", l.Argv)
			}
			continue
		}
		if !ok || got != "project,local" {
			t.Errorf("mode %v: argv %v lacks --setting-sources project,local", mode, l.Argv)
		}
	}
}

func TestBuildLoadsPlugins(t *testing.T) {
	j := &job.Job{Name: "j", Cwd: t.TempDir(), Permission: "auto"}
	plugins := []job.Plugin{{Key: "dev@m", Name: "dev", Version: "1.0.22", Path: "/p/dev/1.0.22", Pinned: true}}
	for _, mode := range []Mode{ModeRun, ModeReply, ModeAttach} {
		runDir := t.TempDir()
		l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: runDir, Mode: mode, Prompt: "/x", Session: "s", Plugins: plugins})
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := argAfter(l.Argv, "--plugin-dir"); !ok || got != "/p/dev/1.0.22" {
			t.Errorf("mode %v: --plugin-dir = %q, %v; argv %v", mode, got, ok, l.Argv)
		}
		b, err := os.ReadFile(protocol.Settings(runDir))
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			EnabledPlugins map[string]bool `json:"enabledPlugins"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		if v, ok := s.EnabledPlugins["dev@m"]; !ok || v {
			t.Errorf("mode %v: enabledPlugins = %v; want dev@m false", mode, s.EnabledPlugins)
		}
	}
	l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: t.TempDir(), Mode: ModeRun, Prompt: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(l.Argv, "--plugin-dir") {
		t.Errorf("argv %v has --plugin-dir without plugins", l.Argv)
	}
}

func TestBuildKeepsSettingsAndMCPFlags(t *testing.T) {
	runDir := t.TempDir()
	j := &job.Job{Name: "j", Cwd: t.TempDir(), Permission: "auto"}
	l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: runDir, Mode: ModeRun, Prompt: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := argAfter(l.Argv, "--settings"); !ok || got != protocol.Settings(runDir) {
		t.Errorf("--settings = %q, %v", got, ok)
	}
	for _, f := range []string{"--strict-mcp-config", "--append-system-prompt"} {
		if !slices.Contains(l.Argv, f) {
			t.Errorf("argv %v lacks %s", l.Argv, f)
		}
	}
	b, err := os.ReadFile(protocol.Settings(runDir))
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if _, ok := s["hooks"]; !ok {
		t.Error("settings lack hooks")
	}
	perms, _ := s["permissions"].(map[string]any)
	deny, _ := perms["deny"].([]any)
	if len(deny) == 0 {
		t.Fatal("settings lack deny rules")
	}
	if !strings.Contains(string(b), ".ssh") {
		t.Error("the deny rules do not name the credential paths")
	}
}

func TestBuildPassesMCPFlags(t *testing.T) {
	j := &job.Job{Name: "j", Cwd: t.TempDir(), Permission: "auto",
		Policy:     job.Policy{MCP: []string{"mcp__pw__x"}},
		MCPServers: map[string]job.MCPServer{"pw": {Command: "npx"}}}
	for _, mode := range []Mode{ModeRun, ModeReply, ModeAttach} {
		l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: t.TempDir(), Mode: mode, Prompt: "/x", Session: "s"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(l.Argv, "--strict-mcp-config") || !slices.Contains(l.Argv, "--mcp-config") {
			t.Errorf("mode %v: argv %v lacks the MCP flags", mode, l.Argv)
		}
	}
}

func TestGuardParagraph(t *testing.T) {
	p := GuardParagraph(job.Policy{Commands: []string{"grep", "ls"}})
	for _, e := range guard.RefusedExamples {
		if !strings.Contains(p, e.Name) {
			t.Errorf("the paragraph lacks %q", e.Name)
		}
	}
	for _, want := range []string{"Read tool with `offset` and `limit`", "`grep -rn`", "run `cd <checkout>` as a call of its own first"} {
		if !strings.Contains(p, want) {
			t.Errorf("the paragraph lacks %q", want)
		}
	}
	// A policy that allows sed and find gets no sentence that says the guard refuses them.
	q := GuardParagraph(job.Policy{Commands: []string{"sed", "find -name", "ls"}})
	for _, e := range guard.RefusedExamples {
		if e.Needs != "" && strings.Contains(q, e.Name) {
			t.Errorf("the paragraph names %q although the policy allows %s", e.Name, e.Needs)
		}
	}
	j := &job.Job{Name: "j", Cwd: t.TempDir(), Permission: "auto", Policy: job.Policy{Commands: []string{"ls"}}}
	for _, mode := range []Mode{ModeRun, ModeReply, ModeAttach} {
		l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r", RunDir: t.TempDir(), Mode: mode, Prompt: "/x", Session: "s"})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.Index(l.Argv, "--append-system-prompt")
		if i < 0 || i+1 >= len(l.Argv) || !strings.Contains(l.Argv[i+1], p[:80]) || !strings.Contains(l.Argv[i+1], "`sed`") {
			t.Errorf("mode %v: the system prompt lacks the paragraph", mode)
		}
	}
}

// A spike job (the build job has one) denies the .env files of its folder in the sandbox, so
// a Bash grep -rn cannot read them.
func TestSettingsDenyEnvRead(t *testing.T) {
	fs := sandboxOf(t, job.Policy{Spike: &job.SpikeRule{}})["filesystem"].(map[string]any)
	read := fs["denyRead"].([]string)
	for _, want := range []string{"/tmp/cue-cwd/**/.env", "/tmp/cue-cwd/**/.env.*"} {
		if !slices.Contains(read, want) {
			t.Errorf("denyRead lacks %s: %v", want, read)
		}
	}
}

// The Edit rules hold the instruction files (CLAUDE.md, AGENTS.md, .claude) unless
// policy.write_instructions names them; .claude/settings.json stays denied.
func TestSettingsEditRulesForInstructionFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	deny := settingsOf(job.Policy{})["permissions"].(map[string]any)["deny"].([]string)
	for _, r := range []string{"Edit(**/CLAUDE.md)", "Edit(**/CLAUDE.local.md)", "Edit(**/AGENTS.md)", "Edit(**/.claude/**)",
		"Edit(**/.cue/**)", "Edit(**/.claude/settings.json)"} {
		if !slices.Contains(deny, r) {
			t.Errorf("no deny rule %s", r)
		}
	}
	deny = settingsOf(job.Policy{WriteInstructions: []string{"AGENTS.md", ".claude"}})["permissions"].(map[string]any)["deny"].([]string)
	for _, r := range []string{"Edit(**/AGENTS.md)", "Edit(**/.claude/**)"} {
		if slices.Contains(deny, r) {
			t.Errorf("deny rule %s with the opt-in", r)
		}
	}
	for _, r := range []string{"Edit(**/CLAUDE.md)", "Edit(**/.claude/settings.json)"} {
		if !slices.Contains(deny, r) {
			t.Errorf("no deny rule %s with the opt-in", r)
		}
	}
}

// The gate files of the loaded jobs get an Edit deny rule, a rule for what is below a
// folder, and an entry in the sandbox's denyWrite.
func TestAddGateFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	kit := filepath.Join(dir, ".cue")
	os.MkdirAll(kit, 0o755)
	file := filepath.Join(dir, "a.gate.ts")
	s := settingsOf(job.Policy{})
	AddGateFiles(s, []string{file, kit, "relative.ts"})
	deny := s["permissions"].(map[string]any)["deny"].([]string)
	for _, r := range []string{"Edit(/" + file + ")", "Edit(/" + kit + ")", "Edit(/" + kit + "/**)"} {
		if !slices.Contains(deny, r) {
			t.Errorf("no deny rule %s", r)
		}
	}
	if slices.Contains(deny, "Edit(relative.ts)") || slices.Contains(deny, "Edit(/"+file+"/**)") {
		t.Errorf("deny = %v", deny)
	}
	dw := s["sandbox"].(map[string]any)["filesystem"].(map[string]any)["denyWrite"].([]string)
	if !slices.Contains(dw, file) || !slices.Contains(dw, kit) || slices.Contains(dw, "relative.ts") {
		t.Errorf("denyWrite = %v", dw)
	}
}

// The guard socket is next to the run folder, in the state folder that the sandbox hides,
// and no allow entry takes it back: no command of the run can ask the guard.
func TestSandboxHidesTheGuardSocket(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CUE_HOME", filepath.Join(home, "state"))
	runDir := paths.RunDir("r1abc")
	item := filepath.Join(paths.Root(), "items", "j", "i1-1")
	for _, pol := range []job.Policy{{}, {Spike: &job.SpikeRule{}}, {Commands: []string{"go build"}}} {
		j := &job.Job{Name: "j", Harness: "claude-code", Permission: "auto", Policy: pol}
		sb := ClaudeCode{}.Settings(j, runDir, "cue", "/tmp/cue-cwd", item)["sandbox"].(map[string]any)
		fs := sb["filesystem"].(map[string]any)
		sock := protocol.GuardSock(runDir)
		under := func(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }
		for _, key := range []string{"allowRead", "allowWrite"} {
			list, _ := fs[key].([]string)
			for _, p := range list {
				if under(sock, p) {
					t.Errorf("%v: %s %s holds the guard socket %s", pol, key, p, sock)
				}
			}
		}
		hidden := false
		for _, p := range fs["denyRead"].([]string) {
			hidden = hidden || under(sock, p)
		}
		if !hidden {
			t.Errorf("%v: denyRead does not hide the guard socket %s: %v", pol, sock, fs["denyRead"])
		}
		if list, ok := sb["network"].(map[string]any)["allowUnixSockets"].([]string); ok && slices.Contains(list, sock) {
			t.Errorf("%v: allowUnixSockets holds the guard socket: %v", pol, list)
		}
	}
}
