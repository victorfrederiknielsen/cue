package job

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Plugin is one Claude Code plugin that a run loads with --plugin-dir.
type Plugin struct {
	// Key is name@marketplace, as in Claude Code's installed_plugins.json.
	Key     string `json:"key"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Path is the plugin folder that the run loads.
	Path string `json:"path"`
	// Pinned is true when the job's plugins block names the version.
	Pinned bool `json:"pinned,omitempty"`
}

// String is the plugin as cue shows it: "dev@acmecorp-internal 1.0.24 (pinned)".
func (p Plugin) String() string {
	s := p.Key + " " + p.Version
	if p.Pinned {
		s += " (pinned)"
	} else {
		s += " (installed)"
	}
	return s
}

var pluginKeyRE = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+$`)
var pluginVersionRE = regexp.MustCompile(`^[A-Za-z0-9._+-]*$`)

// validatePlugins checks the form of the plugins block.
func (j *Job) validatePlugins() []string {
	var p []string
	keys := make([]string, 0, len(j.Plugins))
	for k := range j.Plugins {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	names := map[string]string{}
	for _, k := range keys {
		if !pluginKeyRE.MatchString(k) {
			p = append(p, fmt.Sprintf("plugins: %q is not name@marketplace", k))
			continue
		}
		if v := j.Plugins[k]; !pluginVersionRE.MatchString(v) || v == "." || v == ".." {
			p = append(p, fmt.Sprintf("plugins.%s: %q is not a version", k, v))
		}
		name, _, _ := strings.Cut(k, "@")
		if other, ok := names[name]; ok {
			p = append(p, fmt.Sprintf("plugins: %s and %s have the same name; a run can load only one", other, k))
		}
		names[name] = k
	}
	if len(j.Plugins) > 0 && j.Harness != "" && j.Harness != "claude-code" {
		p = append(p, "plugins: only harness claude-code loads plugins")
	}
	return p
}

// PluginNames returns the plugin names that the job's skill, policy.skills, and
// policy.agents use, from names of the form plugin:name.
func (j *Job) PluginNames() []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		n = strings.TrimPrefix(strings.TrimSpace(n), "/")
		plugin, _, ok := strings.Cut(n, ":")
		if !ok || plugin == "" || seen[plugin] {
			return
		}
		seen[plugin] = true
		out = append(out, plugin)
	}
	add(j.Skill)
	for _, s := range j.Policy.Skills {
		add(s)
	}
	for _, a := range j.Policy.Agents {
		add(a)
	}
	sort.Strings(out)
	return out
}

type installedEntry struct {
	Scope       string `json:"scope"`
	ProjectPath string `json:"projectPath"`
	InstallPath string `json:"installPath"`
	Version     string `json:"version"`
}

// readInstalled reads <home>/.claude/plugins/installed_plugins.json. A missing file is no
// plugins.
func readInstalled(home string) (map[string][]installedEntry, error) {
	b, err := os.ReadFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	if os.IsNotExist(err) {
		return map[string][]installedEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Plugins map[string][]installedEntry `json:"plugins"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("installed_plugins.json: %v", err)
	}
	return f.Plugins, nil
}

// pickEntry returns the install of a plugin for cwd: a project install of cwd, else the
// user install.
func pickEntry(entries []installedEntry, cwd string) (installedEntry, bool) {
	for _, e := range entries {
		if e.ProjectPath != "" && filepath.Clean(e.ProjectPath) == filepath.Clean(cwd) {
			return e, true
		}
	}
	for _, e := range entries {
		if e.Scope == "user" {
			return e, true
		}
	}
	return installedEntry{}, false
}

// projectEnables reports whether a settings file in cwd names the plugin key, so that the
// run loads it from the project source.
func projectEnables(cwd, key string) bool {
	for _, f := range projectSettingsFiles {
		b, err := os.ReadFile(filepath.Join(cwd, f))
		if err != nil {
			continue
		}
		var s struct {
			EnabledPlugins map[string]bool `json:"enabledPlugins"`
		}
		if json.Unmarshal(b, &s) == nil && s.EnabledPlugins[key] {
			return true
		}
	}
	return false
}

// ResolvePlugins returns the plugins that a run of the job loads, in key order: each plugin
// in the plugins block, and each plugin that PluginNames uses. An unpinned plugin is the
// installed version. A pinned plugin is the folder of that version in Claude Code's plugin
// cache. A plugin that a settings file in cwd enables, and that the job does not pin, is
// left to the project source.
func (j *Job) ResolvePlugins(home string) ([]Plugin, error) {
	if j.Harness != "" && j.Harness != "claude-code" {
		return nil, nil
	}
	wanted := map[string]string{}
	for k, v := range j.Plugins {
		wanted[k] = v
	}
	names := j.PluginNames()
	if len(wanted) == 0 && len(names) == 0 {
		return nil, nil
	}
	installed, err := readInstalled(home)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if pluginKeyFor(wanted, name) != "" {
			continue
		}
		var keys []string
		for k := range installed {
			if n, _, _ := strings.Cut(k, "@"); n == name {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		switch len(keys) {
		case 0:
			return nil, fmt.Errorf("plugin %s is not installed: install it with `claude plugin install`", name)
		case 1:
			if projectEnables(j.Cwd, keys[0]) {
				continue
			}
			wanted[keys[0]] = ""
		default:
			return nil, fmt.Errorf("plugin %s is installed from more than one marketplace (%s): name one under plugins", name, strings.Join(keys, ", "))
		}
	}
	keys := make([]string, 0, len(wanted))
	for k := range wanted {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Plugin
	for _, k := range keys {
		e, ok := pickEntry(installed[k], j.Cwd)
		if !ok {
			return nil, fmt.Errorf("plugin %s is not installed: install it with `claude plugin install %s`", k, k)
		}
		name, _, _ := strings.Cut(k, "@")
		p := Plugin{Key: k, Name: name, Version: e.Version, Path: e.InstallPath}
		if v := wanted[k]; v != "" {
			p.Version, p.Pinned = v, true
			p.Path = filepath.Join(filepath.Dir(e.InstallPath), v)
		}
		if _, err := os.Stat(filepath.Join(p.Path, ".claude-plugin", "plugin.json")); err != nil {
			if p.Pinned {
				return nil, fmt.Errorf("plugin %s %s is not in Claude Code's plugin cache (%s); pin a version that is there, or remove the pin", k, p.Version, filepath.Dir(p.Path))
			}
			return nil, fmt.Errorf("plugin %s: %s has no .claude-plugin/plugin.json", k, p.Path)
		}
		out = append(out, p)
	}
	return out, nil
}

func pluginKeyFor(wanted map[string]string, name string) string {
	for k := range wanted {
		if n, _, _ := strings.Cut(k, "@"); n == name {
			return k
		}
	}
	return ""
}
