package job

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// projectSettingsFiles are the Claude Code settings files that a run loads from its cwd.
var projectSettingsFiles = []string{".claude/settings.json", ".claude/settings.local.json"}

// riskySettingsKeys are settings keys that run commands or change the session outside the
// guard and the sandbox, with what each one does.
var riskySettingsKeys = map[string]string{
	"hooks":                      "hooks run commands",
	"apiKeyHelper":               "apiKeyHelper runs a command",
	"awsAuthRefresh":             "awsAuthRefresh runs a command",
	"awsCredentialExport":        "awsCredentialExport runs a command",
	"env":                        "env sets the session's environment",
	"statusLine":                 "statusLine runs a command",
	"enableAllProjectMcpServers": "enableAllProjectMcpServers starts the project's MCP servers",
	"enabledMcpjsonServers":      "enabledMcpjsonServers starts the project's MCP servers",
}

// ProjectSettingsWarnings returns a warning for each Claude Code settings file in cwd that
// has a key from riskySettingsKeys. A run loads these files, and what they run is outside
// the guard and the sandbox.
func ProjectSettingsWarnings(cwd string) []string {
	if cwd == "" {
		return nil
	}
	var w []string
	for _, name := range projectSettingsFiles {
		b, err := os.ReadFile(filepath.Join(cwd, name))
		if err != nil {
			continue
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(b, &keys) != nil {
			w = append(w, "cwd has "+name+", which is not valid JSON; Claude Code may still read parts of it")
			continue
		}
		var found []string
		for k := range keys {
			if what, ok := riskySettingsKeys[k]; ok {
				found = append(found, what)
			}
		}
		if len(found) == 0 {
			continue
		}
		sort.Strings(found)
		w = append(w, "cwd has "+name+": "+strings.Join(found, ", ")+
			"; every run loads it, outside the guard and the sandbox")
	}
	return w
}

// UserOnlyNameWarnings returns a warning for each skill or agent in the policy that only
// the user's folder (<home>/.claude) provides. A run loads the project and local sources of
// its cwd, not the user's, so Claude Code does not know such a name. A plugin name
// (plugin:name) is left out: the run loads its plugin (see Job.ResolvePlugins).
func UserOnlyNameWarnings(home, cwd string, skills, agents []string) []string {
	if home == "" || cwd == "" {
		return nil
	}
	var w []string
	for _, name := range skills {
		if strings.Contains(name, ":") {
			continue
		}
		if !pathExists(filepath.Join(cwd, ".claude", "skills", name)) &&
			!pathExists(filepath.Join(cwd, ".claude", "commands", name+".md")) &&
			pathExists(filepath.Join(home, ".claude", "skills", name)) {
			w = append(w, userOnlyWarning("skills", name, cwd))
		}
	}
	for _, name := range agents {
		if !pathExists(filepath.Join(cwd, ".claude", "agents", name+".md")) &&
			pathExists(filepath.Join(home, ".claude", "agents", name+".md")) {
			w = append(w, userOnlyWarning("agents", name, cwd))
		}
	}
	return w
}

func userOnlyWarning(field, name, cwd string) string {
	dir := "skills"
	if field == "agents" {
		dir = "agents"
	}
	return "policy." + field + " names \"" + name + "\", which only ~/.claude provides; runs no longer load it. Copy it to " +
		filepath.Join(cwd, ".claude", dir) + "/."
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
