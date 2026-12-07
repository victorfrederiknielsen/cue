// Package card builds the card of a job: one screen that says what the job does and when
// an item passes. One function builds the text for `cue show job:x`, `cue job render`, and
// the TUI. The card only reads: the job file, its lifecycle, and the declaration of its gate.
package card

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// MaxLines is the most lines that Lines gives for a card that is not full. The TUI adds a
// title line and a key bar, so the card fits 80x24.
const MaxLines = 22

// maxKinds is the most item kinds that a card that is not full shows.
const maxKinds = 5

// maxText cuts each declared string.
const maxText = 200

// Card is the data of a card. It holds no ANSI codes and no control characters.
type Card struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Lifecycle is the lifecycle that lists the job. Stage is the job's 1-based stage of
	// Stages; both are 0 when the job has no stage.
	Lifecycle string `json:"lifecycle,omitempty"`
	Stage     int    `json:"stage,omitempty"`
	Stages    int    `json:"stages,omitempty"`
	HasGate   bool   `json:"has_gate"`

	// Kinds holds the declared item kinds. KindsDeclared is false for a gate with no card.
	Kinds         []Kind `json:"kinds,omitempty"`
	KindsDeclared bool   `json:"kinds_declared"`
	// Refuses holds the text of each declared refusal of the ended hook.
	Refuses         []string `json:"refuses,omitempty"`
	RefusesDeclared bool     `json:"refuses_declared"`

	Skill      string `json:"skill,omitempty"`
	Model      string `json:"model,omitempty"`
	Permission string `json:"permission,omitempty"`
	Policy     Policy `json:"policy"`
	Limits     Limits `json:"limits"`

	// Approve is the lifecycle stage's approve label; it is empty for a job with no stage.
	Approve string `json:"approve,omitempty"`
	// Then lists the jobs that take the result next.
	Then []string `json:"then,omitempty"`
}

// Kind is one declared kind of item.
type Kind struct {
	Name   string `json:"name"`
	Starts string `json:"starts"`
}

// Policy is the job's policy. The lists hold what the job file holds, and never a secret
// value: Env holds names.
type Policy struct {
	Read     []string `json:"read,omitempty"`
	Write    []string `json:"write,omitempty"`
	Commands []string `json:"commands,omitempty"`
	Web      []string `json:"web,omitempty"`
	Skills   []string `json:"skills,omitempty"`
	Agents   []string `json:"agents,omitempty"`
	MCP      []string `json:"mcp,omitempty"`
	Repos    []string `json:"repos,omitempty"`
	Hosts    []string `json:"hosts,omitempty"`
	Env      []string `json:"env,omitempty"`
	// Egress holds one entry for each egress rule: the command, MCP tool, or channel.
	Egress    []string `json:"egress,omitempty"`
	MaxEgress int      `json:"max_egress,omitempty"`
	SystemTLS bool     `json:"system_tls,omitempty"`
	HasSpike  bool     `json:"has_spike,omitempty"`
	SpikeMax  int      `json:"spike_max,omitempty"`
	SpikeSecs int64    `json:"spike_secs,omitempty"`
}

// Limits holds the job's limits. A zero value means that the job sets none.
type Limits struct {
	MaxRuns     int     `json:"max_runs,omitempty"`
	MaxItems    int     `json:"max_items,omitempty"`
	MaxAttempts int     `json:"max_attempts,omitempty"`
	MaxRequeues int     `json:"max_requeues,omitempty"`
	MaxQueue    int     `json:"max_queue,omitempty"`
	TimeoutSecs int64   `json:"timeout_secs,omitempty"`
	WaitingSecs int64   `json:"waiting_secs,omitempty"`
	MaxCost     float64 `json:"max_cost,omitempty"`
	DailyCost   float64 `json:"daily_cost,omitempty"`
	Priority    string  `json:"priority,omitempty"`
}

// Build combines the job file, the lifecycle, and the gate's declaration. decl is nil for a
// gate with no declaration, for a job with no gate, and when Describe fails. st and lc are
// nil for a job that no lifecycle lists.
func Build(j *job.Job, decl *gate.CardDecl, st *job.Stage, lc *job.Lifecycle) Card {
	c := Card{
		Name:        clean(j.Name),
		Description: clean(j.Description),
		HasGate:     j.Gate != nil,
		Skill:       clean(j.Skill),
		Model:       clean(j.Model),
		Permission:  clean(j.Permission),
		Lifecycle:   clean(j.Lifecycle),
	}
	if lc != nil {
		c.Lifecycle = clean(lc.Name)
		c.Stages = len(lc.Stages)
		for i, s := range lc.Stages {
			if s.Job == j.Name {
				c.Stage = i + 1
			}
		}
	}
	if st != nil {
		c.Approve = clean(st.Approve)
		for _, n := range st.Then {
			c.Then = append(c.Then, clean(n))
		}
	}
	if decl != nil {
		c.KindsDeclared, c.RefusesDeclared = true, true
		for _, k := range decl.Kinds {
			c.Kinds = append(c.Kinds, Kind{Name: clean(k.Name), Starts: clean(k.Starts)})
		}
		for _, r := range decl.Refuses {
			c.Refuses = append(c.Refuses, clean(r.Text))
		}
	}
	p := j.Policy
	c.Policy = Policy{
		Read: cleanAll(p.Read), Write: cleanAll(p.Write), Commands: cleanAll(p.Commands), Web: cleanAll(p.Web),
		Skills: cleanAll(p.Skills), Agents: cleanAll(p.Agents), MCP: cleanAll(p.MCP), Repos: cleanAll(p.Repos),
		Hosts: cleanAll(p.Hosts), Env: cleanAll(p.Env), MaxEgress: p.MaxEgress, SystemTLS: p.SystemTLS,
	}
	for _, e := range p.Egress {
		switch {
		case e.Command != "":
			c.Policy.Egress = append(c.Policy.Egress, "command "+clean(e.Command))
		case e.MCP != "":
			c.Policy.Egress = append(c.Policy.Egress, "mcp "+clean(e.MCP))
		default:
			c.Policy.Egress = append(c.Policy.Egress, "channel "+clean(e.Channel))
		}
	}
	if p.Spike != nil {
		c.Policy.HasSpike = true
		c.Policy.SpikeMax = p.Spike.Max
		c.Policy.SpikeSecs = int64(p.Spike.Timeout.D() / time.Second)
	}
	l := j.Limit
	c.Limits = Limits{
		MaxRuns: l.MaxRuns, MaxItems: l.MaxItems, MaxAttempts: l.MaxAttempts, MaxRequeues: l.MaxRequeues, MaxQueue: l.MaxQueue,
		TimeoutSecs: int64(l.Timeout.D() / time.Second), WaitingSecs: int64(l.WaitingTTL.D() / time.Second),
		MaxCost: l.MaxCost, DailyCost: l.DailyCost, Priority: clean(l.Priority),
	}
	return c
}

// Lines returns the card as plain text, no ANSI codes. A line is never wider than width.
// When full is false, it returns at most MaxLines lines at a width of 80 or more. When full
// is true, it returns every line.
func (c Card) Lines(width int, full bool) []string {
	if width < 20 {
		width = 20
	}
	var out []string
	add := func(s string) { out = append(out, cut(s, width)) }
	const lab = 11 // the width of a label column, such as "HAND-OVER  "
	section := func(name, text string) { add(pad(name, lab) + text) }
	sub := func(name, text string) { add("  " + pad(name, 8) + " " + text) }

	// Header.
	head := "job:" + c.Name
	tail := ""
	switch {
	case c.Stage > 0:
		tail = fmt.Sprintf("  (stage %d of %d, %s)", c.Stage, c.Stages, c.Lifecycle)
	case c.Lifecycle != "":
		tail = fmt.Sprintf("  (%s)", c.Lifecycle)
	}
	if c.Description != "" {
		room := width - runes(head) - runes(tail) - 2
		if room >= 10 {
			head += "  " + cut(c.Description, room)
		}
	}
	add(head + tail)

	// Items.
	switch {
	case !c.HasGate:
		section("ITEMS", "the job has no gate")
	case !c.KindsDeclared:
		section("ITEMS", "the gate does not declare its kinds")
	case len(c.Kinds) == 0:
		section("ITEMS", "the gate declares no kind")
	default:
		section("ITEMS", "what starts each")
		kinds := c.Kinds
		more := 0
		if !full && len(kinds) > maxKinds {
			more = len(kinds) - (maxKinds - 1)
			kinds = kinds[:maxKinds-1]
		}
		for _, k := range kinds {
			sub(k.Name, k.Starts)
		}
		if more > 0 {
			add(fmt.Sprintf("  +%d more kinds", more))
		}
	}

	// Run.
	var run []string
	if c.Skill != "" {
		run = append(run, "skill "+c.Skill)
	}
	if c.Model != "" {
		run = append(run, c.Model)
	}
	if c.Permission != "" {
		run = append(run, c.Permission)
	}
	if len(run) == 0 {
		run = []string{"no skill, model, or permission set"}
	}
	section("RUN", strings.Join(run, " · "))
	p := c.Policy
	if full {
		list := func(name string, vs []string) {
			if len(vs) == 0 {
				sub(name, "none")
				return
			}
			for i, v := range vs {
				n := ""
				if i == 0 {
					n = name
				}
				sub(n, v)
			}
		}
		list("read", p.Read)
		list("write", p.Write)
		list("commands", p.Commands)
		list("web", p.Web)
		list("egress", p.Egress)
		if p.MaxEgress > 0 {
			sub("", fmt.Sprintf("at most %d egress calls in a run", p.MaxEgress))
		}
		for _, x := range []struct {
			name string
			vs   []string
		}{{"skills", p.Skills}, {"agents", p.Agents}, {"mcp", p.MCP}, {"repos", p.Repos}, {"hosts", p.Hosts}, {"env", p.Env}} {
			if len(x.vs) > 0 {
				list(x.name, x.vs)
			}
		}
		if p.SystemTLS {
			sub("tls", "the sandbox opens the macOS trust service")
		}
		if p.HasSpike {
			sub("spike", fmt.Sprintf("%d a run, %s each", p.SpikeMax, dur(p.SpikeSecs)))
		} else {
			sub("spike", "none")
		}
	} else {
		sub("policy", fmt.Sprintf("read %d · write %d · %d commands · %d web hosts", len(p.Read), len(p.Write), len(p.Commands), len(p.Web)))
		egress := fmt.Sprintf("egress %s", plural(len(p.Egress), "rule", "rules"))
		if p.MaxEgress > 0 {
			egress += fmt.Sprintf(", at most %d calls", p.MaxEgress)
		}
		sub("", egress+" · "+spikeText(p))
	}

	// Pass.
	switch {
	case !c.HasGate:
		section("PASS", "the job has no gate, so no hook refuses a result")
	case !c.RefusesDeclared:
		section("PASS", "the gate does not declare its refusals")
	case len(c.Refuses) == 0:
		section("PASS", "the run reports done; the gate declares no refusal")
	default:
		section("PASS", "the run reports done, then ended must not refuse:")
		lines := c.Refuses
		if !full {
			lines = wrap(strings.Join(c.Refuses, " · "), width-12, 2)
		}
		for i, l := range lines {
			label := ""
			if i == 0 {
				label = "refuses"
			}
			sub(label, l)
		}
	}
	if c.Approve != "" {
		sub("approve", c.Approve)
	} else {
		sub("approve", "not known: no lifecycle lists this job")
	}

	// Limits.
	l := c.Limits
	if full {
		var rows [][2]string
		rows = appendIf(rows, l.MaxRuns > 0, "runs", fmt.Sprintf("%d at a time", l.MaxRuns))
		rows = appendIf(rows, l.MaxItems > 0, "items", fmt.Sprintf("%d in a run", l.MaxItems))
		rows = appendIf(rows, l.MaxAttempts > 0, "attempts", fmt.Sprintf("%d for each item", l.MaxAttempts))
		rows = appendIf(rows, l.MaxRequeues > 0, "requeues", fmt.Sprintf("%d for each item", l.MaxRequeues))
		rows = appendIf(rows, l.MaxQueue > 0, "queue", fmt.Sprintf("%d ready items", l.MaxQueue))
		rows = appendIf(rows, l.TimeoutSecs > 0, "timeout", dur(l.TimeoutSecs)+" for a run")
		rows = appendIf(rows, l.WaitingSecs > 0, "waiting", dur(l.WaitingSecs)+" for an answer")
		rows = appendIf(rows, l.MaxCost > 0, "cost", fmt.Sprintf("$%.2f for each item", l.MaxCost))
		rows = appendIf(rows, l.DailyCost > 0, "daily", fmt.Sprintf("$%.2f a day", l.DailyCost))
		rows = appendIf(rows, l.Priority != "", "priority", l.Priority)
		section("LIMITS", "")
		out[len(out)-1] = strings.TrimRight(out[len(out)-1], " ")
		if len(rows) == 0 {
			sub("", "none set")
		}
		for _, r := range rows {
			sub(r[0], r[1])
		}
	} else {
		var parts []string
		if l.MaxRuns > 0 {
			parts = append(parts, plural(l.MaxRuns, "run", "runs"))
		}
		if l.MaxItems > 0 {
			parts = append(parts, plural(l.MaxItems, "item", "items"))
		}
		if l.MaxAttempts > 0 {
			parts = append(parts, plural(l.MaxAttempts, "attempt", "attempts"))
		}
		if l.TimeoutSecs > 0 {
			parts = append(parts, dur(l.TimeoutSecs))
		}
		if l.MaxCost > 0 {
			parts = append(parts, fmt.Sprintf("$%.2f each", l.MaxCost))
		}
		if l.DailyCost > 0 {
			parts = append(parts, fmt.Sprintf("$%.2f a day", l.DailyCost))
		}
		if len(parts) == 0 {
			parts = []string{"none set"}
		}
		section("LIMITS", strings.Join(parts, " · "))
	}

	// Hand-over.
	switch {
	case c.Approve == "" && len(c.Then) == 0:
		section("HAND-OVER", "no lifecycle lists this job")
	case len(c.Then) == 0:
		section("HAND-OVER", "none: "+c.Name+" hands over to no job")
	default:
		section("HAND-OVER", strings.Join(c.Then, ", "))
	}

	if !full && len(out) > MaxLines {
		out = append(out[:MaxLines-1], cut("…", width))
	}
	return out
}

func spikeText(p Policy) string {
	if !p.HasSpike {
		return "no spike"
	}
	return fmt.Sprintf("spike %dx%s", p.SpikeMax, dur(p.SpikeSecs))
}

func appendIf(rows [][2]string, ok bool, name, text string) [][2]string {
	if ok {
		rows = append(rows, [2]string{name, text})
	}
	return rows
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// dur writes a number of seconds as 90s, 5m, or 2d.
func dur(secs int64) string {
	switch {
	case secs%86400 == 0 && secs >= 86400:
		return fmt.Sprintf("%dd", secs/86400)
	case secs%60 == 0:
		return fmt.Sprintf("%dm", secs/60)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// pad fills s with spaces to n runes.
func pad(s string, n int) string {
	if r := runes(s); r < n {
		return s + strings.Repeat(" ", n-r)
	}
	return s
}

// cut shortens s to n runes and ends it with … when it cut something.
func cut(s string, n int) string {
	if n < 1 || runes(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// wrap breaks s at spaces into at most max lines of n runes. It cuts the last line with …
// when text is left.
func wrap(s string, n, max int) []string {
	var lines []string
	cur := ""
	words := strings.Fields(s)
	for i, w := range words {
		next := w
		if cur != "" {
			next = cur + " " + w
		}
		if runes(next) <= n || cur == "" {
			cur = next
			continue
		}
		if len(lines) == max-1 {
			// The last line takes the rest and is cut.
			return append(lines, cut(strings.Join(append([]string{cur}, words[i:]...), " "), n))
		}
		lines = append(lines, cur)
		cur = w
	}
	if cur != "" {
		lines = append(lines, cut(cur, n))
	}
	return lines
}

func cleanAll(vs []string) []string {
	var out []string
	for _, v := range vs {
		out = append(out, clean(v))
	}
	return out
}

// clean removes ANSI escape sequences and control characters from s, and cuts it at maxText
// runes. A declared string is data from a gate author: the card prints it as plain text.
func clean(s string) string {
	s = stripANSI(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return cut(strings.TrimSpace(b.String()), maxText)
}

// stripANSI removes CSI sequences (ESC [ ... final byte) and OSC sequences (ESC ] ... BEL or ESC \).
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != 0x1b || i+1 >= len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		switch s[i+1] {
		case '[':
			j := i + 2
			for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
				j++
			}
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
				j++
			}
			i = j
		case ']':
			j := i + 2
			for j < len(s) && s[j] != 0x07 && s[j] != 0x1b {
				j++
			}
			if j < len(s) && s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
		default:
			i += 2
		}
	}
	return b.String()
}
