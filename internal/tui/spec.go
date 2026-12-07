package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// specLines renders the job file of the open job the way cue validate reads it: what
// runs, when, within which limits, and under which policy.
func (m model) specLines() []string {
	var out []string
	sec := func(title string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, " "+stBold.Render(title))
	}
	kv := func(label, value string) {
		if value == "" {
			return
		}
		ls := wrap(value, m.w-16, "")
		out = append(out, "   "+stDim.Render(cell(label, 11))+ls[0])
		for _, l := range ls[1:] {
			out = append(out, strings.Repeat(" ", 14)+l)
		}
	}
	list := func(xs []string) string { return strings.Join(xs, " · ") }

	j := m.data.spec
	if j == nil {
		if m.data.specErr != nil {
			sec(stRed.Render("✗ ") + "The file does not validate")
			msg := m.data.specErr.Error()
			if _, after, ok := strings.Cut(msg, ": "); ok {
				msg = after
			}
			for _, l := range problemLines(msg) {
				out = append(out, wrap(l, m.w-4, "   ")...)
			}
			out = append(out, "", "   "+stDim.Render(jobPath(m.job)))
		}
		return out
	}

	sec("Run")
	if j.Harness == "exec" {
		kv("command", strings.Join(j.Command, " ")+stDim.Render("  (no guard: trusted scripts only)"))
	} else {
		prompt, err := j.Prompt(nil)
		if err != nil && len(j.Params) > 0 {
			prompt = "/" + j.Skill + " " + j.Args + stDim.Render("  (params at run time)")
		}
		kv("prompt", prompt)
		kv("model", j.Model)
		kv("harness", j.Harness+" · permission "+j.Permission)
	}
	kv("cwd", j.Cwd)

	sec("Trigger")
	var when []string
	switch {
	case j.Trigger.Cron != "":
		when = append(when, "cron "+j.Trigger.Cron)
	case j.Trigger.Every != 0:
		when = append(when, "every "+durText(j.Trigger.Every.D()))
	}
	if j.Trigger.Webhook != nil {
		when = append(when, "on a webhook")
	}
	if len(when) == 0 {
		when = append(when, "manual")
	}
	kv("when", list(when))
	if w := j.Trigger.Webhook; w != nil {
		kv("webhook", webhookURL(j.Name))
		kv("signature", w.Signature+stDim.Render(" · secret "+w.Secret))
		kv("events", list(w.Events))
		kv("filter", whenText(w.When))
		var from []string
		for _, name := range sortedKeys(w.Params) {
			from = append(from, name+" ← "+w.Params[name])
		}
		kv("from body", list(from))
	}
	if g := j.Gate; g != nil {
		if len(g.Command) > 0 {
			kv("gate", strings.Join(g.Command, " ")+stDim.Render(" · timeout "+durText(g.Timeout.D())))
		} else {
			kv("gate", "model "+g.Model+stDim.Render(fmt.Sprintf(" · %d turns · timeout %s", g.MaxTurns, durText(g.Timeout.D()))))
			kv("prompt", strings.TrimSpace(g.Prompt))
		}
	} else {
		kv("gate", stDim.Render("none: every trigger makes one item"))
	}
	if len(j.Params) > 0 {
		var ps []string
		for name, p := range j.Params {
			if p.Required {
				name += " (required)"
			}
			ps = append(ps, name)
		}
		kv("params", list(ps))
	}

	sec("Limits")
	key := "each item's own key, else " + j.KeyFor(nil)
	if j.Limit.Key != "" {
		key = j.Limit.Key
	}
	kv("runs", fmt.Sprintf("%d at a time · %d %s per run", j.Limit.MaxRuns, j.Limit.MaxItems, pluralWord(j.Limit.MaxItems, "item")))
	kv("key", key)
	kv("tries", fmt.Sprintf("%d attempts · %d requeues · timeout %s", j.Limit.MaxAttempts, j.Limit.MaxRequeues, durText(j.Limit.Timeout.D())))
	cost := fmt.Sprintf("$%.2f a run · $%.2f a day", j.Limit.MaxCost, j.Limit.DailyCost)
	if v, ok := m.selJob(); ok && v.Name == j.Name {
		cost += stDim.Render(fmt.Sprintf(" · $%.2f spent today", v.CostToday))
	}
	kv("cost", cost)
	kv("queue", fmt.Sprintf("priority %s · at most %d ready items", j.Limit.Priority, j.Limit.MaxQueue))

	if j.Harness != "exec" {
		p := j.Policy
		sec("Policy")
		reads := p.Read
		if len(reads) == 0 {
			reads = []string{"./**"}
		}
		kv("reads", list(reads))
		kv("writes", list(p.Write))
		kv("commands", list(append(append([]string{}, p.Commands...), "cue report")))
		kv("skills", list(p.Skills))
		kv("agents", list(p.Agents))
		kv("mcp", list(p.MCP))
		if len(j.MCPServers) > 0 {
			var names []string
			for n, srv := range j.MCPServers {
				names = append(names, n+" ("+srv.Command+")")
			}
			sort.Strings(names)
			kv("servers", "only "+strings.Join(names, ", "))
		} else if !j.UsesMCP() {
			kv("servers", "none")
		}
		kv("repos", list(p.Repos))
		kv("network", list(p.Hosts))
		kv("web", list(p.Web))
		for _, e := range p.Egress {
			kv("egress", egressText(e))
		}
		if len(p.Env) > 0 {
			kv("secrets", list(p.Env)+stDim.Render("  (granted per call, never in the agent's environment)"))
		}
	}

	if ws := j.Warnings(); len(ws) > 0 {
		sec("Warnings")
		for _, w := range ws {
			out = append(out, wrap(stAmber.Render("warning ")+w, m.w-4, "   ")...)
		}
	}

	sec("File")
	kv("path", j.File)
	return out
}

func egressText(e job.EgressRule) string {
	what := e.Command + e.MCP
	if e.Channel != "" {
		what += stDim.Render(" · channel " + e.Channel)
	}
	if e.Secret != "" {
		what += stDim.Render(" · secret " + e.Secret + " through cue exec")
	}
	return what
}

// webhookURL is where the job takes webhook requests, or why it takes none.
func webhookURL(name string) string {
	addr := config.Load().Webhooks.Listen
	if addr == "" {
		return "POST /hooks/" + name + stAmber.Render("  listener off: set webhooks.listen in config.yaml")
	}
	return "POST http://" + addr + "/hooks/" + name
}

// whenText writes a webhook filter: "action is opened or closed · draft is false".
func whenText(w map[string][]job.Scalar) string {
	var parts []string
	for _, path := range sortedKeys(w) {
		var vs []string
		for _, v := range w[path] {
			vs = append(vs, string(v))
		}
		parts = append(parts, path+" is "+strings.Join(vs, " or "))
	}
	return strings.Join(parts, " · ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func pluralWord(n int, w string) string {
	if n == 1 {
		return w
	}
	return w + "s"
}

// loadSpec reads a job file the way cue validate does.
func loadSpec(name string) (*job.Job, error) { return job.LoadNamed(filepath.Dir(jobPath(name)), name) }

// durText writes a duration without zero units: 40m, 1h30m, 30s.
func durText(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
