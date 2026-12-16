package settings

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// Widening is what a change adds to what a run may do. A change that has no item does not
// widen, and needs no confirm.
type Widening struct {
	Items  []WideItem // what is added, in a stable order
	Jobs   []string   // Lifecycle tab: the jobs that change
	Expect string     // the name that the user types
}

// WideItem is one difference that widens a run.
type WideItem struct {
	Text string // "+ policy.commands: gh pr view"
	Says string // "Runs of board-build can now run gh pr view with no prompt."

	kind string // the items of one kind share one sentence in the form
	// Says is pre + entry + post for an item of a list. The items of one kind that share a
	// sentence have their entries joined by commas between pre and post.
	pre, entry, post string
}

// NeedsConfirm is the error of a Save that widens a run and has no right name in Confirm.
type NeedsConfirm struct{ W Widening }

func (e *NeedsConfirm) Error() string {
	return "this change widens a run: type " + e.W.Expect + " to confirm"
}

// permissionRank orders the modes by how little they ask: a higher rank asks less.
var permissionRank = map[string]int{"plan": 0, "ask": 1, "dontAsk": 2, "auto": 3}

func rankOf(mode string) int {
	if mode == "" {
		mode = "auto"
	}
	return permissionRank[mode]
}

// listSays is the sentence of each policy list. The entry goes in place of <entry>.
var listSays = map[string]string{
	"read":     "can now read <entry>",
	"write":    "can now write <entry>",
	"commands": "can now run <entry> with no prompt",
	"skills":   "can now use the skill <entry>",
	"agents":   "can now start the subagent <entry>",
	"mcp":      "can now call the MCP tool <entry>",
	"repos":    "can now reach the repository <entry>",
	"web":      "can now fetch <entry>",
	"hosts":    "can now connect to <entry>",
	"env":      "can now ask for the secret <entry>",
}

// Widens compares two loaded jobs and returns an item for each difference that gives a run more
// power, and nothing else. A removal is not a difference that it reports, except the removal of
// the last policy.read entry: an empty policy.read is ./**.
func Widens(old, new *job.Job) []WideItem {
	if old == nil || new == nil {
		return nil
	}
	name := new.Name
	var items []WideItem
	for _, g := range PolicyGroup {
		have := map[string]bool{}
		for _, e := range effectiveList(old.Policy, g) {
			have[e] = true
		}
		for _, e := range effectiveList(new.Policy, g) {
			if have[e] {
				continue
			}
			have[e] = true
			before, after, _ := strings.Cut(listSays[g], "<entry>")
			pre, post := "Runs of "+name+" "+before, after+"."
			items = append(items, WideItem{
				Text: "+ policy." + g + ": " + e,
				Says: pre + e + post,
				kind: "policy." + g,
				pre:  pre, entry: e, post: post,
			})
		}
	}
	oldEnv := map[string]bool{}
	if old.Gate != nil {
		for _, e := range old.Gate.Env {
			oldEnv[e] = true
		}
	}
	if new.Gate != nil {
		for _, e := range new.Gate.Env {
			if oldEnv[e] {
				continue
			}
			oldEnv[e] = true
			pre := "The gate of " + name + " can now read the secret "
			items = append(items, WideItem{
				Text: "+ gate.env: " + e,
				Says: pre + e + ".",
				kind: "gate.env",
				pre:  pre, entry: e, post: ".",
			})
		}
	}
	names := make([]string, 0, len(new.MCPServers))
	for n := range new.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := new.MCPServers[n]
		if o, ok := old.MCPServers[n]; ok && o.Command == s.Command && reflect.DeepEqual(o.Args, s.Args) &&
			(len(s.Env) == 0 || reflect.DeepEqual(o.Env, s.Env)) {
			continue
		}
		cmd := strings.Join(append([]string{s.Command}, s.Args...), " ")
		text := "+ mcp_servers." + n + ": " + cmd
		if o, ok := old.MCPServers[n]; ok && len(o.Env) > 0 && len(s.Env) == 0 {
			text += " (its env is dropped)"
		}
		items = append(items, WideItem{
			Text: text,
			Says: "Runs of " + name + " now start the MCP server " + n + ", which runs " + s.Command + " on this machine.",
			kind: "mcp_servers." + n,
		})
	}
	if len(old.MCPServers) > 0 && len(new.MCPServers) == 0 {
		items = append(items, WideItem{
			Text: "− mcp_servers: all servers",
			Says: "Runs of " + name + " now get every MCP server of your Claude Code setup.",
			kind: "mcp_servers.all",
		})
	}
	if old.Cwd != new.Cwd {
		items = append(items, WideItem{
			Text: "~ cwd: " + orNone(old.Cwd) + " → " + orNone(new.Cwd),
			Says: "Runs of " + name + " now start in " + orNone(new.Cwd) + ". A run loads the Claude Code project settings of its folder, and their hooks run outside the guard.",
			kind: "cwd",
		})
	}
	if rankOf(new.Permission) > rankOf(old.Permission) {
		items = append(items, WideItem{
			Text: "~ permission: " + orDefault2(old.Permission, "auto") + " → " + orDefault2(new.Permission, "auto"),
			Says: "Runs of " + name + " now ask less: " + orDefault2(new.Permission, "auto") + ".",
			kind: "permission",
		})
	}
	return items
}

// effectiveList returns a policy list as the guard reads it: an empty policy.read is ./**, the
// cwd and every file below it.
func effectiveList(p job.Policy, g string) []string {
	l := PolicyList(p, g)
	if g == "read" && len(l) == 0 {
		return []string{"./**"}
	}
	return l
}

// SaysLines returns one sentence for each kind of item. The items of one kind that came from
// one list share a sentence, with the entries joined by commas.
func (w Widening) SaysLines() []string {
	var order []string
	byKind := map[string][]WideItem{}
	for _, it := range w.Items {
		if _, ok := byKind[it.kind]; !ok {
			order = append(order, it.kind)
		}
		byKind[it.kind] = append(byKind[it.kind], it)
	}
	var out []string
	for _, k := range order {
		its := byKind[k]
		line := its[0].Says
		if len(its) > 1 && its[0].entry != "" {
			var entries []string
			for _, it := range its {
				entries = append(entries, it.entry)
			}
			line = its[0].pre + strings.Join(entries, ", ") + its[0].post
		}
		out = append(out, line)
	}
	return out
}

// widening builds the Widening of one job change. expect is the name that the user types.
func widening(items []WideItem, expect string) *Widening {
	if len(items) == 0 {
		return nil
	}
	return &Widening{Items: items, Expect: expect}
}

// lifecycleWidening builds the Widening of a change on the Lifecycle tab: the items of each job
// of the lifecycle, and the names of the jobs that have one.
func lifecycleWidening(name string, perJob map[string][]WideItem, order []string) *Widening {
	w := &Widening{Expect: name}
	seen := map[string]bool{}
	for _, jn := range order {
		its := perJob[jn]
		if len(its) == 0 {
			continue
		}
		w.Jobs = append(w.Jobs, jn)
		for _, it := range its {
			if seen[it.Text] {
				continue
			}
			seen[it.Text] = true
			w.Items = append(w.Items, it)
		}
	}
	if len(w.Jobs) == 0 {
		return nil
	}
	return w
}

// JobsLine is the line of the confirm that names the jobs that change.
func (w Widening) JobsLine() string {
	if len(w.Jobs) == 0 {
		return ""
	}
	if len(w.Jobs) == 1 {
		return "1 job changes: " + w.Jobs[0]
	}
	return fmt.Sprintf("%d jobs change: %s", len(w.Jobs), strings.Join(w.Jobs, ", "))
}
