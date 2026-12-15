package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// validateEnv writes a job with the secrets GH_TOKEN (policy.env) and HOOK (webhook), and a
// config.yaml with the given text.
func validateEnv(t *testing.T, config string) {
	t.Helper()
	setupHome(t)
	if err := os.MkdirAll(paths.JobsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	jobYAML := "version: 1\nskill: dev:review\nargs: \"\"\ncwd: " + cwd + "\nharness: claude-code\npermission: auto\n" +
		"trigger:\n  webhook: { secret: HOOK, signature: token }\n" +
		"policy:\n  skills: [dev:review]\n  env: [GH_TOKEN]\n"
	if err := os.WriteFile(filepath.Join(paths.JobsDir(), "review-prs.yaml"), []byte(jobYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ConfigFile(), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateFailsASecretWithNoSource(t *testing.T) {
	// GH_TOKEN has a source; the webhook secret HOOK has none.
	validateEnv(t, "secrets:\n  GH_TOKEN: env:GH_TOKEN\n")
	var code int
	out := captureStdout(t, func() { code = cmdValidate([]string{"job:review-prs"}, false) })
	if code != 1 {
		t.Fatalf("exit code %d, want 1:\n%s", code, out)
	}
	for _, want := range []string{"✗ job:review-prs is invalid", "secret HOOK: has no source"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not hold %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "is valid") {
		t.Errorf("output calls the job valid:\n%s", out)
	}
}

func TestValidateFailsAKeychainSourceOnLinux(t *testing.T) {
	validateEnv(t, "secrets:\n  GH_TOKEN: keychain:cue/GH_TOKEN\n  HOOK: env:HOOK\n")
	var code int
	out := captureStdout(t, func() { code = cmdValidate([]string{"job:review-prs"}, false) })
	if code != 1 || !strings.Contains(out, "only on macOS") {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
}

// A protocol 2 gate job: validate prints the hosts that gate.hosts declares, and warns
// when gate.env names secrets and gate.hosts is empty.
func TestValidatePrintsGateHostsAndWarns(t *testing.T) {
	if _, _, err := gate.FindNode(os.Environ()); err != nil {
		t.Skip(err)
	}
	setupHome(t)
	if err := os.MkdirAll(paths.JobsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	gateFile := filepath.Join(cwd, "g.gate.ts")
	if _, err := gateInit(gateFile, false); err != nil {
		t.Fatal(err)
	}
	src := "import { gate, t } from \"./.cue/gate.ts\";\nexport default gate({ data: t.object({}) }).hooks({ check: () => ({}) });\n"
	if err := os.WriteFile(gateFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	// A skill with no plugin prefix: a plugin skill needs the plugin installed, which the
	// test home lacks, and validate would warn about it.
	head := "version: 1\nskill: review\nargs: \"\"\ncwd: " + cwd + "\nharness: claude-code\npermission: auto\n" +
		"trigger: {every: 3m}\npolicy:\n  skills: [review]\n"
	jobs := map[string]string{
		"with-hosts": head + "gate: {file: g.gate.ts, env: [TYPESAFE_API_KEY], hosts: [api.typesafe.ai]}\n",
		"no-hosts":   head + "gate: {file: g.gate.ts, env: [TYPESAFE_API_KEY]}\n",
	}
	for name, body := range jobs {
		if err := os.WriteFile(filepath.Join(paths.JobsDir(), name+".yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(paths.ConfigFile(), []byte("secrets:\n  TYPESAFE_API_KEY: env:TYPESAFE_API_KEY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	out := captureStdout(t, func() { code = cmdValidate([]string{"job:with-hosts"}, false) })
	for _, want := range []string{"✓ job:with-hosts is valid", "sends to  api.typesafe.ai (declared, not enforced)", "secrets TYPESAFE_API_KEY"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("with hosts: exit %d, want %q in:\n%s", code, want, out)
		}
	}
	if strings.Contains(out, "warning") {
		t.Errorf("with hosts: unexpected warning:\n%s", out)
	}
	out = captureStdout(t, func() { code = cmdValidate([]string{"job:no-hosts"}, false) })
	// "sends to  " is the field; the warning's own text says "sends to (declared".
	if code != 0 || strings.Contains(out, "sends to  ") || !strings.Contains(out, "warning   gate.env names secrets but gate.hosts lists no host") {
		t.Errorf("no hosts: exit %d:\n%s", code, out)
	}
}

// Attack input 3: a lifecycle secret that config.yaml does not define fails cue validate.
func TestValidateFailsALifecycleSecretWithNoSource(t *testing.T) {
	setupHome(t)
	if err := os.MkdirAll(paths.JobsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"flow.lifecycle.yaml": lcFlow + "secrets: [NOT_IN_CONFIG, HAS_SOURCE]\n",
		"a.yaml":              lcPlain, "b.yaml": lcPlain,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(paths.JobsDir(), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(paths.ConfigFile(), []byte("secrets:\n  HAS_SOURCE: env:HAS_SOURCE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	out := captureStdout(t, func() { code = cmdValidate([]string{"lifecycle:flow"}, false) })
	if code != 1 || !strings.Contains(out, "✗ lifecycle:flow is invalid") || !strings.Contains(out, "secret NOT_IN_CONFIG: has no source") {
		t.Fatalf("exit code %d:\n%s", code, out)
	}
	if strings.Contains(out, "HAS_SOURCE") || strings.Contains(out, "is valid") {
		t.Errorf("output blames the secret with a source, or calls the file valid:\n%s", out)
	}
}

func TestValidatePassesUsableSources(t *testing.T) {
	validateEnv(t, "secrets:\n  GH_TOKEN: env:GH_TOKEN\n  HOOK: { command: [secret-tool, lookup, service, cue, name, HOOK] }\n")
	var code int
	out := captureStdout(t, func() { code = cmdValidate([]string{"job:review-prs"}, false) })
	if code != 0 || !strings.Contains(out, "✓ job:review-prs is valid") {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
}
