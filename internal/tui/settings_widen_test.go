package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/settings"
)

// ctrlS sends ctrl+s and runs the command that it returns.
func ctrlS(m model) model {
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	return settle(nm.(model), cmd, 0)
}

// toRow moves the cursor down to the row with the key.
func toRow(t *testing.T, m model, key string) model {
	t.Helper()
	for i := 0; i < 40; i++ {
		if r, ok := m.selSetting(); ok && r.st.Key == key {
			return m
		}
		m = spress(m, "j")
	}
	t.Fatalf("no row %s", key)
	return m
}

// widening builds the Widening of a change between two jobs, as the store does.
func widening(expect string, old, new job.Job) *settings.Widening {
	old.Name, new.Name = "listen-team-review", "listen-team-review"
	return &settings.Widening{Items: settings.Widens(&old, &new), Expect: expect}
}

func backspaces(m model, n int) model {
	for i := 0; i < n; i++ {
		m = spress(m, "backspace")
	}
	return m
}

// J3: a permission that asks less opens the widen confirm. A wrong name keeps it open, esc goes
// back to the edit form with the value kept, and the right name saves with that name.
func TestWidenConfirmOfPermission(t *testing.T) {
	m, fw := settingsModel(80, 40)
	fw.checkW = widening("listen-team-review", job.Job{Permission: "ask"}, job.Job{Permission: "auto"})
	fw.res = settings.Result{File: "listen-team-review.yaml", Key: "permission", Old: "ask", New: "auto"}
	m = spress(m, ",")
	m = toRow(t, m, "permission")
	m = spress(m, "enter")
	m = stype(m, "auto")
	m = spress(m, "enter")
	if m.form == nil || !m.form.danger || m.form.confirmText != "listen-team-review" {
		t.Fatalf("no widen confirm: %+v", m.form)
	}
	if len(fw.saves) != 0 {
		t.Fatalf("saved before the name: %+v", fw.saves)
	}
	ls := splain(m)
	shasText(t, "title", ls, "Widen job:listen-team-review?")
	shasText(t, "item", ls, "~ permission: ask → auto")
	shasText(t, "says", ls, "Runs of listen-team-review now ask less: auto.")
	shasText(t, "writes", ls, "writes listen-team-review.yaml")
	shasText(t, "prompt", ls, "type listen-team-review to confirm")
	shasText(t, "keys", ls, "[⏎] confirm")
	shasText(t, "keys", ls, "[esc] back to the edit")
	m = stype(m, "listen")
	m = spress(m, "enter")
	if m.form == nil || m.form.errLine != "the name does not match" || len(fw.saves) != 0 {
		t.Fatalf("a wrong name did not keep the confirm open: form %+v, saves %v", m.form, fw.saves)
	}
	shasText(t, "error", splain(m), "✗ the name does not match")
	m = spress(m, "esc")
	if m.form == nil || !strings.Contains(m.form.title, "Change permission of job:listen-team-review") || m.form.inputs[0].Value() != "auto" {
		t.Fatalf("esc did not go back to the edit form with the edit kept: %+v", m.form)
	}
	m = spress(m, "enter")
	m = stype(m, "listen-team-review")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("form %v, saves %v", m.form, fw.saves)
	}
	c := fw.saves[0]
	if c.Key != "permission" || c.Confirm != "listen-team-review" || c.Value.Scalar.Text() != "auto" {
		t.Errorf("change = %+v", c)
	}
	if want := "permission ask → auto in listen-team-review.yaml · applies at the next run; a running run keeps ask"; m.flash != want {
		t.Errorf("flash = %q, want %q", m.flash, want)
	}
}

// The name is trimmed in the TUI, and the confirm takes no other text.
func TestWidenConfirmTrimsTheName(t *testing.T) {
	m, fw := settingsModel(80, 40)
	fw.checkW = widening("listen-team-review", job.Job{Permission: "ask"}, job.Job{Permission: "auto"})
	m = spress(m, ",")
	m = toRow(t, m, "permission")
	m = spress(m, "enter")
	m = stype(m, "auto")
	m = spress(m, "enter")
	m = stype(m, " listen-team-review ")
	m = spress(m, "enter")
	if len(fw.saves) != 1 || fw.saves[0].Confirm != "listen-team-review" {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// A change that adds nothing saves with no confirm.
func TestWidenNotNeededSavesAtOnce(t *testing.T) {
	m, fw := settingsModel(80, 40)
	m = spress(m, ",")
	m = toRow(t, m, "permission")
	m = spress(m, "enter")
	m = stype(m, "plan")
	m = spress(m, "enter")
	if m.form != nil || len(fw.saves) != 1 || fw.saves[0].Confirm != "" {
		t.Errorf("form %v, saves %+v", m.form, fw.saves)
	}
	if len(fw.checks) == 0 {
		t.Error("the form did not call Check")
	}
}

// A bad permission shows the loader's words under the input.
func TestWidenPermissionBypassIsRefused(t *testing.T) {
	m, fw := settingsModel(80, 40)
	m = spress(m, ",")
	m = toRow(t, m, "permission")
	m = spress(m, "enter")
	m = stype(m, "bypassPermissions")
	m = spress(m, "enter")
	if m.form == nil || m.form.errLine != "permission bypassPermissions is refused" || len(fw.saves) != 0 {
		t.Errorf("form %+v, saves %v", m.form, fw.saves)
	}
}

// The policy form has one group for each list and one input for each entry. A new entry goes in
// the empty input at the end of its group, and that opens another empty input.
func TestWidenPolicyForm(t *testing.T) {
	m, fw := settingsModel(80, 40)
	fw.checkW = widening("listen-team-review",
		job.Job{Policy: job.Policy{Commands: []string{"gh pr view", "gh pr diff"}}},
		job.Job{Policy: job.Policy{Commands: []string{"gh pr view", "gh pr diff", "gh pr comment"}}})
	fw.res = settings.Result{File: "listen-team-review.yaml", Key: "policy", Old: "12 entries", New: "13 entries"}
	m = spress(m, ",")
	m = toRow(t, m, "policy")
	ls := splain(m)
	shasText(t, "detail", ls, "lists: read write commands skills agents mcp repos web hosts env")
	shasText(t, "detail", ls, "egress, spike, system_tls, max_egress: edit in the file")
	m = spress(m, "enter")
	f := m.form
	if f == nil || !f.list || len(f.groupLabels) != 10 || len(f.inputs) != 13 {
		t.Fatalf("policy form = %+v", f)
	}
	for i := 0; i < 4; i++ { // read, write, commands 1, commands 2, the empty one
		m = spress(m, "tab")
	}
	m = stype(m, "gh pr comment")
	if len(m.form.inputs) != 14 || m.form.inputs[5].Value() != "" || m.form.groupOf[5] != 2 {
		t.Fatalf("typing in the last input did not add an empty one: %d inputs", len(m.form.inputs))
	}
	m = ctrlS(m)
	if m.form == nil || !m.form.danger {
		t.Fatalf("no widen confirm: %+v", m.form)
	}
	last := fw.checks[len(fw.checks)-1]
	if got := last.Value.Lists["commands"]; len(last.Value.Lists) != 1 || len(got) != 3 || got[2] != "gh pr comment" {
		t.Errorf("lists = %v", last.Value.Lists)
	}
	ls = splain(m)
	shasText(t, "item", ls, "+ policy.commands: gh pr comment")
	shasText(t, "says", ls, "Runs of listen-team-review can now run gh pr comment with no prompt.")
	// esc goes back to the list form with the edits.
	m = spress(m, "esc")
	if m.form == nil || !m.form.list || m.form.inputs[4].Value() != "gh pr comment" {
		t.Fatalf("esc did not return to the list form: %+v", m.form)
	}
	// The right name saves.
	m = ctrlS(m)
	m = stype(m, "listen-team-review")
	m = spress(m, "enter")
	if len(fw.saves) != 1 || fw.saves[0].Confirm != "listen-team-review" || fw.saves[0].Key != "policy" {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// The words of a failed check show under the entries, and the form stays open with them.
func TestWidenPolicyFailureShowsUnderTheForm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.checkErr = errors.New(`listen-team-review.yaml: policy.commands "gh" is a wildcard verb; list each verb, such as "gh pr view"`)
	m = spress(m, ",")
	m = toRow(t, m, "policy")
	m = spress(m, "enter")
	for i := 0; i < 4; i++ {
		m = spress(m, "tab")
	}
	m = stype(m, "gh")
	m = ctrlS(m)
	if m.form == nil || m.form.errLine != `policy.commands "gh" is a wildcard verb; list each verb, such as "gh pr view"` {
		t.Fatalf("form = %+v", m.form)
	}
	if m.form.inputs[4].Value() != "gh" || len(fw.saves) != 0 {
		t.Errorf("entry %q, saves %v", m.form.inputs[4].Value(), fw.saves)
	}
	shasText(t, "error", splain(m), `✗ policy.commands "gh" is a wildcard verb;`)
}

// A removal needs no confirm. An empty entry is dropped.
func TestWidenRemovalSavesWithNoConfirm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "policy")
	m = spress(m, "enter")
	for i := 0; i < 3; i++ { // read, write, commands 1, commands 2: gh pr diff
		m = spress(m, "tab")
	}
	m = backspaces(m, len("gh pr diff"))
	m = ctrlS(m)
	if m.form != nil || len(fw.saves) != 1 {
		t.Fatalf("form %v, saves %v", m.form, fw.saves)
	}
	c := fw.saves[0]
	got := c.Value.Lists["commands"]
	if len(c.Value.Lists) != 1 || len(got) != 1 || got[0] != "gh pr view" || c.Confirm != "" {
		t.Errorf("change = %+v", c)
	}
}

// A form with no change does not save.
func TestWidenFormWithNoChange(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "gate.env")
	m = spress(m, "enter")
	m = ctrlS(m)
	if m.form == nil || m.form.errLine != "nothing changed" || len(fw.saves) != 0 {
		t.Errorf("form %+v, saves %v", m.form, fw.saves)
	}
}

// The gate.env form adds an entry and drops one.
func TestWidenGateEnvForm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "gate.env")
	m = spress(m, "enter")
	if m.form == nil || len(m.form.inputs) != 2 || m.form.inputs[0].Value() != "GH_TOKEN" {
		t.Fatalf("form = %+v", m.form)
	}
	m = backspaces(m, len("GH_TOKEN"))
	m = spress(m, "tab")
	m = stype(m, "OTHER")
	if len(m.form.inputs) != 3 {
		t.Fatalf("%d inputs", len(m.form.inputs))
	}
	m = ctrlS(m)
	if len(fw.saves) != 1 {
		t.Fatalf("saves = %v, form %+v", fw.saves, m.form)
	}
	if l := fw.saves[0].Value.List; len(l) != 1 || l[0] != "OTHER" {
		t.Errorf("list = %v", l)
	}
}

// The window shows at most 8 inputs and scrolls to keep the focus in view.
func TestWidenListFormScrolls(t *testing.T) {
	m, _ := settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "policy")
	m = spress(m, "enter")
	for i := 0; i < 12; i++ {
		m = spress(m, "tab")
	}
	if m.form.focus != 12 || m.form.top != 5 {
		t.Fatalf("focus %d, top %d", m.form.focus, m.form.top)
	}
	n := 0
	for _, l := range splain(m) {
		if strings.Contains(l, "› ") {
			n++
		}
	}
	if n != maxListInputs {
		t.Errorf("the overlay shows %d inputs, want %d", n, maxListInputs)
	}
	shasText(t, "label", splain(m), "env")
}

// The servers form has one line for each server: name command arg…
func TestWidenServersForm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "mcp_servers")
	m = spress(m, "enter")
	if m.form == nil || m.form.inputs[0].Value() != "board node mcp.js" {
		t.Fatalf("form = %+v", m.form)
	}
	m = spress(m, "tab")
	m = stype(m, "other npx -y pkg")
	m = ctrlS(m)
	if len(fw.saves) != 1 {
		t.Fatalf("saves = %v, form %+v", fw.saves, m.form)
	}
	s := fw.saves[0].Value.Servers
	if len(s) != 2 || s[1].Name != "other" || s[1].Command != "npx" || len(s[1].Args) != 2 || s[1].Args[0] != "-y" {
		t.Errorf("servers = %+v", s)
	}
	// A line with no command is refused under the form.
	m, fw = settingsModel(80, 24)
	m = spress(m, ",")
	m = toRow(t, m, "mcp_servers")
	m = spress(m, "enter")
	m = spress(m, "tab")
	m = stype(m, "lonely")
	m = ctrlS(m)
	if m.form == nil || !strings.Contains(m.form.errLine, "needs command") || len(fw.saves) != 0 {
		t.Errorf("form %+v, saves %v", m.form, fw.saves)
	}
}

// A cwd that is not a folder is refused under the input. A real folder asks for the name.
func TestWidenCwdForm(t *testing.T) {
	m, fw := settingsModel(80, 24)
	dir := t.TempDir()
	fw.checkW = widening("listen-team-review", job.Job{Cwd: "/old"}, job.Job{Cwd: dir})
	m = spress(m, ",")
	m = toRow(t, m, "cwd")
	m = spress(m, "enter")
	m = stype(m, "relative/dir")
	m = spress(m, "enter")
	if m.form == nil || m.form.errLine != "type a folder that starts with / or ~/" {
		t.Fatalf("form = %+v", m.form)
	}
	m = backspaces(m, len("relative/dir"))
	m = stype(m, dir)
	m = spress(m, "enter")
	if m.form == nil || !m.form.danger {
		t.Fatalf("no widen confirm: %+v", m.form)
	}
	if !strings.Contains(m.form.title, "A run loads the Claude Code project settings of its folder, and their hooks run outside the guard.") {
		t.Errorf("title = %q", m.form.title)
	}
}

// The Lifecycle tab confirm names the jobs that change and asks for the lifecycle name.
func TestWidenLifecycleConfirm(t *testing.T) {
	view := sampleLifecycleView("dev-cue", nil, nil, lifecycleTabJobs, nil, "")
	m, fw := lifecycleModel(100, 40, view)
	dir := t.TempDir()
	w := widening("dev-cue", job.Job{}, job.Job{Cwd: dir})
	w.Jobs = []string{"triage", "build"}
	fw.checkW = w
	m = toRow(t, m, "cwd")
	m = spress(m, "enter")
	m = stype(m, dir)
	m = spress(m, "enter")
	if m.form == nil || !m.form.danger || m.form.confirmText != "dev-cue" {
		t.Fatalf("no widen confirm: %+v", m.form)
	}
	ls := splain(m)
	shasText(t, "title", ls, "Widen lifecycle:dev-cue?")
	shasText(t, "jobs", ls, "2 jobs change: triage, build")
	shasText(t, "prompt", ls, "type dev-cue to confirm")
	m = stype(m, "triage")
	m = spress(m, "enter")
	if m.form == nil || len(fw.saves) != 0 {
		t.Fatalf("the name of a job confirmed it: %+v", fw.saves)
	}
	m = backspaces(m, len("triage"))
	m = stype(m, "dev-cue")
	m = spress(m, "enter")
	if len(fw.saves) != 1 || fw.saves[0].Confirm != "dev-cue" || fw.saves[0].Lifecycle != "dev-cue" {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// z puts back the last change through the same path. The key bar shows z only after a change, and
// a second z does nothing.
func TestUndoPutsTheLastChangeBack(t *testing.T) {
	m, fw := settingsModel(80, 24)
	row, _ := settings.Lookup(settings.LevelJob, "limit.daily_cost")
	old, _ := settings.Parse(row, "5")
	fw.res.Undo = &settings.Change{Level: settings.LevelJob, Job: "listen-team-review", Key: "limit.daily_cost", Value: old, Hash: "h2"}
	m = spress(m, ",")
	if strings.Contains(skeyBar(m), "undo") {
		t.Errorf("key bar before a change = %q", skeyBar(m))
	}
	m = spress(m, "z")
	if m.flash != "nothing to undo" {
		t.Errorf("flash = %q", m.flash)
	}
	m = spress(m, "enter")
	m = stype(m, "10")
	m = spress(m, "enter")
	if !strings.Contains(skeyBar(m), "[z] undo") {
		t.Fatalf("key bar after a change = %q", skeyBar(m))
	}
	fw.res.Undo = nil
	m = spress(m, "z")
	if len(fw.saves) != 2 {
		t.Fatalf("saves = %+v", fw.saves)
	}
	u := fw.saves[1]
	if u.Key != "limit.daily_cost" || u.Value.Scalar.Text() != "5" || u.Hash != "h2" {
		t.Errorf("undo change = %+v", u)
	}
	if !strings.HasPrefix(m.flash, "undid: limit.daily_cost ") {
		t.Errorf("flash = %q", m.flash)
	}
	if strings.Contains(skeyBar(m), "undo") {
		t.Errorf("key bar after an undo = %q", skeyBar(m))
	}
	m = spress(m, "z")
	if len(fw.saves) != 2 || m.flash != "nothing to undo" {
		t.Errorf("a second z saved %d times, flash %q", len(fw.saves), m.flash)
	}
}

// An undo that puts back an entry that widens a run asks for the name again.
func TestUndoThatWidensAsksAgain(t *testing.T) {
	m, fw := settingsModel(80, 24)
	fw.res = settings.Result{File: "listen-team-review.yaml", Key: "policy", Old: "12 entries", New: "11 entries",
		Undo: &settings.Change{Level: settings.LevelJob, Job: "listen-team-review", Key: "policy",
			Value: settings.Value{Lists: map[string][]string{"commands": {"gh pr view", "gh pr diff"}}}}}
	m = spress(m, ",")
	m = toRow(t, m, "policy")
	m = spress(m, "enter")
	for i := 0; i < 3; i++ { // commands 2: gh pr diff
		m = spress(m, "tab")
	}
	m = backspaces(m, len("gh pr diff"))
	m = ctrlS(m)
	if m.form != nil || len(fw.saves) != 1 || m.undo == nil {
		t.Fatalf("form %v, saves %v, undo %v", m.form, fw.saves, m.undo)
	}
	fw.checkW = widening("listen-team-review",
		job.Job{Policy: job.Policy{Commands: []string{"gh pr view"}}},
		job.Job{Policy: job.Policy{Commands: []string{"gh pr view", "gh pr diff"}}})
	m = spress(m, "z")
	if m.form == nil || !m.form.danger || len(fw.saves) != 1 {
		t.Fatalf("the undo did not ask: form %+v, saves %v", m.form, fw.saves)
	}
	if m.form.back != nil {
		t.Error("the confirm of an undo has no edit form to go back to")
	}
	shasText(t, "item", splain(m), "+ policy.commands: gh pr diff")
	m = stype(m, "listen-team-review")
	m = spress(m, "enter")
	if len(fw.saves) != 2 || fw.saves[1].Confirm != "listen-team-review" {
		t.Errorf("saves = %+v", fw.saves)
	}
}

// The edit form names a budget hold, and the flash says what happened to it.
func TestBudgetHoldInTheFormAndFlash(t *testing.T) {
	m, _ := settingsModel(100, 40)
	m.data.jobs[0].State.Holds["budget"] = "daily_cost $5.00 reached"
	m = spress(m, ",")
	m = spress(m, "enter")
	ls := splain(m)
	shasText(t, "hold", ls, "listen-team-review has a budget hold")
	shasText(t, "hold", ls, "the save clears it")
	m = spress(m, "esc")

	c := settings.Change{Level: settings.LevelJob, Job: "listen-team-review", Key: "limit.daily_cost"}
	res := settings.Result{File: "listen-team-review.yaml", Key: "limit.daily_cost", Old: "$5", New: "$10"}
	nm, _ := m.settingSaved(settingSavedMsg{c: c, res: res, release: &daemon.BudgetRelease{Released: true}})
	if got := nm.(model).flash; !strings.HasSuffix(got, "· cleared the budget hold") {
		t.Errorf("flash = %q", got)
	}
	nm, _ = m.settingSaved(settingSavedMsg{c: c, res: res, release: &daemon.BudgetRelease{Limit: 10, Spent: 10.5}})
	if got := nm.(model).flash; !strings.HasSuffix(got, "· the budget hold stays: $10.50 is spent and the limit is $10") {
		t.Errorf("flash = %q", got)
	}
	nm, _ = m.settingSaved(settingSavedMsg{c: c, res: res})
	if got := nm.(model).flash; strings.Contains(got, "budget hold") {
		t.Errorf("a save with no call names the hold: %q", got)
	}
}

// With no hold, the form says nothing about one.
func TestNoBudgetHoldLineWithoutAHold(t *testing.T) {
	m, _ := settingsModel(100, 40)
	m = spress(m, ",")
	m = spress(m, "enter")
	for _, l := range splain(m) {
		if strings.Contains(l, "budget hold") {
			t.Errorf("line = %q", l)
		}
	}
}

// The forms fit in 80x24 and 100x30.
func TestWidenFormsFitTheScreen(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		m, fw := settingsModel(size[0], size[1])
		fw.checkW = widening("listen-team-review",
			job.Job{Policy: job.Policy{Commands: []string{"gh pr view"}}},
			job.Job{Policy: job.Policy{Commands: []string{"gh pr view", "gh pr diff"}}})
		m = spress(m, ",")
		m = toRow(t, m, "policy")
		m = spress(m, "enter")
		for i := 0; i < 4; i++ {
			m = spress(m, "tab")
		}
		m = stype(m, "gh pr comment")
		check := func(name string) {
			ls := splain(m)
			if len(ls) > size[1] {
				t.Errorf("%dx%d %s: %d lines", size[0], size[1], name, len(ls))
			}
			for _, l := range ls {
				if w := lipgloss.Width(l); w > size[0] {
					t.Errorf("%dx%d %s: a line is %d columns wide: %q", size[0], size[1], name, w, l)
				}
			}
		}
		check("policy form")
		m = ctrlS(m)
		check("widen confirm")
	}
}
