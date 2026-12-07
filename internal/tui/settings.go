package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/settings"
)

// setTab is a tab of the Settings screen.
type setTab int

const (
	setJob setTab = iota
	setLifecycle
	setGlobal
)

// setState is the state of the Settings screen.
type setState struct {
	tab setTab
	job string
	// lifecycle is the lifecycle of the job, or the lifecycle that the screen opened on. It is
	// "" for a job outside a lifecycle, and then the Lifecycle tab shows dim.
	lifecycle string
	view      *settings.View
	// err is why the file could not be read, when view is nil.
	err string
	// saved maps a key to the row state that shows after a save: "saved", or
	// "saved · daemon not running".
	saved map[string]string
}

// setRow is one row of the screen: a setting, or a row that widens a run.
type setRow struct {
	st      settings.RowState
	widens  bool
	shared  bool   // a value of the lifecycle file that the app shows and does not change
	heading bool   // the line of title comes before this row
	title   string // the heading line
}

// settingSavedMsg is the result of a save.
type settingSavedMsg struct {
	c   settings.Change
	res settings.Result
	err error
	// undo is true when the save is an undo.
	undo bool
	// release is the answer of the daemon to the release of a budget hold, or nil when the save
	// made no call.
	release *daemon.BudgetRelease
}

// settingConfirmMsg asks for the y-only confirm before a save.
type settingConfirmMsg struct {
	c     settings.Change
	title string
	undo  bool
}

// settingWidenMsg asks for the typed name before a change that widens a run. back is the edit
// form that esc returns to, or nil.
type settingWidenMsg struct {
	c    settings.Change
	w    settings.Widening
	back *form
	undo bool
}

// undoState is the last change of the session, as the change that puts the old value back.
type undoState struct {
	c settings.Change
}

// newSettingsStore makes the writer of the real files. A save announces its file to the
// daemon before the rename, and asks the daemon to reload after it.
func newSettingsStore(c *client.Client) *settings.Store {
	s := settings.New()
	s.Announce = func(file, hash string) {
		if c != nil {
			c.Post("/reload", map[string]any{"announce": map[string]string{file: hash}}, nil)
		}
	}
	s.Reload = func() error {
		if c == nil {
			return client.ErrNoDaemon
		}
		return c.Post("/reload", nil, nil)
	}
	return s
}

// setRows lists the rows that the cursor moves over.
func (m model) setRows() []setRow {
	v := m.set.view
	if v == nil {
		return nil
	}
	var out []setRow
	for _, r := range v.Rows {
		out = append(out, setRow{st: r})
	}
	for i, r := range v.Widens {
		out = append(out, setRow{st: r, widens: true, heading: i == 0, title: "Widens a run"})
	}
	for i, r := range v.Shared {
		out = append(out, setRow{st: r, shared: true, heading: i == 0, title: "From the lifecycle file"})
	}
	return out
}

// selSetting returns the selected row.
func (m model) selSetting() (setRow, bool) {
	rows := m.setRows()
	if m.cur() >= len(rows) {
		return setRow{}, false
	}
	return rows[m.cur()], true
}

// openSettingsFromScreen is the , key. On a job row it opens the Job tab, and on a lifecycle
// heading the Lifecycle tab; elsewhere it opens the Global tab.
func (m model) openSettingsFromScreen() (tea.Model, tea.Cmd) {
	switch m.screen {
	case scInit:
		m.setNote("settings open from the jobs list, a job, and the other lists")
		return m, nil
	case scSettings:
		return m, nil
	}
	name, lifecycle := "", ""
	switch m.screen {
	case scJobs:
		if r, ok := m.selRow(); ok {
			switch {
			case r.head != nil:
				return m.openSettings(setLifecycle, "", r.head.Name), nil
			case r.job != nil:
				name, lifecycle = r.job.Name, r.job.Lifecycle
			}
		}
	case scJob:
		name = m.job
		for _, j := range m.data.jobs {
			if j.Name == name {
				lifecycle = j.Lifecycle
			}
		}
	}
	if name != "" {
		return m.openSettings(setJob, name, lifecycle), nil
	}
	return m.openSettings(setGlobal, "", ""), nil
}

func (m model) openSettings(t setTab, name, lifecycle string) model {
	m = m.open(scSettings)
	m.set = setState{tab: t, job: name, lifecycle: lifecycle}
	m.cursor[scSettings] = 0
	return m.loadSettingsView()
}

// settingTabs lists the tabs that have a file to show, in order.
func (m model) settingTabs() []setTab {
	var out []setTab
	if m.set.job != "" {
		out = append(out, setJob)
	}
	if m.set.lifecycle != "" {
		out = append(out, setLifecycle)
	}
	return append(out, setGlobal)
}

// loadSettingsView reads the file of the tab again.
func (m model) loadSettingsView() model {
	var v *settings.View
	var err error
	if m.sw == nil {
		m.set.view, m.set.err = nil, "no settings files"
		return m
	}
	switch m.set.tab {
	case setGlobal:
		v, err = m.sw.Global()
	case setLifecycle:
		v, err = m.sw.Lifecycle(m.set.lifecycle)
	default:
		v, err = m.sw.Job(m.set.job)
	}
	if err != nil {
		m.set.view, m.set.err = nil, err.Error()
		return m
	}
	m.set.view, m.set.err = v, ""
	return m
}

// refreshSettings reads the file again when new data arrives, so that a hand edit shows.
// A row that says "saved" shows its value once the daemon has loaded the file.
func (m model) refreshSettings() model {
	if m.form != nil {
		return m
	}
	next := map[string]string{}
	for k, s := range m.set.saved {
		if s != "saved" {
			next[k] = s
		}
	}
	m.set.saved = next
	return m.loadSettingsView()
}

// settingsKey handles the keys of the Settings screen. ok is false for a key that the
// generic handler takes: moving, back, help, and quit.
func (m model) settingsKey(s string) (tea.Model, tea.Cmd, bool) {
	switch s {
	case "q", "ctrl+c", "?", "j", "k", "up", "down", "esc":
		return m, nil, false
	case "tab":
		tabs := m.settingTabs()
		if len(tabs) < 2 {
			m.setNote("no job is selected · open settings from a job to see its tab")
			return m, nil, true
		}
		next := tabs[0]
		for i, t := range tabs {
			if t == m.set.tab {
				next = tabs[(i+1)%len(tabs)]
			}
		}
		m.set.tab = next
		m.cursor[scSettings] = 0
		return m.loadSettingsView(), nil, true
	case "enter":
		nm, cmd := m.settingEdit()
		return nm, cmd, true
	case "backspace", "delete":
		nm, cmd := m.settingClear()
		return nm, cmd, true
	case "z":
		nm, cmd := m.settingUndo()
		return nm, cmd, true
	case "e":
		if m.set.view == nil {
			m.setNote("no file to open")
			return m, nil, true
		}
		return m, editFile(m.set.view.Path), true
	case ",":
		return m, nil, true
	}
	m.setNote("key " + s + " does nothing here · ? lists the keys")
	return m, nil, true
}

// whyNotEditable is the note for a row that the app does not edit.
func (m model) whyNotEditable(r setRow) string {
	v := m.set.view
	if r.shared || (r.widens && r.st.Why != settings.SetInCode && (v == nil || v.ReadOnly == "")) {
		why := strings.TrimPrefix(r.st.Why, settings.EditInFile)
		return r.st.Key + " is edited in the file" + why + " · e opens it"
	}
	if r.st.Why == settings.SetInCode && v != nil {
		return r.st.Key + " is set by code in " + v.Source + " · e opens it"
	}
	if v != nil && v.ReadOnly != "" {
		return v.ReadOnly
	}
	if v != nil && v.LoadErr != "" {
		return "✗ not loaded: " + v.LoadErr
	}
	return r.st.Why + " · e opens the file"
}

// writesLines returns the text under the detail block and the edit form: the first file, and
// what follows it. The Lifecycle tab adds the install folder to the second line.
func (m model) writesLines(v *settings.View) []string {
	w := append([]string(nil), v.Writes...)
	if len(w) == 0 {
		w = []string{v.File}
	}
	if v.Level == settings.LevelLifecycle && v.From != "" && len(w) > 1 {
		w[1] += " · " + tildePath(v.From)
	}
	out := []string{"writes " + w[0]}
	return append(out, w[1:]...)
}

// tildePath shows a path in the home folder with a leading ~.
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// valueInfo is the dim lines under the input of the edit form.
func (m model) valueInfo(r settings.RowState) []string {
	v := m.set.view
	was := "was " + r.Value
	if v.Level == settings.LevelJob && r.Row.Key == "limit.daily_cost" {
		if spent, ok := m.jobSpentToday(v.Job); ok {
			was += " · today " + settings.FormatDollars(spent) + " spent"
		}
		if limit := m.globalCap(); limit > 0 {
			was += " · all jobs stop at " + settings.FormatDollars(limit) + " a day"
		}
	}
	out := []string{was}
	if v.Level == settings.LevelJob && r.Row.Key == "limit.daily_cost" && m.jobHasHold(v.Job, "budget") {
		out = append(out, v.Job+" has a budget hold · the save clears it when the limit is above today's spend")
	}
	return append(out, m.writesLines(v)...)
}

// jobHasHold reports whether the data of the daemon shows a hold on a job.
func (m model) jobHasHold(name, hold string) bool {
	for _, j := range m.data.jobs {
		if j.Name == name {
			_, ok := j.State.Holds[hold]
			return ok
		}
	}
	return false
}

// jobsText says "1 job" or "4 jobs".
func jobsText(n int) string {
	if n == 1 {
		return "1 job"
	}
	return fmt.Sprintf("%d jobs", n)
}

// ownText names the jobs that keep their own value: "build sets its own and keeps it".
func ownText(own []string) string {
	if len(own) == 1 {
		return own[0] + " sets its own and keeps it"
	}
	return strings.Join(own, ", ") + " set their own and keep it"
}

// lifecycleConfirm is the text of the y-only confirm of a change on the Lifecycle tab that
// raises the cost.
func (m model) lifecycleConfirm(v *settings.View, row settings.Row, old, now string) string {
	own := v.Own[row.Key]
	lines := []string{
		fmt.Sprintf("Raise %s for %s of %s?", row.Key, jobsText(len(v.Jobs)-len(own)), v.Lifecycle),
		old + " → " + now,
	}
	if len(own) > 0 {
		lines[1] += " · " + ownText(own)
	}
	return strings.Join(append(lines, m.writesLines(v)...), "\n")
}

func (m model) jobSpentToday(name string) (float64, bool) {
	for _, j := range m.data.jobs {
		if j.Name == name {
			return j.CostToday, true
		}
	}
	return 0, false
}

func (m model) globalCap() float64 {
	if f, ok := m.data.status["daily_cost"].(float64); ok {
		return f
	}
	return 0
}

// settingEdit opens the edit form of the selected row.
func (m model) settingEdit() (tea.Model, tea.Cmd) {
	r, ok := m.selSetting()
	if !ok || m.set.view == nil {
		return m, nil
	}
	if !r.st.Editable {
		m.setNote(m.whyNotEditable(r))
		return m, nil
	}
	v := m.set.view
	row := r.st.Row
	if row.Kind == settings.KindPolicy || row.Kind == settings.KindList || row.Kind == settings.KindServers {
		return m.settingListEdit(r)
	}
	hash, level, jobName, old := v.Hash, v.Level, v.Job, r.st.Value
	title := "Change " + row.Key + " of job:" + v.Job
	switch level {
	case settings.LevelGlobal:
		title = "Change " + row.Key + " in " + v.File
	case settings.LevelLifecycle:
		title = "Change " + row.Key + " of lifecycle:" + v.Lifecycle
	}
	view := v
	build := func(in string) (settings.Change, error) {
		val, err := settings.Parse(row, in)
		if err != nil {
			return settings.Change{}, err
		}
		c := settings.Change{Level: level, Job: jobName, Lifecycle: view.Lifecycle, Key: row.Key, Value: val, Clear: val.Clear, Hash: hash, Hashes: view.Hashes}
		if level != settings.LevelLifecycle {
			c.Lifecycle = ""
		}
		return c, nil
	}
	var f *form
	f = newForm(title, []string{"value"}, nil, nil, func(vals []string) tea.Cmd {
		c, err := build(vals[0])
		if err != nil {
			return func() tea.Msg { return errMsg(err.Error()) }
		}
		val := c.Value
		if row.Widens {
			return m.changeCmd(c, false, f)
		}
		if level == settings.LevelGlobal && settings.Raises(row, old, settings.DisplayValue(row, val)) {
			title := fmt.Sprintf("Change %s from %s to %s for all jobs?\nThis raises a cap: more runs or more cost.", row.Key, old, settings.DisplayValue(row, val))
			return func() tea.Msg { return settingConfirmMsg{c: c, title: title} }
		}
		if level == settings.LevelLifecycle && settings.RaisesCost(row, old, settings.DisplayValue(row, val)) {
			title := m.lifecycleConfirm(view, row, old, settings.DisplayValue(row, val))
			return func() tea.Msg { return settingConfirmMsg{c: c, title: title} }
		}
		return m.saveSettingCmd(c)
	})
	f.verb = "save"
	f.info = m.valueInfo(r.st)
	f.check = func(vals []string) string {
		c, err := build(vals[0])
		if err != nil {
			return err.Error()
		}
		if row.Widens {
			if _, err := m.sw.Check(c); err != nil {
				return failText(err)
			}
		}
		return ""
	}
	m.form = f
	return m, nil
}

// failText is the reason of a failed check, as the form shows it under the input: the loader
// words, with no file name and no "not saved" prefix.
func failText(err error) string {
	var nc *settings.NeedsConfirm
	if errors.As(err, &nc) {
		return err.Error()
	}
	text := strings.TrimPrefix(err.Error(), "not saved: ")
	text = strings.TrimPrefix(text, settings.ErrCannotSplice.Error()+": ")
	if i := strings.Index(text, ".yaml: "); i > 0 && !strings.ContainsAny(text[:i], " \t") {
		text = text[i+len(".yaml: "):]
	}
	return text
}

// changeCmd runs a change through the check. A failure shows as the result of a save, a change
// that widens a run opens the confirm, and any other change saves. back is the edit form that
// esc of the confirm returns to.
func (m model) changeCmd(c settings.Change, undo bool, back *form) tea.Cmd {
	return func() tea.Msg {
		w, err := m.sw.Check(c)
		if err != nil {
			return settingSavedMsg{c: c, err: err, undo: undo}
		}
		if w != nil {
			return settingWidenMsg{c: c, w: *w, back: back, undo: undo}
		}
		return m.saveMsg(c, undo)
	}
}

// widenForm is the danger form of a change that widens a run. It shows what is added and asks for
// the name. A wrong name keeps the form open. esc goes back to the edit form.
func (m model) widenForm(msg settingWidenMsg) *form {
	w := msg.w
	kind := "job:" + msg.c.Job
	switch msg.c.Level {
	case settings.LevelLifecycle:
		kind = "lifecycle:" + msg.c.Lifecycle
	case settings.LevelGlobal:
		kind = "global"
	}
	lines := []string{"Widen " + kind + "?"}
	for _, it := range w.Items {
		lines = append(lines, it.Text)
	}
	lines = append(lines, w.SaysLines()...)
	if jl := w.JobsLine(); jl != "" {
		lines = append(lines, jl)
	}
	if v := m.set.view; v != nil {
		lines = append(lines, m.writesLines(v)...)
	}
	f := newForm(strings.Join(lines, "\n"), []string{"type " + w.Expect + " to confirm"}, nil, nil, func(vals []string) tea.Cmd {
		c := msg.c
		c.Confirm = strings.TrimSpace(vals[0])
		return m.saveCmd(c, msg.undo)
	})
	f.danger = true
	f.confirmText = w.Expect
	f.verb = "confirm"
	f.back = msg.back
	f.check = func(vals []string) string {
		if strings.TrimSpace(vals[0]) != w.Expect {
			return "the name does not match"
		}
		return ""
	}
	return f
}

// settingListEdit opens the list form of a policy, gate.env, or mcp_servers row.
func (m model) settingListEdit(r setRow) (tea.Model, tea.Cmd) {
	v := m.set.view
	row := r.st.Row
	var labels []string
	var entries [][]string
	switch row.Kind {
	case settings.KindPolicy:
		for _, g := range row.Group {
			labels = append(labels, g)
			entries = append(entries, r.st.Groups[g])
		}
	case settings.KindServers:
		var lines []string
		for _, s := range r.st.Servers {
			lines = append(lines, s.Line())
		}
		labels, entries = []string{row.Key}, [][]string{lines}
	default:
		labels, entries = []string{row.Key}, [][]string{r.st.Entries}
	}
	title := "Change " + row.Key + " of job:" + v.Job
	if v.Level == settings.LevelLifecycle {
		title = "Change " + row.Key + " of lifecycle:" + v.Lifecycle
	}
	sameList := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	build := func(groups [][]string) (settings.Change, error) {
		c := settings.Change{Level: v.Level, Job: v.Job, Key: row.Key, Hash: v.Hash, Hashes: v.Hashes}
		switch row.Kind {
		case settings.KindPolicy:
			c.Value.Lists = map[string][]string{}
			for i, g := range labels {
				list, err := settings.ParseList(groups[i])
				if err != nil {
					return c, err
				}
				if !sameList(list, r.st.Groups[g]) {
					c.Value.Lists[g] = list
				}
			}
			if len(c.Value.Lists) == 0 {
				return c, errors.New("nothing changed")
			}
		case settings.KindServers:
			var lines []string
			for _, s := range r.st.Servers {
				lines = append(lines, s.Line())
			}
			if sameList(groups[0], lines) {
				return c, errors.New("nothing changed")
			}
			for _, l := range groups[0] {
				s, err := settings.ParseServer(l)
				if err != nil {
					return c, err
				}
				c.Value.Servers = append(c.Value.Servers, s)
			}
		default:
			list, err := settings.ParseList(groups[0])
			if err != nil {
				return c, err
			}
			if sameList(list, r.st.Entries) {
				return c, errors.New("nothing changed")
			}
			c.Value.List = list
		}
		return c, nil
	}
	var f *form
	f = newListForm(title, labels, entries, func(groups [][]string) tea.Cmd {
		c, err := build(groups)
		if err != nil {
			return func() tea.Msg { return errMsg(err.Error()) }
		}
		return m.changeCmd(c, false, f)
	})
	f.verb = "save"
	f.info = m.valueInfo(r.st)
	f.check = func(vals []string) string {
		c, err := build(f.collect(vals))
		if err != nil {
			return err.Error()
		}
		if _, err := m.sw.Check(c); err != nil {
			return failText(err)
		}
		return ""
	}
	m.form = f
	return m, nil
}

// settingClear removes the value of the selected row from its file.
func (m model) settingClear() (tea.Model, tea.Cmd) {
	r, ok := m.selSetting()
	if !ok || m.set.view == nil {
		return m, nil
	}
	if !r.st.Editable || !r.st.Set {
		if r.st.Editable {
			m.setNote(r.st.Key + " has no value in " + m.set.view.File + " to clear")
		} else {
			m.setNote(m.whyNotEditable(r))
		}
		return m, nil
	}
	v := m.set.view
	row := r.st.Row
	c := settings.Change{Level: v.Level, Job: v.Job, Key: row.Key, Clear: true, Hash: v.Hash, Hashes: v.Hashes}
	if v.Level == settings.LevelLifecycle {
		c.Lifecycle = v.Lifecycle
	}
	if row.Kind == settings.KindPolicy {
		m.setNote("policy lists are cleared in the form: ⏎ opens it, and a list with no entry leaves the file")
		return m, nil
	}
	if row.Widens {
		return m, m.changeCmd(c, false, nil)
	}
	if v.Level == settings.LevelGlobal && settings.Raises(row, r.st.Value, row.Default) {
		m.form = m.settingConfirmForm(c, fmt.Sprintf("Clear %s in %s? It goes from %s to %s for all jobs.\nThis raises a cap: more runs or more cost.", row.Key, v.File, r.st.Value, row.Default), false)
		return m, nil
	}
	if v.Level == settings.LevelLifecycle && settings.RaisesCost(row, r.st.Value, row.Default) {
		m.form = m.settingConfirmForm(c, m.lifecycleConfirm(v, row, r.st.Value, row.Default), false)
		return m, nil
	}
	return m, m.saveSettingCmd(c)
}

// settingConfirm opens the y-only confirm of a change.
func (m model) settingConfirm(msg settingConfirmMsg) model {
	m.form = m.settingConfirmForm(msg.c, msg.title, msg.undo)
	return m
}

func (m model) settingConfirmForm(c settings.Change, title string, undo bool) *form {
	f := confirm(title, func() tea.Cmd { return m.saveCmd(c, undo) })
	f.yesOnly = true
	return f
}

func (m model) saveSettingCmd(c settings.Change) tea.Cmd { return m.saveCmd(c, false) }

func (m model) saveCmd(c settings.Change, undo bool) tea.Cmd {
	return func() tea.Msg { return m.saveMsg(c, undo) }
}

// saveMsg saves a change. After a raise of the daily cost of a job that has a budget hold, it asks
// the daemon to release the hold: the daemon clears it when the new limit is above today's spend.
func (m model) saveMsg(c settings.Change, undo bool) tea.Msg {
	held := c.Level == settings.LevelJob && c.Key == "limit.daily_cost" && m.jobHasHold(c.Job, "budget")
	res, err := m.sw.Save(c)
	msg := settingSavedMsg{c: c, res: res, err: err, undo: undo}
	if err == nil && held && !res.DaemonDown && settings.LimitRaised(res.Old, res.New) && m.c != nil {
		var rel daemon.BudgetRelease
		if m.c.Post("/jobs/"+c.Job+"/holds/budget/release", nil, &rel) == nil {
			msg.release = &rel
		}
	}
	return msg
}

// settingUndo puts the last change of the session back. It opens the tab of that change, and then
// goes the same way as an edit: the check, the confirm, and the save.
func (m model) settingUndo() (tea.Model, tea.Cmd) {
	if m.undo == nil {
		m.setNote("nothing to undo")
		return m, nil
	}
	c := m.undo.c
	switch c.Level {
	case settings.LevelGlobal:
		m.set.tab = setGlobal
	case settings.LevelLifecycle:
		m.set.tab, m.set.lifecycle = setLifecycle, c.Lifecycle
	default:
		m.set.tab, m.set.job = setJob, c.Job
	}
	m = m.loadSettingsView()
	v := m.set.view
	if v == nil {
		m.setErr("not undone: " + m.set.err)
		return m, nil
	}
	// A scalar row of the global or lifecycle level asks for the confirm of its raise, as an edit does.
	if c.Level != settings.LevelJob {
		for _, st := range append(append([]settings.RowState{}, v.Rows...), v.Widens...) {
			if st.Key != c.Key {
				continue
			}
			now := st.Row.Default
			if !c.Clear && !c.Value.Clear {
				now = settings.DisplayValue(st.Row, c.Value)
			}
			if title, ok := m.raiseTitle(v, st.Row, st.Value, now); ok {
				m.form = m.settingConfirmForm(c, title, true)
				return m, nil
			}
		}
	}
	return m, m.changeCmd(c, true, nil)
}

// raiseTitle returns the text of the y-only confirm of a change that raises a cap or the cost of a
// lifecycle, or false when the change needs none.
func (m model) raiseTitle(v *settings.View, row settings.Row, old, now string) (string, bool) {
	switch {
	case v.Level == settings.LevelGlobal && settings.Raises(row, old, now):
		return fmt.Sprintf("Change %s from %s to %s for all jobs?\nThis raises a cap: more runs or more cost.", row.Key, old, now), true
	case v.Level == settings.LevelLifecycle && settings.RaisesCost(row, old, now):
		return m.lifecycleConfirm(v, row, old, now), true
	}
	return "", false
}

// settingFile names the file of a change for a message.
func (m model) settingFile(c settings.Change) string {
	switch c.Level {
	case settings.LevelGlobal:
		return "config.yaml"
	case settings.LevelLifecycle:
		return c.Lifecycle + ".lifecycle.yaml"
	}
	if v := m.set.view; v != nil && v.Level == settings.LevelJob && v.Job == c.Job && v.File != "" {
		return v.File
	}
	return c.Job + ".yaml"
}

// settingSaved shows the result of a save.
func (m model) settingSaved(msg settingSavedMsg) (tea.Model, tea.Cmd) {
	file := m.settingFile(msg.c)
	if msg.err != nil {
		var nc *settings.NeedsConfirm
		switch text := msg.err.Error(); {
		case errors.As(msg.err, &nc):
			m.setErr("not saved: " + text)
		case errors.Is(msg.err, settings.ErrConflict) && text == settings.ErrConflict.Error():
			m.setErr("not saved: " + file + " changed on disk. The screen shows its new values.")
		case strings.HasPrefix(text, "not saved:"):
			m.setErr(text)
		default:
			m.setErr("not saved: " + file + ": " + strings.TrimPrefix(text, settings.ErrCannotSplice.Error()+": "))
		}
		return m.loadSettingsView(), nil
	}
	res := msg.res
	text := fmt.Sprintf("%s %s → %s in %s", res.Key, res.Old, res.New, res.File)
	if msg.undo {
		text = fmt.Sprintf("undid: %s %s → %s in %s", res.Key, res.Old, res.New, res.File)
	}
	if res.Rendered {
		text += " · rendered"
	}
	// The slot holds the change that puts this one back. An undo empties it, so a second z never
	// redoes.
	m.undo = nil
	if res.Undo != nil && !msg.undo {
		m.undo = &undoState{c: *res.Undo}
	}
	state := "saved"
	var own []string
	jobs := 0
	if v := m.set.view; v != nil && msg.c.Level == settings.LevelLifecycle {
		own, jobs = v.Own[res.Key], len(v.Jobs)-len(v.Own[res.Key])
		text += " for " + jobsText(jobs)
		if len(own) == 1 {
			text += fmt.Sprintf("; 1 job sets its own (%s)", own[0])
		} else if len(own) > 1 {
			text += fmt.Sprintf("; %d jobs set their own (%s)", len(own), strings.Join(own, ", "))
		}
	}
	switch {
	case res.DaemonDown:
		state = "saved · daemon not running"
		text += " · saved · the daemon is not running, so it loads the file at its next start"
	case msg.c.Level == settings.LevelJob && strings.HasPrefix(res.Key, "limit."):
		text += " · applies at the next check; running runs keep " + res.Old
		switch r := msg.release; {
		case r != nil && r.Released:
			text += " · cleared the budget hold"
		case r != nil:
			text += fmt.Sprintf(" · the budget hold stays: %s is spent and the limit is %s", settings.FormatDollars(r.Spent), settings.FormatDollars(r.Limit))
		}
	case msg.c.Level == settings.LevelJob && widensKey(res.Key):
		text += " · applies at the next run; a running run keeps " + res.Old
	case msg.c.Level == settings.LevelLifecycle:
		// The flash names the jobs; the daemon applies the value at their next check.
	default:
		text += " · applies at the next check"
	}
	m.setFlash(text)
	saved := map[string]string{}
	for k, s := range m.set.saved {
		saved[k] = s
	}
	saved[res.Key] = state
	m = m.loadSettingsView()
	m.set.saved = saved
	return m, nil
}

// widensKey reports whether a key is one of the rows that widen a run.
func widensKey(key string) bool {
	r, ok := settings.Lookup(settings.LevelJob, key)
	return ok && r.Widens
}

// settingsTabs is the tab line: the file's name, then the three tabs.
func (m model) settingsTabs() string {
	left := " " + stBold.Render(m.settingsTitle()) + "        "
	tab := func(name string, on, dim bool) string {
		switch {
		case on:
			return stBold.Render("[" + name + "]")
		case dim:
			return stDim.Render(" " + name + " ")
		}
		return " " + name + " "
	}
	noJob, noLifecycle := m.set.job == "", m.set.lifecycle == ""
	return left + tab("Job", m.set.tab == setJob, noJob) + "  " + tab("Lifecycle", m.set.tab == setLifecycle, noLifecycle) + "  " + tab("Global", m.set.tab == setGlobal, false)
}

func (m model) settingsTitle() string {
	switch {
	case m.set.tab == setLifecycle && m.set.lifecycle != "":
		return m.set.lifecycle + " › settings"
	case m.set.tab == setGlobal || m.set.job == "":
		return "settings"
	}
	return m.set.job + " › settings"
}

// viewSettings draws the Settings screen.
func (m model) viewSettings() string {
	var b strings.Builder
	b.WriteString(m.settingsTabs() + "\n")
	v := m.set.view
	if v == nil {
		b.WriteString("\n  " + stRed.Render("✗ "+m.set.err) + "\n")
		return b.String()
	}
	notLoaded := v.LoadErr
	if m.set.tab == setGlobal {
		if e, ok := m.data.status["config_error"].(string); ok && e != "" {
			notLoaded = e
		}
	}
	if notLoaded != "" {
		b.WriteString(" " + stRed.Render("✗ not loaded: "+notLoaded) + "\n")
	} else {
		b.WriteString("\n")
	}
	rows := m.setRows()
	keyW, valW := 0, 22
	for _, r := range rows {
		keyW = max(keyW, lipgloss.Width(r.st.Key))
	}
	keyW = min(keyW+3, 24)
	hdr := cell("", 2) + cell("SETTING", keyW) + cell("VALUE", valW) + "FROM"
	b.WriteString(head(hdr) + "\n" + listMark + "\n")
	c := m.cur()
	for i, r := range rows {
		if r.heading {
			b.WriteString("   " + stDim.Render(r.title) + "\n")
		}
		from := r.st.From
		value := r.st.Value
		var fromCell string
		switch {
		case m.set.saved[r.st.Key] != "":
			fromCell = stGreen.Render(m.set.saved[r.st.Key])
		case r.st.Why == settings.SetInCode:
			// A value that code computes: the file that holds it is the source.
			value, fromCell = settings.SetInCode, from
		case !r.st.Editable:
			fromCell = stDim.Render(settings.EditInFile)
		case from == "default":
			fromCell = stDim.Render(from)
		default:
			fromCell = from
		}
		line := "  " + cell(r.st.Key, keyW) + cell(value, valW) + fromCell
		b.WriteString(row(i == c, m.w, line) + "\n")
	}
	if c < len(rows) {
		b.WriteString(dock + "\n" + strings.Join(m.settingsDetail(rows[c]), "\n") + "\n")
	}
	return b.String()
}

// settingsDetail is the detail block of the selected row.
func (m model) settingsDetail(r setRow) []string {
	v := m.set.view
	st := r.st
	desc := st.Row.Desc
	first := " " + stBold.Render(st.Key)
	if r.widens && !st.Editable && st.Why != settings.SetInCode {
		first += stDim.Render(" · widens what a run may do")
		why := strings.TrimPrefix(st.Why, settings.EditInFile)
		return []string{first, " " + stDim.Render(fit("edit in the file: e opens "+v.File+why, m.w-2))}
	}
	if r.shared {
		first += stDim.Render(" · from the lifecycle file")
		return []string{first, " " + stDim.Render("edit in the file: e opens "+v.File)}
	}
	meta := " · " + desc
	if v.Level == settings.LevelLifecycle {
		own := v.Own[st.Key]
		meta += " · " + jobsText(len(v.Jobs)-len(own)) + " get it"
		if len(own) > 0 {
			meta += " · " + ownText(own)
		}
	} else if st.Row.Default != "" && !st.Row.Widens {
		meta += " · default " + st.Row.Default
	}
	if v.Level == settings.LevelJob && st.Key == "limit.daily_cost" {
		if spent, ok := m.jobSpentToday(v.Job); ok {
			meta += " · today " + settings.FormatDollars(spent) + " spent"
		}
		if limit := m.globalCap(); limit > 0 {
			meta += " · all jobs stop at " + settings.FormatDollars(limit)
		}
	}
	if v.Level == settings.LevelGlobal && st.Key == "daily_cost" {
		if f, ok := m.data.status["cost_today"].(float64); ok {
			meta += " · today " + settings.FormatDollars(f) + " spent"
		}
	}
	out := []string{first + stDim.Render(fit(meta, max(0, m.w-2-lipgloss.Width(st.Key))))}
	switch {
	case v.ReadOnly != "":
		out = append(out, wrap(v.ReadOnly, m.w-2, " ")...)
	case st.Why == settings.SetInCode:
		out = append(out, " "+stDim.Render(fit(m.whyNotEditable(r), m.w-2)))
	case !st.Editable:
		out = append(out, " "+stDim.Render(st.Why))
	default:
		if st.From == "lifecycle" && v.Level == settings.LevelJob && v.Lifecycle != "" {
			out = append(out, " "+stDim.Render(fit("the value comes from "+v.Lifecycle+".lifecycle.yaml · a change sets this job's own", m.w-2)))
		}
		if st.Row.Kind == settings.KindPolicy {
			out = append(out,
				" "+stDim.Render(fit("lists: "+strings.Join(st.Row.Group, " "), m.w-2)),
				" "+stDim.Render(fit("egress, spike, system_tls, max_egress: edit in the file", m.w-2)))
		}
		for _, l := range m.writesLines(v) {
			out = append(out, " "+stDim.Render(fit(l, m.w-2)))
		}
	}
	return out
}

// settingsKeys are the key bar entries of the Settings screen. A key shows only when it
// works on the selected row.
func (m model) settingsKeys() (acts, nav []key) {
	nav = []key{{"tab", "level"}, {"esc", "back"}, {"?", "keys"}}
	if m.set.view == nil {
		return nil, nav
	}
	if r, ok := m.selSetting(); ok {
		if r.st.Editable {
			acts = append(acts, key{"⏎", "change"})
			if r.st.Set {
				acts = append(acts, key{"del", "clear"})
			}
		}
	}
	acts = append(acts, key{"e", "open file"})
	if m.undo != nil {
		acts = append(acts, key{"z", "undo"})
	}
	return acts, nav
}
