package initaudit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// protectedDirs are folders under the home folder that launchd agents, and so the daemon,
// cannot read without Full Disk Access.
var protectedDirs = []string{"Documents", "Desktop", "Downloads", "Library/Mobile Documents"}

// Protected reports whether the daemon cannot read path without Full Disk Access.
// CUE_INIT_PROTECT adds folders, separated by colons, so tests can take the mirror path.
func Protected(path string) bool {
	home, _ := os.UserHomeDir()
	var dirs []string
	for _, d := range protectedDirs {
		dirs = append(dirs, filepath.Join(home, d))
	}
	if extra := os.Getenv("CUE_INIT_PROTECT"); extra != "" {
		dirs = append(dirs, filepath.SplitList(extra)...)
	}
	for _, p := range dirs {
		if path == p || strings.HasPrefix(path, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Source is where a job of cue init reads a repository's commits.
type Source struct {
	Kind string `json:"kind"` // clone or mirror
	Git  string `json:"git"`  // the git folder that the gates read
}

// SourceFor picks the source of a repository: the clone when the daemon can read it, or
// else a bare mirror in repoDir that a git hook in the clone fills. cue never asks for
// Full Disk Access.
func SourceFor(repo, repoDir string) Source {
	if !Protected(repo) {
		return Source{Kind: "clone", Git: repo}
	}
	return Source{Kind: "mirror", Git: filepath.Join(repoDir, "mirror.git")}
}

// hookNames are the git hooks that copy the branch to the mirror: a commit, a merge or a
// pull, and a rebase or an amend.
var hookNames = []string{"post-commit", "post-merge", "post-rewrite"}

// HookText is the content of each hook. It is static: plain git, the quoted mirror path and
// branch, no text from the repository. It pushes the branch by name in the background and
// always exits 0, so a commit never waits for it or fails because of it.
func HookText(mirror, branch string) string {
	return fmt.Sprintf(`#!/bin/sh
# Written by cue init: copies %[2]s to cue's mirror at %[1]s.
# cue keeps this file's hash; delete it to stop the copy.
( git push --force --quiet '%[1]s' '+refs/heads/%[2]s:refs/heads/%[2]s' >/dev/null 2>&1 & )
exit 0
`, mirror, branch)
}

// HookPlan is what cue init would write to install the hook, or why it cannot.
type HookPlan struct {
	Dir     string            `json:"dir"`
	Files   map[string]string `json:"files,omitempty"` // path -> content
	Blocked string            `json:"blocked,omitempty"`
}

// PlanHook plans the hook of a clone. cue writes a hook only when the clone has no hooks
// path and none of the hook files exists; otherwise it shows the lines to add.
func PlanHook(repo, mirror, branch string) (HookPlan, error) {
	if strings.ContainsAny(mirror, "'\n") || !branchRe.MatchString(branch) {
		return HookPlan{}, fmt.Errorf("the mirror path or the branch cannot go in a hook")
	}
	out, err := git(repo, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return HookPlan{}, err
	}
	p := HookPlan{Dir: strings.TrimSpace(string(out)), Files: map[string]string{}}
	if hp, err := git(repo, "config", "--get", "core.hooksPath"); err == nil && strings.TrimSpace(string(hp)) != "" {
		p.Blocked = "the clone sets core.hooksPath " + strings.TrimSpace(string(hp))
	}
	text := HookText(mirror, branch)
	for _, n := range hookNames {
		path := filepath.Join(p.Dir, n)
		// A hook with exactly cue's text is cue's own, from an earlier --select.
		if b, err := os.ReadFile(path); err == nil && string(b) != text && p.Blocked == "" {
			p.Blocked = "the clone has a " + n + " hook"
		} else if err != nil && !os.IsNotExist(err) && p.Blocked == "" {
			p.Blocked = "cue cannot read the " + n + " hook: " + err.Error()
		}
		p.Files[path] = text
	}
	return p, nil
}

// EnsureMirror makes the bare mirror if it does not exist, with no hooks of its own, and
// copies the branch into it from the clone.
func EnsureMirror(repo, mirror, branch string) error {
	if _, err := os.Stat(filepath.Join(mirror, "HEAD")); err != nil {
		if err := os.MkdirAll(filepath.Dir(mirror), 0o700); err != nil {
			return err
		}
		if _, err := git(filepath.Dir(mirror), "init", "--quiet", "--bare", mirror); err != nil {
			return err
		}
	}
	if _, err := git(mirror, "config", "core.hooksPath", "/dev/null"); err != nil {
		return err
	}
	_, err := git(repo, "push", "--force", "--quiet", mirror, "+refs/heads/"+branch+":refs/heads/"+branch)
	return err
}
