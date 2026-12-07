package gate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

const contribCue = "../../contrib/dev-cue"

// loadContribJob loads a job file the way the daemon does: with the lifecycle that lists it.
func loadContribJob(path string) (*job.Job, error) {
	return job.LoadNamed(filepath.Dir(path), strings.TrimSuffix(filepath.Base(path), ".yaml"))
}

// The build and spec-draft gates declare a card: kinds and refusals that Go accepts.
func TestContribGatesDeclareACard(t *testing.T) {
	needNode(t)
	for name, kinds := range map[string][]string{
		"build":      {"build", "fix", "ask", "revise", "nolog", "conflict", "merge"},
		"spec-draft": {"spec", "revise"},
	} {
		j, err := loadContribJob(filepath.Join(contribCue, name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		j.Cwd, _ = filepath.Abs(contribCue)
		ty, err := Describe(context.Background(), j, os.Environ())
		if err != nil {
			t.Fatalf("job:%s: %v", name, err)
		}
		if ty.Card == nil || len(ty.Card.Refuses) == 0 {
			t.Fatalf("job:%s declares no card: %+v", name, ty.Card)
		}
		var got []string
		for _, k := range ty.Card.Kinds {
			got = append(got, k.Name)
		}
		if !slices.Equal(got, kinds) {
			t.Errorf("job:%s kinds = %v, want %v", name, got, kinds)
		}
	}
}

// Each job in contrib/ loads and says what it does.
func TestContribJobsHaveADescription(t *testing.T) {
	for _, f := range []string{
		filepath.Join(contribCue, "spec-draft.yaml"),
		filepath.Join(contribCue, "build.yaml"),
		filepath.Join(contribCue, "review.yaml"),
		filepath.Join(contribCue, "auto-merge.yaml"),
	} {
		j, err := loadContribJob(f)
		if err != nil {
			t.Fatal(err)
		}
		if j.Description == "" {
			t.Errorf("%s has no description", f)
		}
	}
}

// The gates of the dev-cue jobs: their own tests, and each job file against its gate's
// types and the policy rules. The runs only read and change files; the gates' hooks do
// every write to git and GitHub.
func TestContribDevCueGates(t *testing.T) {
	node := needNode(t)
	// One node call for every test file: node runs the files in parallel, which takes about
	// as long as the slowest file instead of their sum.
	tests := []string{"lib.test.ts", "spec.test.ts", "build.test.ts", "app-token.test.ts", "review.test.ts", "plan.test.ts", "auto-merge.test.ts", "skills.test.ts"}
	cmd := exec.Command(node, append([]string{"--disable-warning=ExperimentalWarning", "--test"}, tests...)...)
	cmd.Dir = contribCue
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test %s: %v\n%s", strings.Join(tests, " "), err, out)
	}
	for _, c := range []struct{ job string }{
		{"spec-draft.yaml"}, {"build.yaml"}, {"review.yaml"}, {"triage.yaml"},
		{"council-prd.yaml"}, {"council-ux.yaml"}, {"council-engineering.yaml"},
	} {
		if c.job == "" {
			continue
		}
		j, err := loadContribJob(filepath.Join(contribCue, c.job))
		if err != nil {
			t.Fatal(err)
		}
		j.Cwd, _ = filepath.Abs(contribCue)
		ty, err := Describe(context.Background(), j, os.Environ())
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckVars(j, ty); err != nil {
			t.Fatalf("%s: the job's vars do not fit the gate: %v", c.job, err)
		}
		// The build and council gates also report progress (docs/specs/cue-6.2.md).
		wantHooks := "check,prepare,ended"
		if c.job == "build.yaml" || strings.HasPrefix(c.job, "council-") {
			wantHooks = "check,prepare,ended,progress"
		}
		if strings.Join(ty.Hooks, ",") != wantHooks {
			t.Fatalf("%s: hooks %v, want %s", c.job, ty.Hooks, wantHooks)
		}
		if len(j.Policy.Egress) > 0 || len(j.Policy.Hosts) > 0 || len(j.Policy.Env) > 0 || len(j.Policy.Write) > 0 {
			t.Fatalf("%s: the run must have no egress, hosts, env, or write paths: %+v", c.job, j.Policy)
		}
		for _, cmd := range j.Policy.Commands {
			w := strings.Fields(cmd)
			if strings.Contains(cmd, "push") || strings.Contains(cmd, "commit") || w[0] == "gh" || w[0] == "curl" || w[0] == "make" ||
				job.RefusedGo(w) != "" || job.IsRefusedCommand(cmd) {
				t.Fatalf("%s: the run must not get %q", c.job, cmd)
			}
		}
		// Only the council jobs may start subagents, and only general-purpose ones.
		council := strings.HasPrefix(c.job, "council-")
		if council != (len(j.Policy.Agents) > 0) || council && strings.Join(j.Policy.Agents, ",") != "general-purpose" {
			t.Fatalf("%s: agents %v", c.job, j.Policy.Agents)
		}
	}
	// The council jobs differ only in their stage.
	stages := map[string]bool{}
	for _, name := range []string{"council-prd.yaml", "council-ux.yaml", "council-engineering.yaml"} {
		j, err := loadContribJob(filepath.Join(contribCue, name))
		if err != nil {
			t.Fatal(err)
		}
		if j.Skill != "dev-council" || j.Gate.File != "council.gate.ts" {
			t.Fatalf("%s: skill %q, gate %q", name, j.Skill, j.Gate.File)
		}
		stages[fmt.Sprint(j.RawVars["stage"])] = true
	}
	if len(stages) != 3 || !stages["prd"] || !stages["ux"] || !stages["engineering"] {
		t.Fatalf("council stages %v", stages)
	}
}

// The review App's token (docs/specs/cue-17.2.md): only the hooks of the review job get it, no
// run gets it, and the three jobs that need the bot's user ID carry the same value.
func TestContribReviewTokenAndBotID(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(contribCue, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var jobs int
	for _, f := range files {
		// The lifecycle file lists the jobs; it is no job.
		if strings.HasSuffix(f, ".lifecycle.yaml") {
			continue
		}
		jobs++
		j, err := loadContribJob(f)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f)
		if slices.Contains(j.Policy.Env, "CUE_REVIEW_TOKEN") {
			t.Errorf("%s: policy.env holds CUE_REVIEW_TOKEN: %v", name, j.Policy.Env)
		}
		if has, want := slices.Contains(j.Gate.Env, "CUE_REVIEW_TOKEN"), name == "review.yaml"; has != want {
			t.Errorf("%s: gate.env %v, CUE_REVIEW_TOKEN in it: %v, want %v", name, j.Gate.Env, has, want)
		}
	}
	if jobs < 5 {
		t.Fatalf("found %d job files in %s", jobs, contribCue)
	}

	ids := map[string]string{}
	for _, name := range []string{"auto-merge.yaml", "review.yaml", "build.yaml"} {
		j, err := loadContribJob(filepath.Join(contribCue, name))
		if err != nil {
			t.Fatal(err)
		}
		id := strings.TrimSpace(fmt.Sprint(j.RawVars["review_bot_id"]))
		if id == "" || id == "<nil>" {
			t.Fatalf("%s: no review_bot_id", name)
		}
		for _, c := range id {
			if c < '0' || c > '9' {
				t.Fatalf("%s: review_bot_id %q is not digits only", name, id)
			}
		}
		ids[name] = id
		// The var fits the gate's types: the gate declares review_bot_id.
		j.Cwd, _ = filepath.Abs(contribCue)
		ty, err := Describe(context.Background(), j, os.Environ())
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckVars(j, ty); err != nil {
			t.Fatalf("%s: the job's vars do not fit the gate: %v", name, err)
		}
	}
	if ids["auto-merge.yaml"] != ids["review.yaml"] || ids["review.yaml"] != ids["build.yaml"] {
		t.Errorf("review_bot_id differs between the jobs: %v", ids)
	}
}

// Only the build job may research on the web: WebSearch, and WebFetch on the documentation
// sites that build.yaml lists. The guard still refuses every other site, a look-alike host,
// and the 21st outbound call of an item.
func TestContribOnlyBuildResearchesTheWeb(t *testing.T) {
	for _, name := range []string{"triage.yaml", "council-prd.yaml", "council-ux.yaml", "council-engineering.yaml", "spec-draft.yaml", "review.yaml"} {
		j, err := loadContribJob(filepath.Join(contribCue, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(j.Policy.Web) > 0 {
			t.Errorf("%s: web %v; only build may research", name, j.Policy.Web)
		}
	}
	j, err := loadContribJob(filepath.Join(contribCue, "build.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Policy.MaxEgress != 20 {
		t.Errorf("build max_egress %d, want 20", j.Policy.MaxEgress)
	}
	newCtx := func() *guard.Context {
		return &guard.Context{Policy: j.Policy, Items: 1, CurrentItem: "i1", EgressByItem: map[string]int{}}
	}
	fetch := func(ctx *guard.Context, u string) guard.Decision {
		return guard.Decide(guard.Call{Tool: "WebFetch", Input: map[string]any{"url": u, "prompt": "x"}}, ctx)
	}
	for _, u := range []string{
		"https://go.dev/doc/effective_go", "https://pkg.go.dev/time#Time.Round", "https://docs.github.com/en/rest",
		"https://www.freedesktop.org/software/systemd/man/latest/systemd.unit.html", "https://docs.typesafe.ai/models.md",
	} {
		if d := fetch(newCtx(), u); !d.Allow || !d.Egress {
			t.Errorf("%s refused: %+v", u, d)
		}
	}
	for _, u := range []string{
		"https://github.com/acme/notes", "https://raw.githubusercontent.com/acme/x/main/a.md", "https://gist.github.com/x/1",
		"https://evilgo.dev/", "https://go.dev.evil.example/", "https://example.com/?q=go.dev", "http://169.254.169.254/",
		"https://api.typesafe.ai/v1/systemone", "file:///etc/passwd", "go.dev",
	} {
		if d := fetch(newCtx(), u); d.Allow {
			t.Errorf("%s allowed: %+v", u, d)
		}
	}
	if d := guard.Decide(guard.Call{Tool: "WebSearch", Input: map[string]any{"query": "systemd OnFailure"}}, newCtx()); !d.Allow || !d.Egress {
		t.Errorf("WebSearch refused: %+v", d)
	}
	ctx := newCtx()
	for i := 0; i < 20; i++ {
		if d := fetch(ctx, "https://go.dev/ref/spec"); !d.Allow {
			t.Fatalf("call %d refused: %+v", i+1, d)
		}
	}
	if d := fetch(ctx, "https://go.dev/ref/spec"); d.Allow || d.Rule != "max_egress" {
		t.Errorf("call 21 %+v, want a max_egress refusal", d)
	}
}
