package config

import (
	"fmt"
	"os/exec"
	"strings"
)

// defaultLookup reads a secret without a source from the Keychain as cue/<name>.
func defaultLookup(name string) (string, error) {
	return keychainLookup(name, "cue/"+name)
}

// CheckSource returns nil on macOS: a Keychain item cannot be checked without a command.
func CheckSource(name string, s SecretSource) error { return nil }

// keychainLookup reads the secret name from the macOS Keychain as service svc.
// The error never contains the value.
func keychainLookup(name, svc string) (string, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", svc, "-w").Output()
	if err != nil {
		return "", fmt.Errorf("secret %s: not in the keychain as %s", name, svc)
	}
	return strings.TrimSpace(string(out)), nil
}
