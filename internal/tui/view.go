package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func jobPath(name string) string { return filepath.Join(paths.JobsDir(), name+".yaml") }

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(fit(m.header(), m.w) + "\n")
	b.WriteString(stDim.Render(strings.Repeat("─", m.w)) + "\n")
	var body string
	switch {
	case m.err != nil:
		body = m.viewNoDaemon()
	case m.help:
		body = m.viewHelp()
	default:
		switch m.screen {
		case scJobs:
			body = m.viewJobs()
		case scJob:
			body = m.viewJob()
		case scRun:
			body = m.viewRun()
		case scInbox:
			body = m.viewInbox()
		case scStats:
			body = m.viewStats()
		case scRuns:
			body = m.viewRuns()
		case scSettings:
			body = m.viewSettings()
		case scCard:
			body = m.viewCard()
		}
	}
	keyLines := m.footer()
	// A screen too short for the whole key bar keeps its first lines: the actions.
	if n := max(m.h-4, 1); len(keyLines) > n {
		keyLines = keyLines[:n]
	}
	top, docked, _ := strings.Cut(strings.TrimRight(body, "\n"), dock+"\n")
	var detail []string
	if docked != "" {
		detail = strings.Split(docked, "\n")
	}
	// Header and its rule, the tooltip, the footer rule, and the key lines. The detail
	// block sits at the bottom of the content, next to the tooltip and the keys.
	room := max(m.h-4-len(keyLines), 0)
	lines := layout(strings.Split(top, "\n"), detail, room)
	if len(lines) > room {
		lines = lines[:room]
	}
	for i, l := range lines {
		lines[i] = fit(l, m.w)
	}
	b.WriteString(strings.Join(lines, "\n") + "\n")
	b.WriteString(m.tooltip() + "\n")
	b.WriteString(stDim.Render(strings.Repeat("─", m.w)) + "\n")
	b.WriteString(strings.Join(keyLines, "\n"))
	out := b.String()
	if m.form != nil {
		out = m.overlayForm(out)
	}
	return clip(out, m.w, m.h)
}

// clip cuts a screen to h lines of at most w columns.
func clip(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:max(h, 1)]
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = fit(l, w)
		}
	}
	return strings.Join(lines, "\n")
}

// fit cuts styled text to w terminal columns, on one line.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(flat(s), w, "…")
}

// oneLine turns each line break and tab into a space.
var oneLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// flat puts text on one line, so that a row of a list stays one line.
func flat(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	return oneLine.Replace(s)
}

// noTabs turns each tab and carriage return into a space and keeps the line breaks.
var noTabs = strings.NewReplacer("\r\n", "\n", "\r", " ", "\t", " ")

// cell fits styled text into exactly w columns.
func cell(s string, w int) string {
	s = fit(s, w)
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// wrap breaks text into lines of at most w columns, each after an indent.
func wrap(s string, w int, indent string) []string {
	w -= lipgloss.Width(indent)
	if w < 10 {
		w = 10
	}
	var out []string
	for _, l := range strings.Split(ansi.Wrap(noTabs.Replace(s), w, " "), "\n") {
		out = append(out, indent+l)
	}
	return out
}

// harnessDown reports whether a harness failed its health check: then every run of its
// jobs waits, and that outranks everything else on the screen.
func (m model) harnessDown() bool {
	hh, ok := m.data.status["harness_holds"].(map[string]any)
	return ok && len(hh) > 0
}

func (m model) header() string {
	s := m.data.status
	runs, maxRuns, queued := 0, 4, 0
	if s != nil {
		if v, ok := s["runs"].(float64); ok {
			runs = int(v)
		}
		if v, ok := s["max_runs"].(float64); ok {
			maxRuns = int(v)
		}
	}
	if q := m.data.queue; q != nil {
		runs, maxRuns, queued = q.Running, q.Slots, q.Queued
	}
	left := stBold.Render("cue") + stDim.Render(fmt.Sprintf("  %d jobs", len(m.data.jobs)))
	if runs > 0 {
		left += stDim.Render(" · ") + stBlue.Render(fmt.Sprintf("%d/%d running", runs, maxRuns))
	}
	if queued > 0 {
		left += stDim.Render(fmt.Sprintf(" · %d queued", queued))
	}
	var right string
	rows := m.inboxRows()
	asks := false
	for _, r := range rows {
		asks = asks || r.Kind == "needs_you" || r.Kind == "unsure"
	}
	switch n := len(rows); {
	case m.err != nil:
		right = stRed.Render("✗ daemon not running")
	case n > 0 && m.screen == scInbox:
		right = stDim.Render(fmt.Sprintf("◆ %d in inbox", n))
	case n > 0 && asks:
		right = stAmber.Bold(!m.harnessDown()).Render(fmt.Sprintf("◆ %d in inbox", n)) + stDim.Render("  i")
	case n > 0:
		right = stRed.Bold(!m.harnessDown()).Render(fmt.Sprintf("◆ %d in inbox", n)) + stDim.Render("  i")
	default:
		right = stDim.Render("inbox empty")
	}
	if s != nil {
		if hh, ok := s["harness_holds"].(map[string]any); ok && len(hh) > 0 {
			var names []string
			for h := range hh {
				names = append(names, h)
			}
			sort.Strings(names)
			warn := "  " + stRed.Bold(true).Render("▲ "+strings.Join(names, ", ")+" unhealthy") + stDim.Render("  h")
			if lipgloss.Width(left+warn+right)+2 <= m.w {
				left += warn
			}
		}
	}
	gap := m.w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + right
}

// key is one entry of the key bar.
type key struct{ k, label string }

// keys returns the actions that apply to the selection, the first one primary, and the
// navigation keys of the screen.
func (m model) keys() (acts, nav []key) {
	acts, nav = m.baseKeys()
	// A job row lists v (card) when the bar still fits on one line; ? lists it always.
	if m.screen == scJobs {
		if r, ok := m.selRow(); ok && r.head == nil && r.job != nil && r.job.Loaded {
			with := append(slices.Clone(acts), key{"v", "card"})
			if barWidth(with, nav) <= m.w-1 {
				acts = with
			}
		}
	}
	// The Jobs tab lists , (settings) when the bar still fits on one line; ? lists it always.
	if m.screen == scJobs && m.w >= 100 {
		var with []key
		for _, k := range nav {
			if k.k == "?" {
				with = append(with, key{",", "settings"})
			}
			with = append(with, k)
		}
		if barWidth(acts, with) <= m.w-1 {
			nav = with
		}
	}
	return acts, nav
}

// barWidth is the width of a key bar that shows the actions and the navigation keys on one line.
func barWidth(acts, nav []key) int {
	var a, n []string
	for _, k := range acts {
		a = append(a, "["+k.k+"] "+k.label)
	}
	for _, k := range nav {
		n = append(n, k.k+" "+k.label)
	}
	one := strings.Join(a, "  ")
	if one != "" {
		one += "     "
	}
	return lipgloss.Width(one + strings.Join(n, "  "))
}

func (m model) baseKeys() (acts, nav []key) {
	switch m.screen {
	case scSettings:
		return m.settingsKeys()
	case scCard:
		label := "full"
		if m.cardFull {
			label = "short"
		}
		return []key{{"f", label}}, []key{{"j/k", "scroll"}, {"esc", m.escLabel()}, {"?", "keys"}}
	case scRuns:
		// The header shows the inbox and its key, so i is not repeated here.
		nav = []key{{"tab", "jobs"}, {"/", "filter"}, {"s", "stats"}, {"?", "keys"}, {"q", "quit"}}
		if rs := m.runList(); m.cur() < len(rs) {
			acts = append([]key{{"⏎", "open"}}, dropKey(runKeys(rs[m.cur()]), "⏎")...)
		}
	case scJobs:
		nav = []key{{"tab", "runs"}, {"s", "stats"}, {"N", "new"}, {"?", "keys"}, {"q", "quit"}}
		if m.w < 100 {
			// Narrow: N and q still work, and ? lists them; the bar keeps to one line.
			nav = []key{{"tab", "runs"}, {"s", "stats"}, {"?", "keys"}}
		}
		if r, ok := m.selRow(); ok && r.head != nil {
			return headKeys(r.group), nav
		}
		j, ok := m.selJob()
		if !ok {
			return []key{{"N", "new job"}}, []key{{"tab", "runs"}, {"?", "keys"}, {"q", "quit"}}
		}
		switch {
		case !j.Loaded:
			acts = []key{{"e", "edit"}, {"D", "delete"}}
		case len(j.State.Holds) > 0:
			acts = []key{{"h", "clear hold"}, {"e", "edit"}}
		case j.State.Paused:
			acts = []key{{"u", "resume"}, {"n", "run once"}}
		case j.Manual:
			acts = []key{{"n", "run"}, {"p", "pause"}}
		default:
			acts = []key{{"n", "run now"}, {"c", "check"}, {"p", "pause"}}
		}
		if j.Loaded {
			acts = append(acts, key{"⏎", "open"})
		}
	case scJob:
		nav = []key{{"tab", "next tab"}, {"/", "filter"}, {"esc", m.escLabel()}, {"?", "keys"}}
		switch m.tab {
		case tabRuns:
			if rs := m.runList(); m.cur() < len(rs) {
				// The same list as the top Runs tab, with the same primary key.
				acts = append([]key{{"⏎", "open"}}, dropKey(runKeys(rs[m.cur()]), "⏎")...)
			} else {
				acts = []key{{"n", "run now"}}
			}
		case tabItems:
			if is := m.filteredItems(); m.cur() < len(is) {
				acts = itemKeys(is[m.cur()])
			}
		case tabSpec:
			acts = []key{{"e", "edit the file"}}
			nav = []key{{"tab", "next tab"}, {"j/k", "scroll"}, {"esc", m.escLabel()}, {"?", "keys"}}
		default:
			acts = []key{{"c", "check"}, {"n", "run now"}}
		}
	case scRun:
		next := "tools"
		if m.runTab == runTools {
			next = "message"
			if len(m.runTabs()) > 2 {
				next = "items"
			}
		}
		move := key{"j/k", "scroll"}
		if m.runTab != runMessage {
			move = key{"j/k", "move"}
		}
		nav = []key{{"tab", next}, move, {"esc", m.escLabel()}, {"?", "keys"}}
		if m.runTab == runTools {
			nav = []key{{"tab", next}, move, {"/", "filter"}, {"esc", m.escLabel()}, {"?", "keys"}}
		}
		if rd := m.data.run; rd != nil {
			if it, ok := m.runActionItem(); ok && it.Status != store.Done {
				acts = dropKey(itemKeys(it), "⏎")
			}
			if len(acts) == 0 {
				acts = dropKey(runKeys(rd.Run), "⏎")
			}
			if rd.Run.Status != store.RunRunning {
				acts = append(acts, key{"L", "log"})
			}
		}
	case scStats:
		acts = m.statsKeys()
		nav = []key{{"f", "period"}, {"/", "filter"}, {"esc", m.escLabel()}, {"?", "keys"}}
	case scInbox:
		nav = []key{{"/", "filter"}, {"esc", m.escLabel()}, {"?", "keys"}}
		if rows := m.filteredInbox(); m.cur() < len(rows) {
			r := rows[m.cur()]
			switch r.Kind {
			case "needs_you":
				acts = []key{{"r", "reply"}, {"⏎", "open run"}, {"d", "dismiss"}}
			case "unsure":
				acts = []key{{"R", "run again"}, {"d", "dismiss"}}
			case "stuck":
				acts = []key{{"R", "retry"}, {"L", "log"}, {"d", "dismiss"}}
			case "hold":
				acts = []key{{"h", "clear hold"}, {"e", "edit"}}
			case "invalid":
				acts = []key{{"e", "edit"}, {"D", "delete"}}
			case "reply_failed":
				acts = []key{{"⏎", "open run"}, {"d", "dismiss"}}
			case "ended_failed":
				acts = []key{{"R", "retry"}}
			case "leaked":
				acts = []key{{"L", "log"}}
			case "harness":
			default:
				acts = []key{{"⏎", "open"}, {"d", "dismiss"}}
			}
			if r.Run != "" && (r.Kind == "unsure" || r.Kind == "stuck") {
				acts = append(acts, key{"⏎", "open run"})
			}
		}
	}
	return acts, nav
}

func runKeys(r store.Run) []key {
	switch {
	case r.Status == store.RunRunning && r.Kind == store.KindAttach:
		// An attach is a person in the session already: there is nothing to take over.
		return []key{{"⏎", "watch"}, {"x", "cancel"}}
	case r.Status == store.RunRunning:
		return []key{{"⏎", "watch"}, {"T", "take over"}, {"x", "cancel"}}
	case r.NeedsYou:
		return []key{{"r", "reply"}, {"⏎", "open"}, {"a", "attach"}}
	case r.Status == store.RunFailed || r.Status == store.RunCanceled:
		return []key{{"R", "retry"}, {"⏎", "open"}, {"a", "attach"}}
	}
	return []key{{"⏎", "open"}, {"a", "attach"}}
}

func itemKeys(it store.Item) []key {
	switch it.Status {
	case store.Waiting:
		return []key{{"r", "reply"}, {"d", "dismiss"}}
	case store.Unsure:
		return []key{{"R", "run again"}, {"d", "dismiss"}}
	case store.Stuck:
		return []key{{"R", "retry"}, {"d", "dismiss"}}
	case store.Preparing:
		return []key{{"R", "retry"}, {"d", "dismiss"}}
	}
	if it.Hook == "ended" && it.HookAttempts >= store.MaxEndedTries {
		return []key{{"R", "retry"}}
	}
	if it.RunID != "" {
		return []key{{"⏎", "open run"}}
	}
	return nil
}

func dropKey(ks []key, k string) []key {
	var out []key
	for _, x := range ks {
		if x.k != k {
			out = append(out, x)
		}
	}
	return out
}

// footer is the key bar: the actions for the selection, the first one bold, then the
// screen's navigation keys, dim. It wraps instead of hiding keys.
func (m model) footer() []string {
	if m.help {
		if m.helpScroll() > 0 {
			return []string{fit(stDim.Render("j/k scroll · any other key closes the help"), m.w)}
		}
		return []string{fit(stDim.Render("any key closes the help"), m.w)}
	}
	acts, nav := m.keys()
	var a, n []string
	for i, k := range acts {
		s := "[" + k.k + "] " + k.label
		if i == 0 {
			s = stBold.Render(s)
		}
		a = append(a, s)
	}
	for _, k := range nav {
		n = append(n, stDim.Render(k.k+" "+k.label))
	}
	// The actions and the navigation keys share a line when they fit; otherwise each
	// group gets its own lines, so that no key is left alone on a line.
	one := strings.Join(a, "  ")
	if one != "" {
		one += "     "
	}
	one += strings.Join(n, "  ")
	if lipgloss.Width(one) <= m.w-1 {
		return []string{one}
	}
	// The Stats page keeps one key line, so that a short screen keeps its rows: the
	// navigation keys give way, the filter first, and "? keys" stays.
	if m.screen == scStats {
		for _, drop := range []string{"/", "f", "esc"} {
			for i, k := range nav {
				if k.k == drop {
					nav = append(nav[:i:i], nav[i+1:]...)
					n = append(n[:i:i], n[i+1:]...)
					break
				}
			}
			one = strings.Join(a, "  ") + "     " + strings.Join(n, "  ")
			if lipgloss.Width(one) <= m.w-1 {
				return []string{one}
			}
		}
	}
	return append(wrapParts(a, m.w-1), wrapParts(n, m.w-1)...)
}

func wrapParts(parts []string, w int) []string {
	var lines []string
	cur := ""
	for _, p := range parts {
		if cur != "" && lipgloss.Width(cur)+2+lipgloss.Width(p) > w {
			lines = append(lines, fit(cur, w))
			cur = ""
		}
		if cur != "" {
			cur += "  "
		}
		cur += p
	}
	if cur != "" {
		lines = append(lines, fit(cur, w))
	}
	return lines
}

// escLabel names where esc goes.
func (m model) escLabel() string {
	if m.filter != "" {
		return "clear filter"
	}
	if m.screen == scStats && len(m.sback) > 0 {
		up := m.sback[len(m.sback)-1]
		return "by " + pivotNames[up.Pivot]
	}
	if len(m.back) > 0 {
		switch m.back[len(m.back)-1] {
		case scJobs:
			return "jobs"
		case scInbox:
			return "inbox"
		case scJob:
			return fit(m.job, 24)
		case scRuns:
			return "runs"
		}
	}
	return "back"
}

// filterTag is the filter as the title line shows it.
func (m model) filterTag() string {
	if m.filter == "" {
		return ""
	}
	return stDim.Render("  filter ") + stBold.Render(m.filter)
}

// tooltip is the line at the bottom of the content: the last message for a few seconds,
// otherwise one sentence about the selected row.
func (m model) tooltip() string {
	if m.flash != "" && time.Since(m.flashAt) < 8*time.Second {
		switch {
		case m.flashErr:
			return stRed.Render(fit("✗ "+m.flash, m.w-1))
		case m.flashNote:
			return fit(m.flash, m.w-1)
		}
		return fit(stGreen.Render("✓ ")+m.flash, m.w-1)
	}
	return stDim.Render(fit(m.hint(), m.w-1))
}

// hint names a consequence of the selection that the screen does not show, or nothing.
func (m model) hint() string {
	if m.err != nil || m.help {
		return ""
	}
	c := m.cur()
	switch m.screen {
	case scJobs:
		if r, ok := m.selRow(); ok && r.head != nil {
			return ""
		}
		j, ok := m.selJob()
		switch {
		case !ok:
			return "N writes an example job and opens it in $EDITOR"
		case !j.Loaded:
			return "the job never runs until its file validates"
		case len(j.State.Holds) > 0:
			return "cue stopped the job; clearing the hold keeps your own pause"
		case j.State.Paused:
			return "the trigger does nothing until you resume the job"
		case j.Trigger == "webhook":
			return "the job runs when a webhook delivery comes in"
		case j.Manual && !j.Webhook:
			return "the job runs only when you start it"
		}
	case scJob:
		switch m.tab {
		case tabRuns:
			if rs := m.runList(); c < len(rs) {
				return runHint(rs[c])
			}
		case tabItems:
			if is := m.filteredItems(); c < len(is) {
				return itemHint(is[c])
			}
		case tabSpec:
			return "the daemon reloads the file on save; an invalid file keeps the last valid one running"
		case tabChecks:
			if rows := m.gateLog(); c < len(rows) && rows[c].hook != nil {
				return hookHint(*rows[c].hook)
			}
		}
	case scRuns:
		if rs := m.runList(); c < len(rs) {
			return runHint(rs[c])
		}
	case scRun:
		if it, ok := m.runActionItem(); ok {
			if h := itemHint(it); h != "" {
				return h
			}
		}
		if m.data.run != nil {
			return runHint(m.data.run.Run)
		}
	case scInbox:
		if rows := m.filteredInbox(); c < len(rows) {
			switch rows[c].Kind {
			case "needs_you":
				return ""
			case "unsure", "stuck":
				return "cue does not retry it by itself"
			case "ended_failed":
				return "cue item clean " + rows[c].Ref + " removes the folder without the hook"
			case "hold":
				return "clearing the hold keeps your own pause"
			}
		}
	}
	return ""
}

func runHint(r store.Run) string {
	switch {
	case r.NeedsYou:
		return "the question is in the inbox too · r replies here"
	case r.Status == store.RunFailed || r.Status == store.RunCanceled:
		return "retry puts its unfinished items back to ready"
	}
	return ""
}

// itemHint is the detail line of an item: what its status means, and its counters
// ("counters CUE-33#212 fixes 2/3").
func itemHint(it store.Item) string {
	h := itemStatusHint(it)
	lines := it.CounterLines()
	if len(lines) == 0 {
		return h
	}
	c := "counters " + strings.Join(lines, ", ")
	if h == "" {
		return c
	}
	return h + " · " + c
}

func itemStatusHint(it store.Item) string {
	logs := " · cue logs item:" + it.ID + " shows the output"
	if it.Hook == "ended" && it.HookError != "" {
		if it.HookAttempts >= store.MaxEndedTries {
			return it.HookError + " · R runs it again; cue item clean item:" + it.ID + " removes the folder without it" + logs
		}
		return it.HookError + " · next try " + until(it.HookNextAt) + logs
	}
	switch it.Status {
	case store.Preparing:
		if it.HookError != "" {
			return fmt.Sprintf("%s (try %d) · next try %s · R tries now%s", it.HookError, it.Attempts, until(it.HookNextAt), logs)
		}
		return "the gate prepares the item's folder before its first run"
	case store.Unsure:
		return "it may have had its side effects; cue does not retry it by itself"
	case store.Stuck:
		return "cue does not retry it by itself"
	}
	return ""
}

func (m model) viewNoDaemon() string {
	return "\n  " + stBold.Render("The cue daemon is not running.") + "\n\n" +
		"  Install it as a background service:  cue daemon install\n" +
		"  Or run it in a terminal:             cue daemon\n\n" +
		stDim.Render("  "+fmt.Sprint(m.err))
}

// listMark marks where a screen's list rows start; the rows after it scroll.
const listMark = "\x00list"

// metaMark and lowMark mark the detail lines that give way first when the screen is
// short: the meta line, then the body lines after the first.
const (
	metaMark = "\x01"
	lowMark  = "\x02"
)

// layout fits the content into room lines. The list keeps the selected row in view and
// says how many rows it hides above and below. The detail block gives way first: its
// meta line, then its later body lines, so that the title and the reason stay.
func layout(top, detail []string, room int) []string {
	var fixed, rows []string
	if i := indexOf(top, listMark); i >= 0 {
		fixed, rows = top[:i], top[i+1:]
		for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
			rows = rows[:len(rows)-1]
		}
	} else {
		fixed = top
	}
	minRows := min(len(rows), 3)
	for len(fixed)+minRows+len(detail) > room {
		if i := lastWith(detail, metaMark); i >= 0 {
			detail = append(detail[:i], detail[i+1:]...)
		} else if i := lastWith(detail, lowMark); i >= 0 {
			detail = append(detail[:i], detail[i+1:]...)
		} else if len(detail) > 2 {
			detail = detail[:len(detail)-1]
		} else {
			break
		}
	}
	for i, l := range detail {
		detail[i] = strings.TrimLeft(l, metaMark+lowMark)
	}
	avail := room - len(fixed) - len(detail)
	if avail < 1 {
		// Nothing fits beside the detail block: the list wins.
		detail = nil
		avail = room - len(fixed)
	}
	rows = window(rows, avail)
	out := append(append([]string{}, fixed...), rows...)
	if len(out) > room-len(detail) {
		out = out[:max(room-len(detail), 0)]
	}
	for len(out)+len(detail) < room {
		out = append(out, "")
	}
	return append(out, detail...)
}

// window shows at most n of the rows, with the selected row in view, and a dim count
// of the rows it hides above and below.
func window(rows []string, n int) []string {
	if len(rows) <= n || n <= 0 {
		return rows
	}
	sel := max(indexWith(rows, "▌"), 0)
	more := func(arrow string, k int) string { return "   " + stDim.Render(fmt.Sprintf("%s %d more", arrow, k)) }
	if n == 1 {
		return rows[sel : sel+1]
	}
	if n == 2 {
		above, below := sel, len(rows)-sel-1
		var parts []string
		if above > 0 {
			parts = append(parts, fmt.Sprintf("↑ %d", above))
		}
		if below > 0 {
			parts = append(parts, fmt.Sprintf("↓ %d", below))
		}
		return []string{rows[sel], "   " + stDim.Render(strings.Join(parts, "  ")+" more")}
	}
	off := 0
	size := n - 1 // a line for "↓ N more"
	if sel >= size {
		size = n - 2 // and one for "↑ N more"
		off = min(sel-size+1, len(rows)-size)
	}
	out := []string{}
	if off > 0 {
		out = append(out, more("↑", off))
	}
	if off+size >= len(rows) && off > 0 {
		size = len(rows) - off
	}
	out = append(out, rows[off:off+size]...)
	if rest := len(rows) - off - size; rest > 0 {
		out = append(out, more("↓", rest))
	}
	return out
}

func indexOf(lines []string, s string) int {
	for i, l := range lines {
		if l == s {
			return i
		}
	}
	return -1
}

func indexWith(lines []string, s string) int {
	for i, l := range lines {
		if strings.Contains(l, s) {
			return i
		}
	}
	return -1
}

func lastWith(lines []string, prefix string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], prefix) {
			return i
		}
	}
	return -1
}

// dock separates a screen's list from its detail block. View puts the detail block at
// the bottom of the content, directly above the tooltip and the keys.
const dock = "\x00dock"

// row renders a list row. The selected row gets a cursor bar and a background on every
// cell, with dim text lifted so that it stays readable on the background.
func row(sel bool, w int, s string) string {
	if !sel {
		return " " + fit(s, w-1)
	}
	s = cell("▌"+s, w)
	if selOn == "" {
		return s
	}
	s = strings.ReplaceAll(s, dimCode, dimSelCode)
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+selOn)
	return selOn + s + "\x1b[0m"
}

// head renders a column header row, aligned with row.
func head(s string) string { return " " + stDim.Render(s) }

// rcell right-aligns text in w columns.
func rcell(s string, w int) string {
	s = fit(s, w)
	if pad := w - lipgloss.Width(s); pad > 0 {
		s = strings.Repeat(" ", pad) + s
	}
	return s
}

// spinner is a frame that changes every time the screen refreshes.
func spinner() string {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	return frames[(time.Now().Unix()/2)%int64(len(frames))]
}

// ago writes a past time as "2m ago".
func ago(ts int64) string {
	if ts == 0 {
		return ""
	}
	return short2(time.Since(time.Unix(ts, 0))) + " ago"
}

// until writes a future time as "in 7m", or "now".
func until(ts int64) string {
	d := time.Until(time.Unix(ts, 0))
	if d < 30*time.Second {
		return "now"
	}
	return "in " + short2(d)
}

func short2(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// block is the detail block of the selection: a bold title, a dim meta line, and body
// lines under a hanging indent.
func block(w int, title, meta string, body ...string) []string {
	out := []string{" " + stBold.Render(title)}
	if meta != "" {
		out = append(out, metaMark+" "+stDim.Render(meta))
	}
	for i, b := range body {
		for _, l := range wrap(b, w-2, "   ") {
			if i > 0 {
				l = lowMark + l
			}
			out = append(out, l)
		}
	}
	return out
}

// jobGlyph is the state glyph of a job, in its colour.
func jobGlyph(j jobView) string {
	switch {
	case !j.Loaded:
		return stRed.Render("✗")
	case len(j.State.Holds) > 0 || len(j.State.Conditions) > 0:
		return stRed.Render("▲")
	case j.State.Paused:
		return stDim.Render("⏸")
	case j.Counts[store.Waiting] > 0:
		return stAmber.Render("?")
	case len(j.Running) > 0:
		return stBlue.Render(spinner())
	}
	return stGreen.Render("●")
}

// jobState is the state of a job in words, without glyphs.
func jobState(j jobView) string {
	if !j.Loaded {
		return "invalid"
	}
	var parts []string
	if j.State.Paused {
		parts = append(parts, "paused")
	}
	var hs []string
	for h := range j.State.Holds {
		hs = append(hs, h+" hold")
	}
	for c := range j.State.Conditions {
		hs = append(hs, c)
	}
	sort.Strings(hs)
	parts = append(parts, hs...)
	if len(parts) == 0 {
		if len(j.Running) > 0 {
			return "running"
		}
		return "active"
	}
	return strings.Join(parts, " · ")
}

// jobStatus is the STATE cell of a job: the exception in words, or for a healthy job
// when it checks next, so that the list shows that cue is alive.
func jobStatus(j jobView) string {
	switch {
	case !j.Loaded || j.State.Paused || len(j.State.Holds) > 0 || len(j.State.Conditions) > 0:
		return jobState(j)
	case j.Counts[store.Waiting] == 1:
		return stAmber.Render("waits for you")
	case j.Counts[store.Waiting] > 1:
		return stAmber.Render(fmt.Sprintf("%d wait for you", j.Counts[store.Waiting]))
	case len(j.Running) > 0 && j.Queued > 0:
		return stBlue.Render("running") + fmt.Sprintf(" · %d queued", j.Queued)
	case len(j.Running) > 0:
		return stBlue.Render("running")
	case j.Queued > 0 && !j.Manual && j.State.NextCheck > 0:
		return fmt.Sprintf("%d queued · next %s", j.Queued, until(j.State.NextCheck))
	case j.Queued > 0:
		return fmt.Sprintf("%d queued", j.Queued)
	case j.Manual && !j.Webhook:
		return stDim.Render("manual")
	case j.Trigger == "webhook":
		return stDim.Render("waits for webhooks")
	case j.State.NextCheck > 0:
		return "next " + until(j.State.NextCheck)
	}
	return "active"
}

// queueWhy says where a ready item waits in the queue and why, or "".
func (m model) queueWhy(it store.Item) string {
	if it.Status != store.Ready || m.data.queue == nil {
		return ""
	}
	for _, e := range m.data.queue.Entries {
		if e.Job != it.Job || e.Key != it.Key || e.Kind == daemon.QReply || e.Kind == daemon.QGate {
			continue
		}
		if e.Pos > 0 {
			return fmt.Sprintf("queued at position %d: %s", e.Pos, e.Why)
		}
		return "queued: " + e.Why
	}
	if it.NextAt > time.Now().Unix() {
		return "queued: retries " + until(it.NextAt)
	}
	return ""
}

// queueLine says how many of a job's items wait and why the first one waits.
func queueLine(j jobView) string {
	if j.Queued == 0 {
		return ""
	}
	s := fmt.Sprintf("%d queued", j.Queued)
	if j.QueuePos > 0 {
		return s + fmt.Sprintf(" · next at position %d: %s", j.QueuePos, j.QueueWhy)
	}
	return s + ": " + j.QueueWhy
}

func (m model) viewJobs() string {
	rows := m.jobRows()
	if len(rows) == 0 {
		return "\n  " + stBold.Render("No jobs yet.") + "\n\n" +
			"  A job runs a skill when a trigger fires and a gate reports work items.\n" +
			"  Jobs are YAML files in " + paths.JobsDir() + ". A new job starts paused.\n\n" +
			"  " + stBold.Render("[N]") + " new job: write an example and open it in $EDITOR"
	}
	cost, last := false, false
	nameW, trigW, stateW := 3, 7, 5
	for _, j := range m.data.jobs {
		cost = cost || j.CostToday > 0 || j.DailyCost > 0
	}
	cells := make([]rowCells, len(rows))
	for i, r := range rows {
		cells[i] = m.jobCells(r)
		c := cells[i]
		nameW = max(nameW, lipgloss.Width(c.name))
		trigW = max(trigW, lipgloss.Width(c.trig))
		stateW = max(stateW, lipgloss.Width(ansi.Strip(c.state)))
		last = last || c.last != ""
	}
	nameW, trigW, stateW = min(nameW, 24)+2, min(trigW, 20)+2, min(stateW, 24)+2
	// A column appears only when it fits whole: the last run goes first, then the cost,
	// then the trigger.
	costW, lastW := 14, 12
	if !last || 3+nameW+trigW+stateW+lastW+costW > m.w {
		lastW = 0
	}
	if !cost || 3+nameW+trigW+stateW+lastW+costW > m.w {
		costW = 0
	}
	if 3+nameW+trigW+stateW+lastW+costW > m.w {
		trigW = 0
	}
	hdr := cell("", 2) + cell("JOB", nameW)
	if trigW > 0 {
		hdr += cell("TRIGGER", trigW)
	}
	hdr += cell("STATE", stateW)
	if lastW > 0 {
		hdr += cell("LAST RUN", lastW)
	}
	if costW > 0 {
		hdr += "TODAY"
	}
	var b strings.Builder
	b.WriteString(m.topTabs() + "\n\n")
	b.WriteString(head(hdr) + "\n" + listMark + "\n")
	c := m.cur()
	for i, cl := range cells {
		line := cell(cl.name, nameW)
		if trigW > 0 {
			line += cell(cl.trig, trigW)
		}
		line += cell(cl.state, stateW)
		if lastW > 0 {
			line += cell(cl.last, lastW)
		}
		if costW > 0 {
			line += cl.cost
		}
		// A job that you paused recedes: its whole row is dim.
		if cl.dim {
			line = stDim.Render(ansi.Strip(line))
		}
		b.WriteString(row(i == c, m.w, cl.glyph+" "+strings.TrimRight(line, " ")) + "\n")
	}
	if c < len(rows) {
		if r := rows[c]; r.head != nil {
			b.WriteString(dock + "\n" + strings.Join(m.headDetail(r), "\n") + "\n")
		} else {
			b.WriteString(dock + "\n" + strings.Join(m.jobDetail(*r.job), "\n") + "\n")
		}
	}
	return b.String()
}

func money(today, limit float64) string {
	s := fmt.Sprintf("$%.2f", today)
	if limit > 0 {
		s += " of " + dollars(limit)
	}
	return s
}

// dollars writes a limit in whole dollars when it has no cents: $5, $7.50.
func dollars(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// jobDetail is the detail block of the selected job: what it is, why it stops, and what
// it does.
func (m model) jobDetail(j jobView) []string {
	if !j.Loaded {
		return block(m.w, j.Name, j.Name+".yaml does not validate", problemLines(strings.TrimPrefix(j.Error, j.Name+".yaml: "))...)
	}
	facts := []string{j.Trigger}
	if j.Gate != "" && j.Gate != "none" {
		facts = append(facts, j.Gate+" gate")
	}
	if j.Egress > 0 {
		facts = append(facts, fmt.Sprintf("%d egress rules", j.Egress))
	}
	if j.State.LastCheck > 0 {
		facts = append(facts, "last check "+ago(j.State.LastCheck))
	}
	if j.Priority != "" {
		facts = append(facts, j.Priority+" priority")
	}
	// A job of a lifecycle shows its handover and the origin of its values first.
	body := m.lifecycleLines(j)
	if l := queueLine(j); l != "" {
		body = append(body, l)
	}
	if j.GateNote != "" {
		body = append(body, fmt.Sprintf("%s (limit.max_queue %d); the gate checks again when items leave the queue", j.GateNote, j.MaxQueue))
	}
	// The answer of cue why holds the hold and condition text as its evidence. Without
	// the answer, the block lists them.
	why := m.whyOf("job:" + j.Name)
	if why == nil {
		var hs []string
		for h := range j.State.Holds {
			hs = append(hs, h)
		}
		sort.Strings(hs)
		for _, h := range hs {
			body = append(body, stRed.Render("▲ ")+h+" hold: "+j.State.Holds[h])
		}
		for cnd, why := range j.State.Conditions {
			body = append(body, stRed.Render("▲ ")+cnd+": "+why)
		}
		// The description comes last, so that a short screen drops it before a reason.
		if j.Description != "" {
			body = append(body, j.Description)
		}
	}
	out := block(m.w, j.Name, strings.Join(facts, " · "), body...)
	if why != nil {
		out = append(out, whyLines(*why, m.w)...)
		if j.Description != "" {
			for _, l := range wrap(j.Description, m.w-2, "   ") {
				out = append(out, lowMark+l)
			}
		}
	}
	if j.Gate != "" && j.Gate != "none" && len(m.data.checks) > 0 {
		for i, ch := range m.data.checks {
			if i == 3 {
				break
			}
			out = append(out, lowMark+"   "+checkLine(ch))
		}
	}
	return out
}

// whyOf returns the answer of cue why for ref, or nil when the data holds none for it.
func (m model) whyOf(ref string) *daemon.Why {
	if m.data.why != nil && m.data.why.Ref == ref {
		return m.data.why
	}
	return nil
}

// whyLines are the lines of a Why for a detail block. The cause, the text, and the action
// stay on a short screen; the evidence lines give way first.
func whyLines(w daemon.Why, width int) []string {
	const label = 8 // the width of "cause   " in Why.Lines
	var out []string
	for _, l := range w.Lines() {
		name, rest := l[:label], l[label:]
		wrapped := wrap(rest, width-2, strings.Repeat(" ", 3+label))
		wrapped[0] = "   " + stDim.Render(name) + strings.TrimPrefix(wrapped[0], strings.Repeat(" ", 3+label))
		if strings.TrimSpace(name) == "" {
			for i := range wrapped {
				wrapped[i] = lowMark + wrapped[i]
			}
		}
		out = append(out, wrapped...)
	}
	return out
}

// logRow is one row of the Gate log: a gate check or a webhook delivery.
type logRow struct {
	at    int64
	check *store.GateCheck
	hook  *store.Delivery
}

// gateLog merges the gate checks and the webhook deliveries of the open job, newest first.
func (m model) gateLog() []logRow {
	var out []logRow
	for i := range m.data.checks {
		c := &m.data.checks[i]
		if m.match(c.Hook, c.Result, c.Summary, c.Error, c.Item, c.Trigger) {
			out = append(out, logRow{at: c.At, check: c})
		}
	}
	for i := range m.data.hooks {
		h := &m.data.hooks[i]
		if m.match(h.Source, h.Status, h.Event, h.Detail, h.Item, h.Delivery) {
			out = append(out, logRow{at: h.At, hook: h})
		}
	}
	sort.SliceStable(out, func(i, k int) bool { return out[i].at > out[k].at })
	return out
}

func (lr logRow) line() string {
	if ch := lr.check; ch != nil {
		res := cell(stDim.Render(ch.Result), 11)
		switch ch.Result {
		case "items":
			res = cell(ch.Result, 11)
		case "failed":
			res = cell(stRed.Render("failed"), 11)
		case "dry":
			res = cell(stBlue.Render("dry"), 11)
		}
		msg := ch.Summary
		if ch.Error != "" {
			msg = stRed.Render(ch.Error)
		}
		if ch.Cost > 0 {
			msg += stDim.Render(fmt.Sprintf(" · $%.2f", ch.Cost))
		}
		src := "gate"
		switch ch.Hook {
		case "setting":
			// The source column says setting once; the text starts with the key.
			src, res, msg = "setting", cell("changed", 11), strings.TrimPrefix(msg, "setting ")
		case "prepare", "ended":
			src = ch.Hook
			if ch.Result != "failed" {
				res = cell(ch.Result, 11)
			}
			if ch.Item != "" {
				msg += stDim.Render(" · item " + ch.Item)
			}
		}
		return stDim.Render(cell(ago(ch.At), 10)) + stDim.Render(cell(src, 9)) + res + msg
	}
	h := lr.hook
	res := cell(h.Status, 11)
	switch h.Status {
	case store.DeliveryFiltered, store.DeliveryKnown, store.DeliveryDuplicate:
		res = cell(stDim.Render(h.Status), 11)
	case store.DeliveryRejected, store.DeliveryFailed:
		res = cell(stRed.Render(h.Status), 11)
	case store.DeliveryQueueFull:
		res = cell(stAmber.Render(h.Status), 11)
	case store.DeliveryPending, store.DeliveryGating:
		res = cell(stBlue.Render(h.Status), 11)
	}
	var parts []string
	if h.Event != "" {
		parts = append(parts, h.Event)
	}
	if h.Detail != "" {
		parts = append(parts, h.Detail)
	}
	if h.Item != "" {
		parts = append(parts, stDim.Render("item "+h.Item))
	}
	if h.Delivery != "" {
		parts = append(parts, stDim.Render(shortID(h.Delivery)))
	}
	return stDim.Render(cell(ago(h.At), 10)) + stDim.Render(cell(h.Source, 9)) + res + strings.Join(parts, " · ")
}

// hookHint says what cue did with a webhook delivery and what the sender got back.
func hookHint(h store.Delivery) string {
	got := fmt.Sprintf("; the sender got %d", h.Code)
	switch h.Status {
	case store.DeliveryPending, store.DeliveryGating:
		return "waits for the next gate check, which gets every waiting delivery at once"
	case store.DeliveryAccepted:
		if h.Item != "" {
			return "made item " + h.Item + got
		}
		return "the gate read it in trigger.events" + got
	case store.DeliveryFiltered:
		return "the webhook's events or when filter left it out" + got
	case store.DeliveryKnown:
		return "an item with this ID exists, so cue starts no second run" + got
	case store.DeliveryDuplicate:
		return "the sender sent this delivery ID before and got the first answer again"
	case store.DeliveryRejected:
		return "refused: a bad signature, an unreadable secret, or a payload that fails the params" + got
	case store.DeliveryQueueFull:
		return "the job's queue was full; the sender got 429 and may send it again"
	case store.DeliveryFailed:
		return "the gate check that took it failed; the next sweep or delivery tries again"
	}
	return ""
}

// shortID keeps a long delivery ID, such as a GitHub UUID, to its first 8 characters.
func shortID(s string) string {
	if len(s) > 12 {
		return s[:8] + "…"
	}
	return s
}

func checkLine(ch store.GateCheck) string {
	res := cell(stDim.Render(ch.Result), 8)
	switch ch.Result {
	case "items":
		res = cell(ch.Result, 8)
	case "failed":
		res = cell(stRed.Render("failed"), 8)
	case "dry":
		res = cell(stBlue.Render("dry"), 8)
	}
	msg := ch.Summary
	if ch.Error != "" {
		msg = stRed.Render(ch.Error)
	}
	if ch.Cost > 0 {
		msg += stDim.Render(fmt.Sprintf(" · $%.2f", ch.Cost))
	}
	return stDim.Render(cell(ago(ch.At), 10)) + res + msg
}

func (m model) match(fields ...string) bool {
	if m.filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), strings.ToLower(m.filter))
}

var itemRank = map[string]int{store.Waiting: 0, store.Unsure: 1, store.Stuck: 2, store.Started: 3, store.InFlight: 4, store.Ready: 5, store.Preparing: 6}

func sortItems(out []store.Item) {
	sort.SliceStable(out, func(i, k int) bool {
		ri, ok1 := itemRank[out[i].Status]
		rk, ok2 := itemRank[out[k].Status]
		if !ok1 {
			ri = 9
		}
		if !ok2 {
			rk = 9
		}
		return ri < rk
	})
}

func (m model) filteredItems() []store.Item {
	var out []store.Item
	for _, it := range m.data.items {
		if m.match(it.ID, it.Status, it.SourceID, it.Title) {
			out = append(out, it)
		}
	}
	sortItems(out)
	return out
}

// statusWord is a run or item status in words a person uses. The glyph beside it
// carries the colour.
func statusWord(s string) string {
	if s == store.Waiting {
		return "question"
	}
	return strings.ReplaceAll(s, "_", " ")
}

// itemGlyph is the glyph of an item status, in its colour.
func itemGlyph(s string) string {
	switch s {
	case store.Waiting:
		return stAmber.Render("?")
	case store.Unsure:
		return stViolet.Render("~")
	case store.Stuck:
		return stRed.Render("!")
	case store.Ready:
		return stBlue.Render("○")
	case store.Preparing:
		return stBlue.Render("◌")
	case store.InFlight, store.Started:
		return stBlue.Render(spinner())
	case store.Done:
		return stDim.Render("✓")
	}
	return stDim.Render("–")
}

// settled reports whether an item needs nothing more: its whole row recedes.
func settled(s string) bool {
	return s == store.Done || s == store.Dismissed || s == store.Gone
}

func runGlyph(r store.Run) string {
	switch {
	case r.Leaked:
		return stRed.Render("!")
	case r.NeedsYou:
		return stAmber.Render("?")
	case r.Status == store.RunRunning:
		return stBlue.Render(spinner())
	case r.Status == store.RunFailed:
		return stRed.Render("✗")
	case r.Status == store.RunDone:
		return stDim.Render("✓")
	}
	return stDim.Render("–")
}

func runWord(r store.Run) string {
	switch {
	case r.Leaked:
		return "leaked"
	case r.NeedsYou:
		return "question"
	}
	return statusWord(r.Status)
}

func dur(r store.Run) string {
	switch {
	case r.Ended > 0:
		return stats.Duration(r.Ended - r.Started)
	case r.Started > 0:
		return short2(time.Since(time.Unix(r.Started, 0)))
	}
	return ""
}

// count is a right-aligned count, dim when it is zero.
func count(n, w int) string {
	if n == 0 {
		return stDim.Render(rcell("0", w))
	}
	return rcell(fmt.Sprint(n), w)
}

// itemName is the name a person gave the item: its title, or else its source.
func itemName(it store.Item) string {
	if it.Title != "" {
		return it.Title
	}
	return it.SourceID
}

func (m model) viewJob() string {
	var b strings.Builder
	b.WriteString(" " + stBold.Render(m.job) + "   ")
	for i, t := range tabNames {
		if tab(i) == m.tab {
			b.WriteString(stBold.Render("["+t+"]") + "  ")
		} else {
			b.WriteString(" " + stDim.Render(t) + "   ")
		}
	}
	b.WriteString(m.filterTag())
	switch {
	case m.tab == tabRuns && len(m.data.runs) >= jobRunsLimit:
		b.WriteString(newestNote(jobRunsLimit, "runs"))
	case m.tab == tabItems && len(m.data.items) >= jobItemsLimit:
		b.WriteString(newestNote(jobItemsLimit, "items"))
	}
	// The tab line ends at its last label.
	if s := strings.TrimRight(b.String(), " "); len(s) < b.Len() {
		b.Reset()
		b.WriteString(s)
	}
	b.WriteString("\n\n")
	c := m.cur()
	var detail []string
	switch m.tab {
	case tabRuns:
		rs := m.runList()
		if len(rs) == 0 {
			b.WriteString(" " + stDim.Render(m.emptyText("no runs yet · n runs the job now", "run")) + "\n")
			break
		}
		b.WriteString(strings.Join(runTable(rs, c, m.w, false), "\n") + "\n")
		detail = m.runDock(rs[c])
	case tabItems:
		is := m.filteredItems()
		if len(is) == 0 {
			b.WriteString(" " + stDim.Render(m.emptyText("no items yet · the gate reports them", "item")) + "\n")
			break
		}
		keys := false
		nameW, srcW := 8, 6
		for _, it := range is {
			keys = keys || it.Key != m.job
			nameW = max(nameW, lipgloss.Width(itemName(it)))
			srcW = max(srcW, lipgloss.Width(it.SourceID))
		}
		room := m.w - 2 - 7 - 11 - 8 - 7
		if keys {
			room -= 18
		}
		nameW = min(nameW, max(room, 12))
		srcW = min(srcW, room-nameW-2)
		if srcW < 12 {
			srcW = 0
		}
		hdr := cell("", 2) + cell("ITEM", 7) + cell("STATUS", 11) + cell("TITLE", nameW+2)
		if srcW > 0 {
			hdr += cell("SOURCE", srcW+2)
		}
		if keys {
			hdr += cell("KEY", 18)
		}
		b.WriteString(head(hdr+cell("RUN", 6)+"TRIES") + "\n" + listMark + "\n")
		for i, it := range is {
			line := itemGlyph(it.Status) + " " + cell(it.ID, 7) + cell(statusWord(it.Status), 11) + cell(itemName(it), nameW) + "  "
			if srcW > 0 {
				line += stDim.Render(cell(it.SourceID, srcW)) + "  "
			}
			if keys {
				line += cell(it.Key, 18)
			}
			line += cell(it.RunID, 6) + count(it.Attempts, 5)
			if settled(it.Status) {
				line = stDim.Render(ansi.Strip(line))
			}
			b.WriteString(row(i == c, m.w, line) + "\n")
			if i == c {
				detail = itemDetail(it, m.w, m.whyOf("item:"+it.ID))
				if l := m.queueWhy(it); l != "" {
					detail = append(detail, lowMark+"   "+l)
				}
			}
		}
	case tabSpec:
		lines := m.specLines()
		b.WriteString(listMark + "\n")
		if c > 0 {
			b.WriteString("   " + stDim.Render(fmt.Sprintf("↑ %d more", c)) + "\n")
		}
		for _, l := range lines[min(c, len(lines)):] {
			b.WriteString(l + "\n")
		}
	case tabChecks:
		rows := m.gateLog()
		if len(rows) == 0 {
			b.WriteString(" " + stDim.Render(m.emptyText("no checks yet · c checks the gate now", "row")) + "\n")
			break
		}
		if len(m.data.hooks) == 0 && !slices.ContainsFunc(m.data.checks, func(c store.GateCheck) bool { return c.Hook != "" }) {
			b.WriteString(head(cell("CHECKED", 10)+cell("RESULT", 8)+"SUMMARY") + "\n" + listMark + "\n")
			for i, lr := range rows {
				b.WriteString(row(i == c, m.w, checkLine(*lr.check)) + "\n")
			}
			break
		}
		// With webhook deliveries or item hooks the log shows where each row came from.
		b.WriteString(head(cell("WHEN", 10)+cell("FROM", 9)+cell("RESULT", 11)+"SUMMARY") + "\n" + listMark + "\n")
		for i, lr := range rows {
			b.WriteString(row(i == c, m.w, lr.line()) + "\n")
		}
	}
	if len(detail) > 0 {
		b.WriteString(dock + "\n" + strings.Join(detail, "\n") + "\n")
	}
	return b.String()
}

// newestNote says that a full list shows only its newest rows.
func newestNote(n int, noun string) string {
	return stDim.Render(fmt.Sprintf("  the newest %d %s", n, noun))
}

// emptyText is the line of an empty list: none matches the filter, or there is none yet.
func (m model) emptyText(none, noun string) string {
	if m.filter != "" {
		return "no " + noun + " matches the filter · esc clears it"
	}
	return none
}

func runDetailBlock(r store.Run, w int) []string {
	meta := []string{"run " + r.ID}
	if r.Started > 0 {
		meta = append(meta, "started "+time.Unix(r.Started, 0).Format("15:04"))
	}
	if d := dur(r); d != "" {
		meta = append(meta, "took "+d)
	}
	var body []string
	if r.Reason != "" {
		body = append(body, stRed.Render("✗ ")+r.Failure+": "+r.Reason)
	}
	title := store.OutcomeLine(r.Summary)
	if title == "" {
		title = "run " + r.ID
	}
	return block(w, title, strings.Join(meta, " · "), body...)
}

// itemDetail is the detail block of an item: its title, where it comes from, and what
// it asked or why it failed.
func itemDetail(it store.Item, w int, why *daemon.Why) []string {
	var meta []string
	if it.Updated > 0 {
		meta = append(meta, ago(it.Updated))
	}
	if it.Attempts > 0 {
		meta = append(meta, plural(it.Attempts, "try"))
	}
	if it.Title != "" {
		meta = append(meta, it.SourceID)
	}
	meta = append(meta, "item "+it.ID)
	if it.RunID != "" {
		meta = append(meta, "run "+it.RunID)
	}
	var body []string
	if it.Question != "" && it.Status == store.Waiting {
		body = append(body, stAmber.Render("? ")+mdInline(it.Question))
	}
	// The Why lines come after the question and the error. The plain error line goes when
	// the evidence of the Why holds the same text.
	if it.Error != "" && !whyHolds(why, it.Error) {
		body = append(body, stRed.Render("! ")+it.Error)
	}
	out := block(w, itemName(it), strings.Join(meta, " · "), body...)
	if why != nil {
		out = append(out, whyLines(*why, w)...)
	}
	return out
}

// whyHolds reports whether an evidence line of a Why holds text.
func whyHolds(why *daemon.Why, text string) bool {
	if why == nil {
		return false
	}
	for _, e := range why.Evidence {
		if strings.Contains(e, text) {
			return true
		}
	}
	return false
}

// inputText shows a Bash command plainly and other inputs as JSON.
func inputText(s string) string {
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) == nil {
		if c, ok := m["command"].(string); ok {
			return c
		}
		for _, k := range []string{"file_path", "url", "skill", "path", "pattern"} {
			if v, ok := m[k].(string); ok {
				return v
			}
		}
	}
	return s
}

// inboxRows are the inbox rows the TUI shows. A harness problem is in the header, and
// the held jobs show it in the jobs list, so it has no row of its own.
func (m model) inboxRows() []inboxRow {
	var out []inboxRow
	for _, r := range m.data.inbox {
		if r.Kind != "harness" {
			out = append(out, r)
		}
	}
	return out
}

func (m model) filteredInbox() []inboxRow {
	var out []inboxRow
	for _, r := range m.inboxRows() {
		if m.match(r.Kind, r.Ref, r.Job, r.Detail, r.Title) {
			out = append(out, r)
		}
	}
	return out
}

// askedAgain reports whether a question row repeats a question that you answered.
func (m model) askedAgain(r inboxRow) bool {
	for _, q := range r.Questions {
		if q.Answer != "" {
			return true
		}
		if prev, ok := m.replied[r.Job+"\x00"+q.Question]; ok && prev.run != strings.TrimPrefix(r.Ref, "run:") {
			return true
		}
	}
	return false
}

// inboxKind is the glyph and the label of an inbox row. Only the glyph has colour.
func (m model) inboxKind(r inboxRow) (string, string) {
	switch r.Kind {
	case "needs_you":
		if m.askedAgain(r) {
			return stAmber.Render("↻"), "asked again"
		}
		return stAmber.Render("?"), "question"
	case "unsure":
		return stViolet.Render("~"), "unsure"
	case "stuck":
		return stRed.Render("!"), "stuck"
	case "hold":
		return stRed.Render("▲"), "hold"
	case "invalid":
		return stRed.Render("✗"), "invalid"
	case "reply_failed":
		return stRed.Render("✗"), "reply failed"
	case "leaked":
		return stRed.Render("!"), "leaked"
	case "ended_failed":
		return stRed.Render("!"), "ended failed"
	}
	return stRed.Render("▲"), strings.ReplaceAll(r.Kind, "_", " ")
}

// inboxTitle is the name of what an inbox row is about.
func inboxTitle(r inboxRow) string {
	switch {
	case len(r.Questions) > 0 && r.Questions[0].Title != "":
		return r.Questions[0].Title
	case len(r.Questions) > 0:
		return shortSource(r.Questions[0].Source)
	case r.Title != "":
		return r.Title
	case r.Kind == "invalid":
		return r.Job + ".yaml"
	}
	src, _, _ := stuckParts(r.Detail)
	return shortSource(src)
}

// shortSource drops the event suffix of a source ID: "pr:acme/web#12:opened" reads
// "acme/web#12". Other IDs stay as they are.
func shortSource(src string) string {
	kind, rest, ok := strings.Cut(src, ":")
	if !ok || strings.ContainsAny(kind, "/#") {
		return src
	}
	if i := strings.Index(rest, "#"); i > 0 {
		j := i + 1
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		return rest[:j]
	}
	return rest
}

// lastOutput is the last thing the run said about one item: the last session line that
// names the item. A run of that one item speaks only about it, so its last line or
// summary counts too. Otherwise there is no output for the item.
func (m model) lastOutput(run, item, source string) string {
	rd := m.data.run
	if run == "" || rd == nil || rd.Run.ID != run {
		return ""
	}
	names := []string{item, source, shortSource(source)}
	only := len(rd.Items) == 1
	for i := len(m.data.events) - 1; i >= 0; i-- {
		l := strings.TrimSpace(ansi.Strip(m.data.events[i]))
		if l == "" || strings.HasPrefix(l, "→") {
			continue
		}
		l = strings.TrimPrefix(l, "= ")
		if only {
			return l
		}
		for _, n := range names {
			if n != "" && strings.Contains(l, n) {
				return l
			}
		}
	}
	if only {
		return store.OutcomeLine(rd.Run.Summary)
	}
	return ""
}

// stuckParts splits the detail of a stuck or unsure row into source, tries, and reason.
func stuckParts(detail string) (src, used, why string) {
	parts := strings.SplitN(store.Clean(detail), " · ", 3)
	switch len(parts) {
	case 3:
		return parts[0], parts[1], parts[2]
	case 2:
		return parts[0], "", parts[1]
	}
	return "", "", parts[0]
}

// problems splits an invalid job's error into its problems.
func problems(r inboxRow) []string {
	return strings.Split(strings.TrimPrefix(store.Clean(r.Detail), r.Job+".yaml: "), "; ")
}

// problemLines writes each problem with a red ✗, and its fix, the part in parentheses,
// as a dim line under it.
func problemLines(msg string) []string {
	var out []string
	for _, p := range strings.Split(msg, "; ") {
		fix := ""
		if i := strings.LastIndex(p, " ("); i > 0 && strings.HasSuffix(p, ")") {
			p, fix = p[:i], p[i+2:len(p)-1]
		}
		out = append(out, stRed.Render("✗ ")+p)
		if fix != "" {
			out = append(out, stDim.Render("  → "+fix))
		}
	}
	return out
}

// inboxText is the WHAT cell of an inbox row: the question or the reason alone.
func (m model) inboxText(r inboxRow) string {
	switch r.Kind {
	case "needs_you":
		if len(r.Questions) == 0 {
			break
		}
		t := r.Questions[0].Question
		if len(r.Questions) > 1 {
			t += fmt.Sprintf("  +%d", len(r.Questions)-1)
		}
		return t
	case "stuck", "unsure":
		_, _, why := stuckParts(r.Detail)
		return why
	case "invalid":
		ps := problems(r)
		t := ps[0]
		if i := strings.LastIndex(t, " ("); i > 0 {
			t = t[:i]
		}
		if len(ps) > 1 {
			t += fmt.Sprintf("  +%d", len(ps)-1)
		}
		return t
	}
	return store.Clean(r.Detail)
}

// inboxDetail is the detail block of an inbox row: what the row does not show.
func (m model) inboxDetail(r inboxRow) []string {
	switch r.Kind {
	case "needs_you":
		var out []string
		for i, q := range r.Questions {
			title := q.Title
			if title == "" {
				title = q.Source
			}
			meta := []string{}
			if i == 0 {
				meta = append(meta, "asked "+ago(r.At))
			}
			if q.Title != "" {
				meta = append(meta, shortSource(q.Source))
			}
			meta = append(meta, refText(r.Ref))
			body := []string{stAmber.Render("? ") + mdInline(q.Question)}
			answer, at := q.Answer, ""
			if prev, ok := m.replied[r.Job+"\x00"+q.Question]; ok && prev.run != strings.TrimPrefix(r.Ref, "run:") {
				answer, at = prev.answer, " "+prev.at.Format("15:04")
			}
			if answer != "" {
				body = append(body, stDim.Render("↻ you answered"+at+": ")+answer)
			}
			out = append(out, block(m.w, title, strings.Join(meta, " · "), body...)...)
		}
		return out
	case "stuck", "unsure":
		src, used, why := stuckParts(r.Detail)
		title := r.Title
		var meta []string
		if r.At > 0 {
			meta = append(meta, ago(r.At))
		}
		if used != "" {
			meta = append(meta, used)
		}
		if title == "" {
			title = src
		} else {
			meta = append(meta, shortSource(src))
		}
		meta = append(meta, refText(r.Ref))
		if r.Run != "" {
			meta = append(meta, "last run "+r.Run)
		}
		g, _ := m.inboxKind(r)
		body := []string{g + " " + why}
		// What the run said last is the first clue to why the item is stuck.
		if out := m.lastOutput(r.Run, strings.TrimPrefix(r.Ref, "item:"), src); out != "" {
			body = append(body, stDim.Render("  last output: ")+out)
		}
		return block(m.w, title, strings.Join(meta, " · "), body...)
	case "invalid":
		return block(m.w, r.Job+".yaml", "does not validate, so the job never runs",
			problemLines(strings.TrimPrefix(store.Clean(r.Detail), r.Job+".yaml: "))...)
	}
	return block(m.w, refText(r.Ref), ago(r.At), store.Clean(r.Detail))
}

func (m model) viewInbox() string {
	var b strings.Builder
	rows := m.filteredInbox()
	title := " " + stBold.Render("Inbox")
	if m.filter != "" {
		title += stDim.Render(fmt.Sprintf("  %d of %d", len(rows), len(m.inboxRows()))) + m.filterTag()
	}
	b.WriteString(title + "\n\n")
	if len(rows) == 0 {
		if len(m.inboxRows()) == 0 {
			b.WriteString(" Nothing needs you.  " + stDim.Render("esc goes back to the jobs") + "\n")
		} else {
			b.WriteString(" " + stDim.Render("no row matches the filter") + "\n")
		}
		return b.String()
	}
	narrow := m.w < 64
	kindW, jobW, titleW := 14, 4, 6
	for _, r := range rows {
		jobW = max(jobW, lipgloss.Width(r.Job))
		titleW = max(titleW, lipgloss.Width(inboxTitle(r)))
	}
	jobW = min(jobW, 20) + 2
	titleW = min(titleW, 28) + 2
	if narrow {
		kindW, jobW = 0, min(jobW, 12)+1
	}
	// The title shows when the screen has room for it and the reason; under 100 columns
	// the reason stays in the row and the title moves to the detail block.
	if m.w < 100 {
		titleW = 0
	}
	ageW := 5
	whatW := m.w - 2 - 2 - kindW - jobW - titleW - ageW - 1
	hdr := cell("", 2) + cell("KIND", kindW) + cell("JOB", jobW)
	if titleW > 0 {
		hdr += cell("TITLE", titleW)
	}
	b.WriteString(head(hdr+cell("WHAT", whatW)+rcell("AGE", ageW)) + "\n" + listMark + "\n")
	c := m.cur()
	for i, r := range rows {
		g, label := m.inboxKind(r)
		job := r.Job
		if job == "" {
			job = "—"
		}
		age := ""
		if r.At > 0 {
			age = short2(time.Since(time.Unix(r.At, 0)))
		}
		line := g + " " + cell(label, kindW) + cell(job, jobW-1) + " "
		if titleW > 0 {
			line += cell(inboxTitle(r), titleW-2) + "  "
		}
		// A count of more problems or questions stays visible when the text is cut.
		what, more := m.inboxText(r), ""
		if i := strings.LastIndex(what, "  +"); i > 0 {
			what, more = what[:i], what[i:]
		}
		line += cell(fit(what, whatW-lipgloss.Width(more)-1)+more, whatW) + stDim.Render(rcell(age, ageW))
		b.WriteString(row(i == c, m.w, line) + "\n")
	}
	if c < len(rows) {
		b.WriteString(dock + "\n" + strings.Join(m.inboxDetail(rows[c]), "\n") + "\n")
	}
	return b.String()
}

func (m model) overlayForm(base string) string {
	f := m.form
	inner := max(min(84, m.w-4)-4, 10)
	// lines are the box's content; the focused field ends at line focusEnd.
	var lines []string
	add := func(ls ...string) { lines = append(lines, ls...) }
	focusEnd := -1
	input := func(i int) string {
		in := f.inputs[i]
		in.Width = min(in.Width, inner-3)
		return in.View()
	}
	title := strings.Split(f.title, "\n")
	head := stBold
	if f.danger {
		head = stRed.Bold(true)
	}
	for _, l := range wrap(title[0], inner, "") {
		add(head.Render(l))
	}
	for _, l := range title[1:] {
		add(wrap(l, inner, "")...)
	}
	add("")
	var hint string
	if f.confirm {
		if f.yesOnly {
			hint = stBold.Render("[y] yes") + "  " + stDim.Render("[esc] no")
		} else {
			hint = stBold.Render("[y] yes") + "  " + stDim.Render("[n] no")
		}
	} else {
		if f.list {
			// A list form: a window of inputs under dim group labels, the check's words in red,
			// then the dim lines once.
			end := min(len(f.inputs), f.top+maxListInputs)
			for i := f.top; i < end; i++ {
				if g := f.groupOf[i]; i == f.top || f.groupOf[i-1] != g {
					add(stDim.Render(fit(f.groupLabels[g], inner)))
				}
				add(input(i))
				if i == f.focus {
					focusEnd = len(lines)
				}
			}
			if f.errLine != "" {
				for _, l := range wrap("✗ "+f.errLine, inner, "  ") {
					add(stRed.Render(l))
				}
			}
			for _, l := range f.info {
				for _, w := range wrap(l, inner, "") {
					add(stDim.Render(w))
				}
			}
			add("")
		}
		for i := range f.inputs {
			if f.list {
				break
			}
			if f.info != nil {
				// An edit form: the input, the check's words in red, then dim lines.
				add(input(i))
				if f.errLine != "" {
					add(stRed.Render(fit("✗ "+f.errLine, inner)))
				}
				for _, l := range f.info {
					for _, w := range wrap(l, inner, "") {
						add(stDim.Render(w))
					}
				}
			} else {
				// A label's first line is dim context; the lines after it are what to answer.
				ls := strings.Split(f.labels[i], "\n")
				add(stDim.Render(fit(ls[0], inner)))
				for _, l := range ls[1:] {
					add(wrap(l, inner, "")...)
				}
				add(input(i))
				if f.errLine != "" {
					add(stRed.Render(fit("✗ "+f.errLine, inner)))
				}
			}
			if i == f.focus {
				focusEnd = len(lines)
			}
			add("")
		}
		hint = stBold.Render("[ctrl+s] send") + "  " + stDim.Render("tab next field  esc cancel")
		escText := "esc cancel"
		if f.back != nil {
			escText = "[esc] back to the edit"
		}
		verb := f.verb
		if verb == "" {
			verb = "ok"
		}
		switch {
		case f.confirmText != "" && strings.TrimSpace(f.inputs[0].Value()) == f.confirmText:
			word := f.verb
			if word == "" {
				word = "delete"
			}
			hint = stRed.Bold(true).Render("[⏎] "+word) + "  " + stDim.Render(escText)
		case f.confirmText != "":
			word := f.verb
			if word == "" {
				word = "delete"
			}
			hint = stDim.Render("[⏎] " + word + "  " + escText)
		case f.list:
			hint = stBold.Render("[ctrl+s] "+verb) + "  " + stDim.Render("tab next field  esc cancel")
		case len(f.inputs) == 1:
			hint = stBold.Render("[⏎] "+verb) + "  " + stDim.Render("esc cancel")
		}
	}
	add(fit(hint, inner))
	// The box's border takes two lines. A form taller than the screen keeps its first
	// line and its keys, and shows the lines around the focused field.
	lines = formWindow(lines, max(m.h-2, 3), focusEnd)
	box := stBox.Width(inner + 4).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box, lipgloss.WithWhitespaceChars(" "))
}

// formWindow cuts the lines of a form to room lines. It keeps the first line and the last
// (the title and the keys), and from the rest the lines up to focusEnd, the end of the
// focused field, with a dim count of the lines that it hides above and below.
func formWindow(lines []string, room, focusEnd int) []string {
	if len(lines) <= room {
		return lines
	}
	mid := lines[1 : len(lines)-1]
	focusEnd = max(focusEnd-1, 0)
	avail := max(room-4, 1) // the title, the keys, and the two counts
	// The focused field ends at the bottom of the window, so its input always shows.
	from := max(min(focusEnd-avail, len(mid)-avail), 0)
	to := min(from+avail, len(mid))
	out := []string{lines[0], stDim.Render(fmt.Sprintf("↑ %d more lines", from))}
	if from == 0 {
		out[1] = ""
	}
	out = append(out, mid[from:to]...)
	if below := len(mid) - to; below > 0 {
		out = append(out, stDim.Render(fmt.Sprintf("↓ %d more lines", below)))
	} else {
		out = append(out, "")
	}
	return append(out, lines[len(lines)-1])
}

// readEvents turns a run's stream-json file into display lines.
func readEvents(dir string) []string {
	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 32<<20)
	for sc.Scan() {
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type  string          `json:"type"`
					Text  string          `json:"text"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"content"`
			} `json:"message"`
			Result string `json:"result"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				switch c.Type {
				case "text":
					for _, l := range strings.Split(store.Clean(c.Text), "\n") {
						if strings.TrimSpace(l) != "" {
							out = append(out, "  "+l)
						}
					}
				case "tool_use":
					out = append(out, " "+stBlue.Render("→ "+c.Name)+" "+short(inputText(store.Clean(string(c.Input))), 140))
				}
			}
		case "result":
			out = append(out, " "+stDim.Render("= "+short(store.Clean(ev.Result), 200)))
		}
	}
	return out
}

// The legends come from the same glyph functions that draw the screens.
var (
	jobLegend = func() [][2]string {
		return [][2]string{{stGreen.Render("●"), "active"}, {stBlue.Render("⠋"), "running"}, {stAmber.Render("?"), "asks you"},
			{stDim.Render("⏸"), "paused"}, {stRed.Render("▲"), "stopped by cue"}, {stRed.Render("✗"), "invalid"}}
	}
	itemLegend = func() [][2]string {
		var out [][2]string
		for _, s := range []string{store.Waiting, store.Unsure, store.Stuck, store.Ready, store.Preparing, store.Done} {
			out = append(out, [2]string{itemGlyph(s), statusWord(s)})
		}
		return append(out, [2]string{stBlue.Render("⠋"), "in flight"})
	}
	runLegend = func() [][2]string {
		return [][2]string{{runGlyph(store.Run{Status: store.RunDone}), "done"}, {runGlyph(store.Run{Status: store.RunFailed}), "failed"},
			{runGlyph(store.Run{Status: store.RunCanceled}), "canceled"}, {stAmber.Render("?"), "question"}, {stRed.Render("!"), "leaked"},
			{stBlue.Render("⠋"), "running"}}
	}
	inboxLegend = func() [][2]string {
		return [][2]string{{stAmber.Render("?"), "question"}, {stAmber.Render("↻"), "asked again"}, {stViolet.Render("~"), "unsure"},
			{stRed.Render("!"), "stuck"}, {stRed.Render("▲"), "hold"}, {stRed.Render("✗"), "invalid"}}
	}
)

type helpKey struct{ k, what string }

// helpRows are the keys of the help, in pairs that share a row when the screen is wide. A
// pair with an empty second key takes the whole row.
var helpRows = [][2]helpKey{
	{{"j k ↑ ↓", "move"}, {"esc", "back"}},
	{{"⏎", "open"}, {"i", "inbox"}},
	{{"tab", "next tab or pivot"}, {"?", "these keys"}},
	{{"/", "filter the list (Stats runs: denied calls too)"}},
	{{"n", "run the job now"}, {"c", "check the gate (dry run)"}},
	{{"r", "reply (one form)"}, {"a", "attach to an ended run"}},
	{{"R", "retry"}, {"x", "cancel the run"}},
	{{"d", "dismiss"}, {"L", "log of the selected object"}},
	{{"p", "pause the job"}, {"u", "resume the job (your pause)"}},
	{{"", "(on a lifecycle heading p and u act on the whole lifecycle)"}},
	{{"P", "pause all"}, {"U", "resume all"}},
	{{"h", "clear a hold"}, {"g", "test the guard"}},
	{{"e", "edit the job file"}, {"N", "new job"}},
	{{"v", "card of the job: items, run, pass, limits, hand-over (f: full, esc: back)"}},
	{{",", "settings: change a value in a job or config file (⏎ change, del clear, z undo)"}},
	{{"D", "delete the job (asks for its name)"}},
	{{"T", "take over a running run: stop it and open its session"}},
	{{"s", "stats: cost, tokens, refusals by job, item, day, run"}},
	{{"f", "the period of the stats: 30, 7, 90 days, or all"}},
	{{"⏎", "send a one-field form"}, {"ctrl+s", "send a form with fields"}},
	{{"tab", "next field in a form"}, {"q", "quit"}},
}

// helpLines is the help at width w: two columns of keys when they fit, else one, and the
// legends wrapped under their labels.
func helpLines(w int) []string {
	// Two columns when every pair fits on one line.
	const keyW = 10
	colW, rightW := 0, 0
	for _, r := range helpRows {
		if r[1].k != "" {
			colW = max(colW, lipgloss.Width(r[0].what)+2)
			rightW = max(rightW, lipgloss.Width(r[1].what))
		}
	}
	two := 2+2*keyW+colW+rightW <= w
	entry := func(k helpKey) []string {
		ls := wrap(k.what, w, strings.Repeat(" ", 2+keyW))
		ls[0] = fmt.Sprintf("  %-*s", keyW, k.k) + strings.TrimLeft(ls[0], " ")
		return ls
	}
	out := []string{"", "  Keys (each key means one thing on every screen)", ""}
	for _, r := range helpRows {
		switch {
		case r[1].k == "":
			out = append(out, entry(r[0])...)
		case two:
			left := fmt.Sprintf("%-*s%s", keyW, r[0].k, r[0].what)
			out = append(out, fit("  "+cell(left, keyW+colW)+fmt.Sprintf("%-*s%s", keyW, r[1].k, r[1].what), w))
		default:
			out = append(out, entry(r[0])...)
			out = append(out, entry(r[1])...)
		}
	}
	out = append(out, "")
	parts := func(f func() [][2]string) []string {
		var ps []string
		for _, p := range f() {
			ps = append(ps, p[0]+" "+p[1])
		}
		return ps
	}
	legends := []struct {
		label string
		parts []string
		sep   string
	}{
		{"Jobs", parts(jobLegend), "   "}, {"Items", parts(itemLegend), "   "}, {"Inbox", parts(inboxLegend), "   "}, {"Runs", parts(runLegend), "   "},
		{"Stats", []string{"tab: job › item › day › run", stDim.Render("·") + " no cost that day", "█ start-up", stDim.Render("░") + " the rest of the cost",
			stDim.Render("–") + " job file removed", stDim.Render("n/a") + " no record of the token use"}, "   "},
		{"Colours", []string{stAmber.Render("amber waits for you"), stRed.Render("red is broken"), stViolet.Render("violet is unsure"),
			stBlue.Render("blue is working"), stGreen.Render("green is active"), stDim.Render("dim is paused or settled")}, " · "},
	}
	for _, l := range legends {
		out = append(out, packParts(fmt.Sprintf("  %-9s", l.label), strings.Repeat(" ", 11), l.parts, l.sep, w)...)
	}
	return out
}

// packParts puts parts on lines of at most w columns, as many on a line as fit, and never
// breaks a part. The first line starts with first, and the others with indent.
func packParts(first, indent string, parts []string, sep string, w int) []string {
	var out []string
	line := first
	empty := true
	for _, p := range parts {
		switch {
		case empty:
			line += p
		case lipgloss.Width(line+sep+p) <= w:
			line += sep + p
		default:
			out = append(out, fit(line, w))
			line = indent + p
		}
		empty = false
	}
	return append(out, fit(line, w))
}

// helpRoom is the number of lines the help has on the screen, above its one key line.
func (m model) helpRoom() int { return max(m.h-5, 1) }

// helpScroll is the most that j moves the help down.
func (m model) helpScroll() int { return max(len(helpLines(m.w))-m.helpRoom()+1, 0) }

// viewHelp shows the lines of the help from helpTop, with a count of the lines below.
func (m model) viewHelp() string {
	lines, room := helpLines(m.w), m.helpRoom()
	if len(lines) <= room {
		return strings.Join(lines, "\n")
	}
	top := min(max(m.helpTop, 0), m.helpScroll())
	shown := lines[top:min(top+room-1, len(lines))]
	more := stDim.Render(fmt.Sprintf("  lines %d–%d of %d", top+1, top+len(shown), len(lines)))
	return strings.Join(append(append([]string{}, shown...), more), "\n")
}
