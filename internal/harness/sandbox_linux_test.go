package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBwrap puts a script named bwrap and a socat on PATH, and nothing else.
func fakeBwrap(t *testing.T, script string) {
	t.Helper()
	dir := fakeTools(t, map[string]string{"bwrap": script, "socat": "#!/bin/sh\nexit 0\n"})
	t.Setenv("PATH", dir)
}

// fakeTools writes each named script that is not empty into a new folder.
func fakeTools(t *testing.T, tools map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, script := range tools {
		if script == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSandboxProbe(t *testing.T) {
	t.Run("passes", func(t *testing.T) {
		fakeBwrap(t, "#!/bin/sh\nexit 0\n")
		if err := SandboxProbe(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("fails with the first line of the output", func(t *testing.T) {
		fakeBwrap(t, "#!/bin/sh\necho 'bwrap: setting up uid map: Permission denied' >&2\necho second line >&2\nexit 1\n")
		err := SandboxProbe()
		if err == nil || !strings.Contains(err.Error(), "the sandbox did not start: bwrap: setting up uid map: Permission denied") || strings.Contains(err.Error(), "second line") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("bwrap is missing", func(t *testing.T) {
		fakeBwrap(t, "")
		if err := SandboxProbe(); err == nil || !strings.Contains(err.Error(), "bwrap is not installed") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("socat is missing", func(t *testing.T) {
		t.Setenv("PATH", fakeTools(t, map[string]string{"bwrap": "#!/bin/sh\nexit 0\n"}))
		if err := SandboxProbe(); err == nil || !strings.Contains(err.Error(), "socat is not installed") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("the harness health check stops at the probe", func(t *testing.T) {
		fakeBwrap(t, "#!/bin/sh\necho 'bwrap: no' >&2\nexit 1\n")
		if err := (ClaudeCode{}).Health(t.Context(), "/nonexistent/claude"); err == nil || !strings.Contains(err.Error(), "the sandbox did not start") {
			t.Fatalf("error = %v", err)
		}
	})
}
