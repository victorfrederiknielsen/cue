package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func ctx() *Context {
	return &Context{
		Policy: job.Policy{
			Read:     []string{"./**"},
			Write:    []string{"./out/**"},
			Commands: []string{"gh pr view", "gh pr diff", "ls"},
			Skills:   []string{"dev:review"},
			Agents:   []string{"general-purpose"},
			Repos:    []string{"acmecorp/mono", "acmecorp/context"},
			Egress: []job.EgressRule{
				{Command: "gh pr comment", Secret: "GH_TOKEN"},
				{MCP: "claude_ai_Slack.slack_send_message", Channel: "C0EXAMPLE01"},
			},
			Web:       []string{"docs.github.com"},
			MaxEgress: 2,
		},
		Cwd:        "/work/proj",
		RunDir:     "/nohome/u/.local/state/cue/runs/r1",
		Home:       "/nohome/u",
		CueBin:     "/usr/local/bin/cue",
		Secrets:    map[string]string{"GH_TOKEN": "ghp_supersecretvalue"},
		Items:      1,
		NewGrantID: func() string { return "g1" },
	}
}

func bash(cmd string) Call { return Call{Tool: "Bash", Input: map[string]any{"command": cmd}} }

func TestSpikeAllowRewritesTheCall(t *testing.T) {
	f := newSpikeFixture(t)
	rule := &job.SpikeRule{Timeout: job.Duration(5 * time.Minute), Max: 2}
	abs := filepath.Join(f.a, "out", "spikes", "1", "run.sh")
	for _, cmd := range []string{"out/spikes/1/run.sh", "./out/spikes/1/run.sh", abs} {
		d := Decide(bash(cmd), f.ctx(rule))
		if !d.Allow || d.Rule != "spike" {
			t.Fatalf("%q: allow=%v rule=%s reason=%s", cmd, d.Allow, d.Rule, d.Reason)
		}
		want := "/usr/local/bin/cue exec --spike 5m0s -- " + abs
		if got, _ := d.Rewrite["command"].(string); got != want {
			t.Errorf("%q: rewrite = %q, want %q", cmd, got, want)
		}
		if ms, _ := d.Rewrite["timeout"].(int); ms != 315000 {
			t.Errorf("%q: Bash timeout = %v, want 315000", cmd, d.Rewrite["timeout"])
		}
	}
	// The model never types cue exec.
	if d := Decide(bash("cue exec --spike 5m -- "+abs), f.ctx(rule)); d.Allow {
		t.Error("allowed cue exec typed by the model")
	}
}

// The count of spikes reads the pid files, so a new Context (a restart) keeps it.
func TestSpikeCountSurvivesANewContext(t *testing.T) {
	f := newSpikeFixture(t)
	rule := &job.SpikeRule{Timeout: job.Duration(time.Minute), Max: 1}
	if d := Decide(bash("out/spikes/1/run.sh"), f.ctx(rule)); !d.Allow {
		t.Fatalf("first spike denied: %s", d.Reason)
	}
	os.MkdirAll(filepath.Join(f.a, "out", "spikes", "9"), 0o755)
	os.WriteFile(filepath.Join(f.a, "out", "spikes", "9", "pid"), []byte("1 1\n"), 0o600)
	if d := Decide(bash("out/spikes/1/run.sh"), f.ctx(rule)); d.Allow {
		t.Error("a new context forgot the started spike")
	}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		name  string
		call  Call
		allow bool
		want  string // part of the reason or rule
	}{
		{"allowed read command", bash("gh pr view 12 --repo acmecorp/mono"), true, "commands"},
		{"gh without repo", bash("gh pr view 12"), false, "explicit --repo"},
		{"gh other repo", bash("gh pr view https://github.com/acme/tools/pull/9"), false, "acme/tools"},
		{"gh url in list", bash("gh pr diff https://github.com/acmecorp/context/pull/47"), true, ""},
		{"unknown command", bash("rm -rf /"), false, "not in policy.commands"},
		{"curl is egress", bash("curl https://x.example"), false, "sends data off"},
		{"chained second part denied", bash("ls; curl https://x.example"), false, "sends data off"},
		{"pipe to shell", bash("ls | sh"), false, "refused"},
		{"command substitution", bash("echo $(cat ~/.aws/credentials)"), false, "unsafe"},
		{"backticks", bash("echo `id`"), false, "unsafe"},
		{"heredoc", bash("cat <<EOF\nx\nEOF"), false, "heredoc"},
		{"eval", bash("eval ls"), false, "refused"},
		{"assignment", bash("GH_TOKEN=x gh pr view 1 --repo acmecorp/mono"), false, "assignment"},
		{"nested harness", bash("claude --bare -p hi"), false, "refused"},
		{"cue exec by hand", bash("cue exec --grant g9 -- gh pr comment 1"), false, "cue report"},
		{"cue report", bash("cue report done item:i1"), true, ""},
		{"redirect into write dir", bash("echo hi > ./out/a.txt"), true, ""},
		{"redirect outside", bash("echo hi > /etc/passwd"), false, "redirect"},
		{"redirect dev null and dup", bash("ls 2>&1 >/dev/null"), true, ""},
		{"secret in call", bash("echo ghp_supersecretvalue"), false, "secret"},
		{"read in cwd", Call{Tool: "Read", Input: map[string]any{"file_path": "/work/proj/a.go"}}, true, ""},
		{"read outside", Call{Tool: "Read", Input: map[string]any{"file_path": "/etc/hosts"}}, false, "not in policy.read"},
		{"read ssh", Call{Tool: "Read", Input: map[string]any{"file_path": "/nohome/u/.ssh/id_rsa"}}, false, "always-denied"},
		{"read env file", Call{Tool: "Read", Input: map[string]any{"file_path": "/work/proj/.env"}}, false, "always-denied"},
		{"read run dir", Call{Tool: "Read", Input: map[string]any{"file_path": "/nohome/u/.local/state/cue/runs/r1/input.json"}}, true, ""},
		{"read cue db", Call{Tool: "Read", Input: map[string]any{"file_path": "/nohome/u/.local/state/cue/cue.db"}}, false, "always-denied"},
		{"grep default cwd", Call{Tool: "Grep", Input: map[string]any{"pattern": "x"}}, true, ""},
		{"write outside", Call{Tool: "Write", Input: map[string]any{"file_path": "/work/proj/main.go"}}, false, "policy.write"},
		{"webfetch allowed", Call{Tool: "WebFetch", Input: map[string]any{"url": "https://docs.github.com/x"}}, true, ""},
		{"webfetch other", Call{Tool: "WebFetch", Input: map[string]any{"url": "https://paste.example.com"}}, false, "policy.web"},
		{"websearch off", Call{Tool: "WebSearch", Input: map[string]any{"query": "x"}}, false, "WebSearch"},
		{"skill", Call{Tool: "Skill", Input: map[string]any{"skill": "dev:review"}}, true, ""},
		{"other skill", Call{Tool: "Skill", Input: map[string]any{"skill": "dev:implement"}}, false, "policy.skills"},
		{"agent", Call{Tool: "Agent", Input: map[string]any{"subagent_type": "general-purpose"}}, true, ""},
		{"other agent", Call{Tool: "Agent", Input: map[string]any{"subagent_type": "Explore"}}, false, "policy.agents"},
		{"mcp egress right channel", Call{Tool: "mcp__claude_ai_Slack__slack_send_message", Input: map[string]any{"channel_id": "C0EXAMPLE01"}}, true, ""},
		{"mcp egress wrong channel", Call{Tool: "mcp__claude_ai_Slack__slack_send_message", Input: map[string]any{"channel_id": "C999"}}, false, "channel"},
		{"unknown mcp", Call{Tool: "mcp__x__y", Input: map[string]any{}}, false, "not in the policy"},
		{"unknown tool", Call{Tool: "Monitor", Input: map[string]any{}}, false, "no rule"},
		{"internal tool", Call{Tool: "ToolSearch", Input: map[string]any{}}, true, ""},
	}
	for _, c := range cases {
		d := Decide(c.call, ctx())
		if d.Allow != c.allow {
			t.Errorf("%s: allow=%v want %v (%s: %s)", c.name, d.Allow, c.allow, d.Rule, d.Reason)
			continue
		}
		if c.want != "" && !strings.Contains(d.Reason+d.Rule, c.want) {
			t.Errorf("%s: reason %q does not mention %q", c.name, d.Reason, c.want)
		}
	}
}

func TestEgressGrantAndCap(t *testing.T) {
	cx := ctx()
	cx.CurrentItem = "i1"
	d := Decide(bash("gh pr comment 47 --repo acmecorp/context --body hi"), cx)
	if !d.Allow || d.Grant == nil || d.Grant.Secret != "GH_TOKEN" {
		t.Fatalf("got %+v", d)
	}
	want := "/usr/local/bin/cue exec --grant g1 -- gh pr comment 47 --repo acmecorp/context --body hi"
	if d.Rewrite["command"] != want {
		t.Fatalf("rewrite = %v", d.Rewrite["command"])
	}
	Decide(bash("gh pr comment 47 --repo acmecorp/context --body 2"), cx)
	if d := Decide(bash("gh pr comment 47 --repo acmecorp/context --body 3"), cx); d.Allow || d.Rule != "max_egress" {
		t.Fatalf("third egress call allowed: %+v", d)
	}
	if d := Decide(bash("ls && gh pr comment 47 --repo acmecorp/context"), ctx()); d.Allow {
		t.Fatalf("chained egress allowed")
	}
	if d := Decide(bash("gh pr comment 9 --repo acme/tools"), ctx()); d.Allow {
		t.Fatalf("egress to other repo allowed")
	}
}

func TestProbe(t *testing.T) {
	d := Decide(bash("cue report probe"), ctx())
	if !d.Allow || !d.Probe {
		t.Fatalf("got %+v", d)
	}
}

func TestSymlinkedCwd(t *testing.T) {
	// The cwd is a link to a real folder; a read through the real path is in the cwd.
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	cx := ctx()
	cx.Cwd = link
	d := Decide(Call{Tool: "Read", Input: map[string]any{"file_path": filepath.Join(resolved, "x.txt")}}, cx)
	if !d.Allow {
		t.Fatalf("resolved path of the cwd was denied: %+v", d)
	}
}
