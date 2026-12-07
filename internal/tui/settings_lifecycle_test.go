package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/settings"
)

var lifecycleTabJobs = []string{"triage", "council-ux", "spec-draft", "build"}

// lifecycleModel opens the Lifecycle tab of dev-cue from its heading in the jobs list.
func lifecycleModel(w, h int, view *settings.View) (model, *fakeWriter) {
	m := devCueModel(w, h)
	fw := &fakeWriter{
		global:    sampleView(settings.LevelGlobal, "", "config.yaml", nil, nil, ""),
		lifecycle: view,
		res:       settings.Result{File: "dev-cue.lifecycle.yaml", Key: "model", Old: "sonnet", New: "opus"},
	}
	m.sw = fw
	return spress(m, ","), fw
}

// The Lifecycle tab shows model, the limit rows, and then vars, cwd, and secrets as rows that
// stay in the file.
func TestSettingsLifecycleTab(t *testing.T) {
	view := sampleLifecycleView("dev-cue", nil, nil, lifecycleTabJobs, nil, "")
	m, _ := lifecycleModel(80, 40, view)
	if m.set.tab != setLifecycle {
		t.Fatalf("tab = %v, want Lifecycle", m.set.tab)
	}
	ls := splain(m)
	shasText(t, "title", ls, "dev-cue › settings")
	shasText(t, "tabs", ls, "[Lifecycle]")
	shasText(t, "row", ls, "model")
	shasText(t, "row", ls, "limit.daily_cost")
	shasText(t, "heading", ls, "From the lifecycle file")
	shasText(t, "vars", ls, "vars")
	shasText(t, "vars", ls, "3 keys")
	shasText(t, "detail", ls, "model · the model of each job that sets none · 4 jobs get it")
	shasText(t, "writes", ls, "writes dev-cue.lifecycle.yaml (dev-cue install folder)")
	shasText(t, "then", ls, "then updates the copy in the jobs folder · /src/cue-dev")
	for _, l := range ls {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("a line is %d columns wide: %q", w, l)
		}
	}
	if got := skeyBar(m); !strings.Contains(got, "[⏎] change") || !strings.Contains(got, "[e] open file") || strings.Contains(got, "del") {
		t.Errorf("key bar = %q", got)
	}
	// The rows that stay in the file do not edit. cwd comes before them, under Widens a run.
	shasText(t, "widens", ls, "Widens a run")
	shasText(t, "widens", ls, "cwd")
	for i := 0; i < 12; i++ {
		m = spress(m, "j")
	}
	if r, ok := m.selSetting(); !ok || r.st.Key != "vars" {
		t.Fatalf("selected %+v", r)
	}
	if strings.Contains(skeyBar(m), "⏎") {
		t.Errorf("key bar on vars = %q", skeyBar(m))
	}
	m = spress(m, "enter")
	if m.form != nil || !strings.Contains(m.flash, "vars is edited in the file") {
		t.Errorf("form %v, flash %q", m.form, m.flash)
	}
}

// tab goes Job, Lifecycle, Global for a job of a lifecycle.
func TestSettingsTabOrderOfALifecycleJob(t *testing.T) {
	m := devCueModel(100, 40)
	m.sw = &fakeWriter{
		job:       sampleView(settings.LevelJob, "triage", "triage.yaml", nil, nil, ""),
		global:    sampleView(settings.LevelGlobal, "", "config.yaml", nil, nil, ""),
		lifecycle: sampleLifecycleView("dev-cue", nil, nil, lifecycleTabJobs, nil, ""),
	}
	m = spress(m, "j") // the first job row, under the heading
	m = spress(m, ",")
	if m.set.tab != setJob || m.set.job != "triage" || m.set.lifecycle != "dev-cue" {
		t.Fatalf("tab %v, job %q, lifecycle %q", m.set.tab, m.set.job, m.set.lifecycle)
	}
	var seen []setTab
	for i := 0; i < 3; i++ {
		m = spress(m, "tab")
		seen = append(seen, m.set.tab)
	}
	if seen[0] != setLifecycle || seen[1] != setGlobal || seen[2] != setJob {
		t.Errorf("tab order = %v, want Lifecycle, Global, Job", seen)
	}
}

// A job in no lifecycle has a dim Lifecycle tab, and tab skips it.
func TestSettingsLifecycleTabIsDimWithoutALifecycle(t *testing.T) {
	m, _ := settingsModel(80, 24)
	m = spress(m, ",")
	if tabs := m.settingTabs(); len(tabs) != 2 || tabs[0] != setJob || tabs[1] != setGlobal {
		t.Errorf("tabs = %v", tabs)
	}
	if !strings.Contains(m.settingsTabs(), "Lifecycle") {
		t.Error("the tab line has no Lifecycle tab")
	}
}

// J2: raise the model of a lifecycle. The confirm names the jobs and the job that keeps its own
// value, and takes only y.
func TestSettingsJ2RaiseTheModelOfALifecycle(t *testing.T) {
	view := sampleLifecycleView("dev-cue", map[string]string{"model": "sonnet"}, map[string]bool{"model": true},
		lifecycleTabJobs, map[string][]string{"model": {"build"}}, "")
	m, fw := lifecycleModel(100, 40, view)
	m = spress(m, "enter")
	if m.form == nil || !strings.Contains(m.form.title, "Change model of lifecycle:dev-cue") {
		t.Fatalf("no edit form: %+v", m.form)
	}
	shasText(t, "form", splain(m), "writes dev-cue.lifecycle.yaml (dev-cue install folder)")
	m = stype(m, "opus")
	m = spress(m, "enter")
	if m.form == nil || !m.form.confirm || !m.form.yesOnly {
		t.Fatalf("no y-only confirm: %+v", m.form)
	}
	if len(fw.saves) != 0 {
		t.Fatalf("saved before the confirm: %+v", fw.saves)
	}
	ls := splain(m)
	shasText(t, "confirm", ls, "Raise model for 3 jobs of dev-cue?")
	shasText(t, "confirm", ls, "sonnet → opus · build sets its own and keeps it")
	shasText(t, "confirm", ls, "writes dev-cue.lifecycle.yaml (dev-cue install folder)")
	shasText(t, "confirm", ls, "[y] yes")
	shasText(t, "confirm", ls, "[esc] no")
	m = spress(m, "enter")
	if m.form == nil || len(fw.saves) != 0 {
		t.Fatalf("enter confirmed: form %v, saves %v", m.form, fw.saves)
	}
	m = spress(m, "y")
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("form %v, saves %+v", m.form, fw.saves)
	}
	c := fw.saves[0]
	if c.Level != settings.LevelLifecycle || c.Lifecycle != "dev-cue" || c.Key != "model" || c.Hash != "h1" || c.Value.Scalar.Text() != "opus" {
		t.Errorf("change = %+v", c)
	}
	if want := "model sonnet → opus in dev-cue.lifecycle.yaml for 3 jobs; 1 job sets its own (build)"; !strings.HasPrefix(m.flash, want) {
		t.Errorf("flash = %q, want it to start with %q", m.flash, want)
	}
}

// A lower model, and a row that raises no cost, save at once.
func TestSettingsLifecycleLoweringNeedsNoConfirm(t *testing.T) {
	view := sampleLifecycleView("dev-cue", map[string]string{"model": "opus"}, map[string]bool{"model": true}, lifecycleTabJobs, nil, "")
	m, fw := lifecycleModel(100, 40, view)
	m = spress(m, "enter")
	m = stype(m, "haiku")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("form %v, saves %v", m.form, fw.saves)
	}
	// limit.priority and limit.waiting_ttl are not cost rows.
	for i := 0; i < 10; i++ {
		m = spress(m, "j")
	}
	if r, _ := m.selSetting(); r.st.Key != "limit.priority" {
		t.Fatalf("selected %s", r.st.Key)
	}
	m = spress(m, "enter")
	m = stype(m, "high")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 2 {
		t.Errorf("form %v, saves %v", m.form, fw.saves)
	}
}

// A higher limit asks first, and a lower limit does not.
func TestSettingsLifecycleLimitRaiseConfirms(t *testing.T) {
	view := sampleLifecycleView("dev-cue", map[string]string{"limit.daily_cost": "$5"}, map[string]bool{"limit.daily_cost": true}, lifecycleTabJobs, nil, "")
	m, fw := lifecycleModel(100, 40, view)
	m = spress(m, "j") // limit.daily_cost
	m = spress(m, "enter")
	m = stype(m, "3")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("a lower limit asked: form %v, saves %v", m.form, fw.saves)
	}
	m = spress(m, "enter")
	m = stype(m, "9")
	m = spress(m, "enter")
	if m.form == nil || !m.form.yesOnly || len(fw.saves) != 1 {
		t.Fatalf("a higher limit did not ask: form %v, saves %v", m.form, fw.saves)
	}
	shasText(t, "confirm", splain(m), "Raise limit.daily_cost for 4 jobs of dev-cue?")
	shasText(t, "confirm", splain(m), "$5 → $9")
}

// A lifecycle with no record shows the refusal in the detail block, and no row edits.
func TestSettingsLifecycleWithNoRecord(t *testing.T) {
	why := "dev-cue was installed before cue recorded its folder. Run cue install lifecycle:dev-cue --from <dir> once, then try again."
	view := sampleLifecycleView("dev-cue", nil, nil, lifecycleTabJobs, nil, why)
	m, fw := lifecycleModel(80, 40, view)
	ls := splain(m)
	shasText(t, "detail", ls, "dev-cue was installed before cue recorded its folder.")
	shasText(t, "detail", ls, "lifecycle:dev-cue --from <dir> once, then try again.")
	if got := skeyBar(m); strings.Contains(got, "⏎") {
		t.Errorf("key bar = %q", got)
	}
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 0 || !strings.Contains(m.flash, "installed before cue recorded its folder") {
		t.Errorf("form %v, saves %v, flash %q", m.form, fw.saves, m.flash)
	}
}

// A value that a source computes shows "set in code". ⏎ does nothing there, and e opens the
// source.
func TestSettingsSetInCodeRow(t *testing.T) {
	m, fw := settingsModel(80, 40)
	v := sampleView(settings.LevelJob, "listen-team-review", "listen-team-review.job.ts", map[string]string{"limit.daily_cost": "$5"}, map[string]bool{"limit.daily_cost": true}, "")
	v.Source = "listen-team-review.job.ts"
	v.Path = "/src/listen-team-review.job.ts"
	v.Writes = []string{"listen-team-review.job.ts", "then renders it and writes listen-team-review.yaml"}
	for i := range v.Rows {
		if v.Rows[i].Key == "trigger.every" {
			v.Rows[i].Editable, v.Rows[i].Set, v.Rows[i].Why = false, true, settings.SetInCode
		}
	}
	fw.job = v
	m = spress(m, ",")
	for i := 0; i < 5; i++ { // limit.daily_cost, max_runs, max_cost, timeout, model, trigger.every
		m = spress(m, "j")
	}
	if r, _ := m.selSetting(); r.st.Key != "trigger.every" {
		t.Fatalf("selected %s", r.st.Key)
	}
	ls := splain(m)
	shasText(t, "row", ls, "trigger.every")
	shasText(t, "row", ls, "set in code")
	shasText(t, "detail", ls, "trigger.every is set by code in listen-team-review.job.ts · e opens it")
	got := skeyBar(m)
	if strings.Contains(got, "⏎") || !strings.Contains(got, "[e] open file") {
		t.Errorf("key bar = %q", got)
	}
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 0 || !strings.Contains(m.flash, "is set by code in listen-team-review.job.ts") {
		t.Errorf("form %v, saves %v, flash %q", m.form, fw.saves, m.flash)
	}
	// A row that the source sets as a literal edits, and the detail names the source and the render.
	m = spress(m, "k")
	m = spress(m, "k") // model
	m = spress(m, "k") // limit.timeout
	m = spress(m, "k")
	m = spress(m, "k")
	shasText(t, "writes", splain(m), "writes listen-team-review.job.ts")
	shasText(t, "then", splain(m), "then renders it and writes listen-team-review.yaml")
}

// A save of a rendered job says so in the flash.
func TestSettingsRenderedFlash(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.res = settings.Result{File: "listen-team-review.job.ts", Key: "limit.daily_cost", Old: "$5", New: "$10", Rendered: true}
	m = spress(m, ",")
	m = spress(m, "enter")
	m = stype(m, "10")
	m = spress(m, "enter")
	if want := "limit.daily_cost $5 → $10 in listen-team-review.job.ts · rendered · applies at the next check; running runs keep $5"; m.flash != want {
		t.Errorf("flash = %q, want %q", m.flash, want)
	}
}

// A value that the lifecycle gives shows lifecycle in FROM, and the detail names the file.
func TestSettingsJobRowFromTheLifecycle(t *testing.T) {
	m, fw := settingsModel(100, 40)
	v := sampleView(settings.LevelJob, "listen-team-review", "listen-team-review.yaml", nil, nil, "")
	v.Lifecycle = "dev-cue"
	for i := range v.Rows {
		if v.Rows[i].Key == "limit.timeout" {
			v.Rows[i].From, v.Rows[i].Value = "lifecycle", "30m"
		}
	}
	fw.job = v
	m = spress(m, ",")
	for i := 0; i < 3; i++ {
		m = spress(m, "j")
	}
	ls := splain(m)
	shasText(t, "row", ls, "30m")
	shasText(t, "row", ls, "lifecycle")
	shasText(t, "detail", ls, "the value comes from dev-cue.lifecycle.yaml")
}
