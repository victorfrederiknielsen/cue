package job

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A job with a gate and a trigger, and one that starts only by hand.
const (
	gatedJob = "version: 1\nskill: x\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\ngate: {file: g.ts}\n"
	plainJob = "version: 1\nskill: x\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\n"
	// manualJob has no every, cron, or webhook: only a person starts it.
	manualJob = "version: 1\nskill: x\nparams: {n: {}}\nitem_id: \"{n}\"\npolicy: {commands: [ls]}\n"
	// pushJob starts on a webhook that takes only pull_request events.
	prOnlyJob = "version: 1\nskill: x\ntrigger: {webhook: {secret: s, signature: github, events: [pull_request]}}\npolicy: {commands: [ls]}\n"
)

// lcDir writes files (name to body) into a new jobs folder and returns it.
func lcDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const okLifecycle = `version: 1
name: flow
description: Two jobs
vars:
  repo: acme/x
  branch: main
cwd: /srv/work
stages:
  - job: a
    approve: merge
    then: [b]
  - job: b
    approve: none
    then: []
`

func TestLifecycleLoadRules(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string // a part of the load failure of lifecycle "flow", or "" for none
	}{
		{"valid", map[string]string{"flow.lifecycle.yaml": okLifecycle, "a.yaml": gatedJob, "b.yaml": plainJob}, ""},
		{"version", map[string]string{"flow.lifecycle.yaml": strings.Replace(okLifecycle, "version: 1", "version: 3", 1), "a.yaml": gatedJob, "b.yaml": plainJob}, "version must be 1 or 2"},
		{"name", map[string]string{"flow.lifecycle.yaml": strings.Replace(okLifecycle, "name: flow", "name: other", 1), "a.yaml": gatedJob, "b.yaml": plainJob}, `name "other" must equal the file name "flow"`},
		{"unknown key", map[string]string{"flow.lifecycle.yaml": okLifecycle + "bogus: 1\n", "a.yaml": gatedJob, "b.yaml": plainJob}, "field bogus not found"},
		{"unknown job", map[string]string{"flow.lifecycle.yaml": okLifecycle, "a.yaml": gatedJob}, `stage "b": no job file b.yaml`},
		{"job twice", map[string]string{"flow.lifecycle.yaml": okLifecycle + "  - job: a\n    approve: merge\n", "a.yaml": gatedJob, "b.yaml": plainJob}, `job "a" appears twice`},
		{"bad approve", map[string]string{"flow.lifecycle.yaml": strings.Replace(okLifecycle, "approve: none", "approve: maybe", 1), "a.yaml": gatedJob, "b.yaml": plainJob}, "approve must be merge, review, or none"},
		{"bad secret", map[string]string{"flow.lifecycle.yaml": okLifecycle + "secrets: [not a name]\n", "a.yaml": gatedJob, "b.yaml": plainJob}, "is not an environment variable name"},
		{"no stages", map[string]string{"flow.lifecycle.yaml": "version: 1\nname: flow\n"}, "stages must list at least one job"},
		{"job in two lifecycles", map[string]string{
			"flow.lifecycle.yaml": okLifecycle, "other.lifecycle.yaml": strings.Replace(okLifecycle, "name: flow", "name: other", 1),
			"a.yaml": gatedJob, "b.yaml": plainJob}, `job "a" is also in lifecycle other`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lcs := LoadLifecycles(lcDir(t, c.files))
			err := lcs.Errs["flow"]
			if c.want == "" {
				if err != nil || lcs.OK["flow"] == nil {
					t.Fatalf("flow: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("flow error = %v, want %q", err, c.want)
			}
			if lcs.OK["flow"] != nil || lcs.For("a") != nil {
				t.Error("a broken lifecycle gives shared values")
			}
		})
	}
}

func TestLifecycleHandoverRules(t *testing.T) {
	with := func(stages string) string {
		return "version: 1\nname: flow\nstages:\n" + stages
	}
	cases := []struct {
		name   string
		files  map[string]string
		stages string
		want   string // a part of a problem, or "" for none
	}{
		{"valid", map[string]string{"a.yaml": gatedJob, "b.yaml": plainJob},
			"  - {job: a, approve: merge, then: [b]}\n  - {job: b, approve: none}\n", ""},
		{"unknown target with a hint", map[string]string{"a.yaml": gatedJob, "build.yaml": plainJob},
			"  - {job: a, approve: merge, then: [bild]}\n  - {job: build, approve: none}\n", `stage "a" hands over to "bild": no such job; did you mean "build"?`},
		{"unknown target without a hint", map[string]string{"a.yaml": gatedJob, "b.yaml": plainJob},
			"  - {job: a, approve: merge, then: [zzzzzz]}\n  - {job: b, approve: none}\n", `no such job`},
		{"target comes earlier", map[string]string{"a.yaml": gatedJob, "b.yaml": gatedJob},
			"  - {job: a, approve: merge}\n  - {job: b, approve: merge, then: [a]}\n", "it must come later"},
		{"target is the job itself", map[string]string{"a.yaml": gatedJob},
			"  - {job: a, approve: merge, then: [a]}\n", "it must come later"},
		{"manual target", map[string]string{"a.yaml": gatedJob, "b.yaml": manualJob},
			"  - {job: a, approve: merge, then: [b]}\n  - {job: b, approve: none}\n", `hands over to "b": its trigger has no every`},
		{"webhook without push", map[string]string{"a.yaml": gatedJob, "b.yaml": prOnlyJob},
			"  - {job: a, approve: merge, then: [b]}\n  - {job: b, approve: none}\n", `hands over to "b"`},
		{"approve none with a gate", map[string]string{"a.yaml": gatedJob},
			"  - {job: a, approve: none}\n", "approve none needs a job with no gate"},
		{"approve merge without a gate", map[string]string{"a.yaml": plainJob},
			"  - {job: a, approve: review}\n", "approve review needs a job with a gate"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := c.files
			files["flow.lifecycle.yaml"] = with(c.stages)
			dir := lcDir(t, files)
			lcs := LoadLifecycles(dir)
			l := lcs.OK["flow"]
			if l == nil {
				t.Fatalf("flow does not load: %v", lcs.Errs["flow"])
			}
			jobs, errs := Load(dir)
			if len(errs) > 0 {
				t.Fatalf("a job does not load: %v", errs)
			}
			got := strings.Join(l.CheckHandovers(jobs), "\n")
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("problems = %q, want %q", got, c.want)
			}
		})
	}
	t.Run("counts", func(t *testing.T) {
		dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": okLifecycle, "a.yaml": gatedJob, "b.yaml": plainJob})
		l := LoadLifecycles(dir).OK["flow"]
		if len(l.Stages) != 2 || l.Handovers() != 1 {
			t.Errorf("stages %d, handovers %d", len(l.Stages), l.Handovers())
		}
	})
}

func TestLifecycleMerge(t *testing.T) {
	lc := `version: 1
name: flow
vars: {repo: acme/x, branch: main, tags: [a, b]}
cwd: ~/shared
secrets: [TOKEN_A, TOKEN_B]
stages:
  - {job: gated, approve: merge}
  - {job: own, approve: merge}
  - {job: nogate, approve: none}
`
	own := "version: 1\nskill: x\nargs: \"{repo}\"\ncwd: /own\nvars: {repo: mine}\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\ngate: {file: g.ts, env: [TOKEN_B, TOKEN_C]}\n"
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": lc, "gated.yaml": gatedJob, "own.yaml": own, "nogate.yaml": plainJob})
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	g := jobs["gated"]
	if g.Lifecycle != "flow" || g.Vars["repo"] != "acme/x" || g.Vars["branch"] != "main" || g.Vars["tags"] != "a,b" {
		t.Errorf("gated: lifecycle %q vars %v", g.Lifecycle, g.Vars)
	}
	home, _ := os.UserHomeDir()
	if g.Cwd != filepath.Join(home, "shared") {
		t.Errorf("gated cwd = %q", g.Cwd)
	}
	if !reflect.DeepEqual(g.Gate.Env, []string{"TOKEN_A", "TOKEN_B"}) {
		t.Errorf("gated gate.env = %v", g.Gate.Env)
	}
	wantOrigin := map[string]string{"vars.repo": "lifecycle", "vars.branch": "lifecycle", "cwd": "lifecycle", "gate.env.TOKEN_A": "lifecycle"}
	for k, v := range wantOrigin {
		if g.Origin[k] != v {
			t.Errorf("gated origin[%s] = %q, want %q", k, g.Origin[k], v)
		}
	}

	o := jobs["own"]
	if o.Vars["repo"] != "mine" || o.Vars["branch"] != "main" || o.Cwd != "/own" {
		t.Errorf("own: vars %v cwd %q", o.Vars, o.Cwd)
	}
	if !reflect.DeepEqual(o.Gate.Env, []string{"TOKEN_B", "TOKEN_C", "TOKEN_A"}) {
		t.Errorf("own gate.env = %v (no duplicate, the job's names first)", o.Gate.Env)
	}
	for k, v := range map[string]string{
		"vars.repo": "job", "hides.vars.repo": "acme/x", "vars.branch": "lifecycle", "cwd": "job", "hides.cwd": "~/shared",
		"gate.env.TOKEN_B": "job", "gate.env.TOKEN_A": "lifecycle",
	} {
		if o.Origin[k] != v {
			t.Errorf("own origin[%s] = %q, want %q", k, o.Origin[k], v)
		}
	}

	// A job without a gate gets no secret (attack input 4).
	n := jobs["nogate"]
	if n.Gate != nil {
		t.Errorf("nogate has a gate: %+v", n.Gate)
	}
	for k := range n.Origin {
		if strings.HasPrefix(k, "gate.env.") {
			t.Errorf("nogate origin has %s", k)
		}
	}
}

// A directory with no lifecycle file loads the same jobs as LoadFile, field by field, and a job
// that no lifecycle lists does not change when a lifecycle file exists.
func TestLifecycleLeavesOtherJobsAlone(t *testing.T) {
	files := map[string]string{"a.yaml": gatedJob, "b.yaml": plainJob, "c.yaml": gatedJob}
	dir := lcDir(t, files)
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for name := range files {
		old, err := LoadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(old, jobs[strings.TrimSuffix(name, ".yaml")]) {
			t.Errorf("%s differs from LoadFile", name)
		}
		if old.Lifecycle != "" || old.Origin != nil {
			t.Errorf("%s has lifecycle data: %q %v", name, old.Lifecycle, old.Origin)
		}
	}

	lc := "version: 1\nname: flow\nvars: {repo: acme/x}\nsecrets: [TOKEN_A]\ncwd: /srv\nstages:\n  - {job: a, approve: merge}\n"
	dir2 := lcDir(t, map[string]string{"a.yaml": gatedJob, "b.yaml": plainJob, "c.yaml": gatedJob, "flow.lifecycle.yaml": lc})
	with, errs := Load(dir2)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, ok := with["flow.lifecycle"]; ok || len(with) != 3 {
		t.Errorf("the lifecycle file loads as a job: %v", with)
	}
	for _, n := range []string{"b", "c"} {
		old, _ := LoadFile(filepath.Join(dir2, n+".yaml"))
		if !reflect.DeepEqual(old, with[n]) {
			t.Errorf("job %s changed by a lifecycle that does not list it", n)
		}
	}
}

// Attack inputs 1 and 2: a lifecycle that names a policy, limit, gate, trigger, command,
// harness, or mcp_servers key is a load failure, and the jobs that it lists do not load.
func TestLifecycleRefusesPolicyKeys(t *testing.T) {
	for _, extra := range []string{
		"policy: {commands: [rm], write: [\"/**\"]}\n", "mcp_servers: {x: {command: y}}\n",
		"command: [sh]\n", "harness: exec\n", "gate: {env: [X]}\n", "trigger: {every: 1m}\n",
	} {
		dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": okLifecycle + extra, "a.yaml": gatedJob, "b.yaml": plainJob})
		lcs := LoadLifecycles(dir)
		key := strings.SplitN(extra, ":", 2)[0]
		if err := lcs.Errs["flow"]; err == nil || !strings.Contains(err.Error(), "field "+key+" not found") {
			t.Errorf("%s: error = %v", key, err)
		}
		jobs, errs := Load(dir)
		if len(jobs) != 0 || errs["a"] == nil || errs["b"] == nil {
			t.Errorf("%s: jobs %v errs %v", key, jobs, errs)
		}
		// The job's own policy is unchanged when the file is read alone.
		j, err := LoadFile(filepath.Join(dir, "a.yaml"))
		if err != nil || len(j.Policy.Commands) != 1 || j.Policy.Commands[0] != "ls" || len(j.Policy.Write) != 0 {
			t.Errorf("%s: job policy %+v, err %v", key, j.Policy, err)
		}
	}
}

// Attack input 6: two lifecycles list one job, and one has a wider secrets list. Both fail,
// and the job gets neither list.
func TestLifecycleTwoClaimsGiveNothing(t *testing.T) {
	a := "version: 1\nname: one\nsecrets: [TOKEN_A]\nstages:\n  - {job: a, approve: merge}\n"
	b := "version: 1\nname: two\nsecrets: [TOKEN_A, TOKEN_WIDE]\nstages:\n  - {job: a, approve: merge}\n"
	dir := lcDir(t, map[string]string{"one.lifecycle.yaml": a, "two.lifecycle.yaml": b, "a.yaml": gatedJob})
	lcs := LoadLifecycles(dir)
	for _, n := range []string{"one", "two"} {
		if err := lcs.Errs[n]; err == nil || !strings.Contains(err.Error(), `job "a" is also in lifecycle`) {
			t.Errorf("%s: %v", n, err)
		}
	}
	if lcs.For("a") != nil {
		t.Error("the job has a lifecycle")
	}
	if _, errs := Load(dir); errs["a"] == nil {
		t.Error("the job loads")
	}
	j, _ := LoadFile(filepath.Join(dir, "a.yaml"))
	if len(j.Gate.Env) != 0 {
		t.Errorf("gate.env = %v", j.Gate.Env)
	}
}

// Attack input 5: a shared var is data, as in a job file. The loader keeps it as it is.
func TestLifecycleVarsAreData(t *testing.T) {
	lc := "version: 1\nname: flow\nvars: {repo: \"x; rm -rf ~\", clone: \"../../..\"}\nstages:\n  - {job: a, approve: merge}\n"
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": lc, "a.yaml": gatedJob})
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if jobs["a"].Vars["repo"] != "x; rm -rf ~" || jobs["a"].Vars["clone"] != "../../.." {
		t.Errorf("vars = %v", jobs["a"].Vars)
	}
	// The same vars in the job file give the same job policy.
	own := strings.Replace(gatedJob, "trigger", "vars: {repo: \"x; rm -rf ~\", clone: \"../../..\"}\ntrigger", 1)
	j, err := LoadFile(write(t, own))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(j.Policy, jobs["a"].Policy) || !reflect.DeepEqual(j.Vars, jobs["a"].Vars) {
		t.Error("a shared var changes the policy or the vars of the job")
	}
}

// Attack input 8: a lifecycle file that is a symlink to a file outside the jobs folder loads
// as a lifecycle file, as a symlinked job file loads today.
func TestLifecycleSymlinkReadsLikeAJobFile(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "real.yaml")
	lc := "version: 1\nname: flow\nvars: {repo: acme/x}\nstages:\n  - {job: a, approve: merge}\n"
	if err := os.WriteFile(outside, []byte(lc), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := lcDir(t, map[string]string{"a.yaml": gatedJob})
	if err := os.Symlink(outside, filepath.Join(dir, "flow.lifecycle.yaml")); err != nil {
		t.Skip("no symlinks: ", err)
	}
	// A symlinked job file loads the same way.
	if err := os.Symlink(filepath.Join(dir, "a.yaml"), filepath.Join(dir, "linked.yaml")); err != nil {
		t.Fatal(err)
	}
	jobs, errs := Load(dir)
	if len(errs) > 0 || jobs["linked"] == nil {
		t.Fatalf("a symlinked job file: %v", errs)
	}
	if jobs["a"] == nil || jobs["a"].Lifecycle != "flow" || jobs["a"].Vars["repo"] != "acme/x" {
		t.Errorf("a symlinked lifecycle file is not read: %+v", jobs["a"])
	}
}

func TestLifecycleListedJobsOfABrokenFile(t *testing.T) {
	// The strict decode fails on the key, but the stages still name the jobs.
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": okLifecycle + "policy: {commands: [rm]}\n", "a.yaml": gatedJob, "b.yaml": plainJob, "c.yaml": plainJob})
	lcs := LoadLifecycles(dir)
	if got := strings.Join(lcs.Listed["flow"], ","); got != "a,b" {
		t.Errorf("listed = %q", got)
	}
	if name, err := lcs.Broken("a"); name != "flow" || err == nil {
		t.Errorf("Broken(a) = %q, %v", name, err)
	}
	if name, err := lcs.Broken("c"); name != "" || err != nil {
		t.Errorf("Broken(c) = %q, %v", name, err)
	}
}

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"bild", "build", 1}, {"", "ab", 2}, {"same", "same", 0}, {"abc", "xyz", 3}} {
		if got := editDistance(c.a, c.b); got != c.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
