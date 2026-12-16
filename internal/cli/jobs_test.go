package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func TestJobsWide(t *testing.T) {
	jobs := []daemon.JobView{
		{Name: "a", Loaded: true, Trigger: "every 5m", Gate: "kit", Mode: "auto", Description: "Does A."},
		{Name: "b", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto"},
	}

	var narrow strings.Builder
	writeJobs(&narrow, jobs, false)
	lines := strings.Split(narrow.String(), "\n")
	if got := strings.Fields(lines[0]); strings.Join(got, " ") != "JOB TRIGGER GATE MODE STATE RUNNING QUEUED TODAY" {
		t.Fatalf("header = %q", lines[0])
	}
	if strings.Contains(narrow.String(), "Does A.") {
		t.Fatalf("cue jobs without --wide shows the description:\n%s", narrow.String())
	}

	var wide strings.Builder
	writeJobs(&wide, jobs, true)
	lines = strings.Split(wide.String(), "\n")
	if got := strings.Fields(lines[0]); got[len(got)-1] != "DESCRIPTION" {
		t.Fatalf("wide header = %q", lines[0])
	}
	if !strings.HasSuffix(strings.TrimSpace(lines[1]), "Does A.") || !strings.HasSuffix(strings.TrimSpace(lines[2]), "—") {
		t.Fatalf("wide rows:\n%s", wide.String())
	}

	if wide, err := jobsArgs(nil); wide || err != nil {
		t.Fatalf("no arguments: %v %v", wide, err)
	}
	if wide, err := jobsArgs([]string{"--wide"}); !wide || err != nil {
		t.Fatalf("--wide: %v %v", wide, err)
	}
	if _, err := jobsArgs([]string{"--bogus"}); err == nil || !strings.Contains(err.Error(), "unknown argument") {
		t.Fatalf("--bogus: %v", err)
	}
}

func plainJobs() []daemon.JobView {
	return []daemon.JobView{
		{Name: "a", Loaded: true, Trigger: "every 5m", Gate: "kit", Mode: "auto", Description: "Does A."},
		{Name: "b", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto"},
	}
}

// With no lifecycle file, the output is the output of writeJobs, and a golden file that was
// written from writeJobs before this slice holds the same bytes.
func TestJobsGroupedWithoutLifecycle(t *testing.T) {
	for _, wide := range []bool{false, true} {
		name := "plain-narrow"
		if wide {
			name = "plain-wide"
		}
		var plain, grouped, withEmpty strings.Builder
		writeJobs(&plain, plainJobs(), wide)
		writeJobsGrouped(&grouped, plainJobs(), nil, wide)
		// A lifecycle that no job is in changes nothing.
		writeJobsGrouped(&withEmpty, plainJobs(), []daemon.LifecycleView{{Name: "x", Jobs: []string{}}}, wide)
		if grouped.String() != plain.String() || withEmpty.String() != plain.String() {
			t.Errorf("%s: grouped output differs from writeJobs:\n%s\n%s", name, grouped.String(), plain.String())
		}
		golden(t, name, plain.String())
	}
}

// devCueJobs and devCueLifecycle are a lifecycle of three jobs with a hold, a pause, and
// queued items, and a job outside it.
func devCueJobs() []daemon.JobView {
	const trig = "every 30m + webhook"
	return []daemon.JobView{
		{Name: "build", Loaded: true, Trigger: trig, Gate: "kit", Mode: "auto", DailyCost: 5, CostToday: 5.02, Description: "Builds it.",
			State: store.JobState{Holds: map[string]string{"budget": "over"}}, Lifecycle: "dev-cue", Stage: 3},
		{Name: "backup", Loaded: true, Trigger: "every 1h", Gate: "none", Mode: "read", DailyCost: 5, Description: "Backs up."},
		{Name: "triage", Loaded: true, Trigger: trig, Gate: "kit", Mode: "auto", DailyCost: 5, CostToday: 0.12, Queued: 2, Description: "Plans an idea.", Lifecycle: "dev-cue", Stage: 1},
		{Name: "council-prd", Loaded: true, Trigger: trig, Gate: "kit", Mode: "auto", DailyCost: 5, CostToday: 0.5, Queued: 1,
			State: store.JobState{Paused: true}, Lifecycle: "dev-cue", Stage: 2},
	}
}

func devCueLifecycle() daemon.LifecycleView {
	return daemon.LifecycleView{
		Name: "dev-cue", File: "/jobs/dev-cue.lifecycle.yaml", Jobs: []string{"triage", "council-prd", "build"},
		Stages: []daemon.StageView{
			{Job: "triage", Stage: 1, Approve: "merge", Then: []string{"council-prd", "council-ux"}},
			{Job: "council-prd", Stage: 2, Approve: "merge", Then: []string{"build"}},
			{Job: "build", Stage: 3, Approve: "review"},
		},
	}
}

func TestJobsGroupedWithLifecycle(t *testing.T) {
	lcs := []daemon.LifecycleView{devCueLifecycle()}
	for _, wide := range []bool{false, true} {
		name := "lifecycle-narrow"
		if wide {
			name = "lifecycle-wide"
		}
		var b strings.Builder
		writeJobsGrouped(&b, devCueJobs(), lcs, wide)
		golden(t, name, b.String())
	}
}

// The JSON of a job has lifecycle and stage when the job is in a lifecycle, and neither when it
// is not. The list of cue jobs --json holds no sources.
func TestJobViewJSONKeys(t *testing.T) {
	keys := func(v daemon.JobView) map[string]any {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	in := keys(daemon.JobView{Name: "a", Lifecycle: "flow", Stage: 2})
	if in["lifecycle"] != "flow" || in["stage"] != float64(2) {
		t.Errorf("lifecycle job = %v", in)
	}
	out := keys(daemon.JobView{Name: "c"})
	for _, k := range []string{"lifecycle", "stage", "sources"} {
		if _, ok := out[k]; ok {
			t.Errorf("a job outside a lifecycle has %q: %v", k, out)
		}
	}
}

func TestJobsGroupedHandoverFailure(t *testing.T) {
	lc := devCueLifecycle()
	lc.Problems = []string{`stage "triage" hands over to "zz": no such job`, "second problem"}
	for i := range lc.Stages {
		lc.Stages[i].Approve, lc.Stages[i].Then = "", nil
	}
	var b strings.Builder
	writeJobsGrouped(&b, devCueJobs(), []daemon.LifecycleView{lc}, false)
	out := b.String()
	if strings.Contains(out[:strings.Index(out, "\n\n")], "NEXT") {
		t.Errorf("the table of a lifecycle with a handover failure has NEXT:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], "LIFECYCLE dev-cue · 3 jobs") ||
		lines[1] != `▲ lifecycle: stage "triage" hands over to "zz": no such job` || lines[2] != "▲ lifecycle: second problem" ||
		!strings.HasPrefix(lines[3], "JOB ") || !strings.HasPrefix(lines[4], "1 triage") {
		t.Errorf("lines:\n%s", out)
	}
}

func TestJobsGroupedBrokenLifecycle(t *testing.T) {
	jobs := []daemon.JobView{
		{Name: "a", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto", Lifecycle: "flow", State: store.JobState{Conditions: map[string]string{"lifecycle": "broken"}}},
		{Name: "b", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto", Lifecycle: "flow", State: store.JobState{Conditions: map[string]string{"lifecycle": "broken"}}},
		{Name: "c", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto"},
	}
	lcs := []daemon.LifecycleView{{Name: "flow", File: "/jobs/flow.lifecycle.yaml", Jobs: []string{"a", "b"},
		Error: "flow.lifecycle.yaml: stages must list at least one job"}}
	var b strings.Builder
	writeJobsGrouped(&b, jobs, lcs, false)
	lines := strings.Split(b.String(), "\n")
	if lines[0] != "lifecycle flow.lifecycle.yaml: stages must list at least one job; 2 jobs held (△lifecycle)" || lines[1] != "" {
		t.Errorf("first lines:\n%s", b.String())
	}
	if strings.Contains(b.String(), "LIFECYCLE") || strings.Contains(b.String(), "NEXT") {
		t.Errorf("a broken lifecycle has a table:\n%s", b.String())
	}
	if !strings.HasPrefix(lines[2], "JOB ") || !strings.HasPrefix(lines[3], "a ") || !strings.HasPrefix(lines[4], "b ") || !strings.HasPrefix(lines[5], "c ") ||
		!strings.Contains(lines[3], "△lifecycle") {
		t.Errorf("the held jobs are not in the outside table:\n%s", b.String())
	}
}

func TestNextCellAndHeading(t *testing.T) {
	lc := devCueLifecycle()
	for job, want := range map[string]string{
		"triage":      "merge → council-prd +1",
		"council-prd": "merge → build",
		"build":       "review → —",
	} {
		if got := nextCell(&lc, job); got != want {
			t.Errorf("nextCell(%s) = %q, want %q", job, got, want)
		}
	}
	lc.Stages[0].Then = []string{"x", "y", "z"}
	if got := nextCell(&lc, "triage"); got != "merge → x +2" {
		t.Errorf("three targets: %q", got)
	}
	calm := []daemon.JobView{{Name: "a"}, {Name: "b"}}
	if got := headingLine("flow", calm); got != "LIFECYCLE flow · 2 jobs · $0.00 today" {
		t.Errorf("calm heading = %q", got)
	}
}

func showJobFixture() (daemon.JobView, []daemon.LifecycleView) {
	lc := daemon.LifecycleView{Name: "dev-cue", Jobs: []string{"a", "b", "council-ux", "d", "e", "f"},
		Stages: []daemon.StageView{{Job: "council-ux", Stage: 3, Approve: "merge", Then: []string{"spec-draft"}}}}
	v := daemon.JobView{Name: "council-ux", Lifecycle: "dev-cue", Stage: 3}
	return v, []daemon.LifecycleView{lc}
}

func showJob(v daemon.JobView, lcs []daemon.LifecycleView) string {
	var b strings.Builder
	writeLifecycleLine(&b, v, lcs)
	writeSourceLines(&b, v)
	return b.String()
}

func TestShowJobLifecycle(t *testing.T) {
	v, lcs := showJobFixture()
	v.Sources = &daemon.Sources{
		Vars:    []daemon.Source{{Name: "repo", Value: "acme/x", From: "lifecycle"}, {Name: "stage", Value: "ux", From: "job"}},
		Secrets: []daemon.Source{{Name: "github-hook", From: "lifecycle"}},
		Cwd:     &daemon.Source{Name: "cwd", Value: "/work", From: "lifecycle"},
	}
	golden(t, "show-job", showJob(v, lcs))

	v.Sources = &daemon.Sources{Vars: []daemon.Source{{Name: "branch", Value: "dev", From: "job", Hides: "main"}}}
	golden(t, "show-job-hides", showJob(v, lcs))

	v.Sources = &daemon.Sources{Secrets: []daemon.Source{{Name: "HOOK", From: "lifecycle"}, {Name: "OWN", From: "job"}}}
	golden(t, "show-job-secrets", showJob(v, lcs))

	// A job outside a lifecycle prints nothing new.
	if got := showJob(daemon.JobView{Name: "c"}, lcs); got != "" {
		t.Errorf("a job outside a lifecycle prints %q", got)
	}

	// With a handover failure, the line has the reason and no flow. With a broken file, it says so.
	lcs[0].Problems = []string{"a problem"}
	var b strings.Builder
	writeLifecycleLine(&b, v, lcs)
	if want := "lifecycle dev-cue · stage 3 of 6 · ▲ lifecycle: a problem\n"; b.String() != want {
		t.Errorf("problem line = %q", b.String())
	}
	lcs[0].Problems, lcs[0].Error = nil, "flow.lifecycle.yaml: bad key"
	b.Reset()
	writeLifecycleLine(&b, daemon.JobView{Name: "council-ux", Lifecycle: "dev-cue"}, lcs)
	if want := "lifecycle dev-cue · broken: bad key\n"; b.String() != want {
		t.Errorf("broken line = %q", b.String())
	}
}

// cue show job:x prints the card, a blank line, and then the old lines. --full prints every
// line of the card. --json has the card object.
func TestShowJobCard(t *testing.T) {
	j := &job.Job{Name: "x", Description: "Does X.", Skill: "build", Gate: &job.Gate{File: "x.gate.ts"},
		Policy: job.Policy{Commands: []string{"ls", "cat"}}, Limit: job.Limit{MaxRuns: 1}}
	c := card.Build(j, &gate.CardDecl{
		Kinds:   []gate.CardKind{{Name: "a", Match: "^a$", Starts: "a starts"}},
		Refuses: []gate.CardRefuse{{ID: "r", Prefix: "refused: ", Text: "a bad file"}},
	}, nil, nil)
	v := daemon.JobView{Name: "x", Card: &c}

	var short strings.Builder
	writeCard(&short, v, false)
	for _, want := range []string{"job:x  Does X.", "ITEMS      what starts each", "  a        a starts", "  refuses  a bad file", "LIMITS     1 run\n"} {
		if !strings.Contains(short.String(), want) {
			t.Errorf("no %q in:\n%s", want, short.String())
		}
	}
	if !strings.HasSuffix(short.String(), "\n\n") || strings.Contains(short.String(), "  commands ") {
		t.Errorf("the short card ends with a blank line and has no command list:\n%s", short.String())
	}

	var full strings.Builder
	writeCard(&full, v, true)
	if !strings.Contains(full.String(), "  commands ls\n") || !strings.Contains(full.String(), "           cat\n") {
		t.Errorf("--full does not list each command:\n%s", full.String())
	}

	var none strings.Builder
	writeCard(&none, daemon.JobView{Name: "x"}, false)
	if none.Len() != 0 {
		t.Errorf("a job view with no card prints %q", none.String())
	}

	b, err := json.Marshal(v)
	if err != nil || !strings.Contains(string(b), `"card":{"name":"x"`) {
		t.Errorf("--json has no card: %v %s", err, b)
	}
}

func TestShowLifecycle(t *testing.T) {
	lc := devCueLifecycle()
	lc.Description = "One task"
	lc.Vars = map[string]string{"repo": "acme/x"}
	lc.Secrets = []string{"github-hook"}
	lc.Cwd = "/work"
	lc.Stages[0].Then = []string{"council-prd", "build"}
	lc.Stages[0].Kinds = []daemon.KindView{{Name: "plan", Doc: "an idea to plan"}, {Name: "redo", Doc: "a plan to redo\x1b[31m"}}
	jobs := []daemon.JobView{
		{Name: "triage", Loaded: true, Counts: map[string]int{"waiting": 1}},
		{Name: "council-prd", Loaded: true, Counts: map[string]int{}},
		{Name: "build", Loaded: true, Running: []string{"r1"}, Queued: 2, Counts: map[string]int{"stuck": 1, "unsure": 1}},
	}
	var b strings.Builder
	writeLifecycle(&b, lc, jobs)
	golden(t, "show-lifecycle", b.String())

	flow := daemon.LifecycleView{Name: "flow", File: "/jobs/flow.lifecycle.yaml", Jobs: []string{"a", "b"},
		Problems: []string{`stage "a" hands over to "zz": no such job`},
		Stages:   []daemon.StageView{{Job: "a", Stage: 1}, {Job: "b", Stage: 2}}}
	b.Reset()
	writeLifecycle(&b, flow, nil)
	golden(t, "show-lifecycle-problems", b.String())

	broken := daemon.LifecycleView{Name: "flow", File: "/jobs/flow.lifecycle.yaml", Jobs: []string{"a", "b"},
		Error: "flow.lifecycle.yaml: stages must list at least one job"}
	b.Reset()
	writeLifecycle(&b, broken, nil)
	golden(t, "show-lifecycle-broken", b.String())
}

// cue show lifecycle:x calls GET /jobs once and prints the counts of the daemon in the graph.
func TestShowLifecycleCallsJobsOnce(t *testing.T) {
	lc := devCueLifecycle()
	f := &fakeDaemon{lcs: []daemon.LifecycleView{lc}, jobs: map[string]daemon.JobView{
		"triage":      {Name: "triage", Loaded: true, Counts: map[string]int{"waiting": 3}},
		"council-prd": {Name: "council-prd", Loaded: true},
		"build":       {Name: "build", Loaded: true, Queued: 4},
	}}
	c, _ := startFakeDaemon(t, f)
	var err error
	got := captureStdout(t, func() { err = cmdShow(c, &out{}, []string{"lifecycle:dev-cue"}) })
	if err != nil {
		t.Fatal(err)
	}
	if n := f.jobLists.Load(); n != 1 {
		t.Errorf("GET /jobs was called %d times, want 1", n)
	}
	for _, want := range []string{"? 1 triage       merge   3 waits for you\n", "● 3 build        review  4 queued\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestFindLifecycle(t *testing.T) {
	lcs := []daemon.LifecycleView{{Name: "b"}, {Name: "a"}}
	if lc, err := findLifecycle(lcs, "a"); err != nil || lc.Name != "a" {
		t.Errorf("a: %v %v", lc, err)
	}
	if _, err := findLifecycle(lcs, "x"); err == nil || err.Error() != `no lifecycle "x". Known: a, b` {
		t.Errorf("unknown name: %v", err)
	}
	if _, err := findLifecycle(nil, "x"); err == nil || err.Error() != `no lifecycle "x". Known: none` {
		t.Errorf("no lifecycles: %v", err)
	}
}

// lifecycleDir sets CUE_CONFIG to a new folder and writes the files into its jobs folder.
func lifecycleDir(t *testing.T, files map[string]string) {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("CUE_CONFIG", cfg)
	dir := filepath.Join(cfg, "jobs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func validateOut(t *testing.T, args ...string) (int, string) {
	t.Helper()
	out := capture(t, &os.Stdout)
	code := cmdValidate(args, false)
	return code, out()
}

const (
	lcPlain = "version: 1\nskill: x\nargs: \"{repo}\"\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\n"
	lcFlow  = "version: 1\nname: flow\nvars: {repo: acme/x}\nstages:\n  - {job: a, approve: none, then: [b]}\n  - {job: b, approve: none}\n"
)

func TestValidateLifecycle(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
		code  int
	}{
		{"valid", map[string]string{"flow.lifecycle.yaml": lcFlow, "a.yaml": lcPlain, "b.yaml": lcPlain},
			[]string{"✓ lifecycle:flow is valid · 2 jobs · 1 handovers"}, 0},
		{"unknown job", map[string]string{"flow.lifecycle.yaml": lcFlow, "a.yaml": lcPlain},
			[]string{"✗ lifecycle:flow is invalid", `    stage "b": no job file b.yaml`}, 1},
		{"bad then", map[string]string{"flow.lifecycle.yaml": strings.Replace(lcFlow, "then: [b]", "then: [bb]", 1), "a.yaml": lcPlain, "b.yaml": lcPlain},
			[]string{"✗ lifecycle:flow is invalid", `    stage "a" hands over to "bb": no such job; did you mean "b"?`}, 1},
		{"job in two lifecycles", map[string]string{"flow.lifecycle.yaml": lcFlow, "a.yaml": lcPlain, "b.yaml": lcPlain,
			"two.lifecycle.yaml": strings.Replace(lcFlow, "name: flow", "name: two", 1)},
			[]string{"✗ lifecycle:flow is invalid", `job "a" is also in lifecycle two`, "✗ lifecycle:two is invalid"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lifecycleDir(t, c.files)
			code, out := validateOut(t, "lifecycle:flow")
			if c.name == "job in two lifecycles" {
				code, out = validateOut(t, "lifecycle:flow", "lifecycle:two")
			}
			if code != c.code {
				t.Errorf("exit code %d, want %d:\n%s", code, c.code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
		})
	}
}

// With no argument, cue validate checks every lifecycle file and every job file, and a
// lifecycle file is not a job.
func TestValidateAllIncludesLifecycles(t *testing.T) {
	lifecycleDir(t, map[string]string{"flow.lifecycle.yaml": lcFlow, "a.yaml": lcPlain, "b.yaml": lcPlain})
	code, out := validateOut(t)
	if code != 0 || !strings.Contains(out, "✓ lifecycle:flow is valid") || !strings.Contains(out, "✓ job:a is valid") || strings.Contains(out, "job:flow") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
}

// A job of a lifecycle validates after the merge: its {repo} template needs the shared var.
// A job of a broken lifecycle does not validate.
func TestValidateJobOfALifecycle(t *testing.T) {
	lifecycleDir(t, map[string]string{"flow.lifecycle.yaml": lcFlow, "a.yaml": lcPlain, "b.yaml": lcPlain})
	if code, out := validateOut(t, "job:a"); code != 0 || !strings.Contains(out, "✓ job:a is valid") {
		t.Errorf("a lifecycle job: exit code %d:\n%s", code, out)
	}
	lifecycleDir(t, map[string]string{"flow.lifecycle.yaml": lcFlow + "policy: {commands: [rm]}\n", "a.yaml": lcPlain, "b.yaml": lcPlain})
	code, out := validateOut(t, "job:a")
	if code != 1 || !strings.Contains(out, "✗ job:a is invalid") || !strings.Contains(out, "lifecycle:flow is broken") {
		t.Errorf("a job of a broken lifecycle: exit code %d:\n%s", code, out)
	}
	lifecycleDir(t, map[string]string{"a.yaml": lcPlain})
	if code, out := validateOut(t, "job:a"); code != 1 || !strings.Contains(out, "{repo}") {
		t.Errorf("a job outside a lifecycle keeps its own rules: exit code %d:\n%s", code, out)
	}
}

func TestExampleJobHasADescription(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ex.yaml")
	if err := os.WriteFile(p, []byte(fmt.Sprintf(exampleJob, "ex", secretsHint)), 0o644); err != nil {
		t.Fatal(err)
	}
	j, err := job.LoadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if j.Description == "" {
		t.Fatal("the example job has no description")
	}
}

// cue validate fails when policy.write covers the job's gate file or a module that it
// imports: the daemon runs them outside the sandbox (B4).
func TestValidateGateWrites(t *testing.T) {
	cwd := t.TempDir()
	for name, body := range map[string]string{
		"check.sh": "#!/bin/sh\necho '{}'\n", "a.gate.ts": "import { x } from \"./lib/util\";\n",
		"lib/util.ts": "export const x = 1;\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(cwd, name)), 0o755)
		if err := os.WriteFile(filepath.Join(cwd, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	job := func(gate, write string) string {
		return "version: 1\nskill: x\ncwd: " + cwd + "\ntrigger: {every: 5m}\ngate: " + gate +
			"\npolicy: {commands: [ls], write: [\"" + write + "\"]}\n"
	}
	lifecycleDir(t, map[string]string{
		"cmd.yaml":    job("{command: [./check.sh]}", "./**"),
		"ts.yaml":     job("{file: a.gate.ts}", "./lib/**"),
		"narrow.yaml": job("{command: [./check.sh]}", "./out/**"),
	})
	if code, out := validateOut(t, "job:cmd"); code == 0 || !strings.Contains(out, "✗ job:cmd is invalid") ||
		!strings.Contains(out, `policy.write "./**" covers `+filepath.Join(cwd, "check.sh")) {
		t.Errorf("a write over the gate command passed (%d):\n%s", code, out)
	}
	if code, out := validateOut(t, "job:ts"); code == 0 || !strings.Contains(out, filepath.Join(cwd, "lib", "util.ts")) {
		t.Errorf("a write over an imported module passed (%d):\n%s", code, out)
	}
	if code, out := validateOut(t, "job:narrow"); code != 0 || !strings.Contains(out, "✓ job:narrow is valid") {
		t.Errorf("a write beside the gate failed (%d):\n%s", code, out)
	}
}
