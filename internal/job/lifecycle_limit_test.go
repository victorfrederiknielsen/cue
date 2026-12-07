package job

import (
	"strings"
	"testing"
	"time"
)

const lcV2 = `version: 2
name: flow
model: sonnet
limit: {daily_cost: 5, timeout: 30m, max_runs: 2, priority: high}
stages:
  - {job: a, approve: merge}
  - {job: b, approve: none}
`

func TestLoadLifecycleBytesAndFileRefuseTheSame(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"valid v2", lcV2, ""},
		{"v1 with model", "version: 1\nname: flow\nmodel: opus\nstages:\n  - {job: a, approve: none}\n", "model needs version: 2"},
		{"v1 with limit", "version: 1\nname: flow\nlimit: {max_runs: 2}\nstages:\n  - {job: a, approve: none}\n", "limit needs version: 2"},
		{"v2 with neither", "version: 2\nname: flow\nstages:\n  - {job: a, approve: none}\n", "version 2 is for a lifecycle that sets model or limit"},
		{"limit key", "version: 2\nname: flow\nlimit: {key: x}\nstages:\n  - {job: a, approve: none}\n", "field key not found"},
		{"limit unreported", "version: 2\nname: flow\nlimit: {unreported: done}\nstages:\n  - {job: a, approve: none}\n", "field unreported not found"},
		{"bad model", "version: 2\nname: flow\nmodel: --dangerously-skip-permissions\nstages:\n  - {job: a, approve: none}\n", "not a model name"},
		{"bad priority", "version: 2\nname: flow\nlimit: {priority: urgent}\nstages:\n  - {job: a, approve: none}\n", "limit.priority"},
		{"negative", "version: 2\nname: flow\nlimit: {max_runs: -1}\nstages:\n  - {job: a, approve: none}\n", "must not be negative"},
		{"policy", "version: 2\nname: flow\nmodel: opus\npolicy: {commands: [sh]}\nstages:\n  - {job: a, approve: none}\n", "field policy not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, errB := LoadLifecycleBytes("flow.lifecycle.yaml", []byte(c.body))
			dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": c.body})
			_, errF := LoadLifecycleFile(dir + "/flow.lifecycle.yaml")
			if c.want == "" {
				if errB != nil || errF != nil {
					t.Fatalf("bytes %v, file %v", errB, errF)
				}
				return
			}
			for _, err := range []error{errB, errF} {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("error = %v, want %q", err, c.want)
				}
			}
		})
	}
}

func TestLifecycleModelAndLimitReachJobs(t *testing.T) {
	own := "version: 1\nskill: x\nmodel: opus\ntrigger: {every: 5m}\nlimit: {daily_cost: 9}\npolicy: {commands: [ls]}\ngate: {file: g.ts}\n"
	zero := "version: 1\nskill: x\ntrigger: {every: 5m}\nlimit: {max_runs: 0}\npolicy: {commands: [ls]}\n"
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": lcV2, "a.yaml": own, "b.yaml": zero})
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	a, b := jobs["a"], jobs["b"]
	if a.Model != "opus" || a.Origin["model"] != "job" || a.Origin["hides.model"] != "sonnet" {
		t.Errorf("a model %q origin %v", a.Model, a.Origin)
	}
	if a.Limit.DailyCost != 9 || a.Origin["limit.daily_cost"] != "job" || a.Origin["hides.limit.daily_cost"] != "5" {
		t.Errorf("a daily_cost %v origin %v", a.Limit.DailyCost, a.Origin)
	}
	if a.Limit.Timeout.D() != 30*time.Minute || a.Origin["limit.timeout"] != "lifecycle" {
		t.Errorf("a timeout %v origin %v", a.Limit.Timeout, a.Origin)
	}
	if b.Model != "sonnet" || b.Origin["model"] != "lifecycle" {
		t.Errorf("b model %q origin %v", b.Model, b.Origin)
	}
	if b.Limit.MaxRuns != 2 || b.Origin["limit.max_runs"] != "lifecycle" {
		t.Errorf("a zero limit takes the lifecycle value: max_runs %d origin %v", b.Limit.MaxRuns, b.Origin)
	}
	if b.Limit.Priority != "high" || b.Limit.DailyCost != 5 {
		t.Errorf("b priority %q daily_cost %v", b.Limit.Priority, b.Limit.DailyCost)
	}
}

func TestLifecycleWithoutNewKeysAddsNoOrigin(t *testing.T) {
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": okLifecycle, "a.yaml": gatedJob, "b.yaml": plainJob})
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	for k := range jobs["a"].Origin {
		if k == "model" || strings.HasPrefix(k, "limit.") || strings.HasPrefix(k, "hides.limit.") || k == "hides.model" {
			t.Errorf("origin has %s", k)
		}
	}
}
