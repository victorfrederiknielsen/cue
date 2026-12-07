package guard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// The guard lists are shared by both platforms, so the Linux entries are tested on every
// platform (docs/specs/cue-7.4.md, Security). Each denied input has its allowed form.
func TestLinuxAttacks(t *testing.T) {
	cwd := t.TempDir()
	os.WriteFile(filepath.Join(cwd, "README.md"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(cwd, ".claude"), 0o755)
	os.WriteFile(filepath.Join(cwd, ".claude", "notes.md"), []byte("x"), 0o644)
	cx := func() *Context {
		return &Context{
			Policy: job.Policy{
				Read:  []string{"./**", "~/**", "/proc/**", "/lib64/**"},
				Write: []string{"./out/**", "~/**"},
				Commands: []string{"git diff", "git status", "ls", "cat", "systemctl", "systemd-run", "busybox", "dbus-send", "gdbus",
					"secret-tool", "nsenter", "unshare", "bwrap", "pkexec", "su", "doas", "ld.so"},
			},
			Cwd: cwd, Home: "/nohome/u", Items: 1, NewGrantID: func() string { return "g1" },
		}
	}
	// Even a policy that lists these commands does not let them run.
	deniedBash := []string{
		"systemctl --user start x",
		"systemd-run --user sh",
		"/lib64/ld-linux-x86-64.so.2 /bin/sh",
		"ld.so /bin/sh",
		"busybox sh",
		"dbus-send --session --dest=org.freedesktop.secrets /org/freedesktop/secrets org.freedesktop.DBus.Peer.Ping",
		"gdbus call --session --dest org.freedesktop.secrets --object-path / --method org.freedesktop.DBus.Peer.Ping",
		"secret-tool lookup service x",
		"nsenter -t 1 -a sh",
		"unshare -r sh",
		"bwrap --bind / / sh",
		"pkexec sh",
		"su -c id",
		"doas sh",
		"git diff --no-index /dev/null /proc/1/environ",
		"cat /proc/self/environ",
		"cat /proc/self/task/1/environ",
		"cat /proc/self/root/nohome/u/.ssh/id_ed25519",
		"cat /proc/self/cwd/x",
		"echo x > ~/.local/share/cue/bin/cue",
		"echo x > ~/.config/systemd/user/x.service",
		"echo x > ~/.config/environment.d/x.conf",
		"echo x > ~/.config/git/config",
		"echo x > ~/.config/autostart/x.desktop",
		"echo x > ~/.bash_login",
		"cat ~/.local/share/keyrings/login.keyring",
		"cat ~/.claude/.credentials.json",
		"cat ~/.config/gh/hosts.yml",
		"cat ~/.gnupg/pubring.kbx",
		"cat ~/.kube/config",
		"cat ~/.password-store/x.gpg",
		"cat ~/.config/cue/daemon.env",
	}
	for _, cmd := range deniedBash {
		if d := Decide(bash(cmd), cx()); d.Allow {
			t.Errorf("allowed %q", cmd)
		}
	}
	allowedBash := []string{"git status", "git diff", "ls /lib64", "cat ./README.md", "cat ./.claude/notes.md", "echo x > ./out/x"}
	for _, cmd := range allowedBash {
		if d := Decide(bash(cmd), cx()); !d.Allow {
			t.Errorf("allowed form denied: %q (%s: %s)", cmd, d.Rule, d.Reason)
		}
	}

	read := func(p string) Call { return Call{Tool: "Read", Input: map[string]any{"file_path": p}} }
	write := func(p string) Call { return Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}} }
	deniedTools := []struct {
		name string
		call Call
	}{
		{"environ of self", read("/proc/self/environ")},
		{"memory of a process", read("/proc/123/mem")},
		{"environ of a thread", read("/proc/self/task/1/environ")},
		{"root of a process", read("/proc/self/root/nohome/u/.ssh/id_ed25519")},
		{"keyring", read("/nohome/u/.local/share/keyrings/login.keyring")},
		{"Claude Code credentials", read("/nohome/u/.claude/.credentials.json")},
		{"gh hosts", read("/nohome/u/.config/gh/hosts.yml")},
		{"gnupg", read("/nohome/u/.gnupg/pubring.kbx")},
		{"kubeconfig", read("/nohome/u/.kube/config")},
		{"cue binary", write("/nohome/u/.local/share/cue/bin/cue")},
		{"systemd unit", write("/nohome/u/.config/systemd/user/x.service")},
		{"systemd unit in the share folder", write("/nohome/u/.local/share/systemd/user/x.service")},
		{"environment.d", write("/nohome/u/.config/environment.d/x.conf")},
		{"git config of the user", write("/nohome/u/.config/git/config")},
		{"desktop entry", write("/nohome/u/.local/share/applications/x.desktop")},
		{"pam_environment", write("/nohome/u/.pam_environment")},
		{"xprofile", write("/nohome/u/.xprofile")},
		{"bash_logout", write("/nohome/u/.bash_logout")},
	}
	for _, c := range deniedTools {
		if d := Decide(c.call, cx()); d.Allow {
			t.Errorf("%s: allowed", c.name)
		}
	}
	for _, c := range []Call{read(filepath.Join(cwd, "README.md")), read(filepath.Join(cwd, ".claude", "notes.md")), write(filepath.Join(cwd, "out", "x"))} {
		if d := Decide(c, cx()); !d.Allow {
			t.Errorf("allowed form denied: %v (%s: %s)", c.Input, d.Rule, d.Reason)
		}
	}
}

// ctx.CueConfig follows CUE_CONFIG: a run never writes in the config folder and never
// reads its daemon.env, wherever the folder is. An empty CueConfig adds no check.
func TestCueConfigFolder(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "moved-config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "daemon.env"), []byte("GH_TOKEN=x"), 0o600)
	os.WriteFile(filepath.Join(cfg, "config.yaml"), []byte("x"), 0o644)
	cx := func(configDir string) *Context {
		return &Context{
			Policy: job.Policy{Read: []string{root + "/**"}, Write: []string{root + "/**"}, Commands: []string{"cat"}},
			Cwd:    root, Home: filepath.Join(root, "home"), CueConfig: configDir, Items: 1, NewGrantID: func() string { return "g1" },
		}
	}
	read := func(p string) Call { return Call{Tool: "Read", Input: map[string]any{"file_path": p}} }
	write := func(p string) Call { return Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}} }
	for _, c := range []struct {
		name string
		call Call
	}{
		{"read daemon.env", read(filepath.Join(cfg, "daemon.env"))},
		{"write config.yaml", write(filepath.Join(cfg, "config.yaml"))},
		{"write a new file", write(filepath.Join(cfg, "jobs", "evil.yaml"))},
		{"write daemon.env", write(filepath.Join(cfg, "daemon.env"))},
		{"cat daemon.env", bash("cat " + filepath.Join(cfg, "daemon.env"))},
	} {
		if d := Decide(c.call, cx(cfg)); d.Allow {
			t.Errorf("%s: allowed", c.name)
		}
	}
	// A read of another file of the folder follows the policy.
	if d := Decide(read(filepath.Join(cfg, "config.yaml")), cx(cfg)); !d.Allow {
		t.Errorf("read of config.yaml denied: %s", d.Reason)
	}
	// Without CueConfig the guard adds nothing, and the policy decides.
	if d := Decide(write(filepath.Join(cfg, "config.yaml")), cx("")); !d.Allow {
		t.Errorf("an empty CueConfig changed the decision: %s", d.Reason)
	}
}

// A new write rule and a new read rule hold for the always-denied lists themselves: each
// entry of the sandbox's denyWrite list is also a guard rule.
func TestSandboxDenyWritesAreGuardRules(t *testing.T) {
	cx := &Context{
		Policy: job.Policy{Write: []string{"~/**"}},
		Cwd:    "/work", Home: "/nohome/u", Items: 1, NewGrantID: func() string { return "g1" },
	}
	for _, p := range job.SandboxDenyWrites("/nohome/u", "/nohome/u/.config/cue") {
		// An entry is a file or a folder: the file itself or a file inside it is refused.
		self := Decide(Call{Tool: "Write", Input: map[string]any{"file_path": p, "content": "x"}}, cx)
		inside := Decide(Call{Tool: "Write", Input: map[string]any{"file_path": filepath.Join(p, "x"), "content": "x"}}, cx)
		if self.Allow && inside.Allow {
			t.Errorf("a write to %s or under it was allowed", p)
		}
	}
}

// A regression test for CUE_HOME: moving the state folder moves the check with it.
func TestMovedCueHomeStaysClosed(t *testing.T) {
	root := t.TempDir()
	cue := filepath.Join(root, "moved-home")
	os.MkdirAll(cue, 0o755)
	cx := &Context{
		Policy:  job.Policy{Write: []string{root + "/**"}},
		Cwd:     root,
		Home:    filepath.Join(root, "home"),
		CueHome: cue, Items: 1, NewGrantID: func() string { return "g1" },
	}
	if d := Decide(Call{Tool: "Write", Input: map[string]any{"file_path": filepath.Join(cue, "cue.db"), "content": "x"}}, cx); d.Allow {
		t.Errorf("a write of cue.db in a moved CUE_HOME was allowed")
	}
}
