package job

import (
	"encoding/json"
	"strings"
	"testing"
)

const hookBase = "version: 1\nskill: x\npolicy: {commands: [ls]}\n"

func TestValidateWebhook(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"webhook only", hookBase + "trigger: {webhook: {secret: s, signature: github}}\n", ""},
		{"webhook with gate", hookBase + "trigger: {webhook: {secret: s, signature: hmac, events: [push]}}\ngate: {command: [g]}\n", ""},
		{"no secret", hookBase + "trigger: {webhook: {signature: token}}\n", "secret is required"},
		{"no signature", hookBase + "trigger: {webhook: {secret: s}}\n", "signature is required"},
		{"bad signature", hookBase + "trigger: {webhook: {secret: s, signature: md5}}\n", "github, hmac, or token"},
		{"param without pattern", hookBase + "trigger: {webhook: {secret: s, signature: github, params: {pr: pull_request.number}}}\n" +
			"params: {pr: {required: true}}\nitem_id: \"pr:{pr}\"\n", "params.pr needs a pattern"},
		{"param with pattern", hookBase + "trigger: {webhook: {secret: s, signature: github, params: {pr: pull_request.number}}}\n" +
			"params: {pr: {required: true, pattern: '^\\d+$'}}\nitem_id: \"pr:{pr}\"\n", ""},
		{"undeclared param", hookBase + "trigger: {webhook: {secret: s, signature: github, params: {pr: a}}}\n", "not a declared param"},
		{"required param unmapped", hookBase + "trigger: {webhook: {secret: s, signature: github}}\n" +
			"params: {pr: {required: true, pattern: x}}\nitem_id: \"pr:{pr}\"\n", "needs a path for it"},
		{"params with gate", hookBase + "trigger: {webhook: {secret: s, signature: github, params: {pr: a}}}\ngate: {command: [g]}\n" +
			"params: {pr: {pattern: x}}\nitem_id: \"pr:{pr}\"\n", "for a job without a gate"},
		{"bad path", hookBase + "trigger: {webhook: {secret: s, signature: github, when: {\"a..b\": [x]}}}\n", "not a dotted path"},
		{"when list", hookBase + "trigger: {webhook: {secret: s, signature: github, when: {a: [{x: 1}]}}}\n", "a when value"},
	}
	for _, c := range cases {
		_, err := LoadFile(write(t, c.body))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: want error containing %q, got %v", c.name, c.want, err)
		}
	}
}

func TestWebhookWarnings(t *testing.T) {
	j, err := LoadFile(write(t, "version: 1\nskill: x\ntrigger: {webhook: {secret: s, signature: github}}\n"+
		"policy: {repos: [a/b], env: [T], egress: [{command: \"gh pr comment\", secret: T}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w := j.Warnings(); len(w) != 1 || !strings.Contains(w[0], "untrusted") {
		t.Errorf("warnings = %v", w)
	}
}

func TestRepoWarnings(t *testing.T) {
	mk := func(repo, varsRepo string) *Job {
		j := &Job{Trigger: Trigger{Webhook: &Webhook{Repo: repo}}}
		if varsRepo != "" {
			j.Vars = map[string]string{"repo": varsRepo}
		}
		return j
	}
	entries := []string{"kit/a", "kit/b"}
	cases := []struct {
		name    string
		j       *Job
		entries []string
		want    string
	}{
		{"in no entry", mk("kit/c", ""), entries, "trigger.webhook.repo kit/c is in no webhooks.forward entry"},
		{"in an entry", mk("kit/a", ""), entries, ""},
		{"case difference", mk("KIT/A", ""), entries, ""},
		{"no entries", mk("kit/c", ""), nil, ""},
		{"no repo", mk("", ""), entries, ""},
		{"vars differ", mk("kit/a", "kit/b"), entries, "vars.repo kit/b does not match trigger.webhook.repo kit/a"},
		{"vars case difference", mk("kit/a", "Kit/A"), entries, ""},
		{"vars without key differ", mk("kit/a", "not a repo"), entries, "vars.repo not a repo does not match trigger.webhook.repo kit/a"},
		{"wildcard in an entry", mk("Kit/*", ""), entries, ""},
		{"wildcard in no entry", mk("other/*", ""), entries, "trigger.webhook.repo other/* is in no webhooks.forward entry"},
		{"vars in wildcard", mk("kit/*", "kit/b"), entries, ""},
		{"vars outside wildcard", mk("kit/*", "other/b"), entries, "vars.repo other/b does not match trigger.webhook.repo kit/*"},
		{"vars and no webhook repo", mk("", "kit/a"), entries, ""},
	}
	for _, c := range cases {
		got := strings.Join(c.j.RepoWarnings(c.entries), "\n")
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if w := (&Job{}).RepoWarnings(entries); len(w) != 0 {
		t.Errorf("job without webhook: %v", w)
	}
	both := mk("kit/c", "kit/b").RepoWarnings(entries)
	if len(both) != 2 || !strings.HasPrefix(both[0], "trigger.webhook.repo") || !strings.HasPrefix(both[1], "vars.repo") {
		t.Errorf("order = %v", both)
	}
}

// A job with repo warnings still loads.
func TestRepoWarningsDoNotStopLoad(t *testing.T) {
	j, err := LoadFile(write(t, hookBase+"trigger: {webhook: {secret: s, signature: github, repo: kit/c}}\nvars: {repo: kit/d}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w := j.RepoWarnings([]string{"kit/a"}); len(w) != 2 {
		t.Errorf("warnings = %v", w)
	}
	if w := j.Warnings(); len(w) != 0 {
		t.Errorf("Warnings() = %v, want none: it has no config", w)
	}
}

func payload(t *testing.T, s string) any {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestWebhookMatch(t *testing.T) {
	j, err := LoadFile(write(t, hookBase+`trigger:
  webhook:
    secret: s
    signature: github
    events: [pull_request]
    when:
      action: [opened, synchronize]
      pull_request.draft: [false]
`))
	if err != nil {
		t.Fatal(err)
	}
	w := j.Trigger.Webhook
	p := payload(t, `{"action":"opened","pull_request":{"draft":false,"number":12}}`)
	if ok, why := w.Match("pull_request", p); !ok {
		t.Errorf("match: %s", why)
	}
	cases := []struct{ event, body, why string }{
		{"push", `{"action":"opened","pull_request":{"draft":false}}`, "event push is not in events"},
		{"", `{}`, "names no event"},
		{"pull_request", `{"action":"closed","pull_request":{"draft":false}}`, "action is closed"},
		{"pull_request", `{"action":"opened","pull_request":{"draft":true}}`, "pull_request.draft is true"},
		{"pull_request", `{"action":"opened"}`, "pull_request.draft is missing"},
		{"pull_request", `{"action":["opened"],"pull_request":{"draft":false}}`, "not a single value"},
	}
	for _, c := range cases {
		ok, why := w.Match(c.event, payload(t, c.body))
		if ok || !strings.Contains(why, c.why) {
			t.Errorf("%s %s: got %v %q, want %q", c.event, c.body, ok, why, c.why)
		}
	}
}

func TestLookupAndParams(t *testing.T) {
	p := payload(t, `{"pull_request":{"number":12,"labels":[{"name":"bug"}],"head":{"sha":"abc"}},"repository":{"full_name":"o/r"},"n":null}`)
	if v, ok := Lookup(p, "pull_request.labels.0.name"); !ok || v != "bug" {
		t.Errorf("array index: %v %v", v, ok)
	}
	if _, ok := Lookup(p, "pull_request.labels.3.name"); ok {
		t.Error("index out of range found a value")
	}
	w := &Webhook{Params: map[string]string{"pr": "pull_request.number", "repo": "repository.full_name", "gone": "x.y", "nil": "n"}}
	got, err := w.ParamsFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	if got["pr"] != "12" || got["repo"] != "o/r" || len(got) != 2 {
		t.Errorf("params = %v", got)
	}
	w.Params = map[string]string{"head": "pull_request.head"}
	if _, err := w.ParamsFrom(p); err == nil {
		t.Error("an object became a param")
	}
}
