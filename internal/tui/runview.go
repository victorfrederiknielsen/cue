package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The tabs of the Run view. Message is the agent's own words; Tools is every tool call
// with the guard's decision; Items is there only when the run has more than one item.
const (
	runMessage = iota
	runTools
	runItemsTab
)

// runEvents is what a run's event stream says in words: the notes the agent wrote while it
// worked, in order, and its final report.
type runEvents struct {
	Notes  []string
	Result string
	// Gaps[i] is what the agent did before Notes[i]; Tail is what it did after the last
	// note. A gap with no calls and no time is left out.
	Gaps []gap
	Tail gap
}

// gap is the work between two of the agent's messages.
type gap struct {
	Calls, Refused int
	Took           time.Duration
}

// readRunEvents reads the agent's text and its result from a run's stream-json file.
func readRunEvents(dir string) runEvents {
	var out runEvents
	var cur gap
	var since time.Time
	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 32<<20)
	for sc.Scan() {
		var ev struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				Content []struct {
					Type    string          `json:"type"`
					Text    string          `json:"text"`
					IsError bool            `json:"is_error"`
					Content json.RawMessage `json:"content"`
				} `json:"content"`
			} `json:"message"`
			Result string `json:"result"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, ev.Timestamp)
		if since.IsZero() {
			since = at
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				switch {
				case c.Type == "tool_use":
					cur.Calls++
				case c.Type == "text" && strings.TrimSpace(c.Text) != "":
					if !at.IsZero() && !since.IsZero() {
						cur.Took = at.Sub(since)
						since = at
					}
					out.Gaps = append(out.Gaps, cur)
					out.Notes = append(out.Notes, store.Clean(c.Text))
					cur = gap{}
				}
			}
		case "user":
			for _, c := range ev.Message.Content {
				if c.Type == "tool_result" && c.IsError && strings.Contains(string(c.Content), "cue guard refused") {
					cur.Refused++
				}
			}
		case "result":
			if !at.IsZero() && !since.IsZero() {
				cur.Took = at.Sub(since)
			}
			out.Result = store.Clean(ev.Result)
		}
	}
	out.Tail = cur
	// The result repeats the last note in a real Claude Code stream: then the result
	// takes the note's place, and the work before the note stays in front of it.
	if n := len(out.Notes); n > 0 && strings.TrimSpace(out.Notes[n-1]) == strings.TrimSpace(out.Result) {
		out.Tail = out.Gaps[n-1]
		out.Notes, out.Gaps = out.Notes[:n-1], out.Gaps[:n-1]
	}
	return out
}

// divide puts the space between two messages: a blank line, and the divider with a blank
// line on each side if there is one. The first message has no blank line above it.
func divide(out []string, divider string, first bool) []string {
	if !first {
		out = append(out, "")
	}
	if divider != "" {
		out = append(out, divider, "")
	}
	return out
}

// gapLine is the dim divider in front of a message: how many calls the agent made since
// its last message, how many the guard refused, and how long that took. A gap with
// nothing in it is a blank line.
func gapLine(g gap, w int) string {
	var parts []string
	if g.Calls > 0 {
		parts = append(parts, stDim.Render(fmt.Sprintf("%d %s", g.Calls, pluralWord(g.Calls, "tool call"))))
	}
	if g.Refused > 0 {
		parts = append(parts, stRed.Render(fmt.Sprintf("%d refused", g.Refused)))
	}
	if g.Took >= time.Second {
		parts = append(parts, stDim.Render(durText(g.Took.Round(time.Second))))
	}
	if len(parts) == 0 {
		return ""
	}
	label := " " + strings.Join(parts, stDim.Render(" · ")) + " "
	// The label sits in the middle of a rule as wide as the text: w less the margin of two.
	rule := max(min(w, 100)-2-lipgloss.Width(label), 6)
	left := rule / 2
	return "  " + stDim.Render(strings.Repeat("─", left)) + label + stDim.Render(strings.Repeat("─", rule-left))
}

func (m model) runTabs() []string {
	tabs := []string{"Message", "Tools"}
	if m.data.run != nil && len(m.data.run.Items) > 1 {
		tabs = append(tabs, "Items")
	}
	return tabs
}

// runAudit is the run's guard log, oldest first.
func (m model) runAudit() []store.Egress {
	if m.data.run == nil {
		return nil
	}
	a := append([]store.Egress(nil), m.data.run.Audit...)
	sort.Slice(a, func(i, k int) bool { return a[i].ID < a[k].ID })
	return a
}

func refused(e store.Egress) bool { return strings.HasPrefix(e.Decision, "deny") }

// routine reports whether a call is cue's own plumbing, the same in every run: a cue
// report command or the read of the run's input.
func routine(e store.Egress, runDir string) bool {
	var in map[string]any
	json.Unmarshal([]byte(e.Input), &in)
	if c, _ := in["command"].(string); e.Tool == "Bash" && strings.HasPrefix(c, "cue report") {
		return true
	}
	p, _ := in["file_path"].(string)
	return e.Tool == "Read" && runDir != "" && strings.HasSuffix(p, runDir+"/input.json")
}

// toolsShown are the rows of the Tools tab: the guard log, filtered with / on the tool,
// the call, the rule, the reason, and the words "refused" and "allowed".
func (m model) toolsShown() []store.Egress {
	var out []store.Egress
	dir, cwd := "", m.runCwd()
	if m.data.run != nil {
		dir = m.data.run.Dir
	}
	for _, e := range m.runAudit() {
		word := "allowed"
		if refused(e) {
			word = "refused"
		}
		if m.match(toolName(e.Tool), e.Tool, toolCall(e, dir, cwd), e.Rule, e.Reason, word) {
			out = append(out, e)
		}
	}
	return out
}

// toolsStart is the row the Tools tab opens on: the newest call of a running run, else
// the first refusal, else the first call.
func (m model) toolsStart() int {
	a := m.toolsShown()
	if m.data.run != nil && m.data.run.Run.Status == store.RunRunning {
		return max(len(a)-1, 0)
	}
	for i, e := range a {
		if refused(e) {
			return i
		}
	}
	return 0
}

// runHead is the two fixed lines at the top: the run, and what it worked on.
func (m model) runHead() []string {
	rd := m.data.run
	if rd == nil {
		// The first frame after ⏎ comes before the run's data.
		return []string{" " + stBold.Render("run "+m.runID), " " + stDim.Render("loading…")}
	}
	r := rd.Run
	left := " " + stBold.Render("run "+r.ID) + stDim.Render(" · ") + r.Job
	if r.Kind == store.KindReply && r.Parent != "" {
		left += stDim.Render(" · reply to run " + r.Parent)
	}
	var meta []string
	switch {
	case r.Status == store.RunRunning:
		meta = append(meta, dur(r))
		if r.Cost > 0 {
			meta = append(meta, fmt.Sprintf("$%.2f so far", r.Cost))
		}
	default:
		if d := dur(r); d != "" {
			meta = append(meta, "took "+d)
		}
		if r.Cost > 0 {
			meta = append(meta, fmt.Sprintf("$%.2f", r.Cost))
		}
		if r.Started > 0 {
			meta = append(meta, ago(r.Started))
		}
	}
	right := runGlyph(r) + " " + runState(r)
	if len(meta) > 0 {
		right += stDim.Render(" · " + strings.Join(meta, " · "))
	}
	out := []string{spread(left, right, m.w)}

	its := m.runItems()
	switch len(its) {
	case 0:
	case 1:
		it := its[0]
		out = append(out, spread(" "+itemGlyph(it.Status)+" "+itemName(it), stDim.Render(it.SourceID), m.w))
	default:
		n := map[string]int{}
		for _, it := range its {
			n[it.Status]++
		}
		parts := []string{fmt.Sprintf("%d items", len(its))}
		for _, s := range []string{store.Waiting, store.Unsure, store.Stuck, store.InFlight, store.Started, store.Done} {
			if n[s] > 0 {
				parts = append(parts, itemGlyph(s)+" "+fmt.Sprint(n[s])+" "+statusWord(s))
			}
		}
		out = append(out, " "+strings.Join(parts, stDim.Render(" · ")))
	}
	for _, cr := range rd.Chain {
		if cr.ID != r.ID && cr.Parent == r.ID {
			out = append(out, " "+stDim.Render(fmt.Sprintf("↳ answered in run %s · %s", cr.ID, statusWord(cr.Status))))
		}
	}
	return out
}

// runState is the run's state in words, for the header.
func runState(r store.Run) string {
	switch {
	case r.Leaked:
		return stRed.Render("leaked")
	case r.NeedsYou:
		return stAmber.Render("waits for you")
	case r.Status == store.RunRunning:
		return stBlue.Render("running")
	case r.Status == store.RunFailed:
		return stRed.Render("failed")
	}
	return statusWord(r.Status)
}

// spread puts left at the start and right at the end of a line of w columns.
func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return fit(left, w-lipgloss.Width(right)-2) + "  " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m model) runTabLine() string {
	var b strings.Builder
	b.WriteString(" ")
	for i, t := range m.runTabs() {
		label := t
		switch i {
		case runTools:
			a := m.runAudit()
			label = fmt.Sprintf("Tools %d", len(a))
			if n := countRefused(a); n > 0 {
				label += " · " + stRed.Render(fmt.Sprintf("%d refused", n))
			}
		case runItemsTab:
			label = fmt.Sprintf("Items %d", len(m.data.run.Items))
		}
		if i == m.runTab {
			b.WriteString(stBold.Render("[") + stBold.Render(label) + stBold.Render("]") + "   ")
		} else {
			b.WriteString(stDim.Render(" ") + stDim.Render(ansi.Strip(label)) + "    ")
		}
	}
	if m.runTab == runTools {
		b.WriteString(m.filterTag())
	}
	return strings.TrimRight(b.String(), " ")
}

func countRefused(a []store.Egress) int {
	n := 0
	for _, e := range a {
		if refused(e) {
			n++
		}
	}
	return n
}

// runFixed is the number of lines above the pane: header, blank, tabs, rule.
func (m model) runFixed() int { return len(m.runHead()) + 3 }

// runRoom is the number of lines the pane of the Run view has.
func (m model) runRoom() int {
	return max(m.h-4-len(m.footer())-m.runFixed(), 3)
}

// messageLines are the Message pane: a question or a failure first, then the agent's
// notes in order, then its final report. Nothing in it depends on the time, so a line
// keeps its place while the run streams.
func (m model) messageLines() []string {
	rd := m.data.run
	if rd == nil {
		return nil
	}
	// Running text stays readable on a wide terminal: at most 100 columns.
	w := min(m.w-2, 100)
	var out []string
	for _, it := range m.runItems() {
		if it.Status == store.Waiting && it.Question != "" {
			out = append(out, hang(stAmber.Render("? "), "  ", mdInlineIn(it.Question, stAmber), w, "  ")...)
			out = append(out, "")
		}
	}
	ev := m.data.msg
	if r := rd.Run; r.Reason != "" {
		why := r.Reason
		if r.Failure != "" && r.Failure != "item" {
			why += stDim.Render(" · " + r.Failure)
		}
		out = append(out, hang(stRed.Render("✗ "), "  ", why, w, "  ")...)
		out = append(out, "")
		// The report often says the same as the reason: then it is not shown twice.
		if strings.TrimSpace(ev.Result) == strings.TrimSpace(r.Reason) {
			ev.Result = ""
		}
	}
	for i, n := range ev.Notes {
		var g gap
		if i < len(ev.Gaps) {
			g = ev.Gaps[i]
		}
		out = divide(out, gapLine(g, w), i == 0)
		out = append(out, mdLines(n, w)...)
	}
	if ev.Result != "" {
		out = divide(out, gapLine(ev.Tail, w), len(ev.Notes) == 0)
		out = append(out, mdLines(ev.Result, w)...)
	} else if rd.Run.Status == store.RunRunning && len(ev.Notes) > 0 {
		// The work since the last message, at the end, where new lines go.
		if l := gapLine(ev.Tail, w); l != "" {
			out = append(out, "", l)
		}
	}
	if len(ev.Notes) == 0 && ev.Result == "" {
		switch {
		case rd.Run.Status == store.RunRunning:
			out = append(out, "  "+stDim.Render("The agent has not written anything yet. Its calls are in the Tools tab."))
		case rd.Run.Summary != "":
			out = append(out, "  "+store.OutcomeLine(rd.Run.Summary))
		default:
			out = append(out, "  "+stDim.Render("The run wrote no message."))
		}
	}
	// No blank line at the end, and never two in a row.
	var clean []string
	for _, l := range out {
		if strings.TrimSpace(l) == "" && (len(clean) == 0 || strings.TrimSpace(clean[len(clean)-1]) == "") {
			continue
		}
		clean = append(clean, l)
	}
	for len(clean) > 0 && strings.TrimSpace(clean[len(clean)-1]) == "" {
		clean = clean[:len(clean)-1]
	}
	return clean
}

var (
	mdCode = regexp.MustCompile("`([^`]+)`")
	// One pass over the text outside code spans, in this order: a Markdown link, a bare
	// URL, **bold**, ~~strike~~, *italic*. A bare URL ends before trailing punctuation.
	mdSpan = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)` +
		`|(https?://[^\s<>()\[\]` + "`" + `]*[^\s<>()\[\]` + "`" + `.,;:!?'"])` +
		`|\*\*([^*]+)\*\*` +
		`|~~([^~]+)~~` +
		`|\*([^*\s](?:[^*]*[^*\s])?)\*`)
	mdHead    = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	mdBullet  = regexp.MustCompile(`^(\s*)[-*]\s+(.*)$`)
	mdNumber  = regexp.MustCompile(`^(\s*)(\d+[.)])\s+(.*)$`)
	mdOnlyBld = regexp.MustCompile(`^\*\*([^*]+)\*\*:?$`)
)

// mdInline formats the inline Markdown of agent text: `code` in the code accent, links
// underlined and clickable, **bold**, *italic*, and ~~strike~~.
func mdInline(s string) string { return mdInlineIn(s, lipgloss.NewStyle()) }

// mdInlineIn is mdInline for text in a base style, such as an amber question: plain text
// keeps the base style around each formatted span.
func mdInlineIn(s string, base lipgloss.Style) string {
	var b strings.Builder
	last := 0
	for _, m := range mdCode.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(mdSpans(s[last:m[0]], base))
		b.WriteString(stCode.Render(s[m[2]:m[3]]))
		last = m[1]
	}
	b.WriteString(mdSpans(s[last:], base))
	return b.String()
}

// mdSpans formats the text between code spans.
func mdSpans(s string, base lipgloss.Style) string {
	plain := func(t string) string {
		if t == "" {
			return ""
		}
		return base.Render(t)
	}
	var b strings.Builder
	last := 0
	for _, m := range mdSpan.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(plain(s[last:m[0]]))
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return s[m[2*i]:m[2*i+1]]
		}
		switch {
		case g(1) != "":
			b.WriteString(hyperlink(g(2), stLink.Render(g(1))))
		case g(3) != "":
			b.WriteString(hyperlink(g(3), stLink.Render(g(3))))
		case g(4) != "":
			b.WriteString(base.Bold(true).Render(g(4)))
		case g(5) != "":
			b.WriteString(base.Strikethrough(true).Render(g(5)))
		case g(6) != "":
			b.WriteString(base.Italic(true).Render(g(6)))
		}
		last = m[1]
	}
	b.WriteString(plain(s[last:]))
	return b.String()
}

// hyperlink makes text a terminal hyperlink (OSC 8) to url. Terminals without hyperlinks
// show the text alone.
func hyperlink(url, text string) string {
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// mdLines lays out a little Markdown at width w, indented by two: headings and lines in
// bold, bullets with a hanging indent, code blocks in the dim code accent and unwrapped,
// and inline Markdown as mdInline formats it.
func mdLines(text string, w int) []string {
	var out []string
	code := false
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		l = strings.TrimRight(l, " \t")
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			code = !code
			continue
		}
		switch {
		case code:
			out = append(out, "    "+stCodeBlock.Render(l))
		case strings.TrimSpace(l) == "":
			out = append(out, "")
		case mdHead.MatchString(l):
			out = append(out, hang("", "", stBold.Render(mdHead.FindStringSubmatch(l)[1]), w, "  ")...)
		case mdOnlyBld.MatchString(l):
			out = append(out, hang("", "", stBold.Render(mdOnlyBld.FindStringSubmatch(l)[1]), w, "  ")...)
		case mdBullet.MatchString(l):
			g := mdBullet.FindStringSubmatch(l)
			ind := strings.Repeat(" ", min(len(g[1]), 6))
			out = append(out, hang(ind+"• ", ind+"  ", mdInline(g[2]), w, "  ")...)
		case mdNumber.MatchString(l):
			g := mdNumber.FindStringSubmatch(l)
			ind := strings.Repeat(" ", min(len(g[1]), 6))
			out = append(out, hang(ind+g[2]+" ", ind+strings.Repeat(" ", len(g[2])+1), mdInline(g[3]), w, "  ")...)
		default:
			out = append(out, hang("", "", mdInline(strings.TrimSpace(l)), w, "  ")...)
		}
	}
	return out
}

// hang wraps text at width w after a margin: the first line starts with first, the
// others with rest, so a list item's text lines up under its first word.
func hang(first, rest, text string, w int, margin string) []string {
	fw := max(w-lipgloss.Width(margin)-lipgloss.Width(first), 10)
	lines := strings.Split(ansi.Wrap(text, fw, " "), "\n")
	out := []string{margin + first + lines[0]}
	if len(lines) > 1 {
		rw := max(w-lipgloss.Width(margin)-lipgloss.Width(rest), 10)
		for _, l := range strings.Split(ansi.Wrap(strings.Join(lines[1:], " "), rw, " "), "\n") {
			out = append(out, margin+rest+l)
		}
	}
	return out
}

// toolName is a tool's name without its MCP prefix: mcp__playwright__browser_click is
// "browser click".
func toolName(t string) string {
	if rest, ok := strings.CutPrefix(t, "mcp__"); ok {
		if _, name, ok := strings.Cut(rest, "__"); ok {
			name = strings.Replace(name, "take_screenshot", "screenshot", 1)
			return strings.ReplaceAll(name, "_", " ")
		}
	}
	return t
}

// toolCall is the one part of a tool's input that says what the call did.
func toolCall(e store.Egress, runDir, cwd string) string {
	var in map[string]any
	if json.Unmarshal([]byte(e.Input), &in) != nil {
		return e.Input
	}
	str := func(k string) string { s, _ := in[k].(string); return s }
	home, _ := os.UserHomeDir()
	path := func(p string) string {
		for _, pre := range []string{runDir + "/", "/private" + runDir + "/"} {
			if runDir != "" && strings.HasPrefix(p, pre) {
				return "run/" + strings.TrimPrefix(p, pre)
			}
		}
		for _, pre := range []string{cwd + "/", "/private" + cwd + "/"} {
			if cwd != "" && strings.HasPrefix(p, pre) {
				return strings.TrimPrefix(p, pre)
			}
		}
		if home != "" && strings.HasPrefix(p, home+"/") {
			return "~/" + strings.TrimPrefix(p, home+"/")
		}
		return p
	}
	for _, k := range []string{"command", "url", "element", "function", "query", "pattern", "skill", "prompt"} {
		if s := str(k); s != "" {
			return s
		}
	}
	for _, k := range []string{"file_path", "path"} {
		if s := str(k); s != "" {
			return path(s)
		}
	}
	if wd, ok := in["width"].(float64); ok {
		if ht, ok := in["height"].(float64); ok {
			return fmt.Sprintf("%g × %g", wd, ht)
		}
	}
	if fp, _ := in["fullPage"].(bool); fp {
		return "full page"
	}
	if len(in) == 0 {
		return ""
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %v", k, in[k]))
	}
	return strings.Join(parts, " · ")
}

// toolRows are the rows of the Tools tab, and the detail of the selected row.
// runCwd is the working directory of the run's job, from its job file.
func (m model) runCwd() string {
	if m.data.spec != nil {
		return strings.TrimRight(m.data.spec.Cwd, "/")
	}
	return ""
}

func (m model) toolRows() ([]string, []string) {
	a := m.toolsShown()
	dir, cwd := "", m.runCwd()
	if m.data.run != nil {
		dir = m.data.run.Dir
	}
	nameW := 4
	for _, e := range a {
		nameW = max(nameW, lipgloss.Width(toolName(e.Tool)))
	}
	nameW = min(nameW, 20)
	c := m.cur()
	var rows, detail []string
	for i, e := range a {
		glyph := "  "
		switch {
		case refused(e):
			glyph = stRed.Render("✗") + " "
		case e.Decision == "allow-egress" || e.Decision == "grant":
			glyph = stViolet.Render("↗") + " "
		}
		call := toolCall(e, dir, cwd)
		name := cell(fit(toolName(e.Tool), nameW), nameW+2)
		lead := glyph + stDim.Render(cell(time.Unix(e.At, 0).Format("15:04:05"), 10))
		var line string
		switch {
		case refused(e):
			line = lead + stRed.Render(name) + call
		case routine(e, dir):
			line = lead + stDim.Render(name+call)
		default:
			line = lead + name + call
		}
		rows = append(rows, row(i == c, m.w, line))
		if i == c {
			// An allowed call has a dock only when its row cuts the call.
			cut := lipgloss.Width(line) > m.w-2
			if refused(e) || e.Decision == "allow-egress" || e.Decision == "grant" || cut {
				detail = toolDetail(e, dir, cwd, m.w, cut)
			}
		}
	}
	return rows, detail
}

// toolDetail is the dock of the selected tool call. A refusal shows its rule and reason;
// an allowed call only what its row cuts: the whole input.
func toolDetail(e store.Egress, dir, cwd string, w int, cut bool) []string {
	full := e.Tool
	if c := toolCall(e, dir, cwd); c != "" {
		full += " · " + c
	}
	if e.Agent != "" {
		full += " · subagent " + e.Agent
	}
	var out []string
	switch {
	case refused(e):
		head := stRed.Render("✗ refused")
		if e.Rule != "" {
			head += stDim.Render(" · rule " + e.Rule)
		}
		out = append(out, " "+head)
		if e.Reason != "" {
			out = append(out, wrap(e.Reason, w-2, "   ")...)
		}
	case e.Decision == "allow-egress":
		out = append(out, " "+stViolet.Render("↗ allowed, sends data off this machine")+stDim.Render(" · rule "+e.Rule))
	case e.Decision == "grant":
		out = append(out, " "+stViolet.Render("↗ allowed with a secret")+stDim.Render(" · rule "+e.Rule))
	}
	if !cut && e.Agent == "" {
		return out
	}
	for i, l := range wrap(stDim.Render(full), w-2, "   ") {
		if i == 2 {
			break
		}
		if len(out) > 0 {
			l = metaMark + l
		}
		out = append(out, l)
	}
	return out
}

// runStatusLine is the last call of a running run, under the Message pane. It changes in
// place and moves nothing.
func (m model) runStatusLine() string {
	a := m.runAudit()
	if len(a) == 0 {
		return " " + stDim.Render("waiting for the first call")
	}
	e := a[len(a)-1]
	s := stBlue.Render("→ " + toolName(e.Tool))
	if refused(e) {
		s = stRed.Render("✗ " + toolName(e.Tool))
	}
	if c := toolCall(e, m.data.run.Dir, m.runCwd()); c != "" {
		s += " " + stDim.Render(short(c, 70))
	}
	return " " + s + stDim.Render(" · "+ago(e.At))
}

func (m model) viewRun() string {
	rd := m.data.run
	if rd == nil {
		return " loading…"
	}
	var b strings.Builder
	for _, l := range m.runHead() {
		b.WriteString(l + "\n")
	}
	b.WriteString("\n" + m.runTabLine() + "\n")
	b.WriteString(" " + stDim.Render(strings.Repeat("─", max(m.w-2, 1))) + "\n")
	switch m.runTab {
	case runTools:
		rows, detail := m.toolRows()
		if len(rows) == 0 {
			msg := "No tool calls yet."
			if m.filter != "" {
				msg = "No tool call matches the filter. / changes it."
			}
			b.WriteString("  " + stDim.Render(msg) + "\n")
			return b.String()
		}
		b.WriteString(listMark + "\n" + strings.Join(rows, "\n") + "\n")
		if len(detail) > 0 {
			b.WriteString(dock + "\n" + strings.Join(detail, "\n") + "\n")
		}
		return b.String()
	case runItemsTab:
		return b.String() + m.runItemList()
	}
	// The Message pane: a fixed window from the scroll offset, top-anchored.
	lines := m.messageLines()
	room := m.runRoom()
	running := rd.Run.Status == store.RunRunning
	if running {
		room -= 2
	}
	off := min(m.cur(), max(len(lines)-room, 0))
	latest := ""
	if running && len(lines) > off+room && len(m.data.msg.Notes) > 0 {
		n := m.data.msg.Notes[len(m.data.msg.Notes)-1]
		first, _, _ := strings.Cut(strings.TrimSpace(n), "\n")
		latest = " " + stDim.Render("latest note ") + fit(mdInline(first), m.w-15)
	}
	view := lines[off:]
	if len(view) > room {
		view = view[:room-1]
		rest := len(lines) - off - len(view)
		view = append(view, rcell(stDim.Render(fmt.Sprintf("↓ %d more lines", rest)), m.w-2))
	}
	if off > 0 && len(view) > 0 {
		view[0] = rcell(stDim.Render(fmt.Sprintf("↑ %d more lines", off)), m.w-2)
	}
	for len(view) < room {
		view = append(view, "")
	}
	b.WriteString(strings.Join(view, "\n") + "\n")
	if running {
		b.WriteString(latest + "\n" + m.runStatusLine() + "\n")
	}
	return b.String()
}

// runItemList is the Items tab: the run's items, the ones that need you first.
func (m model) runItemList() string {
	var b strings.Builder
	c := m.cur()
	its := m.runItems()
	nameW := 8
	for _, it := range its {
		nameW = max(nameW, lipgloss.Width(itemName(it)))
	}
	nameW = min(nameW, max(m.w/2-20, 12))
	b.WriteString(listMark + "\n")
	var detail []string
	for i, it := range its {
		line := itemGlyph(it.Status) + " " + cell(itemName(it), nameW) + "  " + cell(statusWord(it.Status), 10) + stDim.Render(it.SourceID)
		if settled(it.Status) {
			line = stDim.Render(ansi.Strip(line))
		}
		b.WriteString(row(i == c, m.w, line) + "\n")
		if i == c {
			detail = itemDetail(it, m.w, nil)
		}
	}
	if len(detail) > 0 {
		b.WriteString(dock + "\n" + strings.Join(detail, "\n") + "\n")
	}
	return b.String()
}

// runActionItem is the item that the run screen's item keys act on: the selected one in
// the Items tab, else the first one that needs you.
func (m model) runActionItem() (store.Item, bool) {
	its := m.runItems()
	if m.runTab == runItemsTab {
		if c := m.cur(); c < len(its) {
			return its[c], true
		}
		return store.Item{}, false
	}
	for _, it := range its {
		if it.Status == store.Waiting || it.Status == store.Unsure || it.Status == store.Stuck {
			return it, true
		}
	}
	if len(its) == 1 {
		return its[0], true
	}
	return store.Item{}, false
}
