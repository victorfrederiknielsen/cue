package gitsafe

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Command returns a git command in dir that runs no program that the folder's config
// names: no fsmonitor, no filter driver, and no signature check. It leaves core.hooksPath
// alone, because `rev-parse --git-path hooks` reads it; a command that runs hooks, such
// as push, adds `-c core.hooksPath=/dev/null`.
func Command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = Env(dir)
	return cmd
}

// Env is the environment of Command: the process environment without its git
// config variables, and config that turns off each setting that runs a program. Each
// filter driver that the config of dir names gets an empty clean, smudge, and process
// command, which git skips.
func Env(dir string) []string {
	kv := []string{
		"core.fsmonitor", "false",
		"log.showSignature", "false",
	}
	for _, d := range filterDrivers(dir) {
		kv = append(kv,
			"filter."+d+".clean", "",
			"filter."+d+".smudge", "",
			"filter."+d+".process", "",
			"filter."+d+".required", "false")
	}
	env := baseGitEnv()
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(kv)/2))
	for i := 0; i < len(kv); i += 2 {
		n := strconv.Itoa(i / 2)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+kv[i], "GIT_CONFIG_VALUE_"+n+"="+kv[i+1])
	}
	return env
}

// filterDrivers returns the names of the filter drivers in the config of dir, from every
// scope. Reading config runs no program.
func filterDrivers(dir string) []string {
	cmd := exec.Command("git", "-C", dir, "config", "--null", "--name-only", "--get-regexp", `^filter\.`)
	cmd.Env = baseGitEnv()
	out, _ := cmd.Output()
	seen := map[string]bool{}
	var ds []string
	for _, name := range strings.Split(string(out), "\x00") {
		// A name is filter.<driver>.<key>, and a driver name may hold dots.
		i, j := strings.Index(name, "."), strings.LastIndex(name, ".")
		if i < 0 || j <= i+1 {
			continue
		}
		if d := name[i+1 : j]; !seen[d] {
			seen[d] = true
			ds = append(ds, d)
		}
	}
	return ds
}

// baseGitEnv is the process environment without git config variables, with no prompts
// and no optional locks.
func baseGitEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if k == "GIT_CONFIG_COUNT" || k == "GIT_CONFIG_PARAMETERS" ||
			strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") {
			continue
		}
		env = append(env, e)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}
