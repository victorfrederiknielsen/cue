package job

import (
	"strings"
	"testing"
)

func TestValidRepoAndRepoKey(t *testing.T) {
	cases := []struct {
		name, in string
		key      string
		ok       bool
	}{
		{"plain", "kit/a", "kit/a", true},
		{"ASCII case", "Kit/MixedCase-1.x_y", "kit/mixedcase-1.x_y", true},
		{"Kelvin sign", "Kit/a", "", false},
		{"long s", "kit/ſa", "", false},
		{"zero-width space", "kit/​a", "", false},
		{"full-width slash", "kit／a", "", false},
		{"dot name", "kit/.", "", false},
		{"dot dot owner", "../a", "", false},
		{"dot dot name", "kit/..", "", false},
		{"trailing space", "kit/a ", "", false},
		{"trailing newline", "kit/a\n", "", false},
		{"no slash", "kit", "", false},
		{"empty", "", "", false},
		{"two slashes", "kit/a/b", "", false},
		{"300 bytes", "kit/" + strings.Repeat("a", 296), "kit/" + strings.Repeat("a", 296), true},
	}
	for _, c := range cases {
		key, ok := RepoKey(c.in)
		if ok != c.ok || key != c.key {
			t.Errorf("%s: RepoKey(%q) = %q, %v; want %q, %v", c.name, c.in, key, ok, c.key, c.ok)
		}
		if err := ValidRepo(c.in); (err == nil) != c.ok {
			t.Errorf("%s: ValidRepo(%q) = %v, want ok %v", c.name, c.in, err, c.ok)
		}
	}
}

func TestSameRepo(t *testing.T) {
	if !SameRepo("Kit/A", "kit/a") {
		t.Error("a case variant is the same repository")
	}
	if SameRepo("kit/a", "kit/b") {
		t.Error("two repositories are the same")
	}
	if SameRepo("Kit/a", "kit/a") {
		t.Error("the Kelvin sign equals k")
	}
	if SameRepo("", "") {
		t.Error("two empty names match")
	}
}

func TestRepoMatch(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"kit/a", "kit/a", true},
		{"kit/a", "KIT/A", true},
		{"kit/a", "kit/b", false},
		{"kit/*", "kit/a", true},
		{"Kit/*", "kit/a", true},
		{"kit/*", "KIT/Other-Repo.x", true},
		{"kit/*", "kits/a", false},
		{"kit/*", "ki/a", false},
		{"kit/*", "other/kit", false},
		{"kit/*", "kit/.", false},
		{"kit/*", "kit/..", false},
		{"kit/*", "kit/", false},
		{"kit/*", "kit/a/b", false},
		{"kit/*", "Kit/a", false}, // Kelvin sign
		{"kit/*", "kit/*", false},
		{"*/*", "kit/a", false},
		{"*/a", "kit/a", false},
		{"kit/a*", "kit/ab", false},
		{"../*", "../a", false},
		{"", "kit/a", false},
	}
	for _, c := range cases {
		if got := RepoMatch(c.pattern, c.name); got != c.want {
			t.Errorf("RepoMatch(%q, %q) = %v, want %v", c.pattern, c.name, got, c.want)
		}
	}
	for _, ok := range []string{"kit/a", "kit/*", "Kit-1.x/*"} {
		if err := ValidRepoPattern(ok); err != nil {
			t.Errorf("ValidRepoPattern(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"*/*", "*/a", "kit/a*", "kit/?", "kit/**", "../*", "./*", "/*", "*", "kit/*/x", ""} {
		if ValidRepoPattern(bad) == nil {
			t.Errorf("ValidRepoPattern(%q) = nil", bad)
		}
	}
}

func TestWebhookRepoKey(t *testing.T) {
	good := hookBase + "trigger: {webhook: {secret: s, signature: github, repo: Kit/A}}\ngate: {command: [g]}\n"
	j, err := LoadFile(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if j.Trigger.Webhook.Repo != "Kit/A" {
		t.Errorf("repo = %q", j.Trigger.Webhook.Repo)
	}
	wild, err := LoadFile(write(t, hookBase+"trigger: {webhook: {secret: s, signature: github, repo: \"kit/*\"}}\ngate: {command: [g]}\n"))
	if err != nil || wild.Trigger.Webhook.Repo != "kit/*" {
		t.Errorf("kit/*: %v", err)
	}
	for _, bad := range []string{"*/*", "kit/a*", "kit", "kit/..", "kit/a b", "Kit/a"} {
		body := hookBase + "trigger: {webhook: {secret: s, signature: github, repo: \"" + bad + "\"}}\n"
		if _, err := LoadFile(write(t, body)); err == nil || !strings.Contains(err.Error(), "trigger.webhook.repo") {
			t.Errorf("repo %q: error %v", bad, err)
		}
	}
	// An old job file without repo loads with an empty repo.
	old, err := LoadFile(write(t, hookBase+"trigger: {webhook: {secret: s, signature: github}}\n"))
	if err != nil || old.Trigger.Webhook.Repo != "" {
		t.Errorf("old job: %v %+v", err, old)
	}
}

func TestLifecycleRepoReachesStageJobs(t *testing.T) {
	lc := "version: 1\nname: flow\nrepo: acme/x\nstages:\n  - {job: plain, approve: merge}\n  - {job: own, approve: merge}\n  - {job: nohook, approve: none}\n"
	own := "version: 1\nskill: x\ntrigger: {webhook: {secret: s, signature: github, repo: acme/y}}\npolicy: {commands: [ls]}\n"
	dir := lcDir(t, map[string]string{"flow.lifecycle.yaml": lc, "plain.yaml": prOnlyJob, "own.yaml": own, "nohook.yaml": plainJob})
	jobs, errs := Load(dir)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	p := jobs["plain"]
	if p.Trigger.Webhook.Repo != "acme/x" || p.Origin["repo"] != "lifecycle" {
		t.Errorf("plain: repo %q origin %q", p.Trigger.Webhook.Repo, p.Origin["repo"])
	}
	o := jobs["own"]
	if o.Trigger.Webhook.Repo != "acme/y" || o.Origin["repo"] != "job" || o.Origin["hides.repo"] != "acme/x" {
		t.Errorf("own: repo %q origin %v", o.Trigger.Webhook.Repo, o.Origin)
	}
	if _, ok := jobs["nohook"].Origin["repo"]; ok {
		t.Error("a job without trigger.webhook got a repo origin")
	}
}

func TestLifecycleRepoIsChecked(t *testing.T) {
	lc := "version: 1\nname: flow\nrepo: not-a-repo\nstages:\n  - {job: plain, approve: merge}\n"
	_, errs := Load(lcDir(t, map[string]string{"flow.lifecycle.yaml": lc, "plain.yaml": prOnlyJob}))
	if len(errs) == 0 {
		t.Error("a bad lifecycle repo loaded")
	}
}
