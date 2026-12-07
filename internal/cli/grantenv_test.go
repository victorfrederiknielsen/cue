package cli

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// envValues returns every value of name in env, in order.
func envValues(env []string, name string) []string {
	var out []string
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			out = append(out, v)
		}
	}
	return out
}

// A granted gh reads its settings from an empty folder that only root can write, never
// from ~/.config/gh, which the run may not read.
func TestGrantEnvGivesGhAnEmptyConfigFolder(t *testing.T) {
	env := grantEnv([]string{"PATH=/bin", "HOME=/u"}, "GH_TOKEN", "t0k")
	for name, want := range map[string]string{
		"GH_CONFIG_DIR": "/var/empty", "GH_NO_UPDATE_NOTIFIER": "1",
		"GH_TOKEN": "t0k", "GITHUB_TOKEN": "t0k", "GIT_CONFIG_GLOBAL": "/dev/null", "PATH": "/bin",
	} {
		if got := envValues(env, name); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %q, want [%q]", name, got, want)
		}
	}
	if fi, err := os.Stat(ghConfigDir); err == nil && fi.Mode().Perm()&0o022 != 0 {
		t.Errorf("%s is writable by others: %v", ghConfigDir, fi.Mode())
	}
}

// A value that the run set before cue exec does not win over the grant's own value.
func TestGrantEnvDropsTheRunsValues(t *testing.T) {
	base := []string{"GH_CONFIG_DIR=/tmp/evil", "GH_TOKEN=old", "GITHUB_TOKEN=old",
		"GIT_CONFIG_GLOBAL=/tmp/x", "GIT_CONFIG_COUNT=9", "GIT_CONFIG_KEY_5=core.pager", "KEEP=1"}
	env := grantEnv(base, "GH_TOKEN", "new")
	for _, name := range []string{"GH_CONFIG_DIR", "GH_TOKEN", "GITHUB_TOKEN", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_COUNT"} {
		if got := envValues(env, name); len(got) != 1 {
			t.Errorf("%s has %d values: %q", name, len(got), got)
		}
	}
	if got := envValues(env, "GIT_CONFIG_KEY_5"); got != nil {
		t.Errorf("GIT_CONFIG_KEY_5 kept: %q", got)
	}
	if got := envValues(env, "KEEP"); !slices.Equal(got, []string{"1"}) {
		t.Errorf("KEEP = %q", got)
	}
	if base[0] != "GH_CONFIG_DIR=/tmp/evil" {
		t.Error("grantEnv changed its input")
	}
}

// gh starts with the grant's environment and no readable ~/.config/gh.
func TestGrantEnvRunsGh(t *testing.T) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		t.Skip("gh is not installed")
	}
	if _, err := os.Stat(ghConfigDir); err != nil {
		t.Skipf("%s does not exist", ghConfigDir)
	}
	home := t.TempDir()
	if err := os.MkdirAll(home+"/.config/gh", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home+"/.config/gh", 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home+"/.config/gh", 0o700) })
	cmd := exec.Command(gh, "config", "get", "git_protocol")
	cmd.Env = grantEnv([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}, "GH_TOKEN", "x")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gh failed: %v: %s", err, out)
	}
}
