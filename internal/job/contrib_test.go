package job

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// No workflow runs on a GitHub-hosted macOS runner, and no job's runner is a variable that
// could name one: macOS minutes cost 10 times the Linux rate.
func TestWorkflowsRunOnlyOnUbuntu(t *testing.T) {
	files, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows: %v", err)
	}
	runsOn := regexp.MustCompile(`(?m)^\s*runs-on:\s*(.+)$`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range runsOn.FindAllStringSubmatch(string(b), -1) {
			if strings.TrimSpace(m[1]) != "ubuntu-latest" {
				t.Errorf("%s: runs-on: %s; every job runs on ubuntu-latest", filepath.Base(f), m[1])
			}
		}
		for i, l := range strings.Split(string(b), "\n") {
			if t2 := strings.TrimSpace(l); !strings.HasPrefix(t2, "#") && strings.Contains(strings.ToLower(l), "macos") {
				t.Errorf("%s:%d names macOS outside a comment: %s", filepath.Base(f), i+1, t2)
			}
		}
	}
}

// The dev-cue jobs take GitHub events from the forwarder (docs/specs/cue-11.2.md): each file
// loads with a trigger.webhook block and a 30 minute sweep, raises no error and no egress
// warning, and takes the events of its stage and no others.
func TestDevCueJobsTakeWebhooks(t *testing.T) {
	const dir = "../../contrib/dev-cue"
	main := map[string]any{"ref": "refs/heads/main"}
	branch := map[string]any{"ref": "refs/heads/cue/x"}
	review := map[string]any{"action": "submitted", "review": map[string]any{"state": "changes_requested"}, "pull_request": map[string]any{"number": 1}}
	cases := []struct {
		file   string
		takes  []string       // events that the job takes
		not    []string       // events that it filters out
		onMain map[string]any // a push payload on main
	}{
		{"triage.yaml", []string{"push", "pull_request_review"}, []string{"pull_request", "check_suite"}, main},
		{"spec-draft.yaml", []string{"push", "pull_request_review"}, []string{"pull_request", "check_suite"}, main},
		{"council-prd.yaml", []string{"push", "pull_request", "pull_request_review"}, []string{"check_suite"}, main},
		{"council-ux.yaml", []string{"push", "pull_request", "pull_request_review"}, []string{"check_suite"}, main},
		{"council-engineering.yaml", []string{"push", "pull_request", "pull_request_review"}, []string{"check_suite"}, main},
		{"build.yaml", []string{"pull_request", "pull_request_review", "check_suite"}, []string{"push"}, main},
		{"review.yaml", []string{"pull_request", "pull_request_review", "check_suite"}, []string{"push"}, main},
		{"auto-merge.yaml", []string{"pull_request", "pull_request_review", "check_suite"}, []string{"push"}, main},
	}
	// The sweep of each job in minutes. A job that is not here sweeps every 30m.
	every := map[string]float64{"auto-merge.yaml": 5}
	for _, c := range cases {
		j, err := LoadNamed(dir, strings.TrimSuffix(c.file, ".yaml"))
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		w := j.Trigger.Webhook
		if w == nil || j.Gate == nil {
			t.Errorf("%s: no trigger.webhook or no gate", c.file)
			continue
		}
		want := 30.0
		if m, ok := every[c.file]; ok {
			want = m
		}
		if j.Trigger.Every.D().Minutes() != want {
			t.Errorf("%s: every = %v, want %vm", c.file, j.Trigger.Every.D(), want)
		}
		if w.Secret != "github-hook" || w.Signature != SignatureGitHub {
			t.Errorf("%s: secret %q, signature %q", c.file, w.Secret, w.Signature)
		}
		if p := j.validateWebhook(); len(p) > 0 {
			t.Errorf("%s: %v", c.file, p)
		}
		for _, warn := range j.Warnings() {
			if strings.Contains(warn, "egress") {
				t.Errorf("%s: warns about egress: %s", c.file, warn)
			}
		}
		for _, ev := range c.takes {
			if ok, why := w.Match(ev, any(c.onMain)); !ok {
				t.Errorf("%s: filters out %s on main: %s", c.file, ev, why)
			}
		}
		for _, ev := range c.not {
			if ok, _ := w.Match(ev, any(c.onMain)); ok {
				t.Errorf("%s: takes %s", c.file, ev)
			}
		}
		// A push to another branch reaches a job with a ref filter only when it has none.
		_, filtersRef := w.When["ref"]
		if ok, _ := w.Match("push", any(branch)); ok && filtersRef {
			t.Errorf("%s: takes a push to another branch", c.file)
		}
		// A review that requests changes starts a revision. Its payload has no ref, so a job
		// that takes reviews must take this payload: a `when` on ref would drop it.
		if slices.Contains(c.takes, "pull_request_review") {
			if ok, why := w.Match("pull_request_review", any(review)); !ok {
				t.Errorf("%s: filters out a review that requests changes: %s", c.file, why)
			}
		}
	}
}

// Only the engineering and UX councils and the build job may run spikes (docs/specs/cue-13.2.md,
// and docs/specs/cue-21.md and cue-21.2.md for the UX council and the build job): each job file
// loads with its policy.spike, no interpreter is a command, and the spikes fit the job's time
// limit. The PRD council has no rule. The UX council and the build job may use `go build`
// with a spike, and with no flags.
func TestDevCueSpikeGrant(t *testing.T) {
	const dir = "../../contrib/dev-cue"
	grants := []struct {
		file    string
		timeout time.Duration
		max     int
	}{
		{"council-engineering", 5 * time.Minute, 3},
		{"council-ux", 2 * time.Minute, 6},
		{"build", 5 * time.Minute, 1},
	}
	for _, g := range grants {
		j, err := LoadNamed(dir, g.file)
		if err != nil {
			t.Fatal(err)
		}
		s := j.Policy.Spike
		if s == nil || s.Timeout.D() != g.timeout || s.Max != g.max {
			t.Fatalf("%s policy.spike = %+v, want %s and %d", g.file, s, g.timeout, g.max)
		}
		if total := time.Duration(s.Max) * s.Timeout.D(); total > j.Limit.Timeout.D() {
			t.Errorf("%s: %d spikes of %s are %s, over limit.timeout %s", g.file, s.Max, s.Timeout.D(), total, j.Limit.Timeout.D())
		}
		for _, c := range j.Policy.Commands {
			switch strings.Fields(c)[0] {
			case "sh", "bash", "zsh", "python", "python3", "node", "env", "cue", "claude":
				t.Errorf("%s: policy.commands has %q: the spike grant adds no interpreter", g.file, c)
			case "go":
				// Only council-ux and build compile code, and only with `go build`, `go vet`, and
				// `go version`: no flags, no `go run`, no `go test`.
				if (g.file != "council-ux" && g.file != "build") || (c != "go build" && c != "go vet" && c != "go version") {
					t.Errorf("%s: policy.commands has %q with a spike", g.file, c)
				}
			}
		}
	}
	j, err := LoadNamed(dir, "council-prd")
	if err != nil {
		t.Fatal(err)
	}
	if j.Policy.Spike != nil {
		t.Errorf("council-prd has policy.spike: %+v", j.Policy.Spike)
	}
}

// contrib/dev-cue ships dev-cue.lifecycle.yaml. It is valid, its six jobs get repo, clone,
// branch, and cwd from it, and review and auto-merge stay outside it.
func TestDevCueLifecycle(t *testing.T) {
	const dir = "../../contrib/dev-cue"
	lcs := LoadLifecycles(dir)
	if err := lcs.Errs["dev-cue"]; err != nil {
		t.Fatal(err)
	}
	l := lcs.OK["dev-cue"]
	if l == nil {
		t.Fatal("dev-cue.lifecycle.yaml does not load")
	}
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if problems := l.CheckHandovers(jobs); len(problems) > 0 {
		t.Errorf("handover problems: %v", problems)
	}
	if len(l.Stages) != 6 || l.Handovers() != 8 {
		t.Errorf("%d stages and %d handovers, want 6 and 8", len(l.Stages), l.Handovers())
	}
	home, _ := os.UserHomeDir()
	for _, n := range []string{"triage", "council-prd", "council-ux", "council-engineering", "spec-draft", "build"} {
		j := jobs[n]
		if j == nil {
			t.Errorf("job %s did not load", n)
			continue
		}
		if j.Lifecycle != "dev-cue" || j.Vars["repo"] != "victorfrederiknielsen/cue" || j.Vars["branch"] != "main" ||
			j.Vars["clone"] != "~/.local/share/cue-dev/cue" || j.Cwd != filepath.Join(home, ".local/share/cue-dev") {
			t.Errorf("%s: lifecycle %q, vars %v, cwd %q", n, j.Lifecycle, j.Vars, j.Cwd)
		}
		for _, k := range []string{"vars.repo", "vars.clone", "vars.branch", "cwd"} {
			if j.Origin[k] != "lifecycle" {
				t.Errorf("%s: origin[%s] = %q", n, k, j.Origin[k])
			}
		}
		if j.Vars["app_id"] == "" || j.Vars["max_revisions"] == "" {
			t.Errorf("%s lost app_id or max_revisions: %v", n, j.Vars)
		}
		if !slices.Contains(j.Gate.Env, "CUE_DEV_TOKEN") {
			t.Errorf("%s: gate.env = %v", n, j.Gate.Env)
		}
		// The lifecycle gives the limits, the App ID, and the gate token.
		for _, k := range []string{"limit.max_runs", "limit.max_items", "limit.max_attempts", "vars.app_id", "gate.env.CUE_DEV_TOKEN"} {
			if j.Origin[k] != "lifecycle" {
				t.Errorf("%s: origin[%s] = %q, want lifecycle", n, k, j.Origin[k])
			}
		}
	}
	if jobs["build"].Vars["max_revisions"] != "2" {
		t.Errorf("build max_revisions = %q", jobs["build"].Vars["max_revisions"])
	}
	for _, n := range []string{"review", "auto-merge"} {
		if jobs[n] == nil || jobs[n].Lifecycle != "" {
			t.Errorf("%s is not outside the lifecycle", n)
		}
	}
	// No job file repeats the shared values.
	for _, n := range []string{"triage", "council-prd", "council-ux", "council-engineering", "spec-draft", "build"} {
		b, err := os.ReadFile(filepath.Join(dir, n+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			for _, key := range []string{"repo:", "clone:", "branch:", "cwd:", "max_runs:", "max_items:", "max_attempts:", "app_id:"} {
				if strings.HasPrefix(strings.TrimSpace(line), key) {
					t.Errorf("%s.yaml still sets %s", n, key)
				}
			}
		}
	}
}

var update = flag.Bool("update", false, "rewrite the golden files")

// effective writes the merged policy, trigger, limits, gate env, and vars of one job as text.
// It leaves out Origin: a change of where a value comes from is not a change of the value.
func effective(name string, j *Job) string {
	var b strings.Builder
	fmt.Fprintf(&b, "== %s\n", name)
	line := func(key, value string) { fmt.Fprintf(&b, "%s=%s\n", key, value) }
	line("policy.read", strings.Join(j.Policy.Read, ", "))
	line("policy.write", strings.Join(j.Policy.Write, ", "))
	line("policy.commands", strings.Join(j.Policy.Commands, ", "))
	line("trigger.every", j.Trigger.Every.D().String())
	if w := j.Trigger.Webhook; w != nil {
		line("trigger.webhook.events", strings.Join(w.Events, ", "))
	}
	l := j.Limit
	line("limit.key", l.Key)
	line("limit.max_runs", strconv.Itoa(l.MaxRuns))
	line("limit.max_items", strconv.Itoa(l.MaxItems))
	line("limit.max_attempts", strconv.Itoa(l.MaxAttempts))
	line("limit.max_requeues", strconv.Itoa(l.MaxRequeues))
	line("limit.unreported", l.Unreported)
	line("limit.waiting_ttl", l.WaitingTTL.D().String())
	line("limit.timeout", l.Timeout.D().String())
	line("limit.max_cost", strconv.FormatFloat(l.MaxCost, 'f', -1, 64))
	line("limit.daily_cost", strconv.FormatFloat(l.DailyCost, 'f', -1, 64))
	line("limit.priority", l.Priority)
	line("limit.max_queue", strconv.Itoa(l.MaxQueue))
	if j.Gate != nil {
		line("gate.env", strings.Join(j.Gate.Env, ", "))
	}
	keys := make([]string, 0, len(j.Vars))
	for k := range j.Vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		line("vars."+k, j.Vars[k])
	}
	return b.String()
}

// The merged values of the 9 dev-cue jobs are in testdata/devcue-effective.golden. A change
// that only moves a value into the lifecycle file leaves the golden file as it is: it proves
// that the edit shares values and changes none. Run with -update to record a change on purpose.
func TestDevCueEffective(t *testing.T) {
	const dir = "../../contrib/dev-cue"
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	names := make([]string, 0, len(jobs))
	for n := range jobs {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) != 9 {
		t.Fatalf("%d jobs, want 9: %v", len(names), names)
	}
	var got strings.Builder
	for _, n := range names {
		got.WriteString(effective(n, jobs[n]))
	}
	path := filepath.Join("testdata", "devcue-effective.golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Errorf("merged values differ from %s\n--- got ---\n%s--- want ---\n%s", path, got.String(), want)
	}
}

// A YAML file from before this change, with a plain interval trigger, loads unchanged.
func TestOldTriggerLoadsUnchanged(t *testing.T) {
	j, err := LoadFile(write(t, "version: 1\nskill: x\ntrigger: { every: 5m }\npolicy: {commands: [ls]}\ngate: {file: g.ts}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Trigger.Webhook != nil || j.Trigger.Every.D().Minutes() != 5 {
		t.Errorf("trigger = %+v", j.Trigger)
	}
}
