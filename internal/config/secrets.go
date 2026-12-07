package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"gopkg.in/yaml.v3"
)

// DefaultSecretTimeout is how long a secret command may run.
const DefaultSecretTimeout = 10 * time.Second

// SecretSource says where the value of a secret comes from. In YAML it is a string
// (keychain:<service> or env:<name>) or a mapping with a command:
//
//	GH_TOKEN: { command: [gh, auth, token], cache: 5m, timeout: 10s }
type SecretSource struct {
	Ref     string       // keychain:<service> or env:<name>; empty means keychain:cue/<name>
	Command []string     `yaml:"command"`
	Cache   job.Duration `yaml:"cache"`   // how long to reuse a value; 0 runs the command every time
	Timeout job.Duration `yaml:"timeout"` // DefaultSecretTimeout when 0
}

// UnmarshalYAML reads a string or a command mapping.
func (s *SecretSource) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return n.Decode(&s.Ref)
	}
	type plain SecretSource
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*s = SecretSource(p)
	return nil
}

// CheckJobSecrets checks that each secret that a job needs has a source in secrets. It returns
// one error for each name that fails, in the order of job.SecretNames.
func CheckJobSecrets(j *job.Job, secrets map[string]SecretSource) []error {
	var errs []error
	for _, n := range j.SecretNames() {
		if err := CheckSource(n, secrets[n]); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// Keychain returns the keychain service of the source, or "" when it is not a keychain source.
func (s SecretSource) Keychain(name string) string {
	switch {
	case len(s.Command) > 0:
		return ""
	case s.Ref == "":
		return "cue/" + name
	case strings.HasPrefix(s.Ref, "keychain:"):
		return strings.TrimPrefix(s.Ref, "keychain:")
	}
	return ""
}

// String describes the source without its value.
func (s SecretSource) String() string {
	if len(s.Command) > 0 {
		return "command " + strings.Join(s.Command, " ")
	}
	return s.Ref
}

// Resolve returns the value of secret name. A command runs with env, outside any
// sandbox; its trimmed stdout is the value. Errors never contain the value.
func Resolve(name string, s SecretSource, env []string) (string, error) {
	if len(s.Command) > 0 {
		return runSecretCommand(name, s, env)
	}
	switch {
	case strings.HasPrefix(s.Ref, "env:"):
		v := os.Getenv(strings.TrimPrefix(s.Ref, "env:"))
		if v == "" {
			return "", fmt.Errorf("secret %s: %s is not set", name, s.Ref)
		}
		return v, nil
	case s.Ref == "":
		return defaultLookup(name)
	case strings.HasPrefix(s.Ref, "keychain:"):
		return keychainLookup(name, s.Keychain(name))
	}
	return "", fmt.Errorf("secret %s: unknown source %q", name, s.Ref)
}

func runSecretCommand(name string, s SecretSource, env []string) (string, error) {
	timeout := time.Duration(s.Timeout)
	if timeout <= 0 {
		timeout = DefaultSecretTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Command[0], s.Command[1:]...)
	cmd.Env = env
	// The command and its children run in their own process group; a timeout kills the
	// group, so a child that holds stdout open cannot keep the call waiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	desc := strings.Join(s.Command, " ")
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("secret %s: %s did not finish in %s", name, desc, timeout)
	case err != nil:
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg != "" {
			msg = ": " + msg
		}
		return "", fmt.Errorf("secret %s: %s failed (%v)%s", name, desc, err, msg)
	}
	v := strings.TrimSpace(stdout.String())
	if v == "" {
		return "", fmt.Errorf("secret %s: %s printed nothing", name, desc)
	}
	return v, nil
}
