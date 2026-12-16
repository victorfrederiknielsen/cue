package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// sourceCommit runs git status in the source folder of an install. The folder's config
// may name an fsmonitor hook and a filter driver; neither runs.
func TestSourceCommitRunsNoProgramOfTheFolderConfig(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir, bin := t.TempDir(), t.TempDir()
	mark := filepath.Join(bin, "ran")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=trap\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "flow.lifecycle.yaml"), []byte("a\n"), 0o644)
	run("add", "-A")
	run("commit", "-q", "-m", "first")
	trap := filepath.Join(bin, "trap.sh")
	os.WriteFile(trap, []byte("#!/bin/sh\ntouch '"+mark+"'\ncat\n"), 0o755)
	run("config", "filter.trap.clean", trap)
	run("config", "core.fsmonitor", trap)
	os.WriteFile(filepath.Join(dir, "flow.lifecycle.yaml"), []byte("b\n"), 0o644)

	commit, modified := sourceCommit(dir)
	if len(commit) != 40 || !modified {
		t.Errorf("sourceCommit = %q, %v; want the head and modified", commit, modified)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("git status ran a program from the folder's config")
	}
}
