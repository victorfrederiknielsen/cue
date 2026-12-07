package harness

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func hasVar(env []string, name string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, name+"=") {
			return true
		}
	}
	return false
}

func TestSecretEnvKeepsBusVariables(t *testing.T) {
	base := []string{"PATH=/bin", "HOME=/h", "GH_TOKEN=x", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1/bus", "XDG_RUNTIME_DIR=/run/user/1"}
	env := SecretEnv(base)
	for _, want := range []string{"PATH", "HOME", "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR"} {
		if !hasVar(env, want) {
			t.Errorf("SecretEnv drops %s: %v", want, env)
		}
	}
	if hasVar(env, "GH_TOKEN") {
		t.Errorf("SecretEnv keeps GH_TOKEN: %v", env)
	}
}

func TestSecretEnvAddsNothingWhenUnset(t *testing.T) {
	base := []string{"PATH=/bin", "GH_TOKEN=x"}
	env := SecretEnv(base)
	if len(env) != 1 || env[0] != "PATH=/bin" {
		t.Errorf("SecretEnv(%v) = %v; want only PATH", base, env)
	}
}

func envValue(env []string, name string) (string, bool) {
	v, ok := "", false
	for _, kv := range env {
		if s, found := strings.CutPrefix(kv, name+"="); found {
			v, ok = s, true
		}
	}
	return v, ok
}

func TestWithEntrypoint(t *testing.T) {
	cases := []struct {
		name string
		base []string
		want string
		set  bool
	}{
		{"default", []string{"PATH=/bin"}, DefaultEntrypoint, true},
		{"replaces inherited sdk-cli", []string{"PATH=/bin", "CLAUDE_CODE_ENTRYPOINT=sdk-cli"}, DefaultEntrypoint, true},
		{"custom label", []string{"PATH=/bin", EntrypointVar + "=my-tool"}, "my-tool", true},
		{"empty leaves it unset", []string{"PATH=/bin", EntrypointVar + "="}, "", false},
		{"empty keeps inherited", []string{"CLAUDE_CODE_ENTRYPOINT=sdk-cli", EntrypointVar + "="}, "sdk-cli", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := WithEntrypoint(CleanEnv(c.base), c.base)
			got, set := envValue(env, "CLAUDE_CODE_ENTRYPOINT")
			if got != c.want || set != c.set {
				t.Errorf("CLAUDE_CODE_ENTRYPOINT = %q (set %v); want %q (set %v); env %v", got, set, c.want, c.set, env)
			}
			if n := strings.Count(strings.Join(env, "\n"), "CLAUDE_CODE_ENTRYPOINT="); n > 1 {
				t.Errorf("CLAUDE_CODE_ENTRYPOINT appears %d times: %v", n, env)
			}
		})
	}
}

func TestRunEnvSetsEntrypoint(t *testing.T) {
	env := RunEnv(Request{Job: &job.Job{Name: "j"}, RunID: "r", RunDir: t.TempDir(),
		BaseEnv: []string{"PATH=/bin", "CLAUDE_CODE_ENTRYPOINT=sdk-ts"}})
	if got, _ := envValue(env, "CLAUDE_CODE_ENTRYPOINT"); got != DefaultEntrypoint {
		t.Errorf("RunEnv CLAUDE_CODE_ENTRYPOINT = %q; want %q", got, DefaultEntrypoint)
	}
}

func TestRunEnvDropsBusVariables(t *testing.T) {
	env := RunEnv(Request{
		Job:     &job.Job{Name: "j"},
		RunID:   "r",
		RunDir:  t.TempDir(),
		BaseEnv: []string{"PATH=/bin", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1/bus", "XDG_RUNTIME_DIR=/run/user/1"},
	})
	for _, name := range []string{"DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR"} {
		if hasVar(env, name) {
			t.Errorf("RunEnv keeps %s: %v", name, env)
		}
	}
}
