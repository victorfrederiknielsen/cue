package tui

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/runrec"
	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// pivot is what one row of the Stats page is.
type pivot int

const (
	pvJob pivot = iota
	pvItem
	pvDay
	pvRun
)

var pivotNames = []string{"job", "item", "day", "run"}

// periods are the periods that f cycles through.
var periods = []string{"30d", "7d", "90d", "all"}

// statsView is one level of the Stats page: what a row is, and the drill filters.
type statsView struct {
	Pivot  pivot  `json:"pivot"`
	Job    string `json:"job"`
	Item   string `json:"item"`
	Day    string `json:"day"`
	Cursor int    `json:"cursor"`
}

// pivots are the pivots that a view offers: all four at the top, the ones below a job
// inside a job, and only runs inside an item or a day.
func (v statsView) pivots() []pivot {
	switch {
	case v.Item != "" || v.Day != "":
		return []pivot{pvRun}
	case v.Job != "":
		return []pivot{pvItem, pvDay, pvRun}
	}
	return []pivot{pvJob, pvItem, pvDay, pvRun}
}

// nextPivot is the pivot that tab moves to, or the same pivot when there is no other.
func (v statsView) nextPivot() pivot {
	ps := v.pivots()
	for i, p := range ps {
		if p == v.Pivot {
			return ps[(i+1)%len(ps)]
		}
	}
	return ps[0]
}

// statsQuery is the /stats request of a view.
func statsQuery(v statsView, period int, withJob bool) string {
	q := url.Values{}
	q.Set("since", periods[period])
	if withJob && v.Job != "" {
		q.Set("job", v.Job)
	}
	if v.Item != "" {
		q.Set("item", v.Item)
	}
	if v.Day != "" {
		q.Set("day", v.Day)
	}
	return "/stats?" + q.Encode()
}

func periodWords(p int) string {
	d, _ := stats.ParseSince(periods[p])
	return stats.Since(d)
}

// statsLen is the number of rows of the current pivot, after the filter.
func (m model) statsLen() int {
	if m.data.stats == nil {
		return 0
	}
	switch m.sv.Pivot {
	case pvJob:
		return len(m.statsJobs())
	case pvItem:
		return len(m.statsItems())
	case pvDay:
		return len(m.statsDays())
	}
	return len(m.statsRuns())
}

func (m model) statsJobs() []stats.Job {
	var out []stats.Job
	for _, j := range m.data.stats.Jobs {
		if m.match(j.Job) {
			out = append(out, j)
		}
	}
	return out
}

func (m model) statsItems() []stats.Item {
	var out []stats.Item
	for _, it := range m.data.stats.Items {
		if m.match(it.Key, it.Title, statusWord(it.Status)) {
			out = append(out, it)
		}
	}
	return out
}

func (m model) statsDays() []stats.Day {
	var out []stats.Day
	for _, d := range m.data.stats.Days {
		if m.match(d.Day, dayLabel(d.Start)) {
			out = append(out, d)
		}
	}
	return out
}

func (m model) statsRuns() []stats.Run {
	var out []stats.Run
	for _, r := range m.data.stats.Runs {
		fields := []string{r.ID, r.Job, r.Key, r.Title, r.Kind, r.Status}
		for _, d := range r.Denied {
			fields = append(fields, d.Call)
		}
		if m.match(fields...) {
			out = append(out, r)
		}
	}
	return out
}

// scopeRuns are the runs behind the rows on screen: all runs of the report, or with a
// filter, the runs of the rows that match it.
func (m model) scopeRuns() []stats.Run {
	rep := m.data.stats
	if m.filter == "" {
		return rep.Runs
	}
	keep := map[string]bool{}
	switch m.sv.Pivot {
	case pvJob:
		for _, j := range m.statsJobs() {
			keep[j.Job] = true
		}
	case pvItem:
		for _, it := range m.statsItems() {
			keep[it.Key] = true
		}
	case pvDay:
		for _, d := range m.statsDays() {
			keep[d.Day] = true
		}
	case pvRun:
		return m.statsRuns()
	}
	var out []stats.Run
	for _, r := range rep.Runs {
		var k string
		switch m.sv.Pivot {
		case pvJob:
			k = r.Job
		case pvItem:
			k = r.Key
		case pvDay:
			k = time.Unix(r.Started, 0).Format("2006-01-02")
		}
		if keep[k] {
			out = append(out, r)
		}
	}
	return out
}

// strip sums the runs on screen and their cost a day.
func (m model) strip() (stats.Sum, []float64) {
	rep := m.data.stats
	if m.filter == "" {
		return rep.Total, rep.Daily
	}
	var s stats.Sum
	daily := make([]float64, len(rep.Daily))
	from := time.Unix(rep.From, 0)
	for _, r := range m.scopeRuns() {
		s.Runs++
		if r.Status == store.RunFailed {
			s.Failed++
			s.FailedCost += r.Cost
		}
		s.Refused += r.Refused
		s.Cost += r.Cost
		s.StartupCost += r.StartupCost
		s.Startup += r.Startup
		i := int(dayStart(time.Unix(r.Started, 0)).Sub(from).Hours()/24 + 0.5)
		if i >= 0 && i < len(daily) {
			daily[i] += r.Cost
		}
	}
	return s, daily
}

func dayStart(t time.Time) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, t.Location())
}

// statsEnter drills down from the selected row: a job to its items, an item or a day to
// its runs, a run to the Run screen.
func (m model) statsEnter() (model, bool) {
	if m.data.stats == nil {
		return m, false
	}
	c := m.cur()
	next := m.sv
	next.Cursor = 0
	switch m.sv.Pivot {
	case pvJob:
		js := m.statsJobs()
		if c >= len(js) {
			return m, false
		}
		next.Job, next.Pivot = js[c].Job, pvItem
		if !m.jobHasItems(js[c].Job) {
			next.Pivot = pvRun
		}
	case pvItem:
		is := m.statsItems()
		if c >= len(is) {
			return m, false
		}
		next.Item, next.Pivot = is[c].Key, pvRun
	case pvDay:
		ds := m.statsDays()
		if c >= len(ds) {
			return m, false
		}
		next.Day, next.Pivot = ds[c].Day, pvRun
	case pvRun:
		rs := m.statsRuns()
		if c >= len(rs) {
			return m, false
		}
		m.runID = rs[c].ID
		return m.open(scRun), true
	}
	cur := m.sv
	cur.Cursor = c
	m.sback = append(m.sback, cur)
	m.sv = next
	m.cursor[scStats] = 0
	m.filter = ""
	m.data.stats = nil
	return m, true
}

func (m model) jobHasItems(job string) bool {
	for _, it := range m.data.stats.Items {
		for _, j := range it.Jobs {
			if j == job {
				return true
			}
		}
	}
	return false
}

// statsUp goes one drill level up, to the row it came from.
func (m model) statsUp() model {
	n := len(m.sback)
	m.sv = m.sback[n-1]
	m.sback = m.sback[:n-1]
	m.cursor[scStats] = m.sv.Cursor
	m.data.stats = nil
	return m
}

// scol is a column of a stats table. Columns with a lower keep give way first when the
// screen is narrow; a flex column takes the width that is left.
type scol struct {
	head  string
	w     int
	right bool
	keep  int
	flex  bool
	min   int // the narrowest a flex column may be; 8 when zero
	cell  func(i int) string
}

// fitCols drops the columns that do not fit w, lowest keep first, and gives a flex column
// what is left.
func fitCols(cols []scol, w int) []scol {
	least := func(c scol) int {
		if c.min > 0 {
			return c.min
		}
		return 8
	}
	need := func(cs []scol) int {
		n := 0
		for _, c := range cs {
			if c.flex {
				n += least(c)
			} else {
				n += c.w
			}
		}
		return n
	}
	for need(cols) > w {
		low := -1
		for i, c := range cols {
			if c.keep < 100 && (low < 0 || c.keep < cols[low].keep) {
				low = i
			}
		}
		if low < 0 {
			break
		}
		cols = append(cols[:low:low], cols[low+1:]...)
	}
	rest := w - need(cols)
	for i := range cols {
		if cols[i].flex {
			cols[i].w = least(cols[i]) + rest
			break
		}
	}
	return cols
}

func renderHead(cols []scol) string {
	var b strings.Builder
	for _, c := range cols {
		if c.right {
			b.WriteString(rcell(c.head, c.w-2) + "  ")
		} else {
			b.WriteString(cell(c.head, c.w))
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func renderRow(cols []scol, i int) string {
	var b strings.Builder
	for _, c := range cols {
		if c.right {
			b.WriteString(rcell(c.cell(i), c.w-2) + "  ")
		} else {
			b.WriteString(cell(c.cell(i), c.w-1) + " ")
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// segs joins the parts with a dim " · ", and leaves out whole parts from the right when
// they do not fit w columns. It never cuts a part.
func segs(w int, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p == "" {
			continue
		}
		next := strings.Join(append(append([]string{}, keep...), p), stDim.Render(" · "))
		if lipgloss.Width(next) > w && len(keep) > 0 {
			break
		}
		keep = append(keep, p)
	}
	return strings.Join(keep, stDim.Render(" · "))
}

// listSegs is segs for a list: when items do not fit, a dim "+N" says how many.
func listSegs(w int, parts ...string) string {
	for n := len(parts); n > 0; n-- {
		shown := append([]string{}, parts[:n]...)
		if n < len(parts) {
			shown = append(shown, stDim.Render(fmt.Sprintf("+%d", len(parts)-n)))
		}
		line := strings.Join(shown, stDim.Render(" · "))
		if lipgloss.Width(line) <= w || n == 1 {
			return line
		}
	}
	return ""
}

// spark draws a sparkline in the default colour, with dim dots for days without cost.
func spark(vals []float64, hi float64) string {
	var b strings.Builder
	for _, r := range stats.Spark(vals, hi) {
		if r == stats.SparkZero {
			b.WriteString(stDim.Render(string(r)))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func tail(vals []float64, n int) []float64 {
	if n < len(vals) {
		return vals[len(vals)-n:]
	}
	return vals
}

func num(n int) string { return fmt.Sprint(n) }

// dayLabel writes a day as "Fri  9 Oct", so that the months line up.
func dayLabel(ts int64) string { return time.Unix(ts, 0).Format("Mon _2 Jan") }

// noUse is a dim "n/a" for a value of a run that cue has no record of.
func noUse(r stats.Run, s string) string {
	if r.Source == "" || r.Source == "none" {
		return stDim.Render("n/a")
	}
	return s
}

// costLine is the cost a day of the runs on screen: a sparkline, or the days in words
// when there are fewer than three.
func (m model) costLine(daily []float64) string {
	rep := m.data.stats
	from := time.Unix(rep.From, 0)
	var on []string
	for i, v := range daily {
		if v > 0 {
			on = append(on, from.AddDate(0, 0, i).Format("2 Jan"))
		}
	}
	label := " " + stDim.Render("cost a day") + "  "
	switch {
	case len(on) == 0:
		return ""
	case len(on) == 1:
		return label + "all on " + on[0]
	case len(on) == 2:
		return label + "on " + on[0] + " and " + on[1]
	}
	room := m.w - 2 - 12 - 22
	shown, cut := daily, false
	if room < len(daily) {
		shown, cut = tail(daily, max(room, 7)), true
	}
	hi, at := stats.Max(shown)
	day := from.AddDate(0, 0, at+len(daily)-len(shown)).Format("2 Jan")
	s := label
	if cut {
		s += stDim.Render("…")
	}
	if cut {
		return s + spark(shown, hi) + " " + stDim.Render(fmt.Sprintf("max %s in the last %d days", stats.Money(hi), len(shown)))
	}
	return s + spark(shown, hi) + " " + stDim.Render("max "+stats.Money(hi)+" · "+day)
}

func (m model) statsTitle() string {
	title := " " + stBold.Render("Stats")
	if m.sv.Job != "" {
		title += "  " + m.sv.Job + stDim.Render(" ›")
	}
	if m.sv.Item != "" {
		if m.sv.Job == "" {
			title += " "
		}
		title += " " + m.sv.Item + stDim.Render(" ›")
	}
	if m.sv.Day != "" {
		title += "  " + mustDay(m.sv.Day).Format("Mon 2 Jan") + stDim.Render(" ›")
	}
	ps := m.sv.pivots()
	if m.sv.Job == "" && m.sv.Item == "" && m.sv.Day == "" {
		title += " "
	}
	if len(ps) == 1 {
		title += " " + pivotNames[ps[0]] + "s"
	} else {
		title += " " + stDim.Render("by ")
		for _, p := range ps {
			if p == m.sv.Pivot {
				title += stBold.Render("["+pivotNames[p]+"]") + " "
			} else {
				title += stDim.Render(pivotNames[p]) + " "
			}
		}
	}
	title += m.filterTag()
	right := stDim.Render(periodWords(m.period))
	gap := max(m.w-lipgloss.Width(title)-lipgloss.Width(right)-1, 2)
	return title + strings.Repeat(" ", gap) + right
}

func mustDay(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s, time.Local)
	return t
}

func (m model) viewStats() string {
	var b strings.Builder
	b.WriteString(m.statsTitle() + "\n")
	rep := m.data.stats
	if rep == nil {
		b.WriteString("\n " + stDim.Render("loading…") + "\n")
		return b.String()
	}
	if rep.Total.Runs == 0 {
		b.WriteString("\n " + stDim.Render("no runs in this period · f changes the period") + "\n")
		return b.String()
	}
	t, daily := m.strip()
	// The strip leads with the cost; a narrow screen first shortens the start-up part,
	// then leaves out the counts from the right.
	stripParts := func(startup string) []string {
		return []string{stBold.Render(stats.Money(t.Cost)) + " in " + plural(t.Runs, "run"), startup,
			fmt.Sprintf("%d failed", t.Failed), fmt.Sprintf("%d refused", t.Refused)}
	}
	parts := stripParts("start-up " + stats.Percent(t.StartupCost, t.Cost) + " of the cost")
	if lipgloss.Width(strings.Join(parts, " · ")) > m.w-2 {
		parts = stripParts("start-up " + stats.Percent(t.StartupCost, t.Cost))
	}
	if lipgloss.Width(strings.Join(parts, " · ")) > m.w-2 {
		parts[0] = stBold.Render(stats.Money(t.Cost))
	}
	b.WriteString(" " + segs(m.w-2, parts...) + "\n")
	if m.sv.Pivot != pvDay {
		if l := m.costLine(daily); l != "" {
			b.WriteString(l + "\n")
		}
	}
	if m.h >= 20 {
		b.WriteString("\n")
	}
	c := m.cur()
	var cols []scol
	var n int
	var detail []string
	w := m.w - 2
	switch m.sv.Pivot {
	case pvJob:
		js := m.statsJobs()
		n = len(js)
		hi := 0.0
		nameW := 6
		for _, j := range js {
			h, _ := stats.Max(j.Daily)
			hi = max(hi, h)
			nameW = max(nameW, lipgloss.Width(j.Job))
		}
		cols = []scol{
			{head: "", w: 2, keep: 100, cell: func(i int) string { return m.jobGlyphOf(js[i].Job) }},
			{head: "JOB", w: min(nameW, 24) + 2, keep: 100, cell: func(i int) string { return js[i].Job }},
			{head: "RUNS", w: 6, right: true, keep: 40, cell: func(i int) string { return num(js[i].Runs) }},
			{head: "FAILED", w: 8, right: true, keep: 30, cell: func(i int) string { return num(js[i].Failed) }},
			{head: "COST", w: 9, right: true, keep: 100, cell: func(i int) string { return stats.Money(js[i].Cost) }},
			{head: "PER RUN", w: 9, right: true, keep: 15, cell: func(i int) string { return stats.Money(js[i].Cost / float64(max(js[i].Runs, 1))) }},
			{head: "START-UP", w: 10, right: true, keep: 50, cell: func(i int) string { return stats.Percent(js[i].StartupCost, js[i].Cost) }},
			{head: "REFUSED", w: 9, right: true, keep: 25, cell: func(i int) string { return num(js[i].Refused) }},
			{head: "COST A DAY", flex: true, min: 15, keep: 20, cell: func(i int) string { return "" }},
		}
		cols = fitCols(cols, w)
		for k := range cols {
			if cols[k].flex {
				sw := cols[k].w - 1
				if sw < len(rep.Daily) {
					cols[k].head = fmt.Sprintf("LAST %d DAYS", sw)
				}
				cols[k].cell = func(i int) string { return spark(tail(js[i].Daily, sw), hi) }
			}
		}
		if c < n {
			detail = m.jobStatsDetail(js[c])
		}
	case pvItem:
		is := m.statsItems()
		n = len(is)
		keyW := 3
		for _, it := range is {
			keyW = max(keyW, lipgloss.Width(it.Key))
		}
		cols = []scol{
			{head: "", w: 2, keep: 100, cell: func(i int) string { return itemGlyph(is[i].Status) }},
			{head: "KEY", w: min(keyW, 20) + 2, keep: 100, cell: func(i int) string { return is[i].Key }},
			{head: "TITLE", flex: true, min: 20, keep: 60, cell: func(i int) string { return is[i].Title }},
			{head: "RUNS", w: 6, right: true, keep: 32, cell: func(i int) string { return num(is[i].Runs) }},
			{head: "RETRIES", w: 9, right: true, keep: 25, cell: func(i int) string { return num(is[i].Retries) }},
			{head: "COST", w: 9, right: true, keep: 100, cell: func(i int) string { return stats.Money(is[i].Cost) }},
			{head: "TO DONE", w: 9, right: true, keep: 50, cell: func(i int) string { return toDone(is[i]) }},
			{head: "REFUSED", w: 9, right: true, keep: 20, cell: func(i int) string { return num(is[i].Refused) }},
		}
		cols = fitCols(cols, w)
		if c < n {
			detail = m.itemStatsDetail(is[c])
		}
	case pvDay:
		ds := m.statsDays()
		n = len(ds)
		cols = []scol{
			{head: "", w: 2, keep: 100, cell: func(i int) string {
				if ds[i].Failed > 0 {
					return stRed.Render("✗")
				}
				return ""
			}},
			{head: "DAY", w: 12, keep: 100, cell: func(i int) string { return dayLabel(ds[i].Start) }},
			{head: "RUNS", w: 6, right: true, keep: 40, cell: func(i int) string { return num(ds[i].Runs) }},
			{head: "FAILED", w: 8, right: true, keep: 30, cell: func(i int) string { return num(ds[i].Failed) }},
			{head: "COST", w: 9, right: true, keep: 100, cell: func(i int) string { return stats.Money(ds[i].Cost) }},
			{head: "START-UP", w: 10, right: true, keep: 50, cell: func(i int) string { return stats.Percent(ds[i].StartupCost, ds[i].Cost) }},
			{head: "REFUSED", w: 9, right: true, keep: 25, cell: func(i int) string { return num(ds[i].Refused) }},
		}
		cols = fitCols(cols, w)
		if c < n {
			detail = m.dayStatsDetail(ds[c])
		}
	case pvRun:
		rs := m.statsRuns()
		n = len(rs)
		nameW, keyW := 3, 3
		keys := false
		for _, r := range rs {
			nameW = max(nameW, lipgloss.Width(r.Job))
			keyW = max(keyW, lipgloss.Width(r.Key))
			keys = keys || r.Key != r.Job
		}
		cols = []scol{
			{head: "", w: 2, keep: 100, cell: func(i int) string { return statsRunGlyph(rs[i]) }},
			{head: "RUN", w: 7, keep: 100, cell: func(i int) string { return rs[i].ID }},
		}
		if m.sv.Job == "" {
			cols = append(cols, scol{head: "JOB", w: min(nameW, 20) + 2, keep: 45, cell: func(i int) string { return rs[i].Job }})
		}
		if keys && m.sv.Item == "" {
			cols = append(cols, scol{head: "KEY", w: min(keyW, 20) + 2, keep: 42, cell: func(i int) string { return keyText(rs[i].Key, rs[i].Job) }})
		}
		cols = append(cols,
			scol{head: "STARTED", w: 9, keep: 60, cell: func(i int) string { return ago(rs[i].Started) }},
			scol{head: "KIND", w: 8, keep: 22, cell: func(i int) string { return rs[i].Kind }},
			scol{head: "TOOK", w: 8, right: true, keep: 30, cell: func(i int) string { return stats.Duration(rs[i].Seconds) }},
			scol{head: "COST", w: 8, right: true, keep: 100, cell: func(i int) string { return noUse(rs[i], stats.Money(rs[i].Cost)) }},
			scol{head: "START-UP", w: 10, right: true, keep: 38, cell: func(i int) string { return noUse(rs[i], stats.Tokens(rs[i].Startup)) }},
			scol{head: "OUTPUT", w: 8, right: true, keep: 20, cell: func(i int) string { return noUse(rs[i], stats.Tokens(rs[i].Output)) }},
			scol{head: "REFUSED", w: 9, right: true, keep: 36, cell: func(i int) string { return num(rs[i].Refused) }},
		)
		cols = fitCols(cols, w)
		if c < n {
			detail = m.runStatsDetail(rs[c])
		}
	}
	if n == 0 {
		b.WriteString(" " + stDim.Render("no row matches the filter") + "\n")
		return b.String()
	}
	b.WriteString(head(renderHead(cols)) + "\n" + listMark + "\n")
	for i := 0; i < n; i++ {
		b.WriteString(row(i == c, m.w, renderRow(cols, i)) + "\n")
	}
	if len(detail) > 0 {
		b.WriteString(dock + "\n" + strings.Join(detail, "\n") + "\n")
	}
	return b.String()
}

func keyText(key, job string) string {
	if key == job {
		return "—"
	}
	return key
}

func toDone(it stats.Item) string {
	if it.Done == 0 {
		return "open"
	}
	return stats.Duration(it.Done - it.First)
}

// jobGlyphOf is a dim dash for a job whose file is gone, and nothing for a job that
// exists: its live state is not a fact of the period.
func (m model) jobGlyphOf(name string) string {
	for _, j := range m.data.jobs {
		if j.Name == name {
			return ""
		}
	}
	return stDim.Render("–")
}

func statsRunGlyph(r stats.Run) string {
	return runGlyph(store.Run{Status: r.Status})
}

// startupBar draws the start-up share of a cost as █ and the rest as a dim ░.
func startupBar(startup, cost float64, w int) string {
	if cost <= 0 {
		return ""
	}
	n := int(startup/cost*float64(w) + 0.5)
	return strings.Repeat("█", n) + stDim.Render(strings.Repeat("░", w-n)) + "  start-up " + stats.Percent(startup, cost)
}

// detailBlock is a detail block whose meta and body lines are made of parts that never
// break in the middle.
func detailBlock(w int, title string, meta []string, body ...[]string) []string {
	out := []string{" " + stBold.Render(title)}
	if len(meta) > 0 {
		out = append(out, metaMark+" "+stDim.Render(ansiStrip(segs(w-2, meta...))))
	}
	for i, parts := range body {
		l := "   " + segs(w-4, parts...)
		if len(parts) > 0 && strings.HasPrefix(parts[0], listPart) {
			parts[0] = strings.TrimPrefix(parts[0], listPart)
			l = "   " + listSegs(w-4, parts...)
		}
		if i > 0 {
			l = lowMark + l
		}
		out = append(out, l)
	}
	return out
}

func (m model) jobStatsDetail(j stats.Job) []string {
	total := m.data.stats.Total.Cost
	meta := []string{stats.Percent(j.Cost, total) + " of all cost"}
	if j.Failed > 0 {
		meta = append(meta, fmt.Sprintf("%d failed cost %s", j.Failed, stats.Money(j.FailedCost)))
	}
	if d := stats.Duration(j.Seconds / int64(max(j.Runs, 1))); d != "" {
		meta = append(meta, d+" a run")
	}
	body := [][]string{{startupBar(j.StartupCost, j.Cost, 20), "the rest " + stats.Percent(j.Cost-j.StartupCost, j.Cost)}}
	if len(j.MostRefused) > 0 {
		body = append(body, refusedParts(j.MostRefused))
	}
	return detailBlock(m.w, j.Job, meta, body...)
}

func refusedText(c stats.Count) string { return fmt.Sprintf("×%d %s", c.N, c.Call) }

// itemStatsDetail shows the whole item, one job a line, also when the page shows one job.
func (m model) itemStatsDetail(it stats.Item) []string {
	meta := []string{it.Key}
	inJob := it.Status
	if it.Done > 0 {
		inJob = "done in " + stats.Duration(it.Done-it.First)
	} else {
		inJob = statusWord(it.Status)
	}
	if it.Retries == 1 {
		inJob += ", 1 retry"
	} else if it.Retries > 1 {
		inJob += fmt.Sprintf(", %d retries", it.Retries)
	}
	runs := m.data.stats.Runs
	if m.sv.Job != "" && m.data.statsAll != nil {
		runs = m.data.statsAll.Runs
		meta = append(meta, "in "+m.sv.Job+": "+inJob)
		for _, whole := range m.data.statsAll.Items {
			if whole.Key == it.Key {
				w := "whole item: " + stats.Money(whole.Cost)
				if whole.Status != it.Status {
					w += ", " + statusWord(whole.Status)
				}
				meta = append(meta, w)
			}
		}
	} else {
		meta = append(meta, inJob)
	}
	if it.First > 0 {
		meta = append(meta, "first checked "+stats.Date(it.First))
	}
	var jobs []string
	byJob := map[string][]stats.Run{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Key != it.Key {
			continue
		}
		if _, ok := byJob[r.Job]; !ok {
			jobs = append(jobs, r.Job)
		}
		byJob[r.Job] = append(byJob[r.Job], r)
	}
	nameW := 0
	for _, j := range jobs {
		nameW = max(nameW, lipgloss.Width(j))
	}
	title := it.Title
	if title == "" {
		title = it.Key
	}
	out := detailBlock(m.w, title, meta)
	for i, j := range jobs {
		cost := 0.0
		var gl []string
		for _, r := range byJob[j] {
			cost += r.Cost
			gl = append(gl, statsRunGlyph(r))
		}
		line := cell(j, nameW+2) + rcell(stats.Money(cost), 7) + "  " + strings.Join(gl, " ")
		// A job outside the drill is context: its whole line is dim.
		if m.sv.Job != "" && j != m.sv.Job {
			line = stDim.Render(ansiStrip(line))
		}
		line = "   " + line
		if i > 0 {
			line = lowMark + line
		}
		out = append(out, line)
	}
	return out
}

func (m model) dayStatsDetail(d stats.Day) []string {
	byJob := map[string]float64{}
	var order []string
	for _, r := range m.data.stats.Runs {
		if time.Unix(r.Started, 0).Format("2006-01-02") != d.Day {
			continue
		}
		if _, ok := byJob[r.Job]; !ok {
			order = append(order, r.Job)
		}
		byJob[r.Job] += r.Cost
	}
	sort.SliceStable(order, func(a, b int) bool { return byJob[order[a]] > byJob[order[b]] })
	var jobs []string
	for _, j := range order {
		jobs = append(jobs, j+" "+stats.Money(byJob[j]))
	}
	out := []string{" " + stBold.Render(time.Unix(d.Start, 0).Format("Monday 2 January")), metaMark + " " + listSegs(m.w-2, jobs...)}
	var body [][]string
	if d.Failed > 0 {
		body = append(body, []string{fmt.Sprintf("%s failed cost %s", plural(d.Failed, "run"), stats.Money(d.FailedCost))})
	}
	refused := map[string]int{}
	for _, r := range m.data.stats.Runs {
		if time.Unix(r.Started, 0).Format("2006-01-02") != d.Day {
			continue
		}
		for _, c := range r.Denied {
			tool, call, _ := strings.Cut(c.Call, " ")
			refused[tool+" "+runrec.CallHead(call)] += c.N
		}
	}
	if len(refused) > 0 {
		var cs []stats.Count
		for call, n := range refused {
			cs = append(cs, stats.Count{Call: call, N: n})
		}
		sort.Slice(cs, func(a, b int) bool { return cs[a].N > cs[b].N || cs[a].N == cs[b].N && cs[a].Call < cs[b].Call })
		body = append(body, refusedParts(cs))
	}
	for i, parts := range body {
		parts[0] = strings.TrimPrefix(parts[0], listPart)
		l := "   " + listSegs(m.w-4, parts...)
		if i > 0 {
			l = lowMark + l
		}
		out = append(out, l)
	}
	return out
}

// listPart marks the first part of a detail line whose parts are a list.
const listPart = "\x03"

// refusedParts lists refused calls, the most refused first: "refused most  ×15 Bash curl".
func refusedParts(cs []stats.Count) []string {
	more := len(cs) - min(len(cs), 3)
	cs = cs[:min(len(cs), 3)]
	parts := []string{listPart + stDim.Render("refused most") + "  " + refusedText(cs[0])}
	for _, c := range cs[1:] {
		parts = append(parts, refusedText(c))
	}
	if more > 0 {
		parts = append(parts, stDim.Render(fmt.Sprintf("+%d", more)))
	}
	return parts
}

func (m model) runStatsDetail(r stats.Run) []string {
	title := r.Title
	if title == "" {
		title = "run " + r.ID
	}
	meta := []string{"run " + r.ID, r.Job}
	if r.Parent != "" {
		meta = append(meta, r.Kind+" of run "+r.Parent)
	}
	meta = append(meta, time.Unix(r.Started, 0).Format("2 Jan 15:04"))
	if r.Model != "" {
		meta = append(meta, strings.TrimPrefix(r.Model, "claude-"))
	}
	var body [][]string
	if r.Status == store.RunFailed {
		body = append(body, []string{stRed.Render("✗") + " failed", r.Reason})
	}
	switch {
	case r.Source == "" || r.Source == "none":
		body = append(body, []string{stDim.Render("cue recorded no token use for this run")})
	case r.Turns == 0:
		body = append(body, []string{stDim.Render("no API calls")})
	default:
		body = append(body, []string{"start-up " + stats.Tokens(r.Startup) + " (" + stats.Money(r.StartupCost) + ")",
			"output " + stats.Tokens(r.Output), plural(r.Turns, "turn"), plural(r.Tools, "tool call"), "cache read " + stats.Tokens(r.CacheRead)})
	}
	shown := 0
	for _, d := range r.Denied {
		l := stRed.Render("denied") + "  " + d.Call
		if d.N > 1 {
			l = stRed.Render("denied") + fmt.Sprintf("  ×%d ", d.N) + d.Call
		}
		body = append(body, []string{fit(l, m.w-4)})
		shown += d.N
	}
	if extra := r.Refused - shown; extra > 0 {
		body = append(body, []string{stDim.Render(fmt.Sprintf("and %d more refused", extra))})
	}
	return detailBlock(m.w, title, meta, body...)
}

// statsKeys are the actions of the Stats page: open the selection, and tab when the view
// offers more than one pivot.
func (m model) statsKeys() []key {
	var acts []key
	if m.statsLen() > 0 {
		switch m.sv.Pivot {
		case pvJob:
			if js := m.statsJobs(); m.cur() < len(js) && !m.jobHasItems(js[m.cur()].Job) {
				acts = append(acts, key{"⏎", "runs"})
			} else {
				acts = append(acts, key{"⏎", "items"})
			}
		case pvItem, pvDay:
			acts = append(acts, key{"⏎", "runs"})
		case pvRun:
			acts = append(acts, key{"⏎", "open run"})
		}
	}
	if len(m.sv.pivots()) > 1 {
		acts = append(acts, key{"tab", "by " + pivotNames[m.sv.nextPivot()]})
	}
	return acts
}

func ansiStrip(s string) string { return ansi.Strip(s) }
