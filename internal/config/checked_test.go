package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func writeConfig(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCheckedErrors(t *testing.T) {
	cases := []struct{ name, body string }{
		{"bad syntax", "max_runs: [4\n"},
		{"bad type", "max_runs: many\n"},
		{"bad cost", "daily_cost: [1]\n"},
		{"bad duration", "keep_runs: soon\n"},
		{"negative max_runs", "max_runs: -1\n"},
		{"negative max_gates", "max_gates: -2\n"},
		{"negative max_runs_per_hour", "max_runs_per_hour: -3\n"},
		{"negative daily_cost", "daily_cost: -5\n"},
		{"nan daily_cost", "daily_cost: .nan\n"},
		{"inf daily_cost", "daily_cost: .inf\n"},
		{"negative keep_runs", "keep_runs: -1h\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, tc.body)
			c, _, err := LoadChecked()
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), "config.yaml") {
				t.Errorf("error %q does not name the file", err)
			}
			// On an error, the config holds the defaults, as Load gives them.
			if c.MaxRuns != 4 || c.DailyCost != 20 {
				t.Errorf("config after an error = %+v", c)
			}
			if got := Load(); !reflect.DeepEqual(got, c) {
				t.Errorf("Load = %+v, LoadChecked = %+v", got, c)
			}
		})
	}
}

func TestLoadCheckedWarnsOnAnUnknownKey(t *testing.T) {
	writeConfig(t, "max_runs: 7\nmax_runz: 9\nbogus: 1\n")
	c, warns, err := LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxRuns != 7 {
		t.Errorf("MaxRuns = %d", c.MaxRuns)
	}
	if want := []string{"unknown key bogus", "unknown key max_runz"}; !reflect.DeepEqual(warns, want) {
		t.Errorf("warnings = %v, want %v", warns, want)
	}
}

func TestLoadCheckedDefaults(t *testing.T) {
	// A missing file, an empty file, and a file of comments give the defaults, with no error.
	for _, body := range []string{"", "# nothing\n", "{}\n"} {
		writeConfig(t, body)
		c, warns, err := LoadChecked()
		if err != nil || len(warns) != 0 {
			t.Fatalf("%q: %v %v", body, err, warns)
		}
		if c.MaxRuns != 4 || c.MaxGates != 2 || c.MaxRunsPerHour != 0 || c.DailyCost != 20 || c.Notify != "grouped" ||
			c.KeepRuns != job.Duration(30*24*time.Hour) || c.Harnesses == nil {
			t.Errorf("%q: defaults = %+v", body, c)
		}
	}
	t.Setenv("CUE_CONFIG", t.TempDir())
	c, _, err := LoadChecked()
	if err != nil || c.MaxRuns != 4 {
		t.Errorf("no file: %+v, %v", c, err)
	}
}

func TestLoadAndLoadCheckedAgree(t *testing.T) {
	writeConfig(t, "max_runs: 6\nmax_gates: 3\nmax_runs_per_hour: 10\ndaily_cost: 35.5\nnotify: each\nkeep_runs: 7d\npath: /x\nharnesses:\n  claude-code: {binary: /c}\n")
	c, _, err := LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	if got := Load(); !reflect.DeepEqual(got, c) {
		t.Errorf("Load = %+v, LoadChecked = %+v", got, c)
	}
	if c.MaxRuns != 6 || c.MaxGates != 3 || c.MaxRunsPerHour != 10 || c.DailyCost != 35.5 || c.Notify != "each" ||
		c.KeepRuns != job.Duration(7*24*time.Hour) || c.Path != "/x" || c.Harnesses["claude-code"].Binary != "/c" {
		t.Errorf("config = %+v", c)
	}
}

// A typo does not give the defaults to a running daemon: Load drops the error, so the daemon
// uses LoadChecked.
func TestLoadStillDropsTheError(t *testing.T) {
	writeConfig(t, "max_runs: [4\n")
	if c := Load(); c.MaxRuns != 4 || c.DailyCost != 20 {
		t.Errorf("Load = %+v", c)
	}
}

func TestLiveCopiesOnlyTheLiveKeys(t *testing.T) {
	old := Config{
		MaxRuns: 4, MaxGates: 2, MaxRunsPerHour: 0, DailyCost: 20, Notify: "grouped", KeepRuns: job.Duration(time.Hour),
		Path: "/old", Harnesses: map[string]Harness{"claude-code": {Binary: "/old"}},
		Secrets:  map[string]SecretSource{"A": {Ref: "env:A"}},
		Webhooks: Webhooks{Listen: "127.0.0.1:1"},
	}
	next := Config{
		MaxRuns: 9, MaxGates: 5, MaxRunsPerHour: 7, DailyCost: 99, Notify: "each", KeepRuns: job.Duration(48 * time.Hour),
		Path: "/new", Harnesses: map[string]Harness{"claude-code": {Binary: "/new"}},
		Secrets:  map[string]SecretSource{"B": {Ref: "env:B"}},
		Webhooks: Webhooks{Listen: "127.0.0.1:2"},
	}
	got := Live(old, next)
	if got.MaxRuns != 9 || got.MaxGates != 5 || got.MaxRunsPerHour != 7 || got.DailyCost != 99 || got.Notify != "each" ||
		got.KeepRuns != job.Duration(48*time.Hour) {
		t.Errorf("live keys = %+v", got)
	}
	if got.Path != "/old" || got.Harnesses["claude-code"].Binary != "/old" || got.Secrets["A"].Ref != "env:A" || got.Secrets["B"].Ref != "" ||
		got.Webhooks.Listen != "127.0.0.1:1" {
		t.Errorf("keys that are read at start changed: %+v", got)
	}
	if old.MaxRuns != 4 {
		t.Error("Live changed its argument")
	}
}

// A bad value names the key and the value, so a person can fix the file.
func TestLoadCheckedNamesABadValue(t *testing.T) {
	writeConfig(t, "max_runs: -1\ndaily_cost: -5\n")
	_, _, err := LoadChecked()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"max_runs must be 0 or more, not -1", "daily_cost must be a number of dollars, 0 or more, not -5"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// A config file that cannot be read is an error; a missing file is not.
func TestLoadCheckedUnreadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	if _, _, err := LoadChecked(); err != nil {
		t.Fatalf("missing file: %v", err)
	}
	// A folder in the place of the file cannot be read.
	if err := os.Mkdir(filepath.Join(dir, "config.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, _, err := LoadChecked()
	if err == nil || !strings.Contains(err.Error(), "config.yaml") {
		t.Fatalf("error %v, want one that names config.yaml", err)
	}
	if c.MaxRuns != 4 {
		t.Errorf("config after an error = %+v", c)
	}
}
