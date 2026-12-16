package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// GateSettings is the --settings value of a model gate's Claude Code process. A model gate
// has no shim and no guard, so these rules are its file limits. The allow rules give each
// tool of tools the files below cwd. The deny rules hold the paths that no run reads
// (job.AlwaysDeniedPaths), cue's state folder, and daemon.env. The process has no Bash, so
// the sandbox has nothing to hold.
func GateSettings(cwd string, tools []string) map[string]any {
	home, _ := os.UserHomeDir()
	rule := func(tool, p string) string {
		if strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, p[2:])
		}
		if strings.HasPrefix(p, "/") {
			return tool + "(/" + p + ")"
		}
		return tool + "(" + p + ")"
	}
	allow := []string{}
	if filepath.IsAbs(cwd) {
		for _, t := range tools {
			allow = append(allow, rule(t, filepath.Join(cwd, "**")))
		}
	}
	denied := append([]string{}, job.AlwaysDeniedPaths...)
	denied = append(denied, paths.Root(), filepath.Join(paths.Root(), "**"), filepath.Join(paths.ConfigDir(), "daemon.env"))
	deny := []string{}
	for _, p := range denied {
		// Claude Code matches Glob calls to Read rules.
		for _, t := range []string{"Read", "Grep"} {
			if r := rule(t, p); !slices.Contains(deny, r) {
				deny = append(deny, r)
			}
		}
	}
	return map[string]any{"permissions": map[string]any{"allow": allow, "deny": deny, "defaultMode": "dontAsk"}}
}
