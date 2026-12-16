package settings

import (
	"reflect"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func wj(mod func(*job.Job)) *job.Job {
	j := &job.Job{Name: "board", Permission: "auto"}
	if mod != nil {
		mod(j)
	}
	return j
}

func setPolicyList(p *job.Policy, g string, l []string) {
	switch g {
	case "read":
		p.Read = l
	case "write":
		p.Write = l
	case "commands":
		p.Commands = l
	case "skills":
		p.Skills = l
	case "agents":
		p.Agents = l
	case "mcp":
		p.MCP = l
	case "repos":
		p.Repos = l
	case "web":
		p.Web = l
	case "hosts":
		p.Hosts = l
	case "env":
		p.Env = l
	}
}

// An entry that is new in each of the ten lists is an item with the sentence of its list.
func TestWidensEachPolicyList(t *testing.T) {
	says := map[string]string{
		"read":     "Runs of board can now read x.",
		"write":    "Runs of board can now write x.",
		"commands": "Runs of board can now run x with no prompt.",
		"skills":   "Runs of board can now use the skill x.",
		"agents":   "Runs of board can now start the subagent x.",
		"mcp":      "Runs of board can now call the MCP tool x.",
		"repos":    "Runs of board can now reach the repository x.",
		"web":      "Runs of board can now fetch x.",
		"hosts":    "Runs of board can now connect to x.",
		"env":      "Runs of board can now ask for the secret x.",
	}
	if len(says) != len(PolicyGroup) {
		t.Fatalf("%d sentences for %d lists", len(says), len(PolicyGroup))
	}
	for _, g := range PolicyGroup {
		got := Widens(wj(nil), wj(func(j *job.Job) { setPolicyList(&j.Policy, g, []string{"x"}) }))
		if len(got) != 1 || got[0].Text != "+ policy."+g+": x" || got[0].Says != says[g] {
			t.Errorf("%s: items = %+v", g, got)
		}
		// A removal is not a difference that widens.
		if got := Widens(wj(func(j *job.Job) { setPolicyList(&j.Policy, g, []string{"x", "y"}) }),
			wj(func(j *job.Job) { setPolicyList(&j.Policy, g, []string{"x"}) })); len(got) != 0 {
			t.Errorf("%s: a removal gave %+v", g, got)
		}
	}
}

func TestWidensSecretServerCwd(t *testing.T) {
	old := wj(nil)
	got := Widens(old, wj(func(j *job.Job) { j.Gate = &job.Gate{Env: []string{"GH_TOKEN"}} }))
	if len(got) != 1 || got[0].Text != "+ gate.env: GH_TOKEN" || got[0].Says != "The gate of board can now read the secret GH_TOKEN." {
		t.Errorf("gate.env: %+v", got)
	}
	got = Widens(old, wj(func(j *job.Job) {
		j.MCPServers = map[string]job.MCPServer{"b": {Command: "node", Args: []string{"mcp.js"}}}
	}))
	if len(got) != 1 || got[0].Text != "+ mcp_servers.b: node mcp.js" ||
		got[0].Says != "Runs of board now start the MCP server b, which runs node on this machine." {
		t.Errorf("mcp_servers: %+v", got)
	}
	// Clearing the servers gives a run every server of the Claude Code setup.
	withServers := wj(func(j *job.Job) { j.MCPServers = map[string]job.MCPServer{"b": {Command: "node"}} })
	got = Widens(withServers, wj(nil))
	if len(got) != 1 || got[0].Text != "− mcp_servers: all servers" ||
		got[0].Says != "Runs of board now get every MCP server of your Claude Code setup." {
		t.Errorf("a clear of mcp_servers: %+v", got)
	}
	// A removal of one server of two is no widening. A server that is still there is none either.
	two := wj(func(j *job.Job) {
		j.MCPServers = map[string]job.MCPServer{"a": {Command: "x"}, "b": {Command: "y"}}
	})
	one := wj(func(j *job.Job) { j.MCPServers = map[string]job.MCPServer{"a": {Command: "x"}} })
	if got := Widens(two, one); len(got) != 0 {
		t.Errorf("a removal of a server gave %+v", got)
	}
	// A change of the command is an addition.
	changed := wj(func(j *job.Job) { j.MCPServers = map[string]job.MCPServer{"a": {Command: "other"}} })
	if got := Widens(one, changed); len(got) != 1 || got[0].Text != "+ mcp_servers.a: other" {
		t.Errorf("a changed server: %+v", got)
	}
	// A dropped env shows in the text.
	env := wj(func(j *job.Job) {
		j.MCPServers = map[string]job.MCPServer{"a": {Command: "x", Env: map[string]string{"K": "v"}}}
	})
	if got := Widens(env, wj(func(j *job.Job) {
		j.MCPServers = map[string]job.MCPServer{"a": {Command: "x", Args: []string{"-v"}}}
	})); len(got) != 1 || !strings.HasSuffix(got[0].Text, "(its env is dropped)") {
		t.Errorf("a dropped env: %+v", got)
	}
	// An env that is kept, with the same command and arguments, is no difference.
	if got := Widens(env, wj(func(j *job.Job) {
		j.MCPServers = map[string]job.MCPServer{"a": {Command: "x", Env: map[string]string{"K": "v"}}}
	})); len(got) != 0 {
		t.Errorf("an unchanged server gave %+v", got)
	}

	// A cwd change and a cwd clear always widen.
	home := wj(func(j *job.Job) { j.Cwd = "/work/a" })
	got = Widens(wj(nil), home)
	if len(got) != 1 || got[0].Text != "~ cwd: none → /work/a" ||
		!strings.HasPrefix(got[0].Says, "Runs of board now start in /work/a. A run loads the Claude Code project settings of its folder, and their hooks run outside the guard.") {
		t.Errorf("cwd: %+v", got)
	}
	got = Widens(home, wj(nil))
	if len(got) != 1 || got[0].Text != "~ cwd: /work/a → none" {
		t.Errorf("a cwd clear: %+v", got)
	}
	if got := Widens(home, wj(func(j *job.Job) { j.Cwd = "/work/a" })); len(got) != 0 {
		t.Errorf("the same cwd gave %+v", got)
	}
}

func TestWidensPermission(t *testing.T) {
	// rank: plan 0, ask 1, dontAsk 2, auto 3. A move up widens. A clear goes to auto.
	cases := []struct {
		old, new string
		want     bool
	}{
		{"plan", "ask", true}, {"plan", "dontAsk", true}, {"plan", "auto", true},
		{"ask", "dontAsk", true}, {"ask", "auto", true}, {"dontAsk", "auto", true},
		{"auto", "dontAsk", false}, {"auto", "ask", false}, {"auto", "plan", false},
		{"dontAsk", "ask", false}, {"ask", "plan", false}, {"dontAsk", "plan", false},
		{"ask", "ask", false}, {"auto", "auto", false},
		{"ask", "", true},  // a clear goes to auto
		{"", "ask", false}, // from auto
		{"plan", "", true},
	}
	for _, c := range cases {
		got := Widens(wj(func(j *job.Job) { j.Permission = c.old }), wj(func(j *job.Job) { j.Permission = c.new }))
		if (len(got) == 1) != c.want {
			t.Errorf("%q → %q: items = %+v, want widening %v", c.old, c.new, got, c.want)
		}
		if c.want && got[0].Says != "Runs of board now ask less: "+orDefault2(c.new, "auto")+"." {
			t.Errorf("%q → %q: says %q", c.old, c.new, got[0].Says)
		}
	}
	if got := Widens(wj(func(j *job.Job) { j.Permission = "ask" }), wj(nil)); len(got) != 1 || got[0].Text != "~ permission: ask → auto" {
		t.Errorf("text = %+v", got)
	}
}

// The items come in a stable order: the policy lists in table order, then gate.env, the servers,
// the cwd, and the permission.
func TestWidensOrderAndSays(t *testing.T) {
	got := Widens(wj(func(j *job.Job) { j.Permission = "plan" }), wj(func(j *job.Job) {
		j.Permission = "auto"
		j.Cwd = "/w"
		j.MCPServers = map[string]job.MCPServer{"m": {Command: "c"}}
		j.Gate = &job.Gate{Env: []string{"S"}}
		j.Policy.Write = []string{"w"}
		j.Policy.Read = []string{"r", "r2"}
	}))
	var texts []string
	for _, it := range got {
		texts = append(texts, it.Text)
	}
	want := []string{"+ policy.read: r", "+ policy.read: r2", "+ policy.write: w", "+ gate.env: S", "+ mcp_servers.m: c", "~ cwd: none → /w", "~ permission: plan → auto"}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("texts = %q, want %q", texts, want)
	}
	// One sentence for each kind, with the entries of a list joined by commas.
	w := Widening{Items: got}
	lines := w.SaysLines()
	if len(lines) != 6 || lines[0] != "Runs of board can now read r, r2." {
		t.Errorf("says = %q", lines)
	}
}

func TestWidensNilJobs(t *testing.T) {
	if got := Widens(nil, wj(nil)); got != nil {
		t.Errorf("items = %+v", got)
	}
}

// On the Lifecycle tab, the confirm names each job that changes. A job that sets its own cwd has no
// difference, so it is not named.
func TestLifecycleWidening(t *testing.T) {
	per := map[string][]WideItem{
		"a": {{Text: "~ cwd: none → /w"}},
		"b": nil,
		"c": {{Text: "~ cwd: none → /w"}},
	}
	w := lifecycleWidening("flow", per, []string{"a", "b", "c"})
	if w == nil || !reflect.DeepEqual(w.Jobs, []string{"a", "c"}) || w.Expect != "flow" || len(w.Items) != 1 {
		t.Fatalf("widening = %+v", w)
	}
	if got := w.JobsLine(); got != "2 jobs change: a, c" {
		t.Errorf("jobs line = %q", got)
	}
	if lifecycleWidening("flow", map[string][]WideItem{"a": nil}, []string{"a"}) != nil {
		t.Error("a change that no job feels widens")
	}
	if got := (Widening{Jobs: []string{"a"}}).JobsLine(); got != "1 job changes: a" {
		t.Errorf("jobs line = %q", got)
	}
}

func TestNeedsConfirmError(t *testing.T) {
	e := &NeedsConfirm{W: Widening{Expect: "board"}}
	if !strings.Contains(e.Error(), "type board to confirm") {
		t.Errorf("error = %q", e)
	}
}

// Finding J3: an empty policy.read is ./**, so the removal of the last entry widens. A change
// from an empty list to ./** does not.
func TestWidensRemovalOfTheLastReadEntry(t *testing.T) {
	old := wj(func(j *job.Job) { j.Policy.Read = []string{"src/**"} })
	got := Widens(old, wj(func(j *job.Job) { j.Policy.Read = nil }))
	if len(got) != 1 || got[0].Text != "+ policy.read: ./**" || got[0].Says != "Runs of board can now read ./**." {
		t.Errorf("items = %+v", got)
	}
	if got := Widens(wj(nil), wj(func(j *job.Job) { j.Policy.Read = []string{"./**"} })); len(got) != 0 {
		t.Errorf("empty to ./** gave %+v", got)
	}
	if got := Widens(wj(func(j *job.Job) { j.Policy.Read = []string{"./**"} }), wj(nil)); len(got) != 0 {
		t.Errorf("./** to empty gave %+v", got)
	}
	// Another list keeps its rule: an empty policy.write allows nothing.
	if got := Widens(wj(func(j *job.Job) { j.Policy.Write = []string{"x"} }), wj(nil)); len(got) != 0 {
		t.Errorf("a removal of the last write entry gave %+v", got)
	}
}
