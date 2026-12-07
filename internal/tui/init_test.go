package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/initaudit"
)

// initFindings are the findings of a setplanner-like repository: three units, the repo
// row, and five suggestions.
func initFindings() *initaudit.Findings {
	ev := []initaudit.Evidence{{Path: "docs/design/locks.md", Line: 1, Quote: "Built 2026-10-23"}}
	step := func(unit, s, state string) initaudit.Record {
		return initaudit.Record{Kind: "step", Unit: unit, Step: s, State: state, Evidence: ev}
	}
	sug := func(recipe, unit string, params map[string]string) initaudit.Record {
		rc := initaudit.Recipes[recipe]
		return initaudit.Record{Kind: "suggestion", Recipe: recipe, Unit: unit, Handoff: &initaudit.Handoff{From: rc.From, To: rc.To}, Params: params, Evidence: ev}
	}
	recs := []initaudit.Record{{Kind: "unit", Unit: "app"}, {Kind: "unit", Unit: "sync"}, {Kind: "unit", Unit: "audio"}}
	for i, st := range []string{"automated", "assisted", "automated", "manual", "partial", "missing", "unseen", "unseen"} {
		recs = append(recs, step("app", initaudit.Steps[i], st))
	}
	recs = append(recs, step("sync", "idea", "automated"), step("sync", "spec", "assisted"), step("sync", "deploy", "manual"),
		step("audio", "check", "manual"), step("repo", "spec", "assisted"), step("repo", "release", "missing"))
	recs = append(recs,
		sug("spec-gap", "app", map[string]string{"specs": "docs/design/*.md", "code": "src/**", "branch": "main"}),
		sug("migration-pending", "sync", map[string]string{"migrations": "sync/migrations/*.sql", "apply": "sync/deploy.sh", "branch": "main"}),
		sug("test-gap", "audio", map[string]string{"code": "audio/**", "tests": "audio/**/*.test.ts", "branch": "main"}),
		sug("release-brief", "sync", map[string]string{"paths": "sync/**", "deploy": "sync/deploy.sh", "branch": "main"}),
		sug("test-gap", "app", map[string]string{"code": "src/**", "tests": "src/**/*.test.ts", "branch": "main"}),
	)
	return &initaudit.Findings{Records: recs, Rejected: []initaudit.Rejected{{Line: 31, Reason: `docs "docs/**" matches no file`}}}
}

func initModel(w, h int, phase initPhase) model {
	m := newModel(nil, nil)
	m.w, m.h = w, h
	ws := &initaudit.Workspace{Slug: "setplanner", Repo: "/Users/x/setplanner",
		Snap: &initaudit.Snapshot{Head: "9af4c6012345678", Branch: "main", Files: make([]string, 301),
			Removed: []initaudit.Removed{{Path: ".dev.vars", Reason: "a secret file"}, {Path: "fixtures/key.pem", Reason: "a secret file"}}},
		Inv:   &initaudit.Inventory{Commits30d: 41, Merges30d: 9},
		Facts: &initaudit.Facts{Origin: &initaudit.Origin{Host: "github.com", Repo: "vfn/setplanner"}, Branch: "main", Tracker: "unseen"},
	}
	ch := initaudit.Choices{}
	ch.Decline("release-brief:sync", initaudit.Recipes["release-brief"])
	ch.Decline("test-gap:app", initaudit.Recipes["test-gap"])
	m.ini = &initState{w: ws, phase: phase, run: "r1", started: time.Now().Add(-130 * time.Second), cost: 0.41,
		choices: ch, board: initaudit.NewBoard(initFindings(), ch, ws.Facts), read: map[string]string{}}
	if phase != initConfirm {
		m.ini.status = "running"
	}
	m = m.open(scInit)
	return m
}

// lines returns the screen without colour, and fails a line wider than the screen.
func screenLines(t *testing.T, m model) []string {
	t.Helper()
	out := strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n")
	for i, l := range out {
		if lipgloss.Width(l) > m.w {
			t.Errorf("%dx%d line %d is %d columns: %q", m.w, m.h, i, lipgloss.Width(l), l)
		}
	}
	if len(out) > m.h {
		t.Errorf("%dx%d has %d lines", m.w, m.h, len(out))
	}
	if os.Getenv("SHOW") != "" {
		t.Logf("\n%s", strings.Join(out, "\n"))
	}
	return out
}

func has(t *testing.T, name string, lines []string, want ...string) {
	t.Helper()
	s := strings.Join(lines, "\n")
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("%s: no %q in\n%s", name, w, s)
		}
	}
}

func TestInitScreens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		w, h := size[0], size[1]

		m := initModel(w, h, initConfirm)
		has(t, "confirm", screenLines(t, m), "Audit setplanner @ 9af4c60 (main)?", "41 commits and 9 merges", "Snapshot: 301 of 303 tracked files. Removed:",
			".dev.vars (a secret file)", "GitHub vfn/setplanner · not asked · tracker unseen · main · 0 workflows", "no network", "at most 1.50 USD",
			"cue asks GitHub once about vfn/setplanner", "[⏎] start the audit", "esc cancel")

		m = initModel(w, h, initRunning)
		ls := screenLines(t, m)
		has(t, "running", ls, "Init setplanner @ 9af4c60", "audit 2m · 0.41/1.50 USD", "unit", "operate", "sug",
			"● automated", "– not on row", "2 declined, hidden (/ declined shows them)", "rejected by cue: 1",
			"spec-gap:app", "spec → code", "migration-pending:sync", "fills spec",
			"[⏎] review", "[d] decline", "[x] cancel audit")
		if h >= 30 {
			has(t, "running, tall", ls, "read only · new", `evidence docs/design/locks.md:1 "Built 2026-10-23"`, "no network · no secrets")
		}
		for _, l := range ls {
			if strings.Contains(l, "release-brief:sync") {
				t.Errorf("a declined row shows without the filter: %q", l)
			}
			if strings.HasPrefix(l, " › app") && !strings.Contains(l, "●") {
				t.Errorf("the app row lacks its glyphs: %q", l)
			}
			if strings.HasPrefix(l, "   repo") && !strings.Contains(l, "–") {
				t.Errorf("the repo row does not mark the steps it never carries: %q", l)
			}
		}
		if !strings.Contains(strings.Join(ls, "\n"), " › app") {
			t.Errorf("%dx%d: the unit of the selected suggestion has no ›", w, h)
		}

		m.ini.phase, m.ini.status, m.ini.cost = initDone, "done", 1.12
		has(t, "done", screenLines(t, m), "● done · 1.12 USD · 5 suggestions", "I new audit")

		m.filter = "declined"
		has(t, "declined", screenLines(t, m), "filter: declined", "release-brief:sync", "[z] restore", "You declined it on")

		m = initModel(w, h, initStopped)
		m.ini.status, m.ini.ended = "canceled", m.ini.started.Add(130*time.Second)
		has(t, "stopped", screenLines(t, m), "canceled at 2m", "The audit stopped. Blank cells were not read", "I new audit")

		m = initModel(w, h, initDone)
		m.ini.review, m.ini.lines = "spec-gap:app", []string{"spec-gap:app   job:setplanner-app-spec-gap", "  does      Lists what"}
		m.ini.read["spec-gap:app"] = "sum"
		has(t, "review", screenLines(t, m), "Review spec-gap:app", "nothing is written until you press w", "job:setplanner-app-spec-gap", "[w] write", "esc list")
	}
}

func TestInitLegendFitsTheScreen(t *testing.T) {
	for _, w := range []int{60, 80, 100, 140} {
		l := ansiRe.ReplaceAllString(initLegend(w), "")
		if lipgloss.Width(l) > w {
			t.Errorf("%d: %q", w, l)
		}
		if w >= 80 && !strings.Contains(l, "· unseen") {
			t.Errorf("%d: the legend lost unseen: %q", w, l)
		}
	}
	if !strings.Contains(initLegend(100), "blank: not read") {
		t.Error("at 100 columns the legend explains blank cells")
	}
}

func press(m model, k string) (model, tea.Cmd) {
	nm, cmd := m.Update(keyMsg(k))
	return nm.(model), cmd
}

func TestInitKeys(t *testing.T) {
	m := initModel(100, 30, initRunning)

	// w writes only a draft that you read.
	m, _ = press(m, "w")
	if !strings.Contains(m.flash, "press ⏎ to read the draft first") {
		t.Errorf("w before a review: %q", m.flash)
	}
	if _, cmd := press(m, "enter"); cmd == nil {
		t.Error("⏎ makes the draft")
	}
	m, _ = press(m, "z")
	if !strings.Contains(m.flash, "z restores a declined suggestion") {
		t.Errorf("z on a new row: %q", m.flash)
	}
	if _, cmd := press(m, "d"); cmd == nil {
		t.Error("d declines a new row")
	}
	m, _ = press(m, "D")
	if m.form != nil || !strings.Contains(m.flash, "D deletes the job of a written suggestion") {
		t.Errorf("D on a new row: %q", m.flash)
	}

	// j moves through the suggestions, and › follows the unit.
	m, _ = press(m, "j")
	if r, _ := m.initSel(); r.Key != "migration-pending:sync" {
		t.Errorf("j selects %s", r.Key)
	}

	// x asks before it cancels the audit; without a daemon it says why it does nothing.
	m, _ = press(m, "x")
	if m.form != nil {
		t.Error("x without a daemon")
	}
	m.c = &client.Client{}
	m, _ = press(m, "x")
	if m.form == nil || !strings.Contains(m.form.title, "Cancel the audit, run:r1?") {
		t.Fatalf("x: %+v", m.form)
	}
	m, _ = press(m, "esc")

	// D on a written row asks for the job's name.
	m.ini.board.Rows[0].State = "written"
	m.cursor[scInit] = 0
	m, _ = press(m, "D")
	if m.form == nil || m.form.confirmText != "setplanner-app-spec-gap" || !m.form.danger {
		t.Fatalf("D on a written row: %+v", m.form)
	}
	m, _ = press(m, "esc")

	// In a review, esc goes back to the row that you reviewed.
	m.cursor[scInit] = 1
	m.ini.review, m.ini.lines = "migration-pending:sync", []string{"a", "b"}
	m, _ = press(m, "esc")
	if m.ini.review != "" || m.cur() != 1 || m.screen != scInit {
		t.Errorf("esc in a review: review %q, cursor %d, screen %d", m.ini.review, m.cur(), m.screen)
	}

	// esc leaves the screen; the audit keeps running, and I comes back to it.
	m, _ = press(m, "esc")
	if m.screen == scInit || m.ini == nil {
		t.Fatalf("esc: screen %d", m.screen)
	}
	m, _ = press(m, "I")
	if m.screen != scInit || m.form != nil {
		t.Errorf("I during an audit returns to it: screen %d", m.screen)
	}

	// esc on the confirmation drops the audit that never started.
	m = initModel(100, 30, initConfirm)
	m, _ = press(m, "esc")
	if m.ini != nil || m.screen == scInit {
		t.Errorf("esc on the confirmation: screen %d", m.screen)
	}

	// I with no audit asks for the folder.
	m, _ = press(m, "I")
	if m.form == nil || m.form.labels[0] != "folder" {
		t.Errorf("I: %+v", m.form)
	}
}

func TestInitDataEndsTheAudit(t *testing.T) {
	m := initModel(100, 30, initRunning)
	for status, want := range map[string]initPhase{"running": initRunning, "done": initDone, "canceled": initStopped, "failed": initStopped} {
		m.ini.phase = initRunning
		nm, _ := m.Update(initDataMsg{status: status, board: m.ini.board})
		if got := nm.(model).ini.phase; got != want {
			t.Errorf("%s: phase %d, want %d", status, got, want)
		}
	}
}

// TestInitFlow takes a snapshot of a fixture repository, reads canned findings, reviews a
// suggestion, writes its job, declines one, and restores it. It needs no daemon.
func TestInitFlow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CUE_SHARE", filepath.Join(tmp, "share"))
	t.Setenv("CUE_CONFIG", filepath.Join(tmp, "config"))
	t.Setenv("CUE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("CUE_INIT_PROTECT", filepath.Join(tmp, "protected"))
	repo := filepath.Join(tmp, "app")
	for p, s := range map[string]string{
		"README.md": "# App\n", "docs/spec.md": "The app does a thing.\n", "src/a.ts": "export const a = 1;\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755)
		os.WriteFile(filepath.Join(repo, p), []byte(s), 0o644)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", "-A")
	git("commit", "-q", "-m", "first")
	canned := filepath.Join(tmp, "findings.ndjson")
	os.WriteFile(canned, []byte(strings.Join([]string{
		`{"kind":"unit","unit":"app","evidence":[{"path":"README.md","line":1,"quote":"# App"}]}`,
		`{"kind":"step","unit":"app","step":"spec","state":"manual","evidence":[{"path":"docs/spec.md","line":1,"quote":"does a thing"}]}`,
		`{"kind":"suggestion","recipe":"spec-gap","unit":"app","handoff":{"from":"spec","to":"code"},"params":{"specs":"docs/*.md","code":"src/**","branch":"main"},"evidence":[{"path":"docs/spec.md","line":1,"quote":"does a thing"}]}`,
		`{"kind":"suggestion","recipe":"test-gap","unit":"app","handoff":{"from":"check","to":"merge"},"params":{"code":"src/**","tests":"src/**","branch":"main"},"evidence":[{"path":"src/a.ts","line":1,"quote":"export"}]}`,
	}, "\n")+"\n"), 0o644)
	t.Setenv("CUE_INIT_FINDINGS", canned)

	m := newModel(nil, nil)
	m.w, m.h = 100, 30
	m = settle(m, initPrepare(repo), 0)
	if m.screen != scInit || m.ini == nil || m.ini.phase != initConfirm {
		t.Fatalf("after the snapshot: screen %d, flash %q", m.screen, m.flash)
	}
	m, cmd := press(m, "enter")
	m = settle(m, cmd, 0)
	if m.ini.phase != initDone || len(m.ini.board.Rows) != 1 {
		t.Fatalf("after the start: phase %d, rows %+v, rejected %+v, flash %q", m.ini.phase, m.ini.board.Rows, m.ini.board.Rejected, m.flash)
	}
	if r := m.ini.board.Rejected; len(r) != 1 || !strings.Contains(r[0].Reason, "recorded no check step") {
		t.Errorf("rejected %+v", r)
	}

	m, cmd = press(m, "enter")
	m = settle(m, cmd, 0)
	if m.ini.review != "spec-gap:app" || m.ini.read["spec-gap:app"] == "" {
		t.Fatalf("review: %q, flash %q", m.ini.review, m.flash)
	}
	has(t, "review", screenLines(t, m), "Review spec-gap:app", "job:app-app-spec-gap", "refuses   wrangler deploy", "[w] write")
	for range 40 {
		m, _ = press(m, "j")
	}
	ls := screenLines(t, m)
	has(t, "review, scrolled", ls, "max_cost: 0.5", "timeout: 15m")
	if strings.TrimSpace(ls[len(ls)-4]) == "" {
		t.Error("the scrolled review ends with a blank line above the tooltip")
	}

	m, cmd = press(m, "w")
	m = settle(m, cmd, 0)
	job := filepath.Join(tmp, "config", "jobs", "app-app-spec-gap.yaml")
	if _, err := os.Stat(job); err != nil {
		t.Fatalf("w wrote no job: %v; flash %q", err, m.flash)
	}
	if !strings.Contains(m.flash, "wrote job:app-app-spec-gap (paused)") {
		t.Errorf("flash %q", m.flash)
	}
	if r := m.ini.board.Rows[0]; r.State != "written" {
		t.Errorf("after w: %s", r.State)
	}

	// Decline and restore change only the decision.
	ch, _ := initaudit.LoadChoices(initaudit.RepoDir(filepath.Join(tmp, "share"), "app"))
	ch.Restore("spec-gap:app")
	delete(ch, "spec-gap:app")
	ch.Save(initaudit.RepoDir(filepath.Join(tmp, "share"), "app"))
	m = settle(m, m.initLoad(), 0)
	m, cmd = press(m, "d")
	m = settle(m, cmd, 0)
	if r := m.ini.board.Rows[0]; r.State != "declined" {
		t.Fatalf("after d: %s, flash %q", r.State, m.flash)
	}
	m.filter = "declined"
	m, cmd = press(m, "z")
	m = settle(m, cmd, 0)
	if r := m.ini.board.Rows[0]; r.State != "new" {
		t.Errorf("after z: %s, flash %q", r.State, m.flash)
	}
	if _, err := os.Stat(job); err != nil {
		t.Error("decline or restore removed the job file")
	}
}

// TestInitTrackerQuestion shows the tracker question while it is open: a row first in the
// list that ⏎ answers with a form, and the rows that wait out of the list.
func TestInitTrackerQuestion(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		m := initModel(size[0], size[1], initDone)
		fs := initFindings()
		ev := []initaudit.Evidence{{Path: ".cue/facts.json", Line: 2, Quote: "github.com"}}
		fs.Records = append(fs.Records,
			initaudit.Record{Kind: "suggestion", Recipe: "issue-intake", Unit: "repo", Handoff: &initaudit.Handoff{From: "idea", To: "spec"}, Evidence: ev},
			initaudit.Record{Kind: "suggestion", Recipe: "pr-link", Unit: "repo", Handoff: &initaudit.Handoff{From: "code", To: "merge"}, Params: map[string]string{"branch": "main"}, Evidence: ev})
		m.ini.board = initaudit.NewBoard(fs, m.ini.choices, m.ini.w.Facts)
		m.ini.asked = "gh api: exit status 4"
		ls := screenLines(t, m)
		has(t, "question", ls, "Which tracker?", "github or none", "asks you", "2 recipes wait for the answer", "[⏎] answer", " › repo")
		if size[1] >= 30 {
			has(t, "question, tall", ls, "cue could not ask GitHub: gh api: exit status 4.", "issue-intake:repo and pr-link:repo read vfn/setplanner")
		}
		for _, l := range ls {
			if strings.Contains(l, "pr-link:repo") && !strings.Contains(l, "read vfn") {
				t.Errorf("a row that waits shows in the list: %q", l)
			}
		}

		// w and d keep their meaning: they do not answer the question.
		nm, _ := press(m, "w")
		if !strings.Contains(nm.flash, "⏎ answers the tracker question") {
			t.Errorf("w on the question: %q", nm.flash)
		}
		nm, _ = press(m, "enter")
		if nm.form == nil || nm.form.labels[0] != "github or none" || nm.form.inputs[0].Value() != "github" {
			t.Fatalf("⏎ on the question: %+v", nm.form)
		}

		// After none, the tracker rows are untracked, and z asks again.
		m.ini.choices.AnswerTracker("none")
		m.ini.board = initaudit.NewBoard(fs, m.ini.choices, m.ini.w.Facts)
		has(t, "none", screenLines(t, m), "2 untracked (/ untracked)")
		m.filter = "untracked"
		has(t, "untracked", screenLines(t, m), "issue-intake:repo", "[z] ask again")
		if _, cmd := press(m, "z"); cmd == nil {
			t.Error("z on an untracked row asks again")
		}

		// After github, they are new suggestions that read GitHub.
		m.filter = ""
		m.ini.choices.AnswerTracker("github")
		m.ini.board = initaudit.NewBoard(fs, m.ini.choices, m.ini.w.Facts)
		m.cursor[scInit] = 3
		ls = screenLines(t, m)
		has(t, "github", ls, "issue-intake:repo", "[⏎] review")
		if size[1] >= 30 {
			has(t, "github, tall", ls, "pr-link:repo", "reads GitHub", "the gate reads GitHub with GH_READ")
		}
	}
}
