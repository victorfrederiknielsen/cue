package job

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinuxCommandsAreRefused(t *testing.T) {
	refused := []string{"secret-tool lookup service x", "dbus-send --session", "gdbus call", "busctl --user", "systemctl --user start x",
		"systemd-run --user sh", "loginctl", "nsenter -t 1", "unshare -r sh", "bwrap --bind / / sh", "pkexec sh", "su -c id",
		"doas sh", "flatpak-spawn --host sh", "xdg-open x", "gio open x", "keyctl show", "busybox sh",
		"ld.so /bin/sh", "/lib64/ld-linux-x86-64.so.2 /bin/sh", "ld-linux-aarch64.so.1 /bin/sh", "/usr/lib/ld-linux.so.2 /bin/sh"}
	for _, c := range refused {
		if !IsRefusedCommand(c) {
			t.Errorf("%q is not refused", c)
		}
		j := &Job{Policy: Policy{Commands: []string{c}}}
		if p := ValidatePolicy(j); len(p) == 0 || !strings.Contains(strings.Join(p, "\n"), "refused") {
			t.Errorf("a policy with %q is valid: %v", c, p)
		}
	}
	// Names that only look like these commands, and the ordinary tools, stay allowed.
	for _, c := range []string{"git status", "ls /lib64", "ls", "cat x", "sudoku", "suspend", "ld", "ldd x", "ld-linuxish"} {
		if IsRefusedCommand(c) {
			t.Errorf("%q is refused", c)
		}
	}
}

func TestAlwaysDeniedPathsHoldTheLinuxStores(t *testing.T) {
	for _, want := range []string{"~/.local/share/keyrings/**", "~/.claude/.credentials.json", "~/.config/gh/hosts.yml", "~/.password-store/**",
		"~/.kube/config", "~/.gnupg/**", "~/.config/cue/daemon.env", "/proc/*/environ", "/proc/*/task/*/environ", "/proc/*/root/**",
		"/proc/*/cwd/**", "/proc/*/mem", "~/.claude/projects/**"} {
		if !slices.Contains(AlwaysDeniedPaths, want) {
			t.Errorf("AlwaysDeniedPaths lacks %s", want)
		}
	}
}

// SandboxDenyWrites is built from AlwaysDeniedWrites, so the two cannot drift.
func TestSandboxDenyWritesMatchAlwaysDeniedWrites(t *testing.T) {
	home := "/nohome/u"
	got := SandboxDenyWrites(home, "/elsewhere/cue-config")
	var want []string
	for _, g := range AlwaysDeniedWrites {
		if !strings.HasPrefix(g, "~/") || strings.HasPrefix(g, "~/.claude/") {
			continue
		}
		want = append(want, filepath.Join(home, strings.TrimSuffix(strings.TrimSuffix(g[2:], "/**"), "/")))
	}
	want = append(want, "/elsewhere/cue-config")
	if !slices.Equal(got, want) {
		t.Fatalf("SandboxDenyWrites = %v\nwant %v", got, want)
	}
	for _, p := range []string{"/nohome/u/.config/systemd/user", "/nohome/u/.local/share/cue", "/nohome/u/.config/git", "/nohome/u/.bashrc", "/nohome/u/.pam_environment"} {
		if !slices.Contains(got, p) {
			t.Errorf("no entry %s", p)
		}
	}
	for _, p := range got {
		if strings.Contains(p, "*") || p == "/nohome/u/.claude" {
			t.Errorf("entry %q is a glob or ~/.claude", p)
		}
	}
	// The config folder is listed once, also when it is the default one.
	n := 0
	for _, p := range SandboxDenyWrites(home, "/nohome/u/.config/cue") {
		if p == "/nohome/u/.config/cue" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the default config folder appears %d times", n)
	}
}

// policy.write_instructions takes only the names of InstructionFiles, and each name takes
// its globs out of NeverWritable. AlwaysDeniedWrites stays whole.
func TestWriteInstructions(t *testing.T) {
	j := &Job{Policy: Policy{WriteInstructions: []string{"AGENTS.md", "README.md", ".claude/skills"}}}
	p := strings.Join(ValidatePolicy(j), "\n")
	if strings.Contains(p, `"AGENTS.md"`) || !strings.Contains(p, `policy.write_instructions "README.md"`) ||
		!strings.Contains(p, `policy.write_instructions ".claude/skills"`) {
		t.Errorf("problems:\n%s", p)
	}
	all := NeverWritable(Policy{})
	for _, g := range []string{"**/CLAUDE.md", "**/CLAUDE.local.md", "**/AGENTS.md", "**/.claude", "**/.claude/**", "**/.cue/**"} {
		if !slices.Contains(all, g) {
			t.Errorf("NeverWritable has no %s", g)
		}
	}
	open := NeverWritable(Policy{WriteInstructions: []string{"AGENTS.md", ".claude"}})
	for _, g := range []string{"**/AGENTS.md", "**/.claude", "**/.claude/**"} {
		if slices.Contains(open, g) {
			t.Errorf("NeverWritable with the opt-in has %s", g)
		}
	}
	for _, g := range AlwaysDeniedWrites {
		if !slices.Contains(open, g) {
			t.Errorf("NeverWritable with the opt-in has no %s", g)
		}
	}
}
