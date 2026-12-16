package daemon

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// announceTTL is how long an announced file hash counts.
const announceTTL = time.Minute

// announced is a file hash that a caller of POST /reload said it will write.
type announced struct {
	hash string
	at   time.Time
}

// cfg returns the config snapshot. One dispatch takes one snapshot.
func (d *Daemon) cfg() config.Config {
	if p := d.cfgp.Load(); p != nil {
		return *p
	}
	return config.Config{}
}

// setCfg stores a new config snapshot.
func (d *Daemon) setCfg(c config.Config) { d.cfgp.Store(&c) }

// configError returns why config.yaml is not loaded, or "".
func (d *Daemon) configError() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfgErr
}

// announce records the file hashes of a POST /reload body.
func (d *Daemon) announce(m map[string]string) {
	if len(m) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.announces == nil {
		d.announces = map[string]announced{}
	}
	for f, h := range m {
		d.announces[f] = announced{hash: h, at: time.Now()}
	}
}

// loadStartConfig reads config.yaml at start and records its state. It logs an error and
// each warning, as a reload does. On an error the daemon runs on the defaults.
func (d *Daemon) loadStartConfig() {
	c, warns, err := config.LoadChecked()
	if err != nil {
		d.logf("config.yaml is not loaded: %v; cue runs on the defaults", err)
	}
	for _, w := range warns {
		d.logf("config.yaml: %s", w)
	}
	d.setCfg(c)
	mt := configMtime()
	d.mu.Lock()
	d.cfgMtime = mt
	if err != nil {
		d.cfgErr = err.Error()
	}
	if d.settingVals == nil {
		d.settingVals = map[string]map[string]string{}
	}
	d.settingVals["config.yaml"] = settings.GlobalValues(c)
	d.mu.Unlock()
}

func configMtime() time.Time {
	if fi, err := os.Stat(paths.ConfigFile()); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// reloadConfig loads config.yaml when its modification time changed. On success it applies
// the live keys. On an error it keeps the last good values and keeps the error for the status.
func (d *Daemon) reloadConfig() {
	mt := configMtime()
	d.mu.Lock()
	same := mt.Equal(d.cfgMtime)
	d.mu.Unlock()
	if same {
		return
	}
	// A missing file gives the defaults. A file that cannot be read is an error, as a
	// broken file is.
	raw, err := os.ReadFile(paths.ConfigFile())
	if errors.Is(err, fs.ErrNotExist) {
		raw, err = nil, nil
	}
	var c config.Config
	var warns []string
	if err == nil {
		c, warns, err = config.ParseChecked(raw)
	}
	d.mu.Lock()
	d.cfgMtime = mt
	if err != nil {
		d.cfgErr = err.Error()
		d.mu.Unlock()
		d.logf("config.yaml is not loaded: %v; cue keeps the last good values", err)
		return
	}
	d.cfgErr = ""
	d.mu.Unlock()
	for _, w := range warns {
		d.logf("config.yaml: %s", w)
	}
	next := config.Live(d.cfg(), c)
	d.setCfg(next)
	d.logSettings(settings.LevelGlobal, "config.yaml", "", settings.GlobalValues(next), lifecycleinstall.HashHex(raw), nil, "", "")
}

// logSettings compares the rows of a file with their values at the last load, and logs one
// setting line for each change. The first load of a file logs nothing.
//
// A value that the lifecycle gave (origin says "lifecycle") is named with lifecycleFile, and its
// "by" comes from the announcement of that file. A lifecycle change reloads each of its jobs, so
// the announcement of the lifecycle file stays until it expires: each job logs its own line.
func (d *Daemon) logSettings(level settings.Level, file, jobName string, vals map[string]string, hash string, origin map[string]string, lifecycleFile, lifecycleHash string) {
	d.mu.Lock()
	if d.settingVals == nil {
		d.settingVals = map[string]map[string]string{}
	}
	old := d.settingVals[file]
	d.settingVals[file] = vals
	announcedBy := func(f, h string) string {
		if a, ok := d.announces[f]; ok && a.hash == h && time.Since(a.at) < announceTTL {
			return "tui"
		}
		return "file"
	}
	by := announcedBy(file, hash)
	delete(d.announces, file)
	byLifecycle := "file"
	if lifecycleFile != "" {
		byLifecycle = announcedBy(lifecycleFile, lifecycleHash)
	}
	d.mu.Unlock()
	if old == nil {
		return
	}
	if level == settings.LevelJob {
		d.logWidening(old, vals, file, jobName, by, origin, lifecycleFile, byLifecycle)
	}
	for _, r := range settings.RowsFor(level) {
		if r.Widens || old[r.Key] == vals[r.Key] {
			continue
		}
		at, who := file, by
		if level == settings.LevelJob && lifecycleFile != "" && origin[r.Key] == "lifecycle" {
			at, who = lifecycleFile, byLifecycle
		}
		line := fmt.Sprintf("setting %s %s → %s in %s (%s)", r.Key, old[r.Key], vals[r.Key], at, who)
		if level == settings.LevelGlobal {
			d.logf("%s", line)
			continue
		}
		d.Store.LogCheck(store.GateCheck{Job: jobName, At: time.Now().Unix(), Result: "setting", Summary: line, Hook: "setting"})
	}
}

// jobLogVals returns the values that logSettings compares for a job: the table values, and for
// the five rows that widen a run the full text of each entry (see settings.JobLogValues).
func jobLogVals(j *job.Job) map[string]string {
	v := settings.JobValues(j)
	for k, l := range settings.JobLogValues(j) {
		v[k] = strings.Join(l, "\n")
	}
	return v
}

// logWidening logs the change of a row that widens a run. A list logs +entry and −entry for
// each entry that came or went, so that a swap of two entries shows. permission and cwd log
// old → new. A secret shows by name only: no value is ever in the text.
func (d *Daemon) logWidening(old, vals map[string]string, file, jobName, by string, origin map[string]string, lifecycleFile, byLifecycle string) {
	for _, k := range settings.LogKeys() {
		o, n := old[k], vals[k]
		if o == n {
			continue
		}
		at, who := file, by
		if lifecycleFile != "" && fromLifecycle(origin, k) {
			at, who = lifecycleFile, byLifecycle
		}
		var lines []string
		switch k {
		case "permission", "cwd":
			lines = append(lines, fmt.Sprintf("setting %s %s → %s in %s (%s)", k, shown(o), shown(n), at, who))
		default:
			oldSet, newSet := entrySet(o), entrySet(n)
			for _, e := range splitEntries(n) {
				if !oldSet[e] {
					lines = append(lines, fmt.Sprintf("setting %s +%s in %s (%s)", k, e, at, who))
				}
			}
			for _, e := range splitEntries(o) {
				if !newSet[e] {
					lines = append(lines, fmt.Sprintf("setting %s −%s in %s (%s)", k, e, at, who))
				}
			}
		}
		for _, line := range lines {
			d.Store.LogCheck(store.GateCheck{Job: jobName, At: time.Now().Unix(), Result: "setting", Summary: line, Hook: "setting"})
		}
	}
}

func shown(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func splitEntries(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func entrySet(s string) map[string]bool {
	m := map[string]bool{}
	for _, e := range splitEntries(s) {
		m[e] = true
	}
	return m
}

// fromLifecycle reports whether the lifecycle gave the value of a log key to the job.
func fromLifecycle(origin map[string]string, key string) bool {
	switch key {
	case "cwd":
		return origin["cwd"] == "lifecycle"
	case "gate.env":
		for k, v := range origin {
			if v == "lifecycle" && strings.HasPrefix(k, "gate.env.") {
				return true
			}
		}
	}
	return false
}

// forgetSettings drops the saved values of a removed job file.
func (d *Daemon) forgetSettings(file string) {
	d.mu.Lock()
	delete(d.settingVals, file)
	delete(d.announces, file)
	d.mu.Unlock()
}
