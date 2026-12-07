package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// fakeHub replaces fetch in the gate's node process. It keeps a fake GitHub and a fake Jev in
// one JSON state file, so each check (a new process) reads what the last check wrote.
const fakeHub = `import fs from "node:fs";
const S = "STATEFILE";
const sha = n => String(n).padStart(40, "0");
const pr = n => ({ number: n, title: "Build CUE-" + n, body: "A plain body.", state: "open", draft: false, labels: [],
  user: { login: "ann", type: "User" }, base: { ref: "main" }, head: { ref: "cue/cue-" + n + "-build", sha: sha(n), repo: { full_name: "acme/cue" } } });
const json = (v, code = 200) => new Response(JSON.stringify(v), { status: code });
globalThis.fetch = async (input, init = {}) => {
  const u = new URL(String(input?.url ?? input));
  const method = (init.method ?? "GET").toUpperCase();
  const s = JSON.parse(fs.readFileSync(S, "utf8"));
  s.calls.push(method + " " + u.hostname + u.pathname);
  let r;
  let m;
  if (u.hostname === "api.typesafe.ai") {
    const body = JSON.parse(init.body);
    r = json({ model: body.model, answers: { risk: { type: "noul", noul: 0.1 } }, usage: { input_tokens: 100, output_tokens: 1 } });
  } else {
    const p = u.pathname.replace("/repos/acme/cue", "");
    if (method === "GET" && p === "/pulls") r = json(s.open.map(pr));
    else if (method === "GET" && (m = p.match(/^\/pulls\/(\d+)\/files$/))) r = json(u.searchParams.get("page") === "1" ? [{ filename: "docs/a.md", additions: 1, deletions: 0 }] : []);
    else if (method === "GET" && p.match(/^\/pulls\/\d+\/commits$/)) r = json([{ commit: { author: { email: "ann@example.com" }, message: "Build the task" } }]);
    else if (method === "GET" && p.match(/^\/compare\/[0-9a-f]+\.\.\.main$/)) r = json({ files: [] });
    else if (method === "GET" && p.match(/^\/commits\/[0-9a-f]+\/check-runs$/)) r = json({ total_count: 1, check_runs: [{ id: 1, name: "test", status: "completed", conclusion: "success" }] });
    else if (method === "GET" && (m = p.match(/^\/pulls\/(\d+)\/reviews$/))) {
      const n = Number(m[1]);
      r = json(s.approved.includes(n) ? [{ id: n, state: "APPROVED", user: { login: "wes", type: "User", id: 9 }, commit_id: sha(n), submitted_at: "2026-11-01T00:00:00Z" }] : []);
    } else if (method === "GET" && p.match(/^\/issues\/\d+\/events$/)) r = json([]);
    else if (method === "GET" && p === "/collaborators/wes/permission") r = json({ role_name: "write" });
    else if (method === "GET" && (m = p.match(/^\/issues\/(\d+)\/comments$/))) r = json(s.comments[m[1]] ?? []);
    else if (method === "POST" && (m = p.match(/^\/issues\/(\d+)\/comments$/))) {
      const now = new Date().toISOString();
      const c = { id: s.calls.length, body: JSON.parse(init.body).body, user: { login: "cue-app[bot]", type: "Bot" }, created_at: now, updated_at: now, performed_via_github_app: { id: 77 } };
      (s.comments[m[1]] ??= []).push(c);
      r = json(c, 201);
    } else if (method === "PUT" && (m = p.match(/^\/pulls\/(\d+)\/merge$/))) {
      const n = Number(m[1]);
      const body = JSON.parse(init.body);
      if (!s.open.includes(n)) r = json({}, 405);
      else if (body.sha !== sha(n) || body.merge_method !== "merge") r = json({}, 409);
      else { s.open = s.open.filter(x => x !== n); s.merged.push(n); r = json({ merged: true }); }
    } else r = json({ message: "no fake for " + method + " " + p }, 404);
  }
  fs.writeFileSync(S, JSON.stringify(s));
  return r;
};
`

type hubState struct {
	Open     []int                       `json:"open"`
	Approved []int                       `json:"approved"` // the PRs that a writer approved
	Merged   []int                       `json:"merged"`
	Comments map[string][]map[string]any `json:"comments"`
	Calls    []string                    `json:"calls"`
}

// TestAutoMergeOnASampleDaemon runs the real auto-merge gate under the daemon, with a fake
// GitHub and a fake Jev behind fetch (docs/specs/cue-14.md, Tests). A resumed job merges one PR
// in each check, and a paused job runs no check, so it merges nothing.
func TestAutoMergeOnASampleDaemon(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not in PATH; the gate needs node 22.18 or later")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "contrib", "dev-cue"))
	if err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(root, ".cue", "run.ts")
	gate := filepath.Join(root, "auto-merge.gate.ts")
	for _, f := range []string{runner, gate} {
		if _, err := os.Stat(f); err != nil {
			t.Skipf("%s is missing", f)
		}
	}
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	t.Setenv("CUE_TEST_MERGE_TOKEN", "merge-token-value")
	t.Setenv("CUE_TEST_JEV_KEY", "jev-key-value")

	dir := t.TempDir()
	statePath := filepath.Join(dir, "hub.json")
	writeHub := func(s hubState) {
		b, _ := json.Marshal(s)
		if err := os.WriteFile(statePath, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	readHub := func() hubState {
		var s hubState
		b, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Empty slices, not nil: a nil slice becomes null in the JSON, and the fake calls push on it.
	writeHub(hubState{Open: []int{3, 1, 2}, Approved: []int{1, 2, 3}, Merged: []int{}, Calls: []string{}, Comments: map[string][]map[string]any{}})
	preload := filepath.Join(dir, "hub.mjs")
	os.WriteFile(preload, []byte(strings.Replace(fakeHub, "STATEFILE", statePath, 1)), 0o644)
	// The wrapper runs the real kit runner and the real gate, with the fake fetch loaded first.
	wrapper := filepath.Join(dir, "gate")
	os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\nexec %q --disable-warning=ExperimentalWarning --import file://%s %q %q \"$@\"\n", node, preload, runner, gate)), 0o755)

	j := &job.Job{Name: "auto-merge-e2e", Cwd: dir, Trigger: job.Trigger{Every: job.Duration(5 * time.Minute)},
		RawVars: map[string]any{"repo": "acme/cue", "branch": "main", "app_id": "77"},
		Gate:    &job.Gate{Command: []string{wrapper}, Protocol: 2, Env: []string{"CUE_DEV_TOKEN", "TYPESAFE_API_KEY"}, Timeout: job.Duration(time.Minute)},
		Limit:   job.Limit{MaxRuns: 1, MaxItems: 1, MaxQueue: 50, Priority: "normal"}}
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{
		"CUE_DEV_TOKEN":    {Ref: "env:CUE_TEST_MERGE_TOKEN"},
		"TYPESAFE_API_KEY": {Ref: "env:CUE_TEST_JEV_KEY"},
	}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin"}

	hour := 0
	due := func() bool {
		hour++
		ok, _ := d.dueGate(j.Name, time.Now().Add(time.Duration(hour)*time.Hour))
		return ok
	}
	check := func() {
		t.Helper()
		if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
			t.Fatalf("check: %s\n%s", res.Error, res.Stderr)
		}
	}

	// A paused job (the state after install) has no check due and merges nothing.
	d.Store.SetPaused(j.Name, true)
	if due() {
		t.Fatal("a paused job has a check due")
	}
	if s := readHub(); len(s.Merged) != 0 || len(s.Calls) != 0 {
		t.Fatalf("a paused job reached the fake hub: %+v", s)
	}

	// Resume: each check merges one PR, the lowest number first.
	d.Store.SetPaused(j.Name, false)
	if !due() {
		t.Fatal("a resumed job has no check due")
	}
	check()
	if s := readHub(); fmt.Sprint(s.Merged) != "[1]" || len(s.Comments["1"]) != 1 {
		t.Fatalf("after check 1: merged %v, comments on #1 %d", s.Merged, len(s.Comments["1"]))
	}
	if !due() {
		t.Fatal("no check is due after the first")
	}
	check()
	if s := readHub(); fmt.Sprint(s.Merged) != "[1 2]" {
		t.Fatalf("after check 2: merged %v", s.Merged)
	}

	// Pause: no check is due, so the last PR waits.
	d.Store.SetPaused(j.Name, true)
	if due() {
		t.Fatal("a paused job has a check due")
	}
	if s := readHub(); fmt.Sprint(s.Merged) != "[1 2]" || len(s.Open) != 1 {
		t.Fatalf("while paused: merged %v, open %v", s.Merged, s.Open)
	}

	// Resume again: the last PR merges, and one more check has nothing to merge.
	d.Store.SetPaused(j.Name, false)
	if !due() {
		t.Fatal("a resumed job has no check due")
	}
	check()
	check()
	s := readHub()
	if fmt.Sprint(s.Merged) != "[1 2 3]" || len(s.Open) != 0 {
		t.Fatalf("after the resume: merged %v, open %v", s.Merged, s.Open)
	}
	for n := 1; n <= 3; n++ {
		if c := len(s.Comments[fmt.Sprint(n)]); c != 1 {
			t.Errorf("PR #%d has %d decision comments, want 1", n, c)
		}
	}
	merges := 0
	for _, c := range s.Calls {
		if strings.HasPrefix(c, "PUT ") {
			merges++
		}
	}
	if merges != 3 {
		t.Errorf("%d merge calls, want 3: %v", merges, s.Calls)
	}

	// A PR with no review waits, and an approval lets it merge in the next check
	// (docs/specs/cue-17.md, Tests).
	s.Open = []int{4}
	writeHub(s)
	check()
	check()
	if s = readHub(); fmt.Sprint(s.Merged) != "[1 2 3]" || fmt.Sprint(s.Open) != "[4]" {
		t.Fatalf("a PR with no review: merged %v, open %v", s.Merged, s.Open)
	}
	s.Approved = []int{4}
	writeHub(s)
	check()
	if s = readHub(); fmt.Sprint(s.Merged) != "[1 2 3 4]" || len(s.Open) != 0 {
		t.Fatalf("an approved PR: merged %v, open %v", s.Merged, s.Open)
	}
}
