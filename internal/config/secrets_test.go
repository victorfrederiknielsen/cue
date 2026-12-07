package config

import (
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"gopkg.in/yaml.v3"
)

func TestSecretSourceYAML(t *testing.T) {
	var c Config
	err := yaml.Unmarshal([]byte(`
secrets:
  hook: env:HOOK
  plain: keychain:cue/plain
  GH_TOKEN: { command: [gh, auth, token] }
  GCP: { command: [gcloud, auth, print-access-token], cache: 5m, timeout: 3s }
`), &c)
	if err != nil {
		t.Fatal(err)
	}
	if c.Secrets["hook"].Ref != "env:HOOK" || c.Secrets["plain"].Keychain("plain") != "cue/plain" {
		t.Fatalf("string sources: %+v", c.Secrets)
	}
	gh := c.Secrets["GH_TOKEN"]
	if strings.Join(gh.Command, " ") != "gh auth token" || gh.Cache != 0 || gh.Keychain("GH_TOKEN") != "" {
		t.Fatalf("GH_TOKEN = %+v", gh)
	}
	gcp := c.Secrets["GCP"]
	if gcp.Cache != job.Duration(5*time.Minute) || gcp.Timeout != job.Duration(3*time.Second) {
		t.Fatalf("GCP = %+v", gcp)
	}
	if got := (SecretSource{}).Keychain("X"); got != "cue/X" {
		t.Fatalf("default keychain service = %q", got)
	}
}

func sh(script string) SecretSource {
	return SecretSource{Command: []string{"/bin/sh", "-c", script}}
}

func TestResolveCommand(t *testing.T) {
	v, err := Resolve("T", sh(`printf '  tok-%s\n' "$CUE_TEST_PART"`), []string{"CUE_TEST_PART=abc"})
	if err != nil || v != "tok-abc" {
		t.Fatalf("value %q, err %v", v, err)
	}
}

func TestResolveCommandFailuresNeverShowTheValue(t *testing.T) {
	// The scripts print the value from the environment, so it is not in the command line.
	env := []string{"V=leaked-value"}
	slow := sh(`sleep 5; echo "$V"`)
	slow.Timeout = job.Duration(100 * time.Millisecond)
	cases := map[string]struct {
		src  SecretSource
		want string
	}{
		"non-zero exit": {sh(`echo "$V"; echo 'not logged in' >&2; exit 4`), "failed (exit status 4): not logged in"},
		"empty output":  {sh("echo '   '"), "printed nothing"},
		"timeout":       {slow, "did not finish in 100ms"},
		"no binary":     {SecretSource{Command: []string{"/no/such/tool"}}, "failed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			v, err := Resolve("T", c.src, env)
			if err == nil || v != "" {
				t.Fatalf("value %q, err %v", v, err)
			}
			if !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "secret T: ") {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if strings.Contains(err.Error(), "leaked-value") {
				t.Fatalf("the error shows the value: %v", err)
			}
			if time.Since(start) > 3*time.Second {
				t.Fatalf("took %s", time.Since(start))
			}
		})
	}
}

func TestResolveEnvAndUnknown(t *testing.T) {
	t.Setenv("CUE_TEST_SECRET", "s3cret")
	if v, err := Resolve("T", SecretSource{Ref: "env:CUE_TEST_SECRET"}, nil); err != nil || v != "s3cret" {
		t.Fatalf("value %q, err %v", v, err)
	}
	if _, err := Resolve("T", SecretSource{Ref: "env:CUE_TEST_UNSET"}, nil); err == nil {
		t.Fatal("an unset env source resolved")
	}
	if _, err := Resolve("T", SecretSource{Ref: "vault:x"}, nil); err == nil || !strings.Contains(err.Error(), "unknown source") {
		t.Fatalf("err = %v", err)
	}
}
