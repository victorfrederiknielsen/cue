// Package config reads ~/.config/cue/config.yaml.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"gopkg.in/yaml.v3"
)

// Config is the global configuration.
type Config struct {
	// MaxRuns is the number of slots: processes with a Claude session that cue starts at
	// once (runs, replies, manual runs, model gates). An attach may borrow a slot above it.
	MaxRuns int `yaml:"max_runs"`
	// MaxGates is the number of model gate checks at once. Each also takes a slot.
	MaxGates int `yaml:"max_gates"`
	// MaxRunsPerHour limits the runs that start in an hour; 0 means no limit. Replies
	// and manual runs do not wait for it.
	MaxRunsPerHour int                `yaml:"max_runs_per_hour"`
	DailyCost      float64            `yaml:"daily_cost"`
	Notify         string             `yaml:"notify"`
	Path           string             `yaml:"path"`
	Harnesses      map[string]Harness `yaml:"harnesses"`
	// Secrets maps a name to its source: keychain:<service>, env:<name>, or
	// {command: [...], cache: 5m}. See SecretSource.
	Secrets map[string]SecretSource `yaml:"secrets"`
	// KeepRuns is how long cue keeps the folders of ended runs and the ended items: 30d by default.
	KeepRuns job.Duration `yaml:"keep_runs"`
	// Webhooks configures the webhook listener. It is off until Listen is set.
	Webhooks Webhooks `yaml:"webhooks"`
}

// Webhooks configures the HTTP listener that takes webhook requests.
type Webhooks struct {
	// Listen is the address to listen on, such as 127.0.0.1:7460. Empty turns it off.
	Listen string `yaml:"listen"`
	// Forward lists the repositories whose GitHub events the daemon forwards to POST /hooks
	// with `gh webhook forward`. It needs Listen. The daemon validates each entry at start.
	Forward []Forward `yaml:"forward"`
}

// Forward is one `gh webhook forward` process: one repository and its events.
type Forward struct {
	Repo   string   `yaml:"repo"`
	Events []string `yaml:"events"`
}

// Harness pins one harness binary.
type Harness struct {
	Binary  string `yaml:"binary"`
	Version string `yaml:"version"`
}

// Load reads the config file and fills in defaults. It drops a decode error: a file that
// does not decode gives the defaults. Use LoadChecked to see the error.
func Load() Config {
	c, _, _ := LoadChecked()
	return c
}

// LoadChecked reads the config file and fills in defaults. It returns an error for a file
// that cannot be read, bad syntax, a bad type, or a bad value, and a warning for each unknown
// key. A missing file is not an error. On an error, the Config holds the defaults.
func LoadChecked() (Config, []string, error) {
	b, err := os.ReadFile(paths.ConfigFile())
	if errors.Is(err, fs.ErrNotExist) {
		return withDefaults(Config{}), nil, nil
	}
	if err != nil {
		return withDefaults(Config{}), nil, fmt.Errorf("config.yaml: %w", err)
	}
	return ParseChecked(b)
}

// ParseChecked is LoadChecked for the bytes of a config file.
func ParseChecked(b []byte) (Config, []string, error) {
	c := Config{}
	var warns []string
	if err := yaml.Unmarshal(b, &c); err != nil {
		return withDefaults(Config{}), nil, fmt.Errorf("config.yaml: %w", err)
	}
	if err := c.check(); err != nil {
		return withDefaults(Config{}), nil, fmt.Errorf("config.yaml: %w", err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(b, &m); err == nil {
		known := map[string]bool{}
		t := reflect.TypeOf(c)
		for i := 0; i < t.NumField(); i++ {
			known[strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0]] = true
		}
		var keys []string
		for k := range m {
			if !known[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			warns = append(warns, "unknown key "+k)
		}
	}
	return withDefaults(c), warns, nil
}

// Live copies the global keys that the daemon applies without a restart (max_runs,
// max_gates, max_runs_per_hour, daily_cost, notify, keep_runs) from new into old and returns
// the result. The other keys of old stay: they are read at start.
func Live(old, new Config) Config {
	old.MaxRuns = new.MaxRuns
	old.MaxGates = new.MaxGates
	old.MaxRunsPerHour = new.MaxRunsPerHour
	old.DailyCost = new.DailyCost
	old.Notify = new.Notify
	old.KeepRuns = new.KeepRuns
	return old
}

// check refuses the values that withDefaults would otherwise hide: negative counts, a daily
// cost that is not a finite number of 0 or more, and a negative keep_runs.
func (c Config) check() error {
	var p []string
	for _, n := range []struct {
		key string
		v   int
	}{{"max_runs", c.MaxRuns}, {"max_gates", c.MaxGates}, {"max_runs_per_hour", c.MaxRunsPerHour}} {
		if n.v < 0 {
			p = append(p, fmt.Sprintf("%s must be 0 or more, not %d", n.key, n.v))
		}
	}
	if !job.ValidDollars(c.DailyCost) {
		p = append(p, fmt.Sprintf("daily_cost must be a number of dollars, 0 or more, not %v", c.DailyCost))
	}
	if c.KeepRuns < 0 {
		p = append(p, "keep_runs must be more than 0")
	}
	if len(p) > 0 {
		return errors.New(strings.Join(p, "; "))
	}
	return nil
}

func withDefaults(c Config) Config {
	if c.MaxRuns == 0 {
		c.MaxRuns = 4
	}
	if c.MaxGates <= 0 {
		c.MaxGates = 2
	}
	if c.MaxRunsPerHour < 0 {
		c.MaxRunsPerHour = 0
	}
	if c.DailyCost == 0 {
		c.DailyCost = 20
	}
	if c.Notify == "" {
		c.Notify = "grouped"
	}
	if c.KeepRuns <= 0 {
		c.KeepRuns = job.Duration(30 * 24 * time.Hour)
	}
	if c.Harnesses == nil {
		c.Harnesses = map[string]Harness{}
	}
	return c
}

// Binary returns the binary for a harness.
func (c Config) Binary(harness string) string {
	if h, ok := c.Harnesses[harness]; ok && h.Binary != "" {
		return h.Binary
	}
	if harness == "claude-code" {
		return "claude"
	}
	return ""
}
