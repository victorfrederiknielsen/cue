// Package tui is the cue terminal interface.
package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The lists load at most this many rows: the runs and items of the Job screen, and the
// runs of the Runs tab. A full list says that it shows only the newest.
const (
	jobRunsLimit  = 100
	jobItemsLimit = 300
	topRunsLimit  = 200
)

// Run opens the TUI.
func Run() int {
	switch {
	case os.Getenv("NO_COLOR") != "":
		setNoColor()
	case !lipgloss.HasDarkBackground():
		setPalette(false)
	}
	c, err := client.New()
	m := newModel(c, err)
	// In dev mode (cue-dev), CUE_TUI_STATE names a file that keeps the screen across reloads.
	stateFile := os.Getenv("CUE_TUI_STATE")
	if stateFile != "" {
		m.restore(stateFile)
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithoutSignalHandler())
	if c != nil {
		go func() {
			for {
				c.Events(context.Background(), func(string) bool {
					p.Send(eventMsg{})
					return true
				})
				time.Sleep(2 * time.Second)
			}
		}()
	}
	// SIGTERM is how cue-dev asks for a reload: leave the terminal clean and keep the place.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		for s := range sigs {
			if s == syscall.SIGTERM && stateFile != "" {
				p.Send(reloadMsg{})
			} else {
				p.Quit()
			}
		}
	}()
	final, err := p.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if fm, ok := final.(model); ok && fm.reloading {
		if stateFile != "" {
			fm.save(stateFile)
		}
		return 75 // tells cue-dev that this exit is a reload, not a quit
	}
	return 0
}

type reloadMsg struct{}

// reply is an answer that you sent from the TUI.
type reply struct {
	run, answer string
	at          time.Time
}

// savedState is the place in the TUI that a reload keeps.
type savedState struct {
	Screen screen         `json:"screen"`
	Back   []screen       `json:"back"`
	Tab    tab            `json:"tab"`
	Cursor map[screen]int `json:"cursor"`
	Job    string         `json:"job"`
	Run    string         `json:"run"`
	Filter string         `json:"filter"`
}

func (m model) save(path string) {
	b, _ := json.Marshal(savedState{Screen: m.screen, Back: m.back, Tab: m.tab, Cursor: m.cursor, Job: m.job, Run: m.runID, Filter: m.filter})
	os.WriteFile(path, b, 0o600)
}

func (m *model) restore(path string) {
	var s savedState
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return
	}
	m.screen, m.back, m.tab, m.job, m.runID, m.filter = s.Screen, s.Back, s.Tab, s.Job, s.Run, s.Filter
	if m.screen == scSettings { // the screen has no state to restore: go back to the list
		m.screen, m.back = scJobs, nil
	}
	if s.Cursor != nil {
		m.cursor = s.Cursor
	}
	m.restored = true
	m.setFlash("reloaded")
}

type screen int

const (
	scJobs screen = iota
	scJob
	scRun
	scInbox
	scStats
	scRuns // the Runs tab of the top level
	// scSettings is the Settings screen: the Job and Global tabs.
	scSettings
	// scCard is the card of one job: what it does and when an item passes. It is full screen.
	scCard
)

type tab int

const (
	tabRuns tab = iota
	tabItems
	tabChecks
	tabSpec
)

// tabNames are the tabs of the job screen, in tab order.
var tabNames = []string{"Runs", "Items", "Gate log", "Spec"}

type eventMsg struct{}
type tickMsg struct{}
type dataMsg struct {
	status map[string]any
	queue  *daemon.QueueView
	jobs   []daemon.JobView
	inbox  []daemon.InboxRow
	runs   []store.Run
	items  []store.Item
	checks []store.GateCheck
	hooks  []store.Delivery
	run    *runDetail
	events []string
	msg    runEvents // the agent's words in the open run
	// stats is the report of the Stats page; statsAll is the same period without the job
	// filter, for the whole-item detail.
	stats    *stats.Report
	statsAll *stats.Report
	err      error
	spec     *job.Job
	specErr  error
	// lifecycles come from GET /lifecycles. sources are the origins of the values of the
	// selected job, and sourcesOf is the job that they belong to.
	lifecycles []daemon.LifecycleView
	sources    *daemon.Sources
	sourcesOf  string
	// card is the card of the job that cardOf names, for the Card screen.
	card   *card.Card
	cardOf string
	// why is the answer of GET /why for the selected job or item. Its Ref says which row it
	// answers, so that a late answer for another row is not shown.
	why *daemon.Why
}
type flashMsg string
type errMsg string

type jobView = daemon.JobView
type inboxRow = daemon.InboxRow
type deletedMsg struct{ name, msg string }
type execDone struct{ err error }

type runDetail struct {
	Run   store.Run      `json:"run"`
	Items []store.Item   `json:"items"`
	Chain []store.Run    `json:"chain"`
	Audit []store.Egress `json:"audit"`
	Dir   string         `json:"dir"`
}

// form is a small modal with text fields.
type form struct {
	title   string
	labels  []string
	refs    []string
	inputs  []textinput.Model
	focus   int
	submit  func(values []string) tea.Cmd
	confirm bool // a yes/no question
	danger  bool // the title is a warning
	// confirmText is the text the field must hold before the action is live.
	confirmText string
	// advance moves the cursor to the next row after a send, for triage.
	advance bool
	// verb names the action of a one-field form; it is "ok" when empty.
	verb string
	// check validates the values on send. When it returns text, the form stays open and
	// shows the text in red under the input.
	check   func(values []string) string
	errLine string
	// info lists dim lines under the input, such as the old value and the file.
	info []string
	// yesOnly names esc, not n, as the way out of a confirm.
	yesOnly bool
	// back is the form that esc returns to. It is the same object, so its inputs keep the edits.
	back *form
	// list marks a list form: one input for each entry, grouped under labels. groupOf gives the
	// group of each input, and groupLabels the label of each group. top is the first input that
	// the overlay shows.
	list        bool
	groupOf     []int
	groupLabels []string
	top         int
}

// maxListInputs is the most inputs that a list form shows at once.
const maxListInputs = 8

// newListForm makes a list form. Each group has its entries, and one empty input at the end.
func newListForm(title string, labels []string, entries [][]string, submit func(groups [][]string) tea.Cmd) *form {
	f := &form{title: title, list: true, groupLabels: labels}
	for g := range labels {
		var es []string
		if g < len(entries) {
			es = entries[g]
		}
		for _, e := range append(append([]string{}, es...), "") {
			f.inputs = append(f.inputs, newListInput(e))
			f.groupOf = append(f.groupOf, g)
		}
	}
	if len(f.inputs) > 0 {
		f.inputs[0].Focus()
	}
	f.submit = func(vals []string) tea.Cmd { return submit(f.collect(vals)) }
	return f
}

func newListInput(value string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.CharLimit = 4000
	ti.Width = 70
	ti.SetValue(value)
	return ti
}

// collect returns the entries of each group. An entry is trimmed, and an empty one is dropped.
func (f *form) collect(vals []string) [][]string {
	out := make([][]string, len(f.groupLabels))
	for i, v := range vals {
		if i >= len(f.groupOf) {
			break
		}
		if v = strings.TrimSpace(v); v != "" {
			out[f.groupOf[i]] = append(out[f.groupOf[i]], v)
		}
	}
	return out
}

// grow adds an empty input below the focused one when it is the last of its group and has text.
func (f *form) grow() {
	i := f.focus
	if !f.list || i >= len(f.inputs) || strings.TrimSpace(f.inputs[i].Value()) == "" {
		return
	}
	if i+1 < len(f.inputs) && f.groupOf[i+1] == f.groupOf[i] {
		return
	}
	in := newListInput("")
	f.inputs = append(f.inputs[:i+1], append([]textinput.Model{in}, f.inputs[i+1:]...)...)
	f.groupOf = append(f.groupOf[:i+1], append([]int{f.groupOf[i]}, f.groupOf[i+1:]...)...)
}

// fixScroll keeps the focused input inside the window of a list form.
func (f *form) fixScroll() {
	if f.focus < f.top {
		f.top = f.focus
	}
	if f.focus >= f.top+maxListInputs {
		f.top = f.focus - maxListInputs + 1
	}
}

type model struct {
	c      *client.Client
	err    error
	w, h   int
	screen screen
	back   []screen
	// backFilter holds the filter of each screen on the way back: a filter belongs to the
	// list it was typed in, so opening a screen clears it and going back restores it.
	backFilter []string
	tab        tab
	cursor     map[screen]int
	job        string
	runID      string
	// runTab is the tab of the Run view. toolsFollow keeps the Tools tab on its newest
	// row while the cursor is on the last row; msgFollow keeps the Message tab on its last
	// line the same way. Both start on, so a run opens on its newest output.
	runTab      int
	toolsFollow bool
	msgFollow   bool
	data        dataMsg
	flash       string
	flashAt     time.Time
	flashErr    bool
	flashNote   bool
	// replied maps a job and question to the run that the user answered, so that the
	// inbox can mark the same question when a resumed run asks it again.
	replied  map[string]reply
	started  bool // the first data arrived
	restored bool // cue-dev restored the screen
	filter   string
	form     *form
	help     bool
	helpTop  int // the first line of the help that the screen shows

	// The Stats page: the current view, the drill levels above it, and the period.
	sv     statsView
	sback  []statsView
	period int

	reloading bool // cue-dev asked for a reload

	// navSeq counts cursor moves that need a load. Only the load of the last move runs.
	navSeq int

	// sw reads and writes the settings files; set is the state of the Settings screen.
	sw  settings.Writer
	set setState

	// cardFull makes the Card screen show every line of the card.
	cardFull bool

	// undo holds the change that puts back the last change of this session. It lives in memory only.
	undo *undoState

	// gate lets one load run at a time.
	gate *loadGate
}

func newModel(c *client.Client, err error) model {
	return model{c: c, err: err, cursor: map[screen]int{}, replied: map[string]reply{}, sw: newSettingsStore(c),
		gate: &loadGate{}}
}

func (m model) Init() tea.Cmd { return tea.Batch(m.load(), tick()) }

func tick() tea.Cmd { return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

// settleDelay is how long the cursor must rest before its screen loads. A trackpad or a
// Magic Mouse sends dozens of arrow keys in one swipe; a load per key would queue up and
// freeze the screen until the last one returns.
const settleDelay = 120 * time.Millisecond

// settledMsg ends a cursor move. Its load runs only when no later move came.
type settledMsg struct{ seq int }

// settle moves the load of a cursor move behind settleDelay. Call it as
// cmd := m.settle(), before returning m, so the returned model has the new sequence.
func (m *model) settle() tea.Cmd {
	m.navSeq++
	seq := m.navSeq
	return tea.Tick(settleDelay, func(time.Time) tea.Msg { return settledMsg{seq} })
}

// load fetches what the current screen shows.
func (m model) load() tea.Cmd {
	c, scr, job, runID, sv, period := m.c, m.screen, m.job, m.runID, m.sv, m.period
	// In the inbox, the run of the selected row: its last output explains a stuck item.
	if scr == scInbox {
		runID = m.selRun()
	}
	// On the Jobs tab the selected row names the job; a heading names none.
	sel, selLifecycle := "", false
	if scr == scJobs {
		if r, ok := m.selRow(); ok && r.job != nil {
			sel, selLifecycle = r.job.Name, r.job.Lifecycle != ""
		}
	}
	// The detail block of the selected job (Jobs tab) or item (the job screen's Items tab)
	// shows why it does not move.
	whyRef := ""
	switch {
	case scr == scJobs && sel != "":
		whyRef = "job:" + sel
	case scr == scJob && m.tab == tabItems && strings.HasPrefix(m.selRef(), "item:"):
		whyRef = m.selRef()
	}
	fetch := func() tea.Msg {
		if c == nil {
			return dataMsg{err: client.ErrNoDaemon}
		}
		var d dataMsg
		if err := c.Get("/status", &d.status); err != nil {
			return dataMsg{err: err}
		}
		if whyRef != "" {
			var w daemon.Why
			if err := c.Get("/why?ref="+url.QueryEscape(whyRef), &w); err == nil {
				d.why = &w
			}
		}
		c.Get("/jobs", &d.jobs)
		c.Get("/lifecycles", &d.lifecycles)
		c.Get("/inbox", &d.inbox)
		var q daemon.QueueView
		if err := c.Get("/queue", &q); err == nil {
			d.queue = &q
		}
		switch scr {
		case scCard:
			var jv daemon.JobView
			if err := c.Get("/jobs/"+job, &jv); err == nil {
				d.card, d.cardOf = jv.Card, job
			}
		case scJob:
			c.Get(fmt.Sprintf("/runs?limit=%d&job=%s", jobRunsLimit, job), &d.runs)
			c.Get(fmt.Sprintf("/items?limit=%d&job=%s", jobItemsLimit, job), &d.items)
			c.Get("/jobs/"+job+"/checks?limit=60", &d.checks)
			c.Get("/jobs/"+job+"/deliveries?limit=60", &d.hooks)
			// The Spec tab reads the job file the way cue validate does.
			d.spec, d.specErr = loadSpec(job)
		case scJobs:
			if sel != "" {
				c.Get("/jobs/"+sel+"/checks?limit=12", &d.checks)
			}
			// Only GET /jobs/{job} fills the sources of a job's values.
			if selLifecycle {
				var jv daemon.JobView
				if err := c.Get("/jobs/"+sel, &jv); err == nil {
					d.sources, d.sourcesOf = jv.Sources, sel
				}
			}
			// The tab line counts the live runs.
			c.Get(fmt.Sprintf("/runs?limit=%d", topRunsLimit), &d.runs)
		case scRuns:
			c.Get(fmt.Sprintf("/runs?limit=%d", topRunsLimit), &d.runs)
		case scStats:
			var rep stats.Report
			if err := c.Get(statsQuery(sv, period, true), &rep); err == nil {
				d.stats = &rep
			}
			if sv.Job != "" && sv.Pivot == pvItem {
				var all stats.Report
				if err := c.Get(statsQuery(statsView{}, period, false), &all); err == nil {
					d.statsAll = &all
				}
			}
		case scRun, scInbox:
			if runID == "" {
				break
			}
			var rd runDetail
			if err := c.Get("/runs/"+runID, &rd); err == nil {
				d.run = &rd
				d.events = readEvents(rd.Dir)
				d.msg = readRunEvents(rd.Dir)
				d.spec, d.specErr = loadSpec(rd.Run.Job)
			}
		}
		return d
	}
	// One load at a time: a tick, an event or a key that comes while a load runs only asks
	// for one more, which the dataMsg of the running load starts with the screen as it is then.
	// Loads that overlap pile up in the daemon when it is slow, and make it slower.
	g := m.gate
	return func() tea.Msg {
		if !g.start() {
			return nil
		}
		msg := fetch()
		g.stop()
		return msg
	}
}

// loadGate lets one load run at a time. The model is copied on every update, so the
// gate is a pointer that every copy shares.
type loadGate struct {
	mu          sync.Mutex
	busy, again bool
}

// start reports whether a load may run now. When one runs, it asks for one more.
func (g *loadGate) start() bool {
	if g == nil {
		return true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy {
		g.again = true
		return false
	}
	g.busy = true
	return true
}

func (g *loadGate) stop() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.busy = false
	g.mu.Unlock()
}

// applyData shows what a load fetched.
func (m model) applyData(msg dataMsg) (model, tea.Cmd) {
	m.err = msg.err
	if msg.err == nil {
		keep := m.selectedRunID()
		m.data = msg
		m = m.keepRun(keep)
		if m.screen == scRun && (m.runTab == runTools && m.toolsFollow || m.runTab == runMessage && m.msgFollow) {
			m.cursor[scRun] = max(m.listLen()-1, 0)
		}
		if m.screen == scJobs && m.job == "" && len(msg.jobs) > 0 {
			m.job = msg.jobs[0].Name
		}
		if m.screen == scSettings {
			m = m.refreshSettings()
		}
		// The TUI opens on what needs you, when anything does.
		if !m.started && !m.restored && m.screen == scJobs && len(m.inboxRows()) > 0 {
			m = m.open(scInbox)
			m.started = true
			return m, m.load()
		}
		m.started = true
	}
	return m, nil
}

// takeAgain reports whether a load was asked for while the last one ran, and clears it.
func (g *loadGate) takeAgain() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.again
	g.again = false
	return a
}

func (m *model) setFlash(s string) {
	m.flash, m.flashAt, m.flashErr, m.flashNote = s, time.Now(), false, false
}

// setErr shows a failure: the daemon refused a request, or a request failed.
func (m *model) setErr(s string) {
	m.flash, m.flashAt, m.flashErr, m.flashNote = s, time.Now(), true, false
}

// setNote shows why a key did nothing; it is not a failure.
func (m *model) setNote(s string) {
	m.flash, m.flashAt, m.flashErr, m.flashNote = s, time.Now(), false, true
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case tickMsg:
		return m, tea.Batch(m.load(), tick())
	case settledMsg:
		if msg.seq != m.navSeq {
			return m, nil
		}
		return m, m.load()
	case eventMsg:
		return m, m.load()
	case dataMsg:
		again := m.gate.takeAgain()
		nm, cmd := m.applyData(msg)
		if again {
			cmd = tea.Batch(cmd, nm.load())
		}
		return nm, cmd
	case flashMsg:
		m.setFlash(string(msg))
		return m, m.load()
	case errMsg:
		m.setErr(string(msg))
		return m, m.load()
	case settingConfirmMsg:
		return m.settingConfirm(msg), nil
	case settingWidenMsg:
		m.form = m.widenForm(msg)
		return m, nil
	case settingSavedMsg:
		return m.settingSaved(msg)
	case reloadMsg:
		m.reloading = true
		return m, tea.Quit
	case filterMsg:
		m.filter = string(msg)
		m.cursor[m.screen] = 0
		return m, nil
	case deletedMsg:
		// The deleted job's screen has nothing left to show: go back to the jobs list.
		m.setFlash(msg.msg)
		m.screen, m.back, m.backFilter = scJobs, nil, nil
		m.cursor[scJobs] = 0
		if m.job == msg.name {
			m.job = ""
		}
		return m, m.load()
	case execDone:
		if msg.err != nil {
			m.setFlash(msg.err.Error())
		}
		return m, m.load()
	case tea.KeyMsg:
		if m.form != nil {
			return m.updateForm(msg)
		}
		return m.key(msg)
	}
	return m, nil
}

func (m model) updateForm(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if f.confirm {
		switch k.String() {
		case "y":
			// Only y confirms: ⏎ means open everywhere, and does nothing here.
			m.form = nil
			return m, f.submit(nil)
		case "n", "esc", "q":
			m.form = nil
		}
		return m, nil
	}
	switch k.String() {
	case "esc":
		m.form = f.back
		return m, nil
	case "ctrl+s":
		vals := make([]string, len(f.inputs))
		for i := range f.inputs {
			vals[i] = f.inputs[i].Value()
		}
		if f.check != nil {
			if msg := f.check(vals); msg != "" {
				f.errLine = msg
				return m, nil
			}
		}
		m.form = nil
		if f.advance {
			m.cursor[m.screen] = m.cur() + 1
		}
		return m, f.submit(vals)
	case "enter":
		if len(f.inputs) == 1 && !f.list {
			vals := []string{f.inputs[0].Value()}
			if f.check != nil {
				if msg := f.check(vals); msg != "" {
					f.errLine = msg
					return m, nil
				}
			}
			m.form = nil
			if f.advance {
				m.cursor[m.screen] = m.cur() + 1
			}
			return m, f.submit(vals)
		}
		f.move(1)
		return m, nil
	case "up", "shift+tab":
		f.move(-1)
		return m, nil
	case "down", "tab":
		f.move(1)
		return m, nil
	}
	f.errLine = ""
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(k)
	f.grow()
	return m, cmd
}

func (f *form) move(d int) {
	f.inputs[f.focus].Blur()
	f.focus = (f.focus + d + len(f.inputs)) % len(f.inputs)
	f.inputs[f.focus].Focus()
	f.fixScroll()
}

func newForm(title string, labels, refs, values []string, submit func([]string) tea.Cmd) *form {
	f := &form{title: title, labels: labels, refs: refs, submit: submit}
	for i := range labels {
		ti := textinput.New()
		ti.Prompt = "› "
		ti.CharLimit = 4000
		ti.Width = 70
		if i < len(values) {
			ti.SetValue(values[i])
		}
		f.inputs = append(f.inputs, ti)
	}
	if len(f.inputs) > 0 {
		f.inputs[0].Focus()
	}
	return f
}

func confirm(title string, yes func() tea.Cmd) *form {
	return &form{title: title, confirm: true, submit: func([]string) tea.Cmd { return yes() }}
}

// listLen is the number of rows the current list shows.
func (m model) listLen() int {
	switch m.screen {
	case scJobs:
		return len(m.jobRows())
	case scInbox:
		return len(m.filteredInbox())
	case scJob:
		switch m.tab {
		case tabRuns:
			return len(m.runList())
		case tabItems:
			return len(m.filteredItems())
		case tabSpec:
			return len(m.specLines())
		default:
			return len(m.gateLog())
		}
	case scRun:
		switch m.runTab {
		case runTools:
			return len(m.toolsShown())
		case runItemsTab:
			return len(m.runItems())
		}
		// The Message pane scrolls by its top line, until its last line is in view.
		return max(len(m.messageLines())-m.runRoom()+1, 1)
	case scStats:
		return m.statsLen()
	case scRuns:
		return len(m.runList())
	case scSettings:
		return len(m.setRows())
	case scCard:
		// The card scrolls by its top line, until its last line is in view.
		return max(len(m.cardLines())-m.cardRoom()+1, 1)
	}
	return 0
}

func (m model) cur() int {
	n := m.listLen()
	c := m.cursor[m.screen]
	if c >= n {
		c = n - 1
	}
	if c < 0 {
		c = 0
	}
	return c
}

func (m model) selJob() (daemon.JobView, bool) {
	if m.screen == scJobs {
		if rows := m.jobRows(); m.cur() < len(rows) && rows[m.cur()].job != nil {
			return *rows[m.cur()].job, true
		}
		return daemon.JobView{}, false
	}
	// The Job screen, the card, and Settings show m.job; every other screen selects the
	// job of its selected row.
	name := m.job
	switch m.screen {
	case scStats:
		name = ""
	case scInbox:
		// An inbox row names its own job; a row with no job, or no row, selects none.
		row, _ := m.inboxRow()
		name = row.Job
	case scRuns:
		name = ""
		if rs := m.runList(); m.cur() < len(rs) {
			name = rs[m.cur()].Job
		}
	case scRun:
		if m.data.run != nil {
			name = m.data.run.Run.Job
		}
	}
	return m.jobNamed(name)
}

// inboxRow returns the selected row of the inbox.
func (m model) inboxRow() (inboxRow, bool) {
	if m.screen != scInbox {
		return inboxRow{}, false
	}
	if rows := m.filteredInbox(); m.cur() < len(rows) {
		return rows[m.cur()], true
	}
	return inboxRow{}, false
}

// jobNamed returns the listed job with this name.
func (m model) jobNamed(name string) (daemon.JobView, bool) {
	if name == "" {
		return daemon.JobView{}, false
	}
	for _, j := range m.data.jobs {
		if j.Name == name {
			return j, true
		}
	}
	return daemon.JobView{}, false
}

// selRef returns the ref of the selected row: run:, item:, job:, or harness:.
func (m model) selRef() string {
	c := m.cur()
	switch m.screen {
	case scJobs:
		if r, ok := m.selRow(); ok {
			if r.head != nil {
				return "lifecycle:" + r.head.Name
			}
			return "job:" + r.job.Name
		}
	case scInbox:
		if rows := m.filteredInbox(); c < len(rows) {
			return rows[c].Ref
		}
	case scRuns:
		if rs := m.runList(); c < len(rs) {
			return "run:" + rs[c].ID
		}
	case scJob:
		switch m.tab {
		case tabRuns:
			if rs := m.runList(); c < len(rs) {
				return "run:" + rs[c].ID
			}
		case tabItems:
			if is := m.filteredItems(); c < len(is) {
				return "item:" + is[c].ID
			}
		}
		return "job:" + m.job
	case scRun:
		if m.data.run != nil {
			if it, ok := m.runActionItem(); ok {
				return "item:" + it.ID
			}
			return "run:" + m.data.run.Run.ID
		}
	}
	return ""
}

// selRun returns the run that run actions apply to.
func (m model) selRun() string {
	ref := m.selRef()
	if strings.HasPrefix(ref, "run:") {
		return strings.TrimPrefix(ref, "run:")
	}
	if m.screen == scRun && m.data.run != nil {
		return m.data.run.Run.ID
	}
	if m.screen == scInbox {
		if rows := m.filteredInbox(); m.cur() < len(rows) && rows[m.cur()].Run != "" {
			return rows[m.cur()].Run
		}
	}
	if strings.HasPrefix(ref, "item:") {
		id := strings.TrimPrefix(ref, "item:")
		for _, it := range append(m.data.items, m.runItems()...) {
			if it.ID == id && it.RunID != "" {
				return it.RunID
			}
		}
	}
	return ""
}

// runItems are the items of the open run, the ones that need you first.
func (m model) runItems() []store.Item {
	if m.data.run == nil {
		return nil
	}
	its := append([]store.Item(nil), m.data.run.Items...)
	sortItems(its)
	return its
}

func (m model) post(path string, body any, done string) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		var out map[string]any
		if err := c.Post(path, body, &out); err != nil {
			return errMsg(err.Error())
		}
		if msg, ok := out["message"].(string); ok {
			return flashMsg(msg)
		}
		if r, _ := out["run"].(string); r == "queued" {
			return flashMsg("reply queued: its key is busy or every slot is taken; queued replies start first")
		}
		if r, ok := out["run"].(string); ok && r != "" && strings.Contains(done, "%s") {
			return flashMsg(fmt.Sprintf(done, r))
		}
		return flashMsg(strings.ReplaceAll(done, "%s", ""))
	}
}

func (m model) open(s screen) model {
	m.back = append(m.back, m.screen)
	m.backFilter = append(m.backFilter, m.filter)
	m.filter = ""
	m.screen = s
	if s == scRun {
		m.cursor[scRun] = 0
		m.runTab, m.toolsFollow, m.msgFollow = runMessage, true, true
	}
	return m
}

func (m model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	if m.help {
		// j and k scroll a help that does not fit; any other key closes it.
		switch {
		case (s == "j" || s == "down") && m.helpScroll() > 0:
			m.helpTop = min(m.helpTop+1, m.helpScroll())
		case (s == "k" || s == "up") && m.helpScroll() > 0:
			m.helpTop = max(m.helpTop-1, 0)
		default:
			m.help = false
		}
		return m, nil
	}
	if m.screen == scSettings {
		if nm, cmd, ok := m.settingsKey(s); ok {
			return nm, cmd
		}
	}
	if m.screen == scCard && s == "f" {
		m.cardFull = !m.cardFull
		m.cursor[scCard] = 0
		return m, nil
	}
	switch s {
	case ",":
		return m.openSettingsFromScreen()
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.help, m.helpTop = true, 0
		return m, nil
	case "j", "down", "k", "up":
		if s == "j" || s == "down" {
			m.cursor[m.screen] = min(m.cur()+1, max(m.listLen()-1, 0))
		} else {
			m.cursor[m.screen] = max(m.cur()-1, 0)
		}
		if m.screen == scRun {
			// On the last row a tab follows new output; anywhere above it, it stays put.
			atEnd := m.cur() == m.listLen()-1
			switch m.runTab {
			case runTools:
				m.toolsFollow = atEnd
			case runMessage:
				m.msgFollow = atEnd
			}
		}
		if m.screen == scJobs {
			if j, ok := m.selJob(); ok {
				m.job = j.Name
			}
		}
		// The cursor moves at once; the screen's data loads when the cursor rests.
		if m.screen == scInbox || m.screen == scJobs {
			cmd := m.settle()
			return m, cmd
		}
		return m, nil
	case "esc":
		if m.filter != "" {
			m.filter = ""
			return m, nil
		}
		if m.screen == scStats && len(m.sback) > 0 {
			m = m.statsUp()
			return m, m.load()
		}
		if len(m.back) > 0 {
			m.screen = m.back[len(m.back)-1]
			m.back = m.back[:len(m.back)-1]
			if n := len(m.backFilter); n > 0 {
				m.filter = m.backFilter[n-1]
				m.backFilter = m.backFilter[:n-1]
			}
		}
		return m, m.load()
	case "i":
		if m.screen != scInbox {
			m = m.open(scInbox)
		}
		return m, m.load()
	case "s":
		if m.screen != scStats {
			m = m.open(scStats)
		}
		return m, m.load()
	case "f":
		if m.screen != scStats {
			m.setNote("f changes the period of the stats · s opens them")
			return m, nil
		}
		m.period = (m.period + 1) % len(periods)
		m.data.stats = nil
		return m, m.load()
	case "tab":
		switch m.screen {
		case scJobs, scRuns:
			// The two tabs of the top level: switching adds nothing to the way back.
			m.screen = map[screen]screen{scJobs: scRuns, scRuns: scJobs}[m.screen]
			m.filter = ""
			return m, m.load()
		case scJob:
			m.tab = (m.tab + 1) % tab(len(tabNames))
			m.cursor[scJob] = 0
		case scRun:
			m.runTab = (m.runTab + 1) % len(m.runTabs())
			m.cursor[scRun] = 0
			m.filter = "" // a filter belongs to the Tools tab it was typed in
			switch m.runTab {
			case runTools:
				m.cursor[scRun] = m.toolsStart()
				m.toolsFollow = m.data.run != nil && m.data.run.Run.Status == store.RunRunning
			case runMessage:
				// The Message tab opens on its newest lines.
				m.msgFollow = true
				m.cursor[scRun] = max(m.listLen()-1, 0)
			}
		case scStats:
			if len(m.sv.pivots()) == 1 {
				m.setNote("this view shows " + pivotNames[m.sv.Pivot] + "s only · esc goes up")
				return m, nil
			}
			m.sv.Pivot = m.sv.nextPivot()
			m.cursor[scStats] = 0
			return m, m.load()
		default:
			m.setNote("tab switches the tabs of a screen")
		}
		return m, nil
	case "/":
		m.form = newForm("Filter the list", []string{"text"}, nil, []string{m.filter}, func(v []string) tea.Cmd {
			return func() tea.Msg { return filterMsg(v[0]) }
		})
		return m, nil
	case "enter":
		return m.enter()
	}
	// v only opens a screen and needs no client, so it passes this check.
	if m.c == nil && s != "v" {
		return m, nil
	}
	return m.action(s)
}

type filterMsg string

func (m model) enter() (tea.Model, tea.Cmd) {
	if m.screen == scStats {
		nm, ok := m.statsEnter()
		if !ok {
			m.setNote("nothing to open")
			return m, nil
		}
		return nm, nm.load()
	}
	ref := m.selRef()
	switch {
	case m.screen == scRun:
		// The Run screen shows its run already: ⏎ opens nothing on top of it.
		m.setNote("nothing to open")
		return m, nil
	case m.screen == scJobs:
		if j, ok := m.selJob(); ok {
			m.job = j.Name
			m.tab = tabRuns
			m = m.open(scJob)
		} else if strings.HasPrefix(ref, "lifecycle:") {
			m.setNote("nothing to open")
			return m, nil
		}
	case strings.HasPrefix(ref, "run:"):
		m.runID = strings.TrimPrefix(ref, "run:")
		m = m.open(scRun)
	case strings.HasPrefix(ref, "item:"):
		if r := m.selRun(); r != "" {
			m.runID = r
			m = m.open(scRun)
		} else {
			m.setNote(refText(ref) + " has not run yet")
		}
	case strings.HasPrefix(ref, "job:"):
		m.job = strings.TrimPrefix(ref, "job:")
		m.tab = tabRuns
		m = m.open(scJob)
	default:
		m.setNote("nothing to open")
	}
	return m, m.load()
}

func (m model) action(s string) (tea.Model, tea.Cmd) {
	ref := m.selRef()
	j, haveJob := m.selJob()
	needJob := func() bool {
		if !haveJob {
			if m.screen == scJobs && strings.HasPrefix(ref, "lifecycle:") {
				m.setNote("a lifecycle row takes only p and u")
			} else {
				m.setNote("select a job first")
			}
		}
		return haveJob
	}
	// On a heading, p and u act on the whole lifecycle.
	if s == "p" || s == "u" {
		if r, ok := m.selRow(); ok && r.head != nil {
			return m, m.lifecycleCmd(r.head.Name, s)
		}
	}
	switch s {
	case "v":
		if m.screen != scJobs || !haveJob || !j.Loaded {
			if !haveJob {
				needJob()
			} else {
				m.setNote("v opens the card of a loaded job on the Jobs tab")
			}
			return m, nil
		}
		m.job, m.cardFull = j.Name, false
		m.cursor[scCard] = 0
		m = m.open(scCard)
		return m, m.load()
	case "n":
		if !needJob() {
			return m, nil
		}
		if j.Manual {
			var names []string
			for p := range j.Params {
				names = append(names, p)
			}
			sort.Strings(names)
			labels := make([]string, len(names))
			for i, n := range names {
				labels[i] = n
				if j.Params[n] {
					labels[i] += " *"
				}
			}
			once := j.State.Paused
			m.form = newForm("Run job:"+j.Name, labels, names, nil, func(v []string) tea.Cmd {
				params := map[string]string{}
				for i, n := range names {
					params[n] = v[i]
				}
				return m.post("/jobs/"+j.Name+"/run", map[string]any{"params": params, "once": once}, "run %s started")
			})
			return m, nil
		}
		if j.State.Paused {
			m.form = confirm("job:"+j.Name+" is paused. Run it once anyway?", func() tea.Cmd {
				return m.post("/jobs/"+j.Name+"/run", map[string]any{"once": true}, "checked "+j.Name)
			})
			return m, nil
		}
		return m, m.post("/jobs/"+j.Name+"/run", map[string]any{}, "checked "+j.Name+"; ready items start now")
	case "c":
		if !needJob() {
			return m, nil
		}
		return m, m.checkCmd(j.Name)
	case "p":
		if !needJob() {
			return m, nil
		}
		return m, m.post("/jobs/"+j.Name+"/pause", nil, "paused "+j.Name)
	case "u":
		if !needJob() {
			return m, nil
		}
		return m, m.post("/jobs/"+j.Name+"/resume", nil, "resumed "+j.Name)
	case "P":
		m.form = confirm("Pause every job?", func() tea.Cmd { return m.post("/pause-all", nil, "paused all jobs") })
		return m, nil
	case "U":
		return m, m.post("/resume-all", nil, "resumed all jobs")
	case "h":
		// h clears a held harness from any screen when the selection has no hold of its own.
		viaHarness := false
		if hj, ok := m.harnessJob(); ok && (!haveJob || len(j.State.Holds) == 0) {
			j, haveJob, viaHarness = hj, true, true
		}
		if !needJob() {
			return m, nil
		}
		var holds []string
		for h := range j.State.Holds {
			holds = append(holds, h)
		}
		sort.Strings(holds)
		if len(holds) == 0 {
			m.setNote(j.Name + " has no holds")
			return m, nil
		}
		h := holds[0]
		if row, ok := m.inboxRow(); ok && row.Kind == "hold" {
			// A hold row of the inbox names its hold: "budget: why".
			name, _, _ := strings.Cut(row.Detail, ":")
			if _, held := j.State.Holds[name]; held {
				h = name
			}
		}
		if viaHarness {
			h = "harness"
		}
		what := map[string]string{"budget": "runs go on over today's budget", "failures": "runs start again after the failed runs",
			"harness": "the harness counts as healthy again for every job"}[h]
		m.form = confirm(fmt.Sprintf("Clear the %s hold of job:%s? (%s)", h, j.Name, what), func() tea.Cmd {
			return m.post("/jobs/"+j.Name+"/holds/"+h+"/clear", nil, "cleared the "+h+" hold")
		})
		return m, nil
	case "g":
		if !needJob() {
			return m, nil
		}
		m.form = newForm("Test the guard of job:"+j.Name+" (a Bash command)", []string{"command"}, nil, nil, func(v []string) tea.Cmd {
			c := m.c
			return func() tea.Msg {
				var d guard.Decision
				if err := c.Post("/jobs/"+j.Name+"/guard-test", guard.Call{Tool: "Bash", Input: map[string]any{"command": v[0]}}, &d); err != nil {
					return flashMsg(err.Error())
				}
				verdict := "denied"
				if d.Allow {
					verdict = "allowed"
				}
				msg := fmt.Sprintf("guard: %s (%s) %s", verdict, d.Rule, d.Reason)
				if cmd, ok := d.Rewrite["command"]; ok {
					msg += fmt.Sprintf(" · rewritten to: %v", cmd)
				}
				return flashMsg(msg)
			}
		})
		return m, nil
	case "e":
		if !needJob() {
			return m, nil
		}
		return m, editFile(j.File)
	case "N":
		m.form = newForm("New job: a name", []string{"name"}, nil, nil, func(v []string) tea.Cmd {
			self, _ := os.Executable()
			name := strings.TrimSpace(v[0])
			return tea.ExecProcess(exec.Command("/bin/sh", "-c", shq(self)+" init "+shq(name)+" && ${EDITOR:-vi} "+shq(jobPath(name))),
				func(err error) tea.Msg { return execDone{err} })
		})
		return m, nil
	case "D":
		if !needJob() {
			return m, nil
		}
		name := j.Name
		open := j.Counts["ready"] + j.Counts["waiting"] + j.Counts["unsure"] + j.Counts["stuck"]
		what := []string{}
		if n := len(j.Running); n > 0 {
			what = append(what, "cancels "+plural(n, "run"))
		}
		if open > 0 {
			what = append(what, "dismisses "+plural(open, "open item"))
		}
		what = append(what, "deletes its file")
		title := fmt.Sprintf("Delete job %s?\nThis %s. Its run history stays.", name, joinAnd(what))
		m.form = newForm(title, []string{"type " + name + " to confirm"}, nil, nil, func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) != name {
				return func() tea.Msg { return errMsg("not deleted: the name did not match") }
			}
			c := m.c
			return func() tea.Msg {
				var res daemon.RemoveResult
				if err := c.Post("/jobs/"+name+"/remove", nil, &res); err != nil {
					return errMsg(err.Error())
				}
				return deletedMsg{name: name, msg: fmt.Sprintf("deleted job:%s: %d runs canceled, %d items dismissed", name, len(res.Canceled), res.Dismissed)}
			}
		})
		m.form.danger = true
		m.form.confirmText = name
		return m, nil
	case "x":
		run := m.selRun()
		if run == "" {
			m.setNote("select a run")
			return m, nil
		}
		if !m.runRunning(run) {
			m.setNote("x cancels a running run; run " + run + " has ended")
			return m, nil
		}
		m.form = confirm("Cancel run:"+run+"? Started items become unsure; the rest go back to ready.", func() tea.Cmd {
			return m.post("/runs/"+run+"/cancel", nil, "canceling run:"+run)
		})
		return m, nil
	case "R":
		if !strings.HasPrefix(ref, "item:") && !strings.HasPrefix(ref, "run:") {
			m.setNote("select an item or a run")
			return m, nil
		}
		return m, m.post("/retry", map[string]string{"Ref": ref}, refText(ref)+" is ready again")
	case "d":
		if ref == "" || strings.HasPrefix(ref, "lifecycle:") || strings.HasPrefix(ref, "job:") && m.screen != scInbox {
			m.setNote("select an inbox row or an item")
			return m, nil
		}
		dref := ref
		if m.screen == scInbox && !strings.HasPrefix(ref, "item:") && !strings.HasPrefix(ref, "run:") {
			dref = ref + "|" + m.filteredInbox()[m.cur()].Detail
		}
		return m, m.post("/dismiss", map[string]any{"refs": []string{dref}}, "dismissed "+refText(ref))
	case "r":
		return m.replyForm()
	case "a":
		run := m.selRun()
		if run == "" {
			m.setNote("select a run")
			return m, nil
		}
		self, _ := os.Executable()
		return m, tea.ExecProcess(exec.Command(self, "attach", "run:"+run), func(err error) tea.Msg { return execDone{err} })
	case "T":
		run := m.selRun()
		if run == "" || !m.runRunning(run) {
			m.setNote("T takes over a running run")
			return m, nil
		}
		m.form = confirm("Take over run "+run+"? The run stops, and its started items become unsure. Then its session opens here.", func() tea.Cmd {
			self, _ := os.Executable()
			return tea.ExecProcess(exec.Command(self, "attach", "run:"+run, "--take-over"), func(err error) tea.Msg { return execDone{err} })
		})
		return m, nil
	case "L":
		self, _ := os.Executable()
		target := ref
		if strings.HasPrefix(target, "lifecycle:") {
			target = ""
		}
		if run := m.selRun(); run != "" {
			target = "run:" + run
		}
		if target == "" {
			return m, nil
		}
		return m, tea.ExecProcess(exec.Command("/bin/sh", "-c", shq(self)+" logs "+shq(target)+" | ${PAGER:-less -R}"),
			func(err error) tea.Msg { return execDone{err} })
	}
	m.setNote("key " + s + " does nothing here · ? lists the keys")
	return m, nil
}

// harnessJob is a job that a held harness stops; clearing its harness hold clears the
// harness for every job.
func (m model) harnessJob() (jobView, bool) {
	if !m.harnessDown() {
		return jobView{}, false
	}
	for _, j := range m.data.jobs {
		if _, ok := j.State.Holds["harness"]; ok {
			return j, true
		}
	}
	return jobView{}, false
}

// runRunning reports whether a run on the screen is running.
func (m model) runRunning(id string) bool {
	if m.data.run != nil && m.data.run.Run.ID == id {
		return m.data.run.Run.Status == store.RunRunning
	}
	for _, r := range m.data.runs {
		if r.ID == id {
			return r.Status == store.RunRunning
		}
	}
	for _, j := range m.data.jobs {
		for _, r := range j.Running {
			if r == id {
				return true
			}
		}
	}
	return false
}

func (m model) checkCmd(name string) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		var res daemon.CheckResult
		if err := c.Post("/jobs/"+name+"/check", nil, &res); err != nil {
			return errMsg(err.Error())
		}
		if res.Error != "" {
			return errMsg("check failed: " + res.Error)
		}
		nw, known := 0, 0
		for _, it := range res.Output.Items {
			if _, ok := res.Known[it.ID]; ok {
				known++
			} else {
				nw++
			}
		}
		return flashMsg(fmt.Sprintf("check job:%s (dry run): %d new, %d known, %d gone · $%.4f · cue check job:%s shows all", name, nw, known, len(res.Output.Gone), res.Output.Cost, name))
	}
}

func (m model) replyForm() (tea.Model, tea.Cmd) {
	run := m.selRun()
	if run == "" {
		m.setNote("nothing here waits for a reply")
		return m, nil
	}
	c := m.c
	var rd runDetail
	if err := c.Get("/runs/"+run, &rd); err != nil {
		m.setErr(err.Error())
		return m, nil
	}
	return m.openReplyForm(run, rd), nil
}

// openReplyForm opens the reply form of run, with one field for each waiting item of rd.
func (m model) openReplyForm(run string, rd runDetail) model {
	var labels, refs []string
	for _, it := range rd.Items {
		if it.Status == store.Waiting {
			labels = append(labels, itemName(it)+"\n"+it.Question)
			refs = append(refs, "item:"+it.ID)
		}
	}
	// A run without questions takes a message; a run with questions takes the answers.
	if len(refs) == 0 {
		labels = append(labels, "message to the run")
		refs = append(refs, "")
	}
	m.form = newForm("Reply to run "+run+"\nOne reply answers every question and resumes the run.", labels, refs, nil, func(v []string) tea.Cmd {
		answers := map[string]string{}
		msg := ""
		for i, r := range refs {
			if r == "" {
				msg = v[i]
			} else if strings.TrimSpace(v[i]) != "" {
				answers[r] = v[i]
			}
		}
		for i, r := range refs {
			for _, it := range rd.Items {
				if r == "item:"+it.ID {
					m.replied[rd.Run.Job+"\x00"+it.Question] = reply{run: run, answer: v[i], at: time.Now()}
				}
			}
		}
		return m.post("/runs/"+run+"/reply", map[string]any{"answers": answers, "message": msg, "wait": true}, "reply sent; run %s resumes the job")
	})
	// An empty reply sends nothing: the form stays open, and the cursor stays on the row.
	m.form.check = func(v []string) string {
		for _, s := range v {
			if strings.TrimSpace(s) != "" {
				return ""
			}
		}
		return "type a reply first; esc cancels"
	}
	m.form.advance = m.screen == scInbox
	m.form.verb = "send"
	return m
}

func editFile(path string) tea.Cmd {
	ed := os.Getenv("EDITOR")
	if ed == "" {
		ed = "vi"
	}
	return tea.ExecProcess(exec.Command("/bin/sh", "-c", ed+" "+shq(path)), func(err error) tea.Msg { return execDone{err} })
}

// refText writes a ref the way the screens do: "run r7f3a", not "run:r7f3a".
func refText(ref string) string { return strings.Replace(ref, ":", " ", 1) }

func joinAnd(parts []string) string {
	if len(parts) < 3 {
		return strings.Join(parts, " and ")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func short(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

var (
	stBold   = lipgloss.NewStyle().Bold(true)
	stDim    lipgloss.Style
	stGreen  lipgloss.Style
	stAmber  lipgloss.Style
	stRed    lipgloss.Style
	stBlue   lipgloss.Style
	stViolet lipgloss.Style
	stBox    lipgloss.Style
	// Agent text: `code` and links in one accent that no state colour uses, and code
	// blocks in a dimmer shade of it.
	stCode      lipgloss.Style
	stCodeBlock lipgloss.Style
	stLink      lipgloss.Style
	stItalic    = lipgloss.NewStyle().Italic(true)
	stStrike    = lipgloss.NewStyle().Strikethrough(true)

	// The selected row: its background, and the colour that dim text takes on it.
	selOn, dimCode, dimSelCode string
)

func init() { setPalette(true) }

// paletteDark is the last argument of setPalette.
var paletteDark = true

// setPalette picks colours that keep their contrast on a dark or a light terminal.
func setPalette(dark bool) {
	paletteDark = dark
	c := map[string][2]string{ // name: dark, light
		"dim": {"244", "242"}, "dimSel": {"250", "236"}, "sel": {"236", "254"},
		"green": {"114", "28"}, "amber": {"179", "130"}, "red": {"174", "124"},
		"blue": {"110", "25"}, "violet": {"140", "91"},
		"code": {"73", "30"}, "codeBlock": {"66", "23"},
	}
	pick := func(n string) string {
		if dark {
			return c[n][0]
		}
		return c[n][1]
	}
	fg := func(n string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(pick(n))) }
	stDim, stGreen, stAmber, stRed, stBlue, stViolet = fg("dim"), fg("green"), fg("amber"), fg("red"), fg("blue"), fg("violet")
	stCode, stCodeBlock = fg("code"), fg("codeBlock")
	stLink = fg("code").Underline(true)
	stBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(pick("dim"))).Padding(0, 1)
	selOn = "\x1b[48;5;" + pick("sel") + "m"
	dimCode, dimSelCode = "38;5;"+pick("dim"), "38;5;"+pick("dimSel")
}

// setNoColor drops every colour; the glyphs still carry the meaning.
// It keeps text attributes: the selection is reverse video, and dim text is faint.
// The profile stays ANSI so that the attributes render; no style keeps a colour.
func setNoColor() {
	lipgloss.SetColorProfile(termenv.ANSI)
	plain := lipgloss.NewStyle()
	stGreen, stAmber, stRed, stBlue, stViolet = plain, plain, plain, plain, plain
	stBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	stDim = lipgloss.NewStyle().Faint(true)
	// Without colour, code is bold and a link is underlined.
	stCode, stCodeBlock = lipgloss.NewStyle().Bold(true), lipgloss.NewStyle().Faint(true)
	stLink = lipgloss.NewStyle().Underline(true)
	selOn, dimCode, dimSelCode = "\x1b[7m", "\x00", "\x00"
}
