package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/settings"
)

// fakeWriter is the Writer of the model tests: it holds views and records saves.
type fakeWriter struct {
	job, global, lifecycle *settings.View
	jobErr                 error
	saves                  []settings.Change
	saveErr                error
	res                    settings.Result
	loads                  int
	// checks records each change that Check saw. checkW and checkErr are its answer.
	checks   []settings.Change
	checkW   *settings.Widening
	checkErr error
	// checkFn, when set, answers Check in place of checkW and checkErr.
	checkFn func(c settings.Change) (*settings.Widening, error)
}

func (f *fakeWriter) Check(c settings.Change) (*settings.Widening, error) {
	f.checks = append(f.checks, c)
	if f.checkFn != nil {
		return f.checkFn(c)
	}
	return f.checkW, f.checkErr
}

func (f *fakeWriter) Lifecycle(name string) (*settings.View, error) {
	f.loads++
	if f.lifecycle == nil {
		return nil, errors.New("no lifecycle " + name)
	}
	return f.lifecycle, nil
}

// sampleLifecycleView builds the Lifecycle tab of a lifecycle with an install folder. vals gives
// the displayed values and set marks the keys that the lifecycle file sets. own maps a key to the
// jobs that keep their own value.
func sampleLifecycleView(name string, vals map[string]string, set map[string]bool, jobs []string, own map[string][]string, readOnly string) *settings.View {
	file := name + ".lifecycle.yaml"
	v := &settings.View{Level: settings.LevelLifecycle, Lifecycle: name, File: file, Path: "/src/cue-dev/" + file, Hash: "h1",
		From: "/src/cue-dev", Jobs: jobs, Own: own, ReadOnly: readOnly,
		Writes: []string{file + " (" + name + " install folder)", "then updates the copy in the jobs folder"}}
	for _, r := range settings.RowsFor(settings.LevelLifecycle) {
		rs := settings.RowState{Row: r, Key: r.Key, Value: r.Default, From: "default", Editable: readOnly == ""}
		if x, ok := vals[r.Key]; ok {
			rs.Value = x
		}
		if set[r.Key] {
			rs.Set, rs.From = true, "lifecycle"
		}
		if readOnly != "" {
			rs.Why = settings.EditInFile
		}
		if r.Widens {
			v.Widens = append(v.Widens, rs)
		} else {
			v.Rows = append(v.Rows, rs)
		}
	}
	for _, w := range [][2]string{{"vars", "3 keys"}, {"secrets", "1 name"}} {
		v.Shared = append(v.Shared, settings.RowState{Key: w[0], Value: w[1], From: "lifecycle", Why: settings.EditInFile})
	}
	return v
}

func (f *fakeWriter) Job(name string) (*settings.View, error) {
	f.loads++
	if f.jobErr != nil {
		return nil, f.jobErr
	}
	return f.job, nil
}

func (f *fakeWriter) Global() (*settings.View, error) {
	f.loads++
	return f.global, nil
}

func (f *fakeWriter) Save(c settings.Change) (settings.Result, error) {
	f.saves = append(f.saves, c)
	return f.res, f.saveErr
}

// sampleView builds the rows of a level with the given values; set marks the keys that the
// file sets.
func sampleView(level settings.Level, jobName, file string, vals map[string]string, set map[string]bool, readOnly string) *settings.View {
	v := &settings.View{Level: level, Job: jobName, File: file, Path: "/cfg/" + file, Hash: "h1", ReadOnly: readOnly}
	from := "job"
	if level == settings.LevelGlobal {
		from = "global"
	}
	for _, r := range settings.RowsFor(level) {
		rs := settings.RowState{Row: r, Key: r.Key, Value: r.Default, From: "default", Editable: readOnly == ""}
		if x, ok := vals[r.Key]; ok {
			rs.Value = x
		}
		if set[r.Key] {
			rs.Set, rs.From = true, from
		}
		if readOnly != "" {
			rs.Why = settings.EditInFile
		}
		if r.Widens {
			switch r.Kind {
			case settings.KindPolicy:
				rs.Groups = map[string][]string{"commands": {"gh pr view", "gh pr diff"}, "repos": {"acme/board"}}
			case settings.KindList:
				rs.Entries = []string{"GH_TOKEN"}
			case settings.KindServers:
				rs.Servers = []settings.Server{{Name: "board", Command: "node", Args: []string{"mcp.js"}}}
			}
			v.Widens = append(v.Widens, rs)
		} else {
			v.Rows = append(v.Rows, rs)
		}
	}
	return v
}

func settingsModel(w, h int) (model, *fakeWriter) {
	m := fixture()
	m.w, m.h = w, h
	fw := &fakeWriter{
		job: sampleView(settings.LevelJob, "listen-team-review", "listen-team-review.yaml",
			map[string]string{"limit.daily_cost": "$5", "model": "sonnet", "trigger.every": "3m", "permission": "ask",
				"policy": "12 entries", "cwd": "cue-board", "gate.env": "1 name", "mcp_servers": "1 server"},
			map[string]bool{"limit.daily_cost": true, "model": true, "trigger.every": true}, ""),
		global: sampleView(settings.LevelGlobal, "", "config.yaml",
			map[string]string{"max_runs": "4", "daily_cost": "$20"},
			map[string]bool{"max_runs": true, "daily_cost": true}, ""),
		res: settings.Result{File: "listen-team-review.yaml", Key: "limit.daily_cost", Old: "$5", New: "$10"},
	}
	m.sw = fw
	return m, fw
}

func pressK(m model, k string) (model, tea.Cmd) {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	nm, cmd := m.Update(msg)
	return nm.(model), cmd
}

// press sends a key and runs the command that it returns, with its messages.
func spress(m model, k string) model {
	nm, cmd := pressK(m, k)
	return settle(nm, cmd, 0)
}

func stype(m model, s string) model {
	for _, r := range s {
		m = spress(m, string(r))
	}
	return m
}

func splain(m model) []string { return strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n") }

func shasText(t *testing.T, name string, lines []string, want string) {
	t.Helper()
	for _, l := range lines {
		if strings.Contains(l, want) {
			return
		}
	}
	t.Errorf("%s: no line has %q in:\n%s", name, want, strings.Join(lines, "\n"))
}

func skeyBar(m model) string { return ansiRe.ReplaceAllString(strings.Join(m.footer(), " | "), "") }

// , on a job row opens the Job tab with the rows, their values, and their sources.
func TestSettingsJobTab(t *testing.T) {
	m, _ := settingsModel(80, 40)
	m = spress(m, ",")
	if m.screen != scSettings || m.set.tab != setJob || m.set.job != "listen-team-review" {
		t.Fatalf("screen %v, tab %v, job %q", m.screen, m.set.tab, m.set.job)
	}
	ls := splain(m)
	shasText(t, "tabs", ls, "listen-team-review › settings")
	shasText(t, "tabs", ls, "[Job]")
	shasText(t, "tabs", ls, "Lifecycle")
	shasText(t, "tabs", ls, "Global")
	shasText(t, "head", ls, "SETTING")
	shasText(t, "row", ls, "▌  limit.daily_cost     $5                    job")
	shasText(t, "row", ls, "limit.max_runs")
	shasText(t, "row", ls, "default")
	shasText(t, "widens", ls, "Widens a run")
	shasText(t, "widens", ls, "permission           ask                   default")
	shasText(t, "detail", ls, "limit.daily_cost · USD a day for this job")
	shasText(t, "detail", ls, "today $0.41 spent")
	shasText(t, "detail", ls, "writes listen-team-review.yaml")
	for _, l := range ls {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("a line is %d columns wide: %q", w, l)
		}
	}
	if got := skeyBar(m); !strings.Contains(got, "[⏎] change") || !strings.Contains(got, "[del] clear") || !strings.Contains(got, "[e] open file") ||
		!strings.Contains(got, "tab level") || !strings.Contains(got, "esc back") {
		t.Errorf("key bar = %q", got)
	}
}

// , with no job selected opens the Global tab.
func TestSettingsGlobalTabFromOtherScreens(t *testing.T) {
	for _, scr := range []screen{scInbox, scRuns, scStats} {
		m, _ := settingsModel(80, 24)
		m.screen = scr
		m = spress(m, ",")
		if m.screen != scSettings || m.set.tab != setGlobal {
			t.Errorf("from screen %v: screen %v, tab %v", scr, m.screen, m.set.tab)
		}
	}
	// The selected row is a lifecycle heading: the Lifecycle tab opens.
	m := devCueModel(100, 30)
	m.sw = &fakeWriter{
		global:    sampleView(settings.LevelGlobal, "", "config.yaml", nil, nil, ""),
		lifecycle: sampleLifecycleView("dev-cue", nil, nil, []string{"build", "triage"}, nil, ""),
	}
	m = spress(m, ",")
	if m.screen != scSettings || m.set.tab != setLifecycle || m.set.lifecycle != "dev-cue" {
		t.Fatalf("from a heading: screen %v, tab %v, lifecycle %q", m.screen, m.set.tab, m.set.lifecycle)
	}
	shasText(t, "lifecycle tab", splain(m), "[Lifecycle]")
	m = spress(m, "tab")
	if m.set.tab != setGlobal {
		t.Fatalf("tab from the Lifecycle tab of a heading = %v, want Global", m.set.tab)
	}
	ls := splain(m)
	shasText(t, "global tab", ls, "[Global]")
	shasText(t, "global tab", ls, "max_runs")
	shasText(t, "global tab", ls, "writes config.yaml")
}

// tab goes between the Job and Global tabs and skips the Lifecycle tab of a job that is in no
// lifecycle; esc goes back.
func TestSettingsTabAndEsc(t *testing.T) {
	m, _ := settingsModel(80, 24)
	m = spress(m, ",")
	m = spress(m, "tab")
	if m.set.tab != setGlobal {
		t.Fatalf("tab = %v, want Global", m.set.tab)
	}
	m = spress(m, "tab")
	if m.set.tab != setJob {
		t.Fatalf("tab = %v, want Job", m.set.tab)
	}
	m = spress(m, "esc")
	if m.screen != scJobs {
		t.Errorf("esc went to screen %v", m.screen)
	}
}

// J1: raise the daily budget of one job: , ⏎, the value, ⏎.
func TestSettingsJ1RaiseJobBudget(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = spress(m, "enter")
	if m.form == nil || !strings.Contains(m.form.title, "Change limit.daily_cost of job:listen-team-review") {
		t.Fatalf("no edit form: %+v", m.form)
	}
	ls := splain(m)
	shasText(t, "form", ls, "was $5 · today $0.41 spent")
	shasText(t, "form", ls, "writes listen-team-review.yaml")
	shasText(t, "form", ls, "[⏎] save")
	m = stype(m, "10")
	m = spress(m, "enter")
	if m.form != nil {
		t.Fatal("the form stays open after a good value")
	}
	if len(fw.saves) != 1 {
		t.Fatalf("%d saves", len(fw.saves))
	}
	c := fw.saves[0]
	if c.Level != settings.LevelJob || c.Job != "listen-team-review" || c.Key != "limit.daily_cost" || c.Clear || c.Hash != "h1" || c.Value.Scalar.Text() != "10" {
		t.Errorf("change = %+v", c)
	}
	if want := "limit.daily_cost $5 → $10 in listen-team-review.yaml · applies at the next check; running runs keep $5"; m.flash != want || m.flashErr {
		t.Errorf("flash = %q (error %v), want %q", m.flash, m.flashErr, want)
	}
	// The row says saved until the daemon loads the file, then the value alone.
	shasText(t, "saved row", splain(m), "saved")
	nm, _ := m.Update(dataMsg{status: m.data.status, jobs: m.data.jobs})
	m = nm.(model)
	for _, l := range splain(m) {
		if strings.Contains(l, "limit.daily_cost") && strings.Contains(l, "saved") {
			t.Errorf("the row still says saved: %q", l)
		}
	}
}

// An invalid value keeps the form open and says why. The next try can save.
func TestSettingsInvalidValueKeepsTheFormOpen(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "10x")
	m = spress(m, "enter")
	if m.form == nil {
		t.Fatal("the form closed on a bad value")
	}
	if m.form.errLine != "type a dollar amount above 0, such as 10" {
		t.Errorf("errLine = %q", m.form.errLine)
	}
	shasText(t, "form", splain(m), "✗ type a dollar amount above 0, such as 10")
	if len(fw.saves) != 0 {
		t.Fatalf("a bad value was saved: %+v", fw.saves)
	}
	m = spress(m, "backspace")
	if m.form == nil || m.form.errLine != "" {
		t.Fatalf("the error stays after an edit: %+v", m.form)
	}
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 || fw.saves[0].Value.Scalar.Text() != "10" {
		t.Errorf("form %v, saves %+v", m.form, fw.saves)
	}
}

func TestSettingsEscClosesTheForm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "7")
	m = spress(m, "esc")
	if m.form != nil || m.screen != scSettings || len(fw.saves) != 0 {
		t.Errorf("form %v, screen %v, saves %v", m.form, m.screen, fw.saves)
	}
}

// A failed write says why, and the screen shows the file again.
func TestSettingsFailedWrite(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.saveErr = errors.New("disk full")
	m = spress(m, ",")
	loads := fw.loads
	m = spress(m, "enter")
	m = stype(m, "10")
	m = spress(m, "enter")
	if want := "not saved: listen-team-review.yaml: disk full"; m.flash != want || !m.flashErr {
		t.Errorf("flash = %q (error %v), want %q", m.flash, m.flashErr, want)
	}
	if fw.loads == loads {
		t.Error("the screen did not read the file again")
	}
}

// A file that changed on disk: nothing is saved, and the screen shows the new values.
func TestSettingsConflict(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.saveErr = settings.ErrConflict
	m = spress(m, ",")
	loads := fw.loads
	m = spress(m, "enter")
	m = stype(m, "10")
	m = spress(m, "enter")
	if want := "not saved: listen-team-review.yaml changed on disk. The screen shows its new values."; m.flash != want || !m.flashErr {
		t.Errorf("flash = %q, want %q", m.flash, want)
	}
	if fw.loads == loads {
		t.Error("the screen did not read the file again")
	}
}

func TestSettingsDaemonNotRunning(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.res.DaemonDown = true
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "10")
	m = spress(m, "enter")
	if !strings.Contains(m.flash, "the daemon is not running") {
		t.Errorf("flash = %q", m.flash)
	}
	// Another data load does not clear this state: the file has not been loaded.
	nm, _ := m.Update(dataMsg{status: m.data.status, jobs: m.data.jobs})
	shasText(t, "row", splain(nm.(model)), "saved · daemon not running")
}

// del clears the value of a row that the file sets. A row with no value shows no del.
func TestSettingsClear(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	if !strings.Contains(skeyBar(m), "[del] clear") {
		t.Errorf("key bar = %q", skeyBar(m))
	}
	m = spress(m, "backspace")
	if len(fw.saves) != 1 || !fw.saves[0].Clear || fw.saves[0].Key != "limit.daily_cost" {
		t.Fatalf("saves = %+v", fw.saves)
	}
	// limit.max_runs has no value in the file.
	m = spress(m, "j")
	if got := skeyBar(m); strings.Contains(got, "del") || !strings.Contains(got, "[⏎] change") {
		t.Errorf("key bar on a row with no value = %q", got)
	}
	m = spress(m, "backspace")
	if len(fw.saves) != 1 {
		t.Errorf("del on a row with no value saved: %+v", fw.saves)
	}
}

// A row that the file does not let the app edit hides ⏎ and del, and says why.
func TestSettingsReadOnlyJob(t *testing.T) {
	m, fw := settingsModel(80, 40)
	why := "listen-team-review.yaml is rendered from listen-team-review.job.ts. Editing it here comes in a later release."
	fw.job = sampleView(settings.LevelJob, "listen-team-review", "listen-team-review.yaml",
		map[string]string{"limit.daily_cost": "$5"}, map[string]bool{"limit.daily_cost": true}, why)
	m = spress(m, ",")
	ls := splain(m)
	shasText(t, "rows", ls, "edit in file")
	shasText(t, "detail", ls, "is rendered from listen-team-review.job.ts")
	got := skeyBar(m)
	if strings.Contains(got, "⏎") || strings.Contains(got, "del") || !strings.Contains(got, "[e] open file") {
		t.Errorf("key bar = %q", got)
	}
	m = spress(m, "enter")
	if m.form != nil || !strings.Contains(m.flash, "is rendered from") {
		t.Errorf("form %v, flash %q", m.form, m.flash)
	}
	m = spress(m, "backspace")
	if len(fw.saves) != 0 {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// The rows that widen a run are editable, and show their reason when the file does not allow it.
func TestSettingsWidensRows(t *testing.T) {
	m, fw := settingsModel(80, 40)
	m = spress(m, ",")
	for i := 0; i < 14; i++ { // past the 14 setting rows, to permission
		m = spress(m, "j")
	}
	if r, ok := m.selSetting(); !ok || r.st.Key != "permission" {
		t.Fatalf("selected %+v", r)
	}
	if got := skeyBar(m); !strings.Contains(got, "[⏎] change") {
		t.Errorf("key bar = %q", got)
	}
	m = spress(m, "enter")
	if m.form == nil || !strings.Contains(m.form.title, "Change permission of job:listen-team-review") {
		t.Fatalf("no edit form: %+v", m.form)
	}
	m = spress(m, "esc")
	// A row that the file does not allow shows why.
	v := fw.job
	for i := range v.Widens {
		if v.Widens[i].Key == "permission" {
			v.Widens[i].Editable, v.Widens[i].Why = false, settings.EditInFile+": the key permission is quoted"
		}
	}
	m = m.loadSettingsView()
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 0 || !strings.Contains(m.flash, "permission is edited in the file: the key permission is quoted") {
		t.Errorf("form %v, saves %v, flash %q", m.form, fw.saves, m.flash)
	}
}

// A global raise asks for y first. Enter does nothing in the confirm.
func TestSettingsGlobalRaiseConfirmsWithYOnly(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.res = settings.Result{File: "config.yaml", Key: "max_runs", Old: "4", New: "6"}
	m.screen = scInbox
	m = spress(m, ",")
	m = spress(m, "enter") // max_runs
	m = stype(m, "6")
	m = spress(m, "enter")
	if m.form == nil || !m.form.confirm || !m.form.yesOnly {
		t.Fatalf("no y-only confirm: %+v", m.form)
	}
	if !strings.Contains(m.form.title, "from 4 to 6") {
		t.Errorf("title = %q", m.form.title)
	}
	if len(fw.saves) != 0 {
		t.Fatalf("saved before the confirm: %+v", fw.saves)
	}
	ls := splain(m)
	shasText(t, "confirm", ls, "[y] yes")
	shasText(t, "confirm", ls, "[esc] no")
	for _, l := range ls {
		if strings.Contains(l, "[n] no") {
			t.Errorf("the confirm lists n: %q", l)
		}
	}
	// A second enter does not confirm.
	m = spress(m, "enter")
	if m.form == nil || len(fw.saves) != 0 {
		t.Fatalf("enter confirmed: form %v, saves %v", m.form, fw.saves)
	}
	m = spress(m, "y")
	if m.form != nil || len(fw.saves) != 1 || fw.saves[0].Key != "max_runs" || fw.saves[0].Level != settings.LevelGlobal {
		t.Errorf("form %v, saves %+v", m.form, fw.saves)
	}
	if want := "max_runs 4 → 6 in config.yaml · applies at the next check"; m.flash != want {
		t.Errorf("flash = %q, want %q", m.flash, want)
	}
}

func TestSettingsGlobalConfirmCanBeRefused(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m.screen = scInbox
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "6")
	m = spress(m, "enter")
	m = spress(m, "esc")
	if m.form != nil || len(fw.saves) != 0 {
		t.Errorf("form %v, saves %v", m.form, fw.saves)
	}
}

// A lower cap, and a setting that is no cap, save at once.
func TestSettingsGlobalLowerSavesWithoutConfirm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m.screen = scInbox
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "2")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("form %v, saves %v", m.form, fw.saves)
	}
	m = spress(m, "j") // max_gates
	m = spress(m, "enter")
	m = stype(m, "9")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 2 || fw.saves[1].Key != "max_gates" {
		t.Errorf("form %v, saves %v", m.form, fw.saves)
	}
}

// Clearing a cap that leaves none asks first.
func TestSettingsClearToNoneAsksFirst(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.global = sampleView(settings.LevelGlobal, "", "config.yaml",
		map[string]string{"max_runs_per_hour": "10"}, map[string]bool{"max_runs_per_hour": true}, "")
	m.screen = scInbox
	m = spress(m, ",")
	m = spress(m, "j")
	m = spress(m, "j") // max_runs_per_hour
	m = spress(m, "backspace")
	if m.form == nil || !m.form.yesOnly || len(fw.saves) != 0 {
		t.Fatalf("form %v, saves %v", m.form, fw.saves)
	}
	m = spress(m, "y")
	if len(fw.saves) != 1 || !fw.saves[0].Clear || fw.saves[0].Key != "max_runs_per_hour" {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// A job's own limit needs no confirm, even for a raise.
func TestSettingsJobRaiseNeedsNoConfirm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "500")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 {
		t.Errorf("form %v, saves %v", m.form, fw.saves)
	}
}

// The Global tab shows a config.yaml that the daemon did not load.
func TestSettingsGlobalShowsTheConfigError(t *testing.T) {
	m, _ := settingsModel(80, 24)
	m.data.status["config_error"] = "config.yaml: yaml: line 2: did not find expected key"
	m.screen = scInbox
	m = spress(m, ",")
	shasText(t, "error", splain(m), "✗ not loaded: config.yaml: yaml: line 2")
}

// The key bar lists , at 100 columns when it fits, and the help lists it at 80.
func TestSettingsKeyOnTheJobsTab(t *testing.T) {
	m := devCueModel(100, 30)
	if got := skeyBar(m); !strings.Contains(got, ", settings") {
		t.Errorf("100 columns: key bar = %q", got)
	}
	m = devCueModel(80, 24)
	if got := skeyBar(m); strings.Contains(got, "settings") {
		t.Errorf("80 columns: key bar = %q", got)
	}
	if !strings.Contains(strings.Join(helpLines(120), "\n"), "settings") {
		t.Error("the help does not list ,")
	}
}

// No settings line is wider than the screen, at the two common sizes.
func TestSettingsScreenWidths(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		m, _ := settingsModel(size[0], size[1])
		m = spress(m, ",")
		for _, l := range splain(m) {
			if w := lipgloss.Width(l); w > size[0] {
				t.Errorf("%dx%d: a line is %d columns wide: %q", size[0], size[1], w, l)
			}
		}
		m = spress(m, "enter")
		for _, l := range splain(m) {
			if w := lipgloss.Width(l); w > size[0] {
				t.Errorf("%dx%d form: a line is %d columns wide: %q", size[0], size[1], w, l)
			}
		}
	}
}

// A job whose file is gone shows the reason, and a restored screen does not open on settings.
func TestSettingsNoFile(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.jobErr = errors.New("open x.yaml: no such file")
	m = spress(m, ",")
	shasText(t, "error", splain(m), "✗ open x.yaml: no such file")
	if got := skeyBar(m); strings.Contains(got, "⏎") {
		t.Errorf("key bar = %q", got)
	}
}

func TestSettingsRestoreLeavesTheScreen(t *testing.T) {
	m, _ := settingsModel(80, 24)
	m = spress(m, ",")
	path := t.TempDir() + "/state.json"
	m.save(path)
	n, _ := settingsModel(80, 24)
	n.restore(path)
	if n.screen != scJobs {
		t.Errorf("restored screen = %v", n.screen)
	}
	_ = n.View()
}
