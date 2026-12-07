package config

import (
	"fmt"
	"strings"
)

// keychainLookup returns an error and runs no command: keychain sources exist only on macOS.
func keychainLookup(name, svc string) (string, error) {
	return "", fmt.Errorf("secret %s: `keychain:` sources exist only on macOS. On Linux, use `env:NAME` or `command:<program>`, such as `command:secret-tool lookup service cue name %s`", name, name)
}

// defaultLookup returns the no-source error and runs no command: Linux has no default source.
func defaultLookup(name string) (string, error) {
	return "", noSourceError(name)
}

func noSourceError(name string) error {
	return fmt.Errorf("secret %s: has no source. Add one under `secrets:` in config.yaml: `%s: env:%s` with the value in `daemon.env`, or `%s: { command: [secret-tool, lookup, service, cue, name, %s] }`", name, name, name, name, name)
}

// CheckSource returns the error that Resolve would return for s on this platform, or nil
// when the source can work. It runs nothing and reads nothing.
func CheckSource(name string, s SecretSource) error {
	switch {
	case len(s.Command) == 0 && s.Ref == "":
		return noSourceError(name)
	case len(s.Command) == 0 && strings.HasPrefix(s.Ref, "keychain:"):
		_, err := keychainLookup(name, "")
		return err
	}
	return nil
}
