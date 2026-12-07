package tui

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files of the Jobs tab")

func newState() store.JobState {
	return store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}}
}

// lcJob is a healthy job of the dev-cue lifecycle.
func lcJob(name string, stage int, edit func(*jobView)) jobView {
	j := jobView{Name: name, Loaded: true, Trigger: "every 30m + webhook", Gate: "kit", Mode: "auto",
		State: newState(), Counts: map[string]int{}, Lifecycle: "dev-cue", Stage: stage}
	if edit != nil {
		edit(&j)
	}
	return j
}

var devCueJobs = []string{"triage", "council-prd", "council-ux", "council-engineering", "spec-draft", "build"}

func devCueView() daemon.LifecycleView {
	return daemon.LifecycleView{Name: "dev-cue", File: "/c/jobs/dev-cue.lifecycle.yaml", Jobs: devCueJobs,
		Stages: []daemon.StageView{
			{Job: "triage", Stage: 1, Approve: "merge", Then: []string{"council-prd", "council-ux", "council-engineering"}},
			{Job: "council-prd", Stage: 2, Approve: "merge", Then: []string{"spec-draft"}},
			{Job: "council-ux", Stage: 3, Approve: "merge", Then: []string{"spec-draft"}},
			{Job: "council-engineering", Stage: 4, Approve: "merge", Then: []string{"spec-draft"}},
			{Job: "spec-draft", Stage: 5, Approve: "merge", Then: []string{"build"}},
			{Job: "build", Stage: 6, Approve: "review"},
		}}
}

// devCueModel is the sample of the UX document: screen 2.
func devCueModel(w, h int) model {
	m := newModel(nil, nil)
	m.w, m.h = w, h
	jobs := []jobView{
		{Name: "backup", Loaded: true, Trigger: "every 1h", State: newState(), Counts: map[string]int{}},
		lcJob("build", 6, func(j *jobView) { j.State.Holds["budget"] = "spent $5.02 of $5"; j.CostToday = 5.02 }),
		lcJob("council-engineering", 4, nil),
		lcJob("council-prd", 2, func(j *jobView) { j.Running = []string{"rjqk5"}; j.CostToday = 0.61 }),
		lcJob("council-ux", 3, func(j *jobView) { j.Counts[store.Waiting] = 1; j.CostToday = 0.30 }),
		lcJob("spec-draft", 5, func(j *jobView) { j.State.Paused = true }),
		lcJob("triage", 1, func(j *jobView) { j.Queued = 2; j.CostToday = 0.12 }),
	}
	m.data = dataMsg{status: map[string]any{"runs": 1.0, "max_runs": 4.0}, jobs: jobs, lifecycles: []daemon.LifecycleView{devCueView()}}
	return m
}

func rowNames(rows []jobRow) []string {
	var out []string
	for _, r := range rows {
		if r.head != nil {
			out = append(out, "H:"+r.head.Name)
		} else {
			out = append(out, "J:"+r.job.Name)
		}
	}
	return out
}

func TestJobRows(t *testing.T) {
	two := devCueModel(80, 24)
	two.data.jobs = append(two.data.jobs,
		jobView{Name: "alpha-1", Loaded: true, Lifecycle: "alpha", Stage: 1, State: newState()},
		jobView{Name: "alpha-2", Loaded: true, Lifecycle: "alpha", Stage: 2, State: newState()},
		jobView{Name: "ghost", Loaded: true, Lifecycle: "gone", State: newState()})
	two.data.lifecycles = append([]daemon.LifecycleView{{Name: "alpha", Jobs: []string{"alpha-1", "alpha-2"}}}, two.data.lifecycles...)

	broken := devCueModel(80, 24)
	broken.data.lifecycles = []daemon.LifecycleView{{Name: "dev-cue", File: "dev-cue.lifecycle.yaml", Error: "line 7: cannot parse", Jobs: devCueJobs}}

	empty := devCueModel(80, 24)
	empty.data.lifecycles = []daemon.LifecycleView{devCueView(), {Name: "lonely", Error: "line 1: cannot parse"}}

	plain := devCueModel(80, 24)
	plain.data.lifecycles = nil

	tests := []struct {
		name string
		m    model
		want []string
	}{
		{"two lifecycles and outside jobs", two, []string{
			"H:alpha", "J:alpha-1", "J:alpha-2",
			"H:dev-cue", "J:triage", "J:council-prd", "J:council-ux", "J:council-engineering", "J:spec-draft", "J:build",
			"J:backup", "J:ghost"}},
		{"a broken lifecycle with a saved job list", broken, []string{
			"H:dev-cue", "J:triage", "J:council-prd", "J:council-ux", "J:council-engineering", "J:spec-draft", "J:build", "J:backup"}},
		{"a lifecycle with no job in the list", empty, []string{
			"H:dev-cue", "J:triage", "J:council-prd", "J:council-ux", "J:council-engineering", "J:spec-draft", "J:build", "H:lonely", "J:backup"}},
		{"no lifecycle gives the old order", plain, []string{
			"J:backup", "J:build", "J:council-engineering", "J:council-prd", "J:council-ux", "J:spec-draft", "J:triage"}},
	}
	for _, tc := range tests {
		got := rowNames(tc.m.jobRows())
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s:\n got %v\nwant %v", tc.name, got, tc.want)
		}
	}
	rows := two.jobRows()
	for _, r := range rows {
		if r.job != nil && r.job.Name == "ghost" && r.under {
			t.Error("a job of an unknown lifecycle sits under a heading")
		}
		if r.job != nil && r.job.Name == "build" && (!r.under || r.stage != 6 || r.of != 6) {
			t.Errorf("build row: under %v stage %d of %d", r.under, r.stage, r.of)
		}
	}
	for _, r := range plain.jobRows() {
		if r.under || r.head != nil {
			t.Error("a plain row sits under a heading")
		}
	}
}

// pressJ sends one key and returns the model.
func pressJ(t *testing.T, m model, k string) model {
	t.Helper()
	nm, _ := m.Update(keyMsg(k))
	return nm.(model)
}

func TestJobRowsSelection(t *testing.T) {
	m := devCueModel(80, 24)
	m.job = "backup"
	if _, ok := m.selJob(); ok {
		t.Fatal("selJob is true on a heading")
	}
	if r, ok := m.selRow(); !ok || r.head == nil {
		t.Fatal("selRow is not the heading")
	}
	if ref := m.selRef(); ref != "lifecycle:dev-cue" {
		t.Errorf("selRef on a heading = %q", ref)
	}
	if n := m.listLen(); n != 8 {
		t.Errorf("listLen = %d, want 8", n)
	}
	// k on the heading stays on it, and m.job does not change.
	m = pressJ(t, m, "k")
	if m.cur() != 0 || m.job != "backup" {
		t.Errorf("k on the heading: cursor %d, job %q", m.cur(), m.job)
	}
	m = pressJ(t, m, "j")
	if j, ok := m.selJob(); !ok || j.Name != "triage" || m.job != "triage" {
		t.Errorf("j to the first job: %v %v, job %q", j.Name, ok, m.job)
	}
	m = pressJ(t, m, "k")
	if _, ok := m.selJob(); ok || m.job != "triage" {
		t.Errorf("k back to the heading: job %q", m.job)
	}
	for i := 0; i < 20; i++ {
		m = pressJ(t, m, "j")
	}
	if j, _ := m.selJob(); j.Name != "backup" {
		t.Errorf("the cursor ended on %q, want backup", j.Name)
	}
	// The lifecycles go away: the cursor stays inside the list.
	m.cursor[scJobs] = 20
	m.data.lifecycles = nil
	if c := m.cur(); c != len(m.data.jobs)-1 {
		t.Errorf("cursor %d after the lifecycles vanished, want %d", c, len(m.data.jobs)-1)
	}
}

func plainGlyph(lc daemon.LifecycleView, group ...jobView) string {
	return ansi.Strip(headGlyph(&lc, group))
}

func TestHeadGlyph(t *testing.T) {
	ok := func() jobView { return lcJob("a", 1, nil) }
	held := lcJob("h", 2, func(j *jobView) { j.State.Holds["budget"] = "x" })
	invalid := jobView{Name: "i", Lifecycle: "dev-cue", State: newState()}
	paused := func(n string) jobView { return lcJob(n, 3, func(j *jobView) { j.State.Paused = true }) }
	waiting := lcJob("w", 4, func(j *jobView) { j.Counts[store.Waiting] = 1 })
	running := lcJob("r", 5, func(j *jobView) { j.Running = []string{"r1"} })
	cond := lcJob("c", 6, func(j *jobView) { j.State.Conditions["lifecycle"] = "x" })
	tests := []struct {
		name string
		lc   daemon.LifecycleView
		jobs []jobView
		want string
	}{
		{"1 a job that did not load", daemon.LifecycleView{}, []jobView{ok(), invalid}, "✗"},
		{"2 a hold", daemon.LifecycleView{}, []jobView{ok(), held}, "▲"},
		{"2 a condition", daemon.LifecycleView{}, []jobView{ok(), cond}, "▲"},
		{"2 an error", daemon.LifecycleView{Error: "x"}, []jobView{ok()}, "▲"},
		{"2 a problem", daemon.LifecycleView{Problems: []string{"x"}}, []jobView{ok()}, "▲"},
		{"3 every job paused", daemon.LifecycleView{}, []jobView{paused("p1"), paused("p2")}, "⏸"},
		{"3 one job paused is not enough", daemon.LifecycleView{}, []jobView{ok(), paused("p1")}, "●"},
		{"4 a waiting item", daemon.LifecycleView{}, []jobView{ok(), waiting}, "?"},
		{"5 a run", daemon.LifecycleView{}, []jobView{ok(), running}, "spinner"},
		{"6 calm", daemon.LifecycleView{}, []jobView{ok()}, "●"},
		{"6 no job and no error", daemon.LifecycleView{}, nil, "●"},
		{"1 beats 2", daemon.LifecycleView{}, []jobView{held, invalid}, "✗"},
		{"2 beats 3", daemon.LifecycleView{}, []jobView{held, paused("p1")}, "▲"},
		{"3 beats 4", daemon.LifecycleView{}, []jobView{paused("p1"), paused("p2")}, "⏸"},
		{"4 beats 5", daemon.LifecycleView{}, []jobView{running, waiting}, "?"},
	}
	for _, tc := range tests {
		got := plainGlyph(tc.lc, tc.jobs...)
		if tc.want == "spinner" {
			if strings.Contains("✗▲⏸?●", got) {
				t.Errorf("%s: got %q, want the spinner", tc.name, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestHeadCells(t *testing.T) {
	m := devCueModel(80, 24)
	r := m.jobRows()[0]
	c := m.jobCells(r)
	if c.name != "dev-cue" || c.trig != "6 jobs" || c.cost != "$6.05" || c.last != "" {
		t.Errorf("heading cells: %+v", c)
	}
	if got := ansi.Strip(c.state); got != "1 hold · 1 paused" {
		t.Errorf("screen 2 STATE = %q", got)
	}
	if headTrigger([]jobView{lcJob("a", 1, nil)}) != "1 job" {
		t.Error("one job is not '1 job'")
	}
	if c.dim {
		t.Error("a heading with a hold is dim")
	}

	// Screen 4: every job paused.
	for i := range m.data.jobs {
		if m.data.jobs[i].Lifecycle != "" {
			m.data.jobs[i].State.Paused = true
		}
	}
	c = m.jobCells(m.jobRows()[0])
	if got := ansi.Strip(c.state); got != "1 hold · 6 paused" {
		t.Errorf("screen 4 STATE = %q", got)
	}

	state := func(lc daemon.LifecycleView, jobs ...jobView) string { return ansi.Strip(headState(&lc, jobs)) }
	cond := func(n string) jobView { return lcJob(n, 1, func(j *jobView) { j.State.Conditions["lifecycle"] = "x" }) }
	six := []jobView{cond("a"), cond("b"), cond("c"), cond("d"), cond("e"), cond("f")}
	if got := state(daemon.LifecycleView{Error: "x"}, six...); got != "6 lifecycle" {
		t.Errorf("screen 6 STATE = %q", got)
	}
	// The error counts each job before the daemon sets the condition.
	calm := []jobView{lcJob("a", 1, nil), lcJob("b", 2, nil)}
	if got := state(daemon.LifecycleView{Error: "x"}, calm...); got != "2 lifecycle" {
		t.Errorf("error without conditions: %q", got)
	}
	if got := state(daemon.LifecycleView{Error: "x"}); got != "lifecycle" {
		t.Errorf("error without jobs: %q", got)
	}
	held := lcJob("h", 1, func(j *jobView) { j.State.Holds["budget"] = "x" })
	if got := state(daemon.LifecycleView{Problems: []string{"p"}}, held); got != "lifecycle · 1 hold" {
		t.Errorf("handover problem: %q", got)
	}
	invalid := jobView{Name: "i", Lifecycle: "dev-cue", State: newState()}
	if got := state(daemon.LifecycleView{}, held, invalid); got != "1 invalid · 1 hold" {
		t.Errorf("invalid first: %q", got)
	}
	wait := lcJob("w", 1, func(j *jobView) { j.Counts[store.Waiting] = 2 })
	run := lcJob("r", 2, func(j *jobView) { j.Running = []string{"r1"} })
	for _, tc := range []struct {
		jobs []jobView
		want string
	}{
		{[]jobView{wait, run}, "1 waits for you · 1 running"},
		{[]jobView{wait, wait, run}, "2 wait for you · 1 running"},
		{[]jobView{run}, "1 running"},
		{calm, "active"},
		{nil, "active"},
	} {
		if got := state(daemon.LifecycleView{}, tc.jobs...); got != tc.want {
			t.Errorf("no exception: got %q, want %q", got, tc.want)
		}
	}
}

func TestFlowLine(t *testing.T) {
	lc := devCueView()
	if got := flowLine(&lc); got != "triage → council-prd, council-ux, council-engineering → spec-draft → build" {
		t.Errorf("dev-cue flow = %q", got)
	}
	noThen := daemon.LifecycleView{Jobs: []string{"a", "b", "c"}, Stages: []daemon.StageView{{Job: "a"}, {Job: "b"}, {Job: "c"}}}
	if got := flowLine(&noThen); got != "a, b, c" {
		t.Errorf("no then: %q", got)
	}
	diamond := daemon.LifecycleView{Jobs: []string{"a", "b", "c", "d"}, Stages: []daemon.StageView{
		{Job: "a", Then: []string{"b", "c"}}, {Job: "b", Then: []string{"d"}}, {Job: "c", Then: []string{"d"}}, {Job: "d"}}}
	if got := flowLine(&diamond); got != "a → b, c → d" {
		t.Errorf("diamond: %q", got)
	}
	// A job that is reached by a longer path goes to the later level.
	skip := daemon.LifecycleView{Jobs: []string{"a", "b", "c"}, Stages: []daemon.StageView{
		{Job: "a", Then: []string{"b", "c"}}, {Job: "b", Then: []string{"c"}}}}
	if got := flowLine(&skip); got != "a → b → c" {
		t.Errorf("skip: %q", got)
	}
	cycle := daemon.LifecycleView{Jobs: []string{"a", "b"}, Stages: []daemon.StageView{
		{Job: "a", Then: []string{"b"}}, {Job: "b", Then: []string{"a"}}}}
	_ = flowLine(&cycle) // must end
	problem := devCueView()
	problem.Problems = []string{"triage hands over to build, which does not fit"}
	if got := flowLine(&problem); got != "" {
		t.Errorf("a problem still gives a flow line: %q", got)
	}
	m := devCueModel(80, 24)
	m.data.lifecycles = []daemon.LifecycleView{problem}
	d := ansi.Strip(strings.Join(m.headDetail(m.jobRows()[0]), "\n"))
	if strings.Contains(d, "→ spec-draft") || !strings.Contains(d, "▲ lifecycle: triage hands over to build, which does not fit") {
		t.Errorf("problem detail:\n%s", d)
	}
}

func TestNeedLine(t *testing.T) {
	m := devCueModel(80, 24)
	r := m.jobRows()[0]
	if got := ansi.Strip(needLine(r.group)); got != "▲ build budget hold · ⏸ spec-draft paused · ? council-ux waits for you" {
		t.Errorf("screen 2 need line = %q", got)
	}
	if got := ansi.Strip(strings.Join(m.headDetail(r), "\n")); !strings.Contains(got, "lifecycle · 6 jobs · $6.05 today") {
		t.Errorf("meta line missing:\n%s", got)
	}

	// Screen 4: every job paused, one run keeps going.
	for i := range m.data.jobs {
		if m.data.jobs[i].Lifecycle != "" {
			m.data.jobs[i].State.Paused = true
		}
	}
	got := ansi.Strip(needLine(m.jobRows()[0].group))
	if got != "▲ build budget hold · all other jobs paused · run:rjqk5 keeps going" {
		t.Errorf("screen 4 need line = %q", got)
	}
	// With no hold, no job comes first.
	delete(m.data.jobs[1].State.Holds, "budget")
	if got := ansi.Strip(needLine(m.jobRows()[0].group)); got != "all jobs paused · run:rjqk5 keeps going" {
		t.Errorf("all jobs paused = %q", got)
	}
	worst := []jobView{
		lcJob("w1", 1, func(j *jobView) { j.Counts[store.Waiting] = 1 }),
		lcJob("w2", 2, func(j *jobView) { j.Counts[store.Waiting] = 1 }),
		lcJob("p", 3, func(j *jobView) { j.State.Paused = true }),
		lcJob("h", 4, func(j *jobView) { j.State.Holds["failures"] = "x" }),
		{Name: "i", State: newState()},
	}
	if got := ansi.Strip(needLine(worst)); got != "✗ i invalid · ▲ h failures hold · ⏸ p paused · ? 2 wait for you" {
		t.Errorf("order = %q", got)
	}
	if got := needLine([]jobView{lcJob("a", 1, nil), lcJob("b", 2, func(j *jobView) { j.Running = []string{"r1"} })}); got != "" {
		t.Errorf("a calm lifecycle has a need line: %q", got)
	}
}

func TestHeadDetailError(t *testing.T) {
	m := devCueModel(80, 24)
	m.data.lifecycles = []daemon.LifecycleView{{Name: "dev-cue", File: "/c/jobs/dev-cue.yaml", Error: "line 7: cannot parse", Jobs: devCueJobs}}
	d := ansi.Strip(strings.Join(m.headDetail(m.jobRows()[0]), "\n"))
	if !strings.Contains(d, "▲ lifecycle: dev-cue.yaml: line 7: cannot parse; the jobs stay held") {
		t.Errorf("the error line adds the file name:\n%s", d)
	}
	m.data.lifecycles[0].Error = "dev-cue.yaml: line 7: cannot parse"
	d = ansi.Strip(strings.Join(m.headDetail(m.jobRows()[0]), "\n"))
	if strings.Count(d, "dev-cue.yaml") != 1 {
		t.Errorf("the file name shows twice:\n%s", d)
	}
}

func sampleSources() *daemon.Sources {
	return &daemon.Sources{
		Vars: []daemon.Source{
			{Name: "branch", Value: "main", From: "lifecycle"},
			{Name: "clone", Value: "/c", From: "lifecycle"},
			{Name: "prototype", Value: "x", From: "job"},
			{Name: "repo", Value: "a/b", From: "lifecycle"},
			{Name: "stage", Value: "ux", From: "job"},
		},
		Secrets: []daemon.Source{{Name: "CUE_DEV_TOKEN", From: "lifecycle"}},
		Cwd:     &daemon.Source{Name: "cwd", Value: "/w", From: "lifecycle"},
	}
}

func TestJobDetailLifecycle(t *testing.T) {
	m := devCueModel(80, 24)
	m.cursor[scJobs] = 3 // council-ux
	m.data.sources, m.data.sourcesOf = sampleSources(), "council-ux"
	d := ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n"))
	for _, want := range []string{
		"after merge → spec-draft · stage 3 of 6 in dev-cue",
		"dev-cue gives branch, clone, repo, cwd · own: prototype, stage",
	} {
		if !strings.Contains(d, want) {
			t.Errorf("detail lacks %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "CUE_DEV_TOKEN") {
		t.Errorf("a secret name shows:\n%s", d)
	}
	// An override.
	m.data.sources.Vars[0] = daemon.Source{Name: "branch", Value: "dev", From: "job", Hides: "main"}
	d = ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n"))
	// The line is long, so it may wrap: drop the block marks and collapse the spaces.
	d = strings.NewReplacer(metaMark, " ", lowMark, " ").Replace(d)
	if !strings.Contains(strings.Join(strings.Fields(d), " "), "dev-cue gives clone, repo, cwd · branch overrides dev-cue (main) · own: prototype, stage") {
		t.Errorf("override line:\n%s", d)
	}
	// The sources of another job do not show.
	m.data.sourcesOf = "build"
	d = ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n"))
	if strings.Contains(d, "gives") || !strings.Contains(d, "stage 3 of 6") {
		t.Errorf("sources of another job:\n%s", d)
	}
	m.data.sources, m.data.sourcesOf = nil, ""
	d = ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n"))
	if strings.Contains(d, "gives") {
		t.Errorf("no sources, yet a gives line:\n%s", d)
	}
	// build has no target.
	if d := ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[6].job), "\n")); !strings.Contains(d, "after review → — · stage 6 of 6 in dev-cue") {
		t.Errorf("job without a target:\n%s", d)
	}
	// An outside job is unchanged.
	outside := m.data.jobs[0]
	plain := m
	plain.data.lifecycles = nil
	if a, b := strings.Join(m.jobDetail(outside), "\n"), strings.Join(plain.jobDetail(outside), "\n"); a != b {
		t.Errorf("an outside job's block changed:\n%s\n%s", a, b)
	}
	// A handover problem and a broken file.
	m.data.lifecycles[0].Problems = []string{"x"}
	if d := ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n")); !strings.Contains(d, "stage 3 of 6 in dev-cue") || strings.Contains(d, "after merge") {
		t.Errorf("job of a lifecycle with a problem:\n%s", d)
	}
	m.data.lifecycles[0].Problems = nil
	m.data.lifecycles[0].Error = "line 7: cannot parse"
	for i := range m.data.jobs {
		m.data.jobs[i].Stage = 0
	}
	if d := ansi.Strip(strings.Join(m.jobDetail(*m.jobRows()[3].job), "\n")); !strings.Contains(d, "in dev-cue") || strings.Contains(d, "stage") {
		t.Errorf("job of a broken lifecycle:\n%s", d)
	}
}

func keyLabels(ks []key) string {
	var parts []string
	for _, k := range ks {
		parts = append(parts, k.k+" "+k.label)
	}
	return strings.Join(parts, ", ")
}

func TestHeadKeys(t *testing.T) {
	m := devCueModel(80, 24)
	acts, nav := m.keys()
	if got := keyLabels(acts); got != "p pause lifecycle, u resume lifecycle" {
		t.Errorf("one job paused: %q", got)
	}
	if got := keyLabels(nav); got != "tab runs, s stats, ? keys" {
		t.Errorf("nav = %q", got)
	}
	for i := range m.data.jobs {
		m.data.jobs[i].State.Paused = false
	}
	if got := keyLabels(func() []key { a, _ := m.keys(); return a }()); got != "p pause lifecycle" {
		t.Errorf("none paused: %q", got)
	}
	for i := range m.data.jobs {
		m.data.jobs[i].State.Paused = true
	}
	if got := keyLabels(func() []key { a, _ := m.keys(); return a }()); got != "u resume lifecycle" {
		t.Errorf("all paused: %q", got)
	}
	empty := devCueModel(80, 24)
	empty.data.jobs = nil
	if got := keyLabels(func() []key { a, _ := empty.keys(); return a }()); got != "" {
		t.Errorf("no job: %q", got)
	}
	if h := m.hint(); h != "" {
		t.Errorf("hint on a heading = %q", h)
	}

	// Enter and the job keys on a heading.
	nm, _ := m.enter()
	if got := nm.(model); got.screen != scJobs || got.flash != "nothing to open" {
		t.Errorf("enter on a heading: screen %v, flash %q", got.screen, got.flash)
	}
	for _, k := range []string{"n", "c", "e", "g", "D", "h"} {
		nm, _ := m.action(k)
		if got := nm.(model).flash; got != "a lifecycle row takes only p and u" {
			t.Errorf("key %s on a heading: flash %q", k, got)
		}
	}
	nm, cmd := m.action("p")
	if cmd == nil {
		t.Error("p on a heading has no command")
	}
	if nm.(model).flash != "" {
		t.Errorf("p on a heading set a note: %q", nm.(model).flash)
	}
	// A job row keeps its own keys.
	m = devCueModel(80, 24)
	m.cursor[scJobs] = 1
	if acts, _ := m.keys(); keyLabels(acts) != "n run now, c check, p pause, ⏎ open" {
		t.Errorf("job row keys: %q", keyLabels(acts))
	}
}

func TestLifecycleFlash(t *testing.T) {
	res := func(verb string, jobs ...daemon.JobResult) daemon.LifecycleResult {
		return daemon.LifecycleResult{Lifecycle: "dev-cue", Verb: verb, Jobs: jobs}
	}
	jr := func(r string) daemon.JobResult { return daemon.JobResult{Job: "x", Result: r} }
	run := func(r string, ids ...string) daemon.JobResult {
		return daemon.JobResult{Job: "x", Result: r, Running: ids}
	}
	tests := []struct {
		name   string
		in     daemon.LifecycleResult
		want   string
		failed bool
	}{
		{"pause with a run", res("pause", jr("paused"), jr("paused"), jr("paused"), jr("paused"), jr("paused"), run("paused", "r1")),
			"paused 6 jobs of dev-cue · 1 run keeps going", false},
		{"pause with two runs", res("pause", run("paused", "r1"), run("paused", "r2")), "paused 2 jobs of dev-cue · 2 runs keep going", false},
		{"pause one job", res("pause", jr("paused")), "paused 1 job of dev-cue", false},
		{"pause already paused", res("pause", jr("paused"), jr("already_paused"), jr("already_paused")),
			"paused 1 job of dev-cue · 2 already paused", false},
		{"pause no change", res("pause", jr("already_paused")), "no job changed in dev-cue · 1 already paused", false},
		{"resume", res("resume", jr("resumed"), jr("resumed"), jr("stays_paused"), jr("held")),
			"resumed 2 jobs of dev-cue · 1 stay paused · 1 held", false},
		{"resume one", res("resume", jr("resumed")), "resumed 1 job of dev-cue", false},
		{"resume no change", res("resume", jr("stays_paused"), jr("not_paused")), "no job changed in dev-cue · 1 stay paused", false},
		{"failure", res("pause", jr("paused"), daemon.JobResult{Job: "b", Result: "failed", Error: "disk full"}, daemon.JobResult{Job: "c", Result: "failed", Error: "other"}),
			"paused 1 job of dev-cue · 2 failed: disk full", true},
	}
	for _, tc := range tests {
		got, failed := lifecycleFlash(tc.in)
		if got != tc.want || failed != tc.failed {
			t.Errorf("%s: got %q (failed %v), want %q (failed %v)", tc.name, got, failed, tc.want, tc.failed)
		}
	}
}

type fakePoster struct {
	path string
	in   any
	res  daemon.LifecycleResult
	err  error
}

func (f *fakePoster) Post(path string, in, out any) error {
	f.path, f.in = path, in
	if f.err != nil {
		return f.err
	}
	*(out.(*daemon.LifecycleResult)) = f.res
	return nil
}

func TestLifecycleCmd(t *testing.T) {
	ok := daemon.LifecycleResult{Lifecycle: "dev-cue", Jobs: []daemon.JobResult{{Job: "a", Result: "paused"}}}
	f := &fakePoster{res: ok}
	msg := postLifecycle(f, "dev-cue", "p")()
	if f.path != "/lifecycles/dev-cue/pause" || f.in != nil {
		t.Errorf("p posted %q with body %v", f.path, f.in)
	}
	if got, isFlash := msg.(flashMsg); !isFlash || got != "paused 1 job of dev-cue" {
		t.Errorf("p gave %#v", msg)
	}
	f.res = daemon.LifecycleResult{Lifecycle: "dev-cue", Jobs: []daemon.JobResult{{Job: "a", Result: "resumed"}}}
	msg = postLifecycle(f, "dev-cue", "u")()
	if f.path != "/lifecycles/dev-cue/resume" {
		t.Errorf("u posted %q", f.path)
	}
	if got, isFlash := msg.(flashMsg); !isFlash || got != "resumed 1 job of dev-cue" {
		t.Errorf("u gave %#v", msg)
	}
	f.res = daemon.LifecycleResult{Lifecycle: "dev-cue", Jobs: []daemon.JobResult{{Job: "a", Result: "failed", Error: "boom"}}}
	if _, isErr := postLifecycle(f, "dev-cue", "p")().(errMsg); !isErr {
		t.Error("a failed result is not an errMsg")
	}
	f.err = errors.New("404 page not found")
	if got, isErr := postLifecycle(f, "dev-cue", "p")().(errMsg); !isErr || got != "404 page not found" {
		t.Errorf("a failed call gave %#v", got)
	}
}

// plainLines returns the view without styles, one string per line, without trailing spaces.
func plainLines(view string) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(view), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func hasLine(t *testing.T, name string, ls []string, want string) {
	t.Helper()
	for _, l := range ls {
		if l == want {
			return
		}
	}
	t.Errorf("%s: no line %q in:\n%s", name, want, strings.Join(ls, "\n"))
}

// TestLifecycleScreens renders screens 2 to 6 of the UX document at 80x24 and 100x30.
func TestLifecycleScreens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		w, h := size[0], size[1]
		name := func(s string) string { return s + " " + strconv.Itoa(w) }
		m := devCueModel(w, h)

		// Screen 2: the heading is selected.
		ls := plainLines(m.View())
		nav, headNav := "tab runs  s stats  ? keys", "tab runs  s stats  ? keys"
		if w >= 100 {
			// , lists settings when the bar fits on one line: a heading row has room for it, and a
			// job row at 100 columns has not.
			nav = "tab runs  s stats  N new  ? keys  q quit"
			headNav = "tab runs  s stats  N new  , settings  ? keys  q quit"
		}
		hasLine(t, name("screen 2"), ls, " dev-cue")
		hasLine(t, name("screen 2"), ls, " lifecycle · 6 jobs · $6.05 today")
		hasLine(t, name("screen 2"), ls, "   triage → council-prd, council-ux, council-engineering → spec-draft → build")
		hasLine(t, name("screen 2"), ls, "   ▲ build budget hold · ⏸ spec-draft paused · ? council-ux waits for you")
		hasLine(t, name("screen 2"), ls, "[p] pause lifecycle  [u] resume lifecycle     "+headNav)
		var head, triage string
		for _, l := range ls {
			if strings.HasPrefix(l, "▌▲ dev-cue") {
				head = l
			}
			if strings.HasPrefix(l, " ●   triage") {
				triage = l
			}
		}
		if w == 80 {
			// The last-run column drops first at 80, so the TODAY column and the heading cost stay.
			if want := "▌▲ dev-cue                6 jobs               1 hold · 1 paused  $6.05"; head != want {
				t.Errorf("screen 2 heading row:\n got %q\nwant %q", head, want)
			}
		} else {
			if !strings.HasSuffix(head, "$6.05") || strings.Contains(head, "ago") {
				t.Errorf("screen 5 heading row: %q", head)
			}
			if i := indexWith(ls, "   JOB "); i < 0 || !strings.HasSuffix(ls[i], "TODAY") {
				t.Errorf("screen 5: no TODAY column in the header")
			}
		}
		if triage == "" {
			t.Errorf("%dx%d: no indented triage row", w, h)
		}
		for _, want := range []string{" ⠋", " ?   council-ux", " ●   council-engineering", " ⏸   spec-draft", " ▲   build", " ● backup"} {
			found := false
			for _, l := range ls {
				found = found || strings.HasPrefix(l, want) || (want == " ⠋" && strings.Contains(l, "council-prd"))
			}
			if !found {
				t.Errorf("%dx%d: no row %q", w, h, want)
			}
		}

		// Screen 3: a job of the lifecycle.
		m3 := m
		m3.cursor[scJobs] = 3
		m3.data.sources, m3.data.sourcesOf = sampleSources(), "council-ux"
		ls = plainLines(m3.View())
		hasLine(t, name("screen 3"), ls, " council-ux")
		hasLine(t, name("screen 3"), ls, "   after merge → spec-draft · stage 3 of 6 in dev-cue")
		hasLine(t, name("screen 3"), ls, "   dev-cue gives branch, clone, repo, cwd · own: prototype, stage")
		// v lists the card when the bar fits on one line: at 100 columns it does, at 80 it does not.
		jobActs := "[n] run now  [c] check  [p] pause  [⏎] open"
		if w >= 100 {
			jobActs += "  [v] card"
		}
		hasLine(t, name("screen 3"), ls, jobActs+"     "+nav)

		// Screen 4: after p on the heading.
		m4 := devCueModel(w, h)
		for i := range m4.data.jobs {
			if m4.data.jobs[i].Lifecycle != "" {
				m4.data.jobs[i].State.Paused = true
			}
		}
		m4.setFlash("paused 6 jobs of dev-cue · 1 run keeps going")
		ls = plainLines(m4.View())
		hasLine(t, name("screen 4"), ls, "   ▲ build budget hold · all other jobs paused · run:rjqk5 keeps going")
		hasLine(t, name("screen 4"), ls, "✓ paused 6 jobs of dev-cue · 1 run keeps going")
		hasLine(t, name("screen 4"), ls, "[u] resume lifecycle     "+headNav)
		for _, l := range ls {
			if strings.HasPrefix(l, "▌▲ dev-cue") && !strings.Contains(l, "1 hold · 6 paused") {
				t.Errorf("screen 4 heading row: %q", l)
			}
		}

		// Screen 6: the lifecycle file is broken.
		m6 := devCueModel(w, h)
		m6.data.lifecycles = []daemon.LifecycleView{{Name: "dev-cue", File: "/c/jobs/dev-cue.yaml", Jobs: devCueJobs,
			Error: "dev-cue.yaml: line 7: cannot parse"}}
		for i := range m6.data.jobs {
			j := &m6.data.jobs[i]
			if j.Lifecycle != "" {
				j.Stage, j.State, j.CostToday = 0, newState(), 0
				j.State.Conditions["lifecycle"] = "dev-cue.yaml: line 7: cannot parse"
			}
		}
		ls = plainLines(m6.View())
		hasLine(t, name("screen 6"), ls, "   ▲ lifecycle: dev-cue.yaml: line 7: cannot parse; the jobs stay held")
		hasLine(t, name("screen 6"), ls, " lifecycle · 6 jobs")
		for _, l := range ls {
			if strings.HasPrefix(l, "▌▲ dev-cue") && !strings.HasSuffix(l, "6 lifecycle") && w == 80 {
				t.Errorf("screen 6 heading row: %q", l)
			}
		}
	}
}

func TestLifecycleColours(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); setPalette(true) })
	m := devCueModel(80, 24)
	tag := tagged(m.View())
	for _, want := range []string{"{red:▲}", "{amber:?}", "{green:●}"} {
		if !strings.Contains(tag, want) {
			t.Errorf("the capture has no %s:\n%s", want, tag)
		}
	}
	if !strings.Contains(tag, "{amber:waits for you}") {
		t.Errorf("no amber waits for you:\n%s", tag)
	}
	// A paused heading is dim.
	for i := range m.data.jobs {
		if m.data.jobs[i].Lifecycle != "" {
			m.data.jobs[i].State.Paused = true
			delete(m.data.jobs[i].State.Holds, "budget")
		}
	}
	m.cursor[scJobs] = 2
	if tag := tagged(m.View()); !strings.Contains(tag, "{dim:⏸}") || !strings.Contains(tag, "{dim:dev-cue") {
		t.Errorf("a paused heading is not dim:\n%s", tag)
	}
}

// TestJobsGolden checks that the Jobs tab with no lifecycle prints the same frame as before
// lifecycles. Write the files from the code of main with: go test ./internal/tui -run
// TestJobsGolden -update
func TestJobsGolden(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); setPalette(true) })
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		name := filepath.Join("testdata", "jobs-"+strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1])+".golden")
		got := tagged(goldenModel(size[0], size[1]).View())
		if *updateGolden {
			os.MkdirAll("testdata", 0o755)
			if err := os.WriteFile(name, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(name)
		if err != nil {
			t.Skipf("%s is missing: write it from main with -update", name)
		}
		if string(want) != got {
			t.Errorf("%s differs from the frame of the Jobs tab:\n--- want\n%s\n--- got\n%s", name, want, got)
		}
	}
}
