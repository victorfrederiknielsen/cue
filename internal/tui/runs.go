package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The top level has two tabs: Jobs and Runs. They are two screens, so that each keeps its
// own cursor, and tab switches between them without adding to the way back.

// topTabs is the tab line of the top level. The Runs label counts the live runs in blue.
func (m model) topTabs() string {
	live := 0
	for _, r := range m.data.runs {
		if r.Status == store.RunRunning {
			live++
		}
	}
	runs := "Runs"
	label := func(name string, on bool, extra string) string {
		if on {
			return stBold.Render("["+name) + extra + stBold.Render("]")
		}
		return " " + name + extra + " "
	}
	extra := ""
	if live > 0 {
		extra = stDim.Render(" · ") + stBlue.Render(fmt.Sprintf("%d running", live))
	}
	return strings.TrimRight(" "+label("Jobs", m.screen == scJobs, "")+"  "+label(runs, m.screen == scRuns, extra), " ")
}

// runList is the runs of the list on screen, newest first, that match the filter.
func (m model) runList() []store.Run {
	var out []store.Run
	for _, r := range m.data.runs {
		if m.match(r.ID, r.Job, r.Title, r.Kind, runWord(r), r.Reason, store.OutcomeLine(r.Summary)) {
			out = append(out, r)
		}
	}
	return out
}

// runWhat is the WHAT cell of a run: what it worked on, with its kind in front when it
// is a reply or an attach.
func runWhat(r store.Run) string {
	t := r.Title
	if t == "" {
		t = stDim.Render("no item")
	}
	switch r.Kind {
	case store.KindReply:
		return stDim.Render("reply · ") + t
	case store.KindAttach:
		return stDim.Render("attach · ") + t
	}
	return t
}

// runStatus is the STATUS cell: amber when the run waits for you, red when it failed,
// dim when it is settled.
func runStatus(r store.Run) string {
	w := runWord(r)
	switch {
	case r.Leaked || r.Status == store.RunFailed:
		return stRed.Render(w)
	case r.NeedsYou:
		return stAmber.Render(w)
	case r.Status == store.RunRunning:
		return w
	}
	return stDim.Render(w)
}

// runTable lays out a run list: glyph, WHEN, JOB (when showJob), WHAT, STATUS, TOOK, COST.
// WHAT takes the spare width; COST and then TOOK go first when the screen is narrow.
func runTable(rs []store.Run, c, w int, showJob bool) []string {
	const whenW, statusW, tookW, costW = 8, 10, 5, 7
	jobW := 0
	if showJob {
		jobW = 3
		for _, r := range rs {
			jobW = max(jobW, lipgloss.Width(r.Job))
		}
		jobW = min(jobW, 16) + 2
	}
	cost := false
	for _, r := range rs {
		cost = cost || r.Cost > 0
	}
	fixed := func(took, cost bool) int {
		n := 2 + whenW + 2 + jobW + statusW
		if took {
			n += tookW + 2
		}
		if cost {
			n += costW
		}
		return n
	}
	took := true
	if w-fixed(took, cost) < 24 {
		cost = false
	}
	if w-fixed(took, cost) < 24 {
		took = false
	}
	// Two spaces after WHAT, and one column for the selection bar that row puts in front.
	// A long title is about 72 columns; past that, the spare width stays at the right edge
	// so that the status stays near the title.
	whatW := min(max(w-fixed(took, cost)-3, 12), 72)
	hdr := cell("", 2) + rcell("WHEN", whenW) + "  "
	if showJob {
		hdr += cell("JOB", jobW)
	}
	hdr += cell("WHAT", whatW+2) + cell("STATUS", statusW)
	if took {
		hdr += rcell("TOOK", tookW) + "  "
	}
	if cost {
		hdr += rcell("COST", costW)
	}
	out := []string{head(strings.TrimRight(hdr, " ")), listMark}
	for i, r := range rs {
		line := runGlyph(r) + " " + stDim.Render(rcell(ago(r.Started), whenW)) + "  "
		if showJob {
			line += cell(r.Job, jobW)
		}
		line += cell(runWhat(r), whatW) + "  " + cell(runStatus(r), statusW)
		if took {
			line += stDim.Render(rcell(dur(r), tookW)) + "  "
		}
		if cost && r.Cost > 0 {
			line += stDim.Render(rcell(fmt.Sprintf("$%.2f", r.Cost), costW))
		}
		out = append(out, row(i == c, w, strings.TrimRight(line, " ")))
	}
	return out
}

// runDock is the detail block of the selected run: what it worked on, the run and its
// times, then its question, its failure, or its summary.
func (m model) runDock(r store.Run) []string {
	title := r.Title
	if title == "" {
		title = "run " + r.ID
	}
	meta := []string{"run " + r.ID}
	// On a job's own screen the job is the screen's title.
	if m.screen != scJob {
		meta = append(meta, r.Job)
	}
	if r.Kind != store.KindRun {
		meta = append(meta, r.Kind)
	}
	if r.Started > 0 {
		meta = append(meta, "started "+time.Unix(r.Started, 0).Format("15:04"))
	}
	if d := dur(r); d != "" {
		if r.Status == store.RunRunning {
			meta = append(meta, d+" so far")
		} else {
			meta = append(meta, "took "+d)
		}
	}
	if r.Cost > 0 {
		meta = append(meta, fmt.Sprintf("$%.2f", r.Cost))
	}
	var body []string
	switch {
	case r.NeedsYou:
		if q := m.runQuestion(r.ID); q != "" {
			body = append(body, stAmber.Render("? ")+mdInline(q))
		}
	case r.Reason != "" && (r.Status == store.RunFailed || r.Leaked):
		line := stRed.Render("✗ ") + r.Reason
		if r.Status == store.RunFailed && r.NextAttempt > 0 {
			line += stDim.Render(" · next attempt " + clock(r.NextAttempt))
		}
		body = append(body, line)
	case r.Reason != "":
		// A run that ended well can still say why it ended, such as an attach you left.
		body = append(body, stDim.Render(r.Reason))
	case r.Progress != "":
		// One line, cut to the width that block wraps at: two columns of margin and an
		// indent of three.
		body = append(body, fit(r.Progress, m.w-5))
	case r.Summary != "":
		body = append(body, mdInline(store.OutcomeLine(r.Summary)))
	}
	if pr := prLine(r); pr != "" {
		body = append(body, pr)
	}
	return block(m.w, ansi.Strip(title), strings.Join(meta, " · "), body...)
}

// prLine is the PR line of a run's detail block: the PR as a teal link, whether it is
// still a draft, when cue last updated it, and the state of the last update.
func prLine(r store.Run) string {
	if r.PRLink == "" {
		return ""
	}
	line := hyperlink(r.PRLink, stLink.Render(prName(r.PRLink)))
	// The gate marks the PR ready for review in the ended hook, after the run.
	if r.Status == store.RunRunning || r.Status == store.RunFailed {
		line += " draft"
	}
	if r.PRAt > 0 {
		line += stDim.Render(" · updated " + ago(r.PRAt))
	}
	if r.UpdateFailed != "" {
		line += stRed.Render(" · last update failed: " + r.UpdateFailed)
	}
	if r.NextUpdate > 0 && r.NextUpdate > time.Now().Unix() {
		line += stDim.Render(" · next update " + clock(r.NextUpdate))
	}
	return line
}

// prName is "PR #142" for a link that ends in /pull/142, or the link itself.
func prName(link string) string {
	if i := strings.LastIndex(link, "/pull/"); i >= 0 {
		n := strings.TrimRight(link[i+len("/pull/"):], "/")
		if n != "" && strings.Trim(n, "0123456789") == "" {
			return "PR #" + n
		}
	}
	return link
}

// clock writes a time of day as 15:04.
func clock(ts int64) string {
	return time.Unix(ts, 0).Format("15:04")
}

// runQuestion is the question that a run asks, from the inbox.
func (m model) runQuestion(run string) string {
	for _, row := range m.data.inbox {
		if row.Run != run {
			continue
		}
		for _, q := range row.Questions {
			if q.Question != "" {
				return q.Question
			}
		}
	}
	return ""
}

// viewRuns is the Runs tab of the top level: every run of every job, newest first.
func (m model) viewRuns() string {
	var b strings.Builder
	b.WriteString(m.topTabs())
	if m.filter != "" {
		b.WriteString("  " + m.filterTag())
	}
	if len(m.data.runs) >= topRunsLimit {
		b.WriteString(newestNote(topRunsLimit, "runs"))
	}
	b.WriteString("\n\n")
	rs := m.runList()
	if len(rs) == 0 {
		switch {
		case !m.started:
			b.WriteString("  " + stDim.Render("loading…") + "\n")
		case m.filter != "":
			b.WriteString("  " + stDim.Render("no run matches the filter · esc clears it") + "\n")
		default:
			b.WriteString("  " + stDim.Render("no runs yet · a job runs when its gate finds work, or with n on the Jobs tab") + "\n")
		}
		return b.String()
	}
	c := m.cur()
	b.WriteString(strings.Join(runTable(rs, c, m.w, true), "\n") + "\n")
	b.WriteString(dock + "\n" + strings.Join(m.runDock(rs[c]), "\n") + "\n")
	return b.String()
}

// selectedRunID is the run under the cursor of a run list, or "".
func (m model) selectedRunID() string {
	if m.screen != scRuns && (m.screen != scJob || m.tab != tabRuns) {
		return ""
	}
	if rs := m.runList(); m.cur() < len(rs) {
		return rs[m.cur()].ID
	}
	return ""
}

// keepRun puts the cursor of a run list back on the run it was on, after new runs came in
// at the top. The list is newest first, so without this the selection would slide down.
func (m model) keepRun(id string) model {
	if id == "" {
		return m
	}
	for i, r := range m.runList() {
		if r.ID == id {
			m.cursor[m.screen] = i
			break
		}
	}
	return m
}

// lastRun is the newest run of a job that has ended: its glyph and its age. A running
// run is in the job's state already.
func (m model) lastRun(job string) string {
	for _, r := range m.data.runs {
		if r.Job == job && r.Status != store.RunRunning {
			// The glyph without its colour: the row's own glyph carries the colour.
			return ansi.Strip(runGlyph(r)) + " " + stDim.Render(ago(r.Started))
		}
	}
	return ""
}
