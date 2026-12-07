package card

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

var update = flag.Bool("update", false, "rewrite the golden files of the card")

// buildJob holds the values of contrib/dev-cue/build.yaml that the card shows. The golden
// files do not depend on how the loader fills in defaults.
func buildJob() (*job.Job, *job.Stage, *job.Lifecycle) {
	j := &job.Job{
		Name:        "build",
		Description: "Builds each Ready task that has a spec, opens a PR that moves it to Done, and fixes the PR's CI.",
		Skill:       "build",
		Model:       "sonnet",
		Permission:  "auto",
		Gate:        &job.Gate{File: "build.gate.ts"},
		Policy: job.Policy{
			Read: []string{"~/.local/share/cue-dev/**", "~/go/pkg/mod/**"},
			Web: []string{"search", "go.dev", "nodejs.org", "developer.mozilla.org", "docs.github.com", "docs.anthropic.com",
				"docs.claude.com", "freedesktop.org", "man7.org", "developer.apple.com", "sqlite.org", "docs.typesafe.ai"},
			Commands: []string{"cd", "ls", "cat", "head", "tail", "wc", "grep", "git log", "git show", "git diff", "git status",
				"git grep", "git ls-files", "git rev-parse", "gofmt", "go build", "go vet", "go version"},
			Skills:    []string{"build"},
			MaxEgress: 20,
			Spike:     &job.SpikeRule{Timeout: job.Duration(5 * time.Minute), Max: 1},
		},
		Limit: job.Limit{MaxRuns: 2, MaxItems: 1, MaxAttempts: 2, Timeout: job.Duration(60 * time.Minute), MaxCost: 100, DailyCost: 300},
	}
	lc := &job.Lifecycle{Name: "dev-cue"}
	for _, n := range []string{"triage", "council-prd", "council-ux", "council-engineering", "spec-draft", "build"} {
		lc.Stages = append(lc.Stages, job.Stage{Job: n, Approve: "merge"})
	}
	lc.Stages[5].Approve = "review"
	return j, &lc.Stages[5], lc
}

// buildDecl is the card that contrib/dev-cue/build.gate.ts declares.
func buildDecl() *gate.CardDecl {
	d := &gate.CardDecl{}
	for _, k := range [][2]string{
		{"build", "the task is Ready on main and has a spec"},
		{"fix", "CI failed on the build PR, at that head; at most 3 rounds"},
		{"ask", "CI still fails after 3 fix rounds; the run asks the user"},
		{"revise", "a writer or the review job requested changes on the build PR"},
		{"conflict", "cue cannot merge main into the build PR; the run asks the user"},
		{"merge", "main conflicts with the build PR in text files; at most 3 rounds"},
	} {
		d.Kinds = append(d.Kinds, gate.CardKind{Name: k[0], Match: "^" + k[0] + "$", Starts: k[1]})
	}
	for i, r := range []string{
		"a file outside the allowed paths",
		"a line that looks like a secret",
		"a symlink change",
		"a file that is not regular text, or a name with a control character",
		"a file or a count over the limit",
		"a push over a commit that cue did not make",
		"a secret or a remote image in the summary",
	} {
		d.Refuses = append(d.Refuses, gate.CardRefuse{ID: fmt.Sprint("r", i), Prefix: "refused: ", Text: r})
	}
	return d
}

func golden(t *testing.T, name string, lines []string) {
	t.Helper()
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", name)
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs (run go test ./internal/card -update to rewrite it)\n got:\n%s\nwant:\n%s", name, got, want)
	}
}

func TestBuildCardGolden(t *testing.T) {
	j, st, lc := buildJob()
	c := Build(j, buildDecl(), st, lc)
	golden(t, "build.card", c.Lines(80, false))
	golden(t, "build.full.card", c.Lines(80, true))
}

// The card of a job file that cue loads: the contrib build job, with the lifecycle that lists it.
func TestContribBuildCard(t *testing.T) {
	j, err := job.LoadNamed("../../contrib/dev-cue", "build")
	if err != nil {
		t.Fatal(err)
	}
	var st *job.Stage
	lcs := job.LoadLifecycles("../../contrib/dev-cue")
	lc := lcs.For("build")
	if lc == nil {
		t.Fatal("no lifecycle lists build")
	}
	for i := range lc.Stages {
		if lc.Stages[i].Job == "build" {
			st = &lc.Stages[i]
		}
	}
	c := Build(j, buildDecl(), st, lc)
	if c.Name != "build" || c.Lifecycle != "dev-cue" || c.Stage != 6 || c.Stages != 6 || c.Approve != "review" || len(c.Then) != 0 || c.Skill != "build" {
		t.Errorf("card = %+v", c)
	}
	if len(c.Policy.Commands) == 0 || len(c.Policy.Web) == 0 || c.Limits.MaxRuns != 2 || c.Model != "sonnet" {
		t.Errorf("policy %+v, limits %+v, model %q", c.Policy, c.Limits, c.Model)
	}
}

func TestFallbackCards(t *testing.T) {
	j, st, lc := buildJob()
	// A gate with no declaration: the card says which parts are not declared.
	lines := Build(j, nil, st, lc).Lines(80, false)
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"ITEMS      the gate does not declare its kinds",
		"PASS       the gate does not declare its refusals",
		"RUN        skill build · sonnet · auto",
		"  approve  review",
		"LIMITS     2 runs · 1 item · 2 attempts · 60m · $100.00 each · $300.00 a day",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no declaration: no line %q in:\n%s", want, text)
		}
	}
	// A job with no gate and no lifecycle.
	j.Gate = nil
	text = strings.Join(Build(j, nil, nil, nil).Lines(80, false), "\n")
	for _, want := range []string{
		"ITEMS      the job has no gate",
		"PASS       the job has no gate, so no hook refuses a result",
		"  approve  not known: no lifecycle lists this job",
		"HAND-OVER  no lifecycle lists this job",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no gate: no line %q in:\n%s", want, text)
		}
	}
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Contains(first, "stage") {
		t.Errorf("a job with no lifecycle has a stage in its header: %q", first)
	}
}

func TestManyKindsKeepTheCardOnOneScreen(t *testing.T) {
	j, st, lc := buildJob()
	d := buildDecl()
	for i := 0; i < 5; i++ {
		d.Kinds = append(d.Kinds, gate.CardKind{Name: fmt.Sprint("extra", i), Match: "x", Starts: "an extra kind"})
	}
	c := Build(j, d, st, lc)
	lines := c.Lines(80, false)
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "  +7 more kinds") || len(lines) > MaxLines {
		t.Errorf("%d lines; want +7 more kinds and at most %d lines:\n%s", len(lines), MaxLines, text)
	}
	// Exactly 5 kinds show all five.
	d.Kinds = d.Kinds[:5]
	text = strings.Join(Build(j, d, st, lc).Lines(80, false), "\n")
	if strings.Contains(text, "more kinds") || !strings.Contains(text, "  conflict ") {
		t.Errorf("5 kinds:\n%s", text)
	}
	// The full card has every kind.
	if full := strings.Join(c.Lines(80, true), "\n"); !strings.Contains(full, "extra4") || strings.Contains(full, "more kinds") {
		t.Errorf("full card:\n%s", full)
	}
}

func TestLongTextIsCutAtTheWidth(t *testing.T) {
	j, st, lc := buildJob()
	j.Description = strings.Repeat("long ", 60)
	d := buildDecl()
	d.Refuses[0].Text = strings.Repeat("a very long refusal ", 30)
	d.Kinds[0].Starts = strings.Repeat("long-sentence-", 30)
	c := Build(j, d, st, lc)
	for _, width := range []int{80, 100, 132} {
		for _, full := range []bool{false, true} {
			lines := c.Lines(width, full)
			for _, l := range lines {
				if n := utf8.RuneCountInString(l); n > width {
					t.Errorf("width %d full %v: a line has %d columns: %q", width, full, n, l)
				}
			}
			if !full && len(lines) > MaxLines {
				t.Errorf("width %d: %d lines", width, len(lines))
			}
		}
	}
	if !strings.Contains(c.Lines(80, false)[0], "…") {
		t.Errorf("the header does not cut the description: %q", c.Lines(80, false)[0])
	}
	// Each declared string stops at 200 characters.
	if n := utf8.RuneCountInString(c.Kinds[0].Starts); n != 200 {
		t.Errorf("a declared string has %d characters, want 200", n)
	}
}

func TestControlCharactersDoNotReachTheCard(t *testing.T) {
	j, st, lc := buildJob()
	j.Description = "a \x1b[31mred\x1b[0m job\x07"
	d := buildDecl()
	d.Kinds[0].Name = "bu\x1b]0;title\x07ild"
	d.Kinds[0].Starts = "starts\x1b[2Jwith\nnewline\x00and\x1b[ a broken code"
	d.Refuses[0].Text = "a \x1b[1mbold\x1b[0m refusal\r\n\x7f"
	c := Build(j, d, st, lc)
	for _, full := range []bool{false, true} {
		text := strings.Join(c.Lines(80, full), "\n")
		for _, r := range text {
			if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)) {
				t.Errorf("full %v: control character %q in:\n%s", full, r, text)
			}
		}
		if strings.Contains(text, "\x1b[") {
			t.Errorf("full %v: an escape sequence reached the card:\n%s", full, text)
		}
	}
	if got := c.Kinds[0].Name; got != "build" {
		t.Errorf("kind name = %q", got)
	}
	if got := c.Description; got != "a red job" {
		t.Errorf("description = %q", got)
	}
	b, err := json.Marshal(c)
	if err != nil || strings.Contains(string(b), `\u001b`) {
		t.Errorf("the JSON holds an escape: %v %s", err, b)
	}
}

// Every contrib job gets a card of at most 22 lines at 80 columns, with and without a declaration.
func TestEveryContribJobFitsOneScreen(t *testing.T) {
	jobs, errs := job.Load("../../contrib/dev-cue")
	if len(errs) > 0 {
		t.Fatalf("jobs do not load: %v", errs)
	}
	if len(jobs) == 0 {
		t.Fatal("no jobs")
	}
	for name, j := range jobs {
		for _, d := range []*gate.CardDecl{nil, buildDecl()} {
			lines := Build(j, d, nil, nil).Lines(80, false)
			if len(lines) > MaxLines {
				t.Errorf("job:%s: %d lines", name, len(lines))
			}
			for _, l := range lines {
				if n := utf8.RuneCountInString(l); n > 80 {
					t.Errorf("job:%s: a line has %d columns: %q", name, n, l)
				}
			}
		}
	}
}
