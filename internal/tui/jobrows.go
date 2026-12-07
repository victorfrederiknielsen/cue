package tui

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// jobRow is one row of the Jobs tab: a lifecycle heading or a job.
type jobRow struct {
	head  *daemon.LifecycleView // set on a heading
	group []jobView             // the jobs of a heading, in stage order
	job   *jobView              // set on a job row
	stage int                   // the stage of a job under a heading, or 0
	of    int                   // the jobs of its lifecycle, for "stage 3 of 6"
	under bool                  // the job sits under a heading
}

// jobRows returns the rows of the Jobs tab, in the order that the tab draws them.
func (m model) jobRows() []jobRow {
	jobs := m.data.jobs
	rows := make([]jobRow, 0, len(jobs)+len(m.data.lifecycles))
	member := map[string]bool{}
	for i := range m.data.lifecycles {
		lc := &m.data.lifecycles[i]
		var group []jobView
		for _, n := range lc.Jobs {
			if member[n] {
				continue
			}
			for _, j := range jobs {
				if j.Name == n && j.Lifecycle == lc.Name {
					group = append(group, j)
					member[n] = true
					break
				}
			}
		}
		rows = append(rows, jobRow{head: lc, group: group})
		for k := range group {
			rows = append(rows, jobRow{job: &group[k], stage: group[k].Stage, of: len(group), under: true})
		}
	}
	for i := range jobs {
		if !member[jobs[i].Name] {
			rows = append(rows, jobRow{job: &jobs[i]})
		}
	}
	return rows
}

// selRow returns the selected row of the Jobs tab. On other screens it returns the
// selected job as a job row.
func (m model) selRow() (jobRow, bool) {
	if m.screen == scJobs {
		rows := m.jobRows()
		if c := m.cur(); c < len(rows) {
			return rows[c], true
		}
		return jobRow{}, false
	}
	if j, ok := m.selJob(); ok {
		return jobRow{job: &j}, true
	}
	return jobRow{}, false
}

// lifecycleOf returns the listed lifecycle that holds job j, and its member count.
func (m model) lifecycleOf(j jobView) (*daemon.LifecycleView, int) {
	if j.Lifecycle == "" {
		return nil, 0
	}
	for i := range m.data.lifecycles {
		lc := &m.data.lifecycles[i]
		if lc.Name != j.Lifecycle {
			continue
		}
		n, in := 0, false
		for _, name := range lc.Jobs {
			for _, o := range m.data.jobs {
				if o.Name == name && o.Lifecycle == lc.Name {
					n++
					in = in || name == j.Name
				}
			}
		}
		if !in {
			return nil, 0
		}
		return lc, n
	}
	return nil, 0
}

// glyphText is the glyph of a job without its colour.
func glyphText(j jobView) string { return ansi.Strip(jobGlyph(j)) }

// headGlyph is the glyph of a heading: the worst glyph of its jobs.
func headGlyph(lc *daemon.LifecycleView, group []jobView) string {
	has := func(g string) bool {
		for _, j := range group {
			if glyphText(j) == g {
				return true
			}
		}
		return false
	}
	switch {
	case has("✗"):
		return stRed.Render("✗")
	case has("▲") || lc.Error != "" || len(lc.Problems) > 0:
		return stRed.Render("▲")
	case len(group) > 0 && func() bool {
		for _, j := range group {
			if glyphText(j) != "⏸" {
				return false
			}
		}
		return true
	}():
		return stDim.Render("⏸")
	case has("?"):
		return stAmber.Render("?")
	}
	for _, j := range group {
		// A job that runs shows the spinner, which no other rule uses.
		if !strings.Contains("✗▲⏸?●", glyphText(j)) {
			return stBlue.Render(spinner())
		}
	}
	return stGreen.Render("●")
}

// headTrigger is the TRIGGER cell of a heading.
func headTrigger(group []jobView) string {
	if len(group) == 1 {
		return "1 job"
	}
	return fmt.Sprintf("%d jobs", len(group))
}

// headCost is the cost of the jobs of a heading today.
func headCost(group []jobView) float64 {
	var sum float64
	for _, j := range group {
		sum += j.CostToday
	}
	return sum
}

// headState is the STATE cell of a heading: the exceptions in counts.
func headState(lc *daemon.LifecycleView, group []jobView) string {
	var parts []string
	if len(lc.Problems) > 0 {
		parts = append(parts, "lifecycle")
	}
	invalid, hold, paused := 0, 0, 0
	conds := map[string]int{}
	for _, j := range group {
		if !j.Loaded {
			invalid++
			continue
		}
		if len(j.State.Holds) > 0 {
			hold++
		}
		for c := range j.State.Conditions {
			conds[c]++
		}
		if j.State.Paused {
			paused++
		}
	}
	if lc.Error != "" {
		if len(group) == 0 {
			parts = append(parts, "lifecycle")
		} else {
			conds["lifecycle"] = len(group)
		}
	}
	if invalid > 0 {
		parts = append(parts, fmt.Sprintf("%d invalid", invalid))
	}
	if hold > 0 {
		parts = append(parts, fmt.Sprintf("%d hold", hold))
	}
	names := make([]string, 0, len(conds))
	for c := range conds {
		names = append(names, c)
	}
	sort.Strings(names)
	for _, c := range names {
		parts = append(parts, fmt.Sprintf("%d %s", conds[c], c))
	}
	if paused > 0 {
		parts = append(parts, fmt.Sprintf("%d paused", paused))
	}
	if lc.Drift != nil && lc.Drift.State == lifecycleinstall.StateDrift {
		parts = append(parts, "drift")
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	wait, run := 0, 0
	for _, j := range group {
		if j.Loaded && j.Counts[store.Waiting] > 0 {
			wait++
		}
		if j.Loaded && len(j.Running) > 0 {
			run++
		}
	}
	if wait == 1 {
		parts = append(parts, stAmber.Render("1 waits for you"))
	} else if wait > 1 {
		parts = append(parts, stAmber.Render(fmt.Sprintf("%d wait for you", wait)))
	}
	if run > 0 {
		parts = append(parts, stBlue.Render(fmt.Sprintf("%d running", run)))
	}
	if len(parts) == 0 {
		return "active"
	}
	return strings.Join(parts, " · ")
}

// rowCells are the cells of one row of the Jobs list.
type rowCells struct {
	glyph, name, trig, state, last, cost string
	dim                                  bool
}

// jobCells returns the cells of a row. The cost is empty when the row shows none.
func (m model) jobCells(r jobRow) rowCells {
	if lc := r.head; lc != nil {
		cells := rowCells{glyph: headGlyph(lc, r.group), name: lc.Name, trig: headTrigger(r.group),
			state: headState(lc, r.group), cost: fmt.Sprintf("$%.2f", headCost(r.group))}
		cells.dim = ansi.Strip(cells.glyph) == "⏸"
		return cells
	}
	j := *r.job
	c := rowCells{glyph: jobGlyph(j), name: j.Name, trig: j.Trigger, state: jobStatus(j), last: m.lastRun(j.Name)}
	if r.under {
		c.name = "  " + j.Name
	}
	if j.Loaded {
		c.cost = money(j.CostToday, j.DailyCost)
	}
	// A job that you paused recedes: its whole row is dim.
	c.dim = j.State.Paused && len(j.State.Holds) == 0 && j.Loaded
	return c
}

// headDetail is the detail block of a heading.
func (m model) headDetail(r jobRow) []string {
	lc := r.head
	meta := "lifecycle · " + headTrigger(r.group)
	if sum := headCost(r.group); sum > 0 {
		meta += fmt.Sprintf(" · $%.2f today", sum)
	}
	var body []string
	switch {
	case lc.Error != "":
		body = append(body, stRed.Render("▲ ")+"lifecycle: "+lifecycleError(lc)+"; the jobs stay held")
	case len(lc.Problems) > 0:
		for _, p := range lc.Problems {
			body = append(body, stRed.Render("▲ ")+"lifecycle: "+p)
		}
	default:
		if f := flowLine(lc); f != "" {
			body = append(body, f)
		}
		if n := needLine(r.group); n != "" {
			body = append(body, n)
		}
	}
	if lc.Drift != nil {
		body = append(body, lc.Drift.Lines()...)
	}
	return block(m.w, lc.Name, meta, body...)
}

// lifecycleError is the load error of a broken lifecycle file, with the file name first.
func lifecycleError(lc *daemon.LifecycleView) string {
	base := filepath.Base(lc.File)
	if lc.File == "" || strings.HasPrefix(lc.Error, base) {
		return lc.Error
	}
	return base + ": " + lc.Error
}

// flowLine writes the handover order of a lifecycle in one line: the levels joined with
// an arrow, the jobs of one level joined with a comma.
func flowLine(lc *daemon.LifecycleView) string {
	if lc.Error != "" || len(lc.Problems) > 0 || len(lc.Jobs) == 0 {
		return ""
	}
	level := map[string]int{}
	for _, n := range lc.Jobs {
		level[n] = 0
	}
	for range lc.Jobs {
		changed := false
		for _, s := range lc.Stages {
			for _, t := range s.Then {
				if _, ok := level[t]; ok && level[t] < level[s.Job]+1 && level[s.Job] < len(lc.Jobs) {
					level[t] = level[s.Job] + 1
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	top := 0
	for _, l := range level {
		top = max(top, l)
	}
	groups := make([][]string, top+1)
	for _, n := range lc.Jobs {
		groups[level[n]] = append(groups[level[n]], n)
	}
	var lines []string
	for _, g := range groups {
		if len(g) > 0 {
			lines = append(lines, strings.Join(g, ", "))
		}
	}
	return strings.Join(lines, " → ")
}

// exceptionWords names the holds and conditions of a job, without its pause.
func exceptionWords(j jobView) string {
	var hs []string
	for h := range j.State.Holds {
		hs = append(hs, h+" hold")
	}
	for c := range j.State.Conditions {
		hs = append(hs, c)
	}
	sort.Strings(hs)
	return strings.Join(hs, " · ")
}

// needLine lists the jobs that need the operator, the worst first.
func needLine(group []jobView) string {
	var invalid, held, paused, waits []jobView
	allPaused := len(group) > 0
	for _, j := range group {
		allPaused = allPaused && j.State.Paused
		switch glyphText(j) {
		case "✗":
			invalid = append(invalid, j)
		case "▲":
			held = append(held, j)
		case "⏸":
			paused = append(paused, j)
		case "?":
			waits = append(waits, j)
		}
	}
	var parts []string
	for _, j := range invalid {
		parts = append(parts, stRed.Render("✗ ")+j.Name+" invalid")
	}
	for _, j := range held {
		parts = append(parts, stRed.Render("▲ ")+j.Name+" "+exceptionWords(j))
	}
	switch {
	case allPaused && len(paused) > 0:
		if len(parts) > 0 {
			parts = append(parts, "all other jobs paused")
		} else {
			parts = append(parts, "all jobs paused")
		}
	default:
		for _, j := range paused {
			parts = append(parts, stDim.Render("⏸ ")+j.Name+" paused")
		}
	}
	switch len(waits) {
	case 0:
	case 1:
		parts = append(parts, stAmber.Render("? ")+waits[0].Name+" waits for you")
	default:
		parts = append(parts, stAmber.Render("? ")+fmt.Sprintf("%d wait for you", len(waits)))
	}
	for _, j := range group {
		if j.State.Paused {
			for _, id := range j.Running {
				parts = append(parts, "run:"+id+" keeps going")
			}
		}
	}
	return strings.Join(parts, " · ")
}

// lifecycleLines are the two lines that a job of a lifecycle adds to its detail block:
// the handover, and the origin of its shared values.
func (m model) lifecycleLines(j jobView) []string {
	lc, of := m.lifecycleOf(j)
	if lc == nil {
		return nil
	}
	var parts []string
	if lc.Error == "" && len(lc.Problems) == 0 {
		for _, s := range lc.Stages {
			if s.Job != j.Name || s.Approve == "" {
				continue
			}
			to := "—"
			if len(s.Then) > 0 {
				to = strings.Join(s.Then, ", ")
			}
			parts = append(parts, "after "+s.Approve+" → "+to)
		}
	}
	if lc.Error != "" || j.Stage == 0 {
		parts = append(parts, "in "+lc.Name)
	} else {
		parts = append(parts, fmt.Sprintf("stage %d of %d in %s", j.Stage, of, lc.Name))
	}
	lines := []string{strings.Join(parts, " · ")}
	if l := m.sourcesLine(j, lc.Name); l != "" {
		lines = append(lines, l)
	}
	return lines
}

// sourcesLine says where the values of a job come from. It names no secret.
func (m model) sourcesLine(j jobView, lifecycle string) string {
	src := m.data.sources
	if src == nil || m.data.sourcesOf != j.Name {
		return ""
	}
	all := append([]daemon.Source(nil), src.Vars...)
	if src.Cwd != nil {
		c := *src.Cwd
		if c.Name == "" {
			c.Name = "cwd"
		}
		all = append(all, c)
	}
	var gives, own, over []string
	for _, s := range all {
		switch {
		case s.From == "lifecycle":
			gives = append(gives, s.Name)
		case s.Hides != "":
			over = append(over, fmt.Sprintf("%s overrides %s (%s)", s.Name, lifecycle, s.Hides))
		default:
			own = append(own, s.Name)
		}
	}
	var parts []string
	if len(gives) > 0 {
		parts = append(parts, lifecycle+" gives "+strings.Join(gives, ", "))
	}
	parts = append(parts, over...)
	if len(own) > 0 {
		parts = append(parts, "own: "+strings.Join(own, ", "))
	}
	return strings.Join(parts, " · ")
}

// headKeys are the action keys of a heading.
func headKeys(group []jobView) []key {
	var acts []key
	notPaused, paused := false, false
	for _, j := range group {
		if j.State.Paused {
			paused = true
		} else {
			notPaused = true
		}
	}
	if notPaused {
		acts = append(acts, key{"p", "pause lifecycle"})
	}
	if paused {
		acts = append(acts, key{"u", "resume lifecycle"})
	}
	return acts
}

// poster is the part of the control client that a lifecycle action needs.
type poster interface {
	Post(path string, in, out any) error
}

// lifecycleCmd pauses (p) or resumes (u) the whole lifecycle name.
func (m model) lifecycleCmd(name, key string) tea.Cmd {
	return postLifecycle(m.c, name, key)
}

func postLifecycle(c poster, name, key string) tea.Cmd {
	verb := "pause"
	if key == "u" {
		verb = "resume"
	}
	return func() tea.Msg {
		var res daemon.LifecycleResult
		if err := c.Post("/lifecycles/"+name+"/"+verb, nil, &res); err != nil {
			return errMsg(err.Error())
		}
		if res.Lifecycle == "" {
			res.Lifecycle = name
		}
		if res.Verb == "" {
			res.Verb = verb
		}
		text, failed := lifecycleFlash(res)
		if failed {
			return errMsg(text)
		}
		return flashMsg(text)
	}
}

// lifecycleFlash builds the flash line of a lifecycle pause or resume.
func lifecycleFlash(res daemon.LifecycleResult) (text string, failed bool) {
	count := map[string]int{}
	runs, nfailed, firstErr := 0, 0, ""
	for _, r := range res.Jobs {
		count[r.Result]++
		runs += len(r.Running)
		if r.Result == daemon.ResultFailed {
			if nfailed == 0 {
				firstErr = r.Error
			}
			nfailed++
		}
	}
	done, past := count[daemon.ResultPaused], "paused"
	if res.Verb == "resume" {
		done, past = count[daemon.ResultResumed], "resumed"
	}
	if done == 0 {
		text = "no job changed in " + res.Lifecycle
	} else {
		text = fmt.Sprintf("%s %s of %s", past, plural(done, "job"), res.Lifecycle)
	}
	if res.Verb == "resume" {
		if n := count[daemon.ResultStaysPaused]; n > 0 {
			text += fmt.Sprintf(" · %d stay paused", n)
		}
		if n := count[daemon.ResultHeld]; n > 0 {
			text += fmt.Sprintf(" · %d held", n)
		}
	} else {
		if runs == 1 {
			text += " · 1 run keeps going"
		} else if runs > 1 {
			text += fmt.Sprintf(" · %d runs keep going", runs)
		}
		if n := count[daemon.ResultAlreadyPaused]; n > 0 {
			text += fmt.Sprintf(" · %d already paused", n)
		}
	}
	if nfailed > 0 {
		text += fmt.Sprintf(" · %d failed: %s", nfailed, firstErr)
	}
	return text, nfailed > 0
}
