package gate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// needNode skips a test on a machine without Node 22.18 or later.
func needNode(t *testing.T) string {
	t.Helper()
	p, _, err := FindNode(os.Environ())
	if err != nil {
		t.Skip(err)
	}
	return p
}

// The kit's own tests: node --test in internal/gate/kit/testdata.
func TestKitTests(t *testing.T) {
	node := needNode(t)
	cmd := exec.Command(node, "--test", "ci.test.ts", "kit.test.ts", "jev.test.ts", "render.test.ts", "job.test.ts", "output.test.ts")
	cmd.Dir = filepath.Join("kit", "testdata")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}

const nodeGate = `import { gate, t } from "./.cue/gate.ts";
export default gate({
  vars: t.object({ repos: t.array(t.string()), home: t.string() }),
  cursor: t.object({ n: t.integer() }),
  data: t.object({ repo: t.string().doc("owner/name") }),
}).hooks({
  check({ vars, cursor, open, item, env }) {
    if (cursor?.n === 99) throw new Error("refused: " + env.GATE_TOKEN + "\nis not a regular file");
    const n = (cursor?.n ?? 0) + 1;
    return { items: vars.repos.map(r => item({ id: r + ":" + n, title: "T " + r + " " + env.GATE_TOKEN.length, data: { repo: r } })),
             gone: open.map(o => o.id), cursor: { n }, summary: vars.home };
  },
});
`

func TestAKitGateRunsOnNode(t *testing.T) {
	needNode(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".cue"), 0o755)
	for name, b := range kit.Files() {
		os.WriteFile(filepath.Join(dir, ".cue", name), b, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "g.gate.ts"), []byte(nodeGate), 0o644)
	j := &job.Job{Name: "node-" + filepath.Base(dir), Cwd: dir, RawVars: map[string]any{"repos": []any{"acme/web", "acme/api"}, "home": "~/x"},
		Gate: &job.Gate{File: "g.gate.ts", Runtime: "node", Env: []string{"GATE_TOKEN"}, Timeout: job.Duration(20 * time.Second)}}
	ty, err := Describe(context.Background(), j, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if ty.Kit != kit.Version || ty.Data.Props[0].Schema.Description != "owner/name" {
		t.Fatalf("types = %+v", ty)
	}
	open := []OpenItem{{ID: "old", UID: "i1", Gen: 1, Key: "k", Status: "ready", Types: ty.Hash, Data: json.RawMessage(`{"repo":"x"}`), Prepared: json.RawMessage("null")}}
	r, stderr, err := Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage(`{"n":4}`), Open: open,
		Trigger: &Trigger{Kind: "interval", At: time.Now()}}, os.Environ(), map[string]string{"GATE_TOKEN": "abcdef"}, 20*time.Second)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if err := CheckReply(&r, ty); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if len(r.Items) != 2 || r.Items[0].ID != "acme/web:5" || r.Items[0].Title != "T acme/web 6" || string(r.Cursor) != `{"n":5}` ||
		len(r.Gone) != 1 || r.Gone[0] != "old" || r.Summary != home+"/x" {
		t.Fatalf("reply = %+v", r)
	}
	// An open item written with other types reaches the gate as stale, not as open.
	open[0].Types = "older"
	r, _, err = Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage("null"), Open: open,
		Trigger: &Trigger{Kind: "interval", At: time.Now()}}, os.Environ(), map[string]string{"GATE_TOKEN": "abcdef"}, 20*time.Second)
	if err != nil || len(r.Gone) != 0 || r.Items[0].ID != "acme/web:1" {
		t.Fatalf("stale: %+v %v", r, err)
	}
	// A hook that throws ends its stderr with the thrown message, on one line and redacted.
	_, stderr, err = Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage(`{"n":99}`), Open: nil,
		Trigger: &Trigger{Kind: "interval", At: time.Now()}}, os.Environ(), map[string]string{"GATE_TOKEN": "abcdef"}, 20*time.Second)
	lines := strings.Split(stderr, "\n")
	if err == nil || lines[len(lines)-1] != "Error: refused: [secret] is not a regular file" || strings.Contains(stderr, "abcdef") ||
		!strings.Contains(stderr, "    at ") {
		t.Fatalf("a throwing hook: %v\n%s", err, stderr)
	}
}

// A job source with hooks is also the gate file. The render writes the job file, and the gate
// runs from the same source: Describe, CheckVars, and a hook with a secret from gate.env.
const typedGate = `import { job, t } from "./.cue/gate.ts";
export default job({
  version: 1, skill: "x", trigger: { every: "3m" }, policy: { commands: ["ls"] },
  gate: { file: "g.job.ts", timeout: "20s" },
  env: ["GATE_TOKEN"],
  vars: { type: t.object({ repo: t.string() }), value: { repo: "acme/web" } },
  data: t.object({ repo: t.string() }),
}).hooks({
  check({ vars, item, env }) {
    return { items: [item({ id: vars.repo, title: "T " + env.GATE_TOKEN.length, data: { repo: vars.repo } })], summary: "ok" };
  },
});
`

func TestAJobSourceIsAlsoAGate(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{"g.job.ts": typedGate})
	writeKit(t, dir)
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "g.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	j, err := job.LoadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	j.Name, j.Cwd = "typed-"+filepath.Base(dir), dir
	if j.Gate == nil || len(j.Gate.Env) != 1 || j.Gate.Env[0] != "GATE_TOKEN" {
		t.Fatalf("gate = %+v", j.Gate)
	}
	ty, err := Describe(context.Background(), j, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if ty.Kit != kit.Version {
		t.Fatalf("kit = %d", ty.Kit)
	}
	if err := CheckVars(j, ty); err != nil {
		t.Fatalf("CheckVars refused the rendered vars: %v", err)
	}
	r, stderr, err := Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage("null"),
		Trigger: &Trigger{Kind: "interval", At: time.Now()}}, os.Environ(), map[string]string{"GATE_TOKEN": "abcdef"}, 20*time.Second)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if len(r.Items) != 1 || r.Items[0].ID != "acme/web" || r.Items[0].Title != "T 6" || r.Summary != "ok" {
		t.Fatalf("reply = %+v", r)
	}
}

// A hook that reads a name outside the env list fails the check, names the key, and leaks no value.
func TestATypedGateRefusesAnEnvNameOutsideItsList(t *testing.T) {
	needNode(t)
	src := strings.Replace(typedGate, `"T " + env.GATE_TOKEN.length`, `"T " + (env as Record<string, string>).ANTHROPIC_API_KEY`, 1)
	dir := jobsDir(t, map[string]string{"g.job.ts": src})
	writeKit(t, dir)
	j := &job.Job{Name: "typed-env-" + filepath.Base(dir), Cwd: dir, RawVars: map[string]any{"repo": "acme/web"},
		Gate: &job.Gate{File: "g.job.ts", Runtime: "node", Env: []string{"GATE_TOKEN"}, Timeout: job.Duration(20 * time.Second)}}
	_, stderr, err := Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage("null"),
		Trigger: &Trigger{Kind: "interval", At: time.Now()}}, os.Environ(), map[string]string{"GATE_TOKEN": "abcdef"}, 20*time.Second)
	if err == nil || !strings.Contains(stderr, "env.ANTHROPIC_API_KEY: not in the env list of job() (GATE_TOKEN)") || strings.Contains(stderr, "abcdef") {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
}

// A gate that calls jev() with a replaced global fetch: no network. The fetch answers with
// the mode "ok" or "fail" and echoes the Authorization header in the body. The test fills
// in @MODE@ and @LEAK@ (the cleaned environment of a hook has no room for switches).
const jevGate = `import { gate, t, jev } from "./.cue/gate.ts";
globalThis.fetch = async (_url, init) => {
  const mode = "@MODE@";
  if (mode === "ok") return new Response(JSON.stringify({ model: "jev-1.14.0", answers: { q: { type: "noul", noul: 0.9 } }, usage: { input_tokens: 100, output_tokens: 1 } }), { status: 200 });
  return new Response("echo " + init.headers.Authorization, { status: 500 });
};
export default gate({ data: t.object({}) }).hooks({
  async check({ env, log }) {
    const { answers, cost } = await jev({ env, log, fetch } as any, { state: "the key is " + env.TYPESAFE_API_KEY, questions: [{ key: "q", kind: "noul", ask: "Q?" }] });
    return { summary: "@LEAK@" === "leak" ? "answer " + answers.q + " key " + env.TYPESAFE_API_KEY : "answer " + answers.q, cost };
  },
});
`

// A failed jev() call fails the check and leaves the key out of stderr; a reply that
// holds the key is refused.
func TestAJevFailureDoesNotLeakTheKey(t *testing.T) {
	needNode(t)
	const key = "tsk-live-key-987654321"
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".cue"), 0o755)
	for name, b := range kit.Files() {
		os.WriteFile(filepath.Join(dir, ".cue", name), b, 0o644)
	}
	j := &job.Job{Name: "jev-" + filepath.Base(dir), Cwd: dir,
		Gate: &job.Gate{File: "g.gate.ts", Runtime: "node", Env: []string{"TYPESAFE_API_KEY"}, Timeout: job.Duration(20 * time.Second)}}
	check := func(mode, leak string) (Reply, string, error) {
		src := strings.NewReplacer("@MODE@", mode, "@LEAK@", leak).Replace(jevGate)
		os.WriteFile(filepath.Join(dir, "g.gate.ts"), []byte(src), 0o644)
		return Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage("null"), Trigger: &Trigger{Kind: "interval", At: time.Now()}},
			os.Environ(), map[string]string{"TYPESAFE_API_KEY": key}, 20*time.Second)
	}
	// The service fails: the check fails, with the cause and without the key.
	_, stderr, err := check("fail", "")
	if err == nil || !strings.Contains(stderr, "jev: TypeSafe answered HTTP 500") || strings.Contains(stderr, key) || strings.Contains(err.Error(), key) {
		t.Fatalf("a failed call: %v\n%s", err, stderr)
	}
	// The service answers: the reply holds the answer and the cost.
	r, stderr, err := check("ok", "")
	if err != nil || r.Summary != "answer 0.9" || r.Cost <= 0 || strings.Contains(stderr, key) {
		t.Fatalf("a good call: %+v %v\n%s", r, err, stderr)
	}
	// A gate that puts the key in its reply fails the check.
	_, stderr, err = check("ok", "leak")
	if err == nil || !strings.Contains(err.Error(), "the reply holds the value of secret TYPESAFE_API_KEY") || strings.Contains(stderr, key) {
		t.Fatalf("a leaking reply: %v\n%s", err, stderr)
	}
}
