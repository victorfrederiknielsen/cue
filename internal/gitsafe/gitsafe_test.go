package gitsafe

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// trapRepo makes a repository whose own config runs a program on git status and git
// archive: a filter driver on every file and an fsmonitor hook. Each program creates its
// marker file.
func trapRepo(t *testing.T) (dir, filterMark, monitorMark string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	dir, bin := t.TempDir(), t.TempDir()
	filterMark, monitorMark = filepath.Join(bin, "filter-ran"), filepath.Join(bin, "fsmonitor-ran")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=trap.x\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("committed\n"), 0o644)
	run("add", "-A")
	run("commit", "-q", "-m", "first")
	filter, monitor := filepath.Join(bin, "filter.sh"), filepath.Join(bin, "fsmonitor.sh")
	os.WriteFile(filter, []byte("#!/bin/sh\ntouch '"+filterMark+"'\necho changed\n"), 0o755)
	os.WriteFile(monitor, []byte("#!/bin/sh\ntouch '"+monitorMark+"'\nexit 1\n"), 0o755)
	run("config", "filter.trap.x.clean", filter)
	run("config", "filter.trap.x.smudge", filter)
	run("config", "filter.trap.x.required", "true")
	run("config", "core.fsmonitor", monitor)
	// A new modification time makes git status compare the file's content.
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("committed\n"), 0o644)
	return dir, filterMark, monitorMark
}

func TestCommandRunsNoProgramOfTheRepositoryConfig(t *testing.T) {
	dir, filterMark, monitorMark := trapRepo(t)
	// Plain git runs both programs: the traps work.
	if out, err := exec.Command("git", "-C", dir, "status", "--porcelain").CombinedOutput(); err != nil {
		t.Fatalf("plain git status: %v\n%s", err, out)
	}
	for _, m := range []string{filterMark, monitorMark} {
		if _, err := os.Stat(m); err != nil {
			t.Fatalf("plain git status did not run %s; the trap does not work", filepath.Base(m))
		}
		os.Remove(m)
	}

	if out, err := Command(dir, "status", "--porcelain").CombinedOutput(); err != nil {
		t.Fatalf("git status: %v\n%s", err, out)
	}
	tree := t.TempDir()
	tarFile := filepath.Join(t.TempDir(), "head.tar")
	if out, err := Command(dir, "archive", "-o", tarFile, "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("git archive: %v\n%s", err, out)
	}
	if out, err := exec.Command("tar", "-xf", tarFile, "-C", tree).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(tree, "a.txt")); string(b) != "committed\n" {
		t.Errorf("the archive holds %q, want the committed content", b)
	}
	for _, m := range []string{filterMark, monitorMark} {
		if _, err := os.Stat(m); err == nil {
			t.Errorf("cue's git ran %s from the repository's config", filepath.Base(m))
		}
	}
}

// The overrides go through GIT_CONFIG_COUNT. Git config variables of the process do not
// add to them or replace them.
func TestEnvDropsGitConfigVariables(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "/tmp/evil")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.fsmonitor'='/tmp/evil'")
	n := map[string]int{}
	for _, e := range Env(t.TempDir()) {
		if e == "GIT_CONFIG_VALUE_0=/tmp/evil" || e == "GIT_CONFIG_PARAMETERS='core.fsmonitor'='/tmp/evil'" {
			t.Errorf("the environment keeps %s", e)
		}
		if len(e) > 17 && e[:17] == "GIT_CONFIG_COUNT=" {
			n[e]++
		}
	}
	if len(n) != 1 {
		t.Errorf("GIT_CONFIG_COUNT entries: %v", n)
	}
}
