package config

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestCheckJobSecretsMissingSource(t *testing.T) {
	j := &job.Job{Policy: job.Policy{Env: []string{"GH_TOKEN"}}}
	errs := CheckJobSecrets(j, nil)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "GH_TOKEN") {
		t.Errorf("errors = %v, want one that names GH_TOKEN", errs)
	}
}

func TestKeychainOnLinux(t *testing.T) {
	// An empty PATH makes any command fail to start, so a value here means a command ran.
	t.Setenv("PATH", "")
	v, err := Resolve("GH_TOKEN", SecretSource{Ref: "keychain:x"}, nil)
	if err == nil || v != "" {
		t.Fatalf("Resolve(keychain:x) = %q, %v; want an error", v, err)
	}
	for _, want := range []string{"env:", "command:", "only on macOS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not hold %q", err, want)
		}
	}
}

func TestNoSourceOnLinux(t *testing.T) {
	t.Setenv("PATH", "")
	v, err := Resolve("GH_TOKEN", SecretSource{}, nil)
	if err == nil || v != "" {
		t.Fatalf("Resolve(no source) = %q, %v; want an error", v, err)
	}
	for _, want := range []string{"env:", "command:", "GH_TOKEN"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not hold %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "only on macOS") {
		t.Errorf("error %q names macOS", err)
	}
}

func TestCheckSourceOnLinux(t *testing.T) {
	t.Setenv("PATH", "")
	for _, s := range []SecretSource{{Ref: "env:X"}, {Command: []string{"no-such-program"}}} {
		if err := CheckSource("X", s); err != nil {
			t.Errorf("CheckSource(%v) = %v; want nil", s, err)
		}
	}
	err := CheckSource("X", SecretSource{})
	if err == nil || !strings.Contains(err.Error(), "has no source") {
		t.Errorf("CheckSource(no source) = %v; want the no-source error", err)
	}
	err = CheckSource("X", SecretSource{Ref: "keychain:x"})
	if err == nil || !strings.Contains(err.Error(), "only on macOS") {
		t.Errorf("CheckSource(keychain:x) = %v; want the keychain error", err)
	}
}
