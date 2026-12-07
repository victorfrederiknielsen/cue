package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// setHarnessPin keeps the comments and the order of config.yaml.
func TestSetHarnessPinKeepsComments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	file := filepath.Join(dir, "config.yaml")
	before := "# my settings\nmax_runs: 6 # six at once\n\nharnesses:\n  claude-code:\n    binary: /old/claude # old\n    version: 1.0.0\nnotify: grouped\n"
	if err := os.WriteFile(file, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setHarnessPin("/new/claude", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	want := "# my settings\nmax_runs: 6 # six at once\n\nharnesses:\n  claude-code:\n    binary: /new/claude # old\n    version: 2.0.0\nnotify: grouped\n"
	if string(got) != want {
		t.Errorf("config.yaml =\n%s\nwant\n%s", got, want)
	}
	c := config.Load()
	if h := c.Harnesses["claude-code"]; h.Binary != "/new/claude" || h.Version != "2.0.0" {
		t.Errorf("harness = %+v", h)
	}
}

// With no config.yaml, setHarnessPin makes one that loads.
func TestSetHarnessPinMakesTheFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	if err := setHarnessPin("/bin/claude", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if !strings.Contains(string(got), "claude-code:") {
		t.Errorf("config.yaml = %q", got)
	}
	if h := config.Load().Harnesses["claude-code"]; h.Binary != "/bin/claude" || h.Version != "2.0.0" {
		t.Errorf("harness = %+v", h)
	}
}

func TestWatchdogAlert(t *testing.T) {
	cases := []struct {
		name                           string
		stale, loaded, running, failed bool
		want                           bool
	}{
		{"running with a stale heartbeat", true, true, true, false, false},
		{"running with a fresh heartbeat", false, true, true, false, false},
		{"failed with a fresh heartbeat", false, true, false, true, true},
		{"failed with a stale heartbeat", true, true, false, true, true},
		{"not loaded with a stale heartbeat", true, false, false, false, true},
		{"not loaded with a fresh heartbeat", false, false, false, false, false},
		{"stopped with a stale heartbeat", true, true, false, false, true},
		{"stopped with a fresh heartbeat", false, true, false, false, false},
	}
	for _, c := range cases {
		if got := watchdogAlert(c.stale, c.loaded, c.running, c.failed); got != c.want {
			t.Errorf("%s: watchdogAlert(stale %v, loaded %v, running %v, failed %v) = %v, want %v",
				c.name, c.stale, c.loaded, c.running, c.failed, got, c.want)
		}
	}
}

// The watchdog restarts a daemon that the service manager runs but whose main loop stopped.
func TestWatchdogRestart(t *testing.T) {
	cases := []struct {
		name            string
		staleFor        time.Duration
		loaded, running bool
		want            bool
	}{
		{"running, hung past the limit", 11 * time.Minute, true, true, true},
		{"running, stale but within the limit", 5 * time.Minute, true, true, false},
		{"running by hand, hung", time.Hour, false, false, false},
		{"loaded but stopped", time.Hour, true, false, false},
	}
	for _, c := range cases {
		if got := watchdogRestart(c.staleFor, c.loaded, c.running); got != c.want {
			t.Errorf("%s: watchdogRestart = %v, want %v", c.name, got, c.want)
		}
	}
}
