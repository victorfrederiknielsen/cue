package job

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const base = "version: 1\nskill: x\ntrigger: {every: 3m}\npolicy: {commands: [ls]}\n"

func TestGateFileFields(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"file and command", "gate: {file: g.ts, command: [g]}\n", "one of file, command, and model"},
		{"nothing", "gate: {timeout: 1m}\n", "gate needs file, command, or model"},
		{"not ts", "gate: {file: g.js}\n", "must be a .ts file"},
		{"runtime", "gate: {file: g.ts, runtime: deno}\n", `runtime "deno" is not supported`},
		{"runtime without file", "gate: {command: [g], runtime: node}\n", "gate.runtime needs gate.file"},
		{"protocol on file", "gate: {file: g.ts, protocol: 2}\n", "gate.protocol is for a command gate"},
		{"protocol 3", "gate: {command: [g], protocol: 3}\n", "must be 1 or 2"},
		{"env on protocol 1", "gate: {command: [g], env: [TOKEN]}\n", "need protocol 2"},
		{"bad env name", "gate: {command: [g], protocol: 2, env: [\"not a name\"]}\n", "not an environment variable name"},
		{"file", "gate: {file: g.ts}\n", ""},
		{"command 2", "gate: {command: [g], protocol: 2}\n", ""},
		{"command 1", "gate: {command: [g], protocol: 1}\n", ""},
		{"nested var", "vars: {a: {b: 1}}\n", "vars.a: a var is a string"},
		{"nested list", "vars: {a: [[1]]}\n", "vars.a: a list holds only"},
		{"model gate read tools", "gate: {model: haiku, prompt: p, tools: [Read, Grep, Glob]}\n", ""},
		{"model gate no tools", "gate: {model: haiku, prompt: p}\n", ""},
		{"model gate Bash", "gate: {model: haiku, prompt: p, tools: [Read, Bash]}\n", `gate.tools: "Bash" is not a read-only tool; a model gate takes Read, Grep, Glob`},
		{"model gate Write", "gate: {model: haiku, prompt: p, tools: [Write]}\n", `gate.tools: "Write" is not a read-only tool`},
		{"model gate WebFetch", "gate: {model: haiku, prompt: p, tools: [WebFetch]}\n", `"WebFetch" is not a read-only tool`},
		{"model gate MCP", "gate: {model: haiku, prompt: p, tools: [mcp__slack__read_channel]}\n", `"mcp__slack__read_channel" is not a read-only tool`},
		{"model gate rule", "gate: {model: haiku, prompt: p, tools: [\"Read(~/.ssh/**)\"]}\n", `"Read(~/.ssh/**)" is not a read-only tool`},
		{"model gate two in one", "gate: {model: haiku, prompt: p, tools: [\"Read,Bash\"]}\n", `"Read,Bash" is not a read-only tool`},
		{"tools on a command gate", "gate: {command: [g], tools: [Read]}\n", "gate.tools is for a model gate"},
	}
	for _, c := range cases {
		_, err := LoadFile(write(t, base+c.body))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: err %v, want %q", c.name, err, c.want)
		}
	}
}

func TestGateFileDefaultsAndProtocol(t *testing.T) {
	j, err := LoadFile(write(t, base+"gate: {file: listen.gate.ts, env: [LINEAR_API_KEY]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Gate.Runtime != "node" || j.Gate.HookTimeout.D().Minutes() != 10 || j.Gate.ProtocolVersion() != 2 {
		t.Fatalf("gate = %+v", j.Gate)
	}
	j, _ = LoadFile(write(t, base+"gate: {command: [g]}\n"))
	if j.Gate.ProtocolVersion() != 1 {
		t.Fatal("a command gate is protocol 1 by default")
	}
	var none *Gate
	if none.ProtocolVersion() != 1 {
		t.Fatal("no gate is protocol 1")
	}
}

func TestGateHostsLoadAndEnvWithoutHostsWarns(t *testing.T) {
	j, err := LoadFile(write(t, base+"gate: {file: g.ts, env: [TYPESAFE_API_KEY], hosts: [api.typesafe.ai, slack.com]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(j.Gate.Hosts, []string{"api.typesafe.ai", "slack.com"}) {
		t.Fatalf("hosts = %v", j.Gate.Hosts)
	}
	if w := j.Warnings(); len(w) != 0 {
		t.Fatalf("a gate with hosts: warnings %v", w)
	}
	// Env without hosts loads, and warns.
	j, err = LoadFile(write(t, base+"gate: {file: g.ts, env: [GH_TOKEN]}\n"))
	if err != nil {
		t.Fatalf("env without hosts must load: %v", err)
	}
	if w := j.Warnings(); len(w) != 1 || !strings.Contains(w[0], "gate.hosts") || !strings.Contains(w[0], "declared, not enforced") {
		t.Fatalf("warnings = %v", w)
	}
	// No env, no hosts: no warning.
	j, _ = LoadFile(write(t, base+"gate: {file: g.ts}\n"))
	if w := j.Warnings(); len(w) != 0 {
		t.Fatalf("a gate without env: warnings %v", w)
	}
	// A job without a gate has no warning, and no panic.
	j, _ = LoadFile(write(t, base))
	if w := j.Warnings(); len(w) != 0 {
		t.Fatalf("no gate: warnings %v", w)
	}
}

func TestVarsRenderAsStringsAndReachTheGateTyped(t *testing.T) {
	home, _ := os.UserHomeDir()
	j, err := LoadFile(write(t, base+"args: \"{repos} {n} {on} {work}\"\nvars: {repos: [acme/web, acme/api], n: 3, on: true, work: ~/w, list: [~/a, 2]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := j.Prompt(nil); p != "/x acme/web,acme/api 3 true ~/w" {
		t.Fatalf("prompt = %q", p)
	}
	want := map[string]any{"repos": []any{"acme/web", "acme/api"}, "n": 3, "on": true, "work": home + "/w", "list": []any{home + "/a", 2}}
	if got := j.GateVars(); !reflect.DeepEqual(got, want) {
		t.Fatalf("gate vars = %#v", got)
	}
	// A job built in code, with string vars only, gives them as strings.
	k := &Job{Vars: map[string]string{"a": "~/x"}}
	if got := k.GateVars(); got["a"] != home+"/x" {
		t.Fatalf("gate vars = %#v", got)
	}
}
