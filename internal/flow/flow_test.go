package flow

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

var update = flag.Bool("update", false, "rewrite the golden file")

const devCueDir = "../../contrib/dev-cue"

// devCueView builds the view of the dev-cue lifecycle from the real files in contrib/dev-cue: the
// stages from the lifecycle file, and the kinds from the types of each gate that node reads. It
// skips the test when node is not in PATH.
func devCueView(t *testing.T) daemon.LifecycleView {
	t.Helper()
	env := os.Environ()
	if _, _, err := gate.FindNode(env); err != nil {
		t.Skipf("no usable node: %v", err)
	}
	lcs := job.LoadLifecycles(devCueDir)
	if err := lcs.Errs["dev-cue"]; err != nil {
		t.Fatal(err)
	}
	l := lcs.OK["dev-cue"]
	if l == nil {
		t.Fatal("dev-cue.lifecycle.yaml does not load")
	}
	jobs, errs := job.Load(devCueDir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	abs, err := filepath.Abs(devCueDir)
	if err != nil {
		t.Fatal(err)
	}
	lv := daemon.LifecycleView{Name: l.Name, Jobs: l.Jobs()}
	for i, s := range l.Stages {
		sv := daemon.StageView{Job: s.Job, Stage: i + 1, Approve: s.Approve, Then: s.Then}
		j := *jobs[s.Job]
		if j.Gate != nil && j.Gate.ProtocolVersion() == 2 {
			// The lifecycle sets the cwd to the clone of the user. The gate files are here.
			j.Cwd = abs
			j.Name = "flowtest-" + s.Job
			t.Cleanup(func() { gate.ForgetTypes(j.Name) })
			ty, err := gate.Describe(context.Background(), &j, env)
			if err != nil {
				t.Fatalf("describe %s: %v", s.Job, err)
			}
			for _, k := range gate.Kinds(ty) {
				sv.Kinds = append(sv.Kinds, daemon.KindView{Name: k.Name, Doc: k.Doc})
			}
		}
		lv.Stages = append(lv.Stages, sv)
	}
	return lv
}

// devCueJobs gives each job of the dev-cue lifecycle a state and counts.
func devCueJobs() []daemon.JobView {
	return []daemon.JobView{
		{Name: "triage", Loaded: true, Counts: map[string]int{store.Waiting: 1}},
		{Name: "council-prd", Loaded: true},
		{Name: "council-ux", Loaded: true},
		{Name: "council-engineering", Loaded: true, Running: []string{"r1"}},
		{Name: "spec-draft", Loaded: true},
		{Name: "build", Loaded: true, Queued: 2, Counts: map[string]int{store.Stuck: 1},
			State: store.JobState{Holds: map[string]string{"budget": "over"}}},
	}
}

func plain(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Plain() + "\n")
	}
	return b.String()
}

// The golden file comes from the real lifecycle and job files, so a changed then, approve, or
// gate changes the graph and fails the test with no second edit.
func TestGraphOfDevCue(t *testing.T) {
	lv := devCueView(t)
	got := plain(Graph(lv, devCueJobs(), 80))
	path := filepath.Join("testdata", "dev-cue.golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the graph differs from %s\n--- got ---\n%s--- want ---\n%s", path, got, want)
	}
	// No line is wider than 80 columns, and none is wider than 60 columns at width 60.
	for _, w := range []int{80, 60} {
		for _, l := range Graph(lv, devCueJobs(), w) {
			if n := lipgloss.Width(l.Plain()); n > w {
				t.Errorf("width %d: a line is %d columns: %q", w, n, l.Plain())
			}
		}
	}
	// The count of hand-overs in the graph is the count of the lifecycle.
	if n := strings.Count(got, "→ ") - strings.Count(got, "→ end"); n != 8 {
		t.Errorf("%d hand-over lines, want 8", n)
	}
}

func TestJobGlyph(t *testing.T) {
	cases := []struct {
		name string
		j    daemon.JobView
		want string
		role string
	}{
		{"not loaded", daemon.JobView{}, "✗", RoleProblem},
		{"hold", daemon.JobView{Loaded: true, State: store.JobState{Holds: map[string]string{"budget": "x"}}}, "▲", RoleProblem},
		{"condition", daemon.JobView{Loaded: true, State: store.JobState{Conditions: map[string]string{"cwd": "x"}}}, "▲", RoleProblem},
		{"paused", daemon.JobView{Loaded: true, State: store.JobState{Paused: true}}, "⏸", RoleGlyph},
		{"waits", daemon.JobView{Loaded: true, Counts: map[string]int{store.Waiting: 1}}, "?", RoleWait},
		{"runs", daemon.JobView{Loaded: true, Running: []string{"r1"}}, Spinner, RoleRun},
		{"calm", daemon.JobView{Loaded: true}, "●", RoleGlyph},
		// The first rule that matches wins.
		{"hold and paused", daemon.JobView{Loaded: true, State: store.JobState{Paused: true, Holds: map[string]string{"budget": "x"}}}, "▲", RoleProblem},
		{"paused and waits", daemon.JobView{Loaded: true, State: store.JobState{Paused: true}, Counts: map[string]int{store.Waiting: 1}}, "⏸", RoleGlyph},
		{"waits and runs", daemon.JobView{Loaded: true, Running: []string{"r1"}, Counts: map[string]int{store.Waiting: 1}}, "?", RoleWait},
	}
	for _, c := range cases {
		if g, r := JobGlyph(c.j); g != c.want || r != c.role {
			t.Errorf("%s: JobGlyph = %q, %q; want %q, %q", c.name, g, r, c.want, c.role)
		}
	}
}

func twoStages() daemon.LifecycleView {
	return daemon.LifecycleView{Name: "flow", Jobs: []string{"a", "b"}, Stages: []daemon.StageView{
		{Job: "a", Stage: 1, Approve: "merge", Then: []string{"b"}},
		{Job: "b", Stage: 2, Approve: "none"},
	}}
}

// A view from an older daemon has no kinds: it draws with no error and no kind line.
func TestGraphWithNoKinds(t *testing.T) {
	got := plain(Graph(twoStages(), nil, 80))
	if strings.Contains(got, "↺") {
		t.Errorf("a kind line without kinds:\n%s", got)
	}
	want := "✗ 1 a    merge   —\n    → b    after you merge its PR\n✗ 2 b    none    —\n    → end  after the run ends\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestGraphStripsEscapesFromDocs(t *testing.T) {
	lv := twoStages()
	lv.Stages[0].Kinds = []daemon.KindView{
		{Name: "x\x1b[2J", Doc: "red \x1b[31mtext\x1b[0m\x1b]0;title\x07 and \x07bell\r\nnext\x7f"},
		{Name: "y", Doc: "\x1b[H\x1b[2Jclear"},
	}
	got := plain(Graph(lv, nil, 80))
	if strings.ContainsAny(got, "\x1b\x07\r\x7f") {
		t.Errorf("a control character stays: %q", got)
	}
	for _, want := range []string{"↺ x  red text and bell next", "↺ y  clear"} {
		if !strings.Contains(got, want) {
			t.Errorf("the graph lacks %q:\n%s", want, got)
		}
	}
}

func TestGraphCountsAndDash(t *testing.T) {
	lv := twoStages()
	jobs := []daemon.JobView{
		{Name: "a", Loaded: true, Running: []string{"r1", "r2"}, Queued: 3, Counts: map[string]int{store.Waiting: 1, store.Stuck: 2, store.Unsure: 1}},
		{Name: "b", Loaded: true, Counts: map[string]int{store.Done: 5}},
	}
	got := plain(Graph(lv, jobs, 80))
	if !strings.Contains(got, "merge   2 running · 1 waits for you · 3 queued · 3 stuck\n") {
		t.Errorf("counts of a:\n%s", got)
	}
	if !strings.Contains(got, "● 2 b    none    —\n") {
		t.Errorf("a node with no counts has no dash:\n%s", got)
	}
}

// A lifecycle with a problem has a problem line, the nodes, and no edge and no kind line.
func TestGraphWithProblems(t *testing.T) {
	lv := twoStages()
	lv.Problems = []string{"stage \"a\" hands over to \"zz\": no such job"}
	for i := range lv.Stages {
		lv.Stages[i].Approve, lv.Stages[i].Then = "", nil
	}
	lines := Graph(lv, nil, 80)
	got := plain(lines)
	if strings.Contains(got, "→") || strings.Contains(got, "↺") {
		t.Errorf("a problem lifecycle has edges:\n%s", got)
	}
	if !strings.HasPrefix(got, "▲ lifecycle: stage \"a\" hands over") || len(lines) != 3 || lines[0][0].Role != RoleProblem {
		t.Errorf("got:\n%s", got)
	}
}

// A line that is too wide loses the end of its doc first, then of its edge text. It never loses
// a name, an arrow, or a count.
func TestGraphCutsDocThenEdge(t *testing.T) {
	lv := daemon.LifecycleView{Name: "flow", Stages: []daemon.StageView{
		{Job: "alpha", Stage: 1, Approve: "merge", Then: []string{"beta"},
			Kinds: []daemon.KindView{{Name: "k", Doc: "one two three four five six"}}},
		{Job: "beta", Stage: 2, Approve: "review"},
	}}
	for w := 12; w <= 50; w++ {
		for _, l := range Graph(lv, nil, w) {
			text := l.Plain()
			if strings.Contains(text, "↺") && !strings.HasPrefix(text, "    ↺ k  ") {
				t.Errorf("width %d: the kind line lost its name: %q", w, text)
			}
			if strings.Contains(text, "→") && !strings.Contains(text, "→ beta") && !strings.Contains(text, "→ end") {
				t.Errorf("width %d: the hand-over lost its target: %q", w, text)
			}
		}
	}
	got := plain(Graph(lv, nil, 30))
	for _, want := range []string{"    ↺ k  one two three four…\n", "    → beta   after you merge…\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("width 30 lacks %q:\n%s", want, got)
		}
	}
	// A line that cannot fit stays as it is.
	for _, l := range Graph(lv, nil, 5) {
		if !strings.HasPrefix(l.Plain(), "✗") && !strings.HasPrefix(l.Plain(), "    ") {
			t.Errorf("unexpected line %q", l.Plain())
		}
	}
}

func TestEdgeText(t *testing.T) {
	for approve, want := range map[string]string{
		"merge": "after you merge its PR", "review": "after a review passes", "none": "after the run ends",
	} {
		if got := EdgeText(approve); got != want {
			t.Errorf("EdgeText(%q) = %q, want %q", approve, got, want)
		}
	}
}
