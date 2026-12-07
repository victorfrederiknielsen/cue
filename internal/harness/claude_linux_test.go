package harness

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// Linux has no trust service: policy.system_tls adds nothing to the sandbox.
func TestLinuxHasNoWeakerNetworkIsolation(t *testing.T) {
	sb := sandboxOf(t, job.Policy{SystemTLS: true, Hosts: []string{"api.github.com"}})
	if _, ok := sb["enableWeakerNetworkIsolation"]; ok {
		t.Fatalf("the sandbox sets enableWeakerNetworkIsolation on Linux: %v", sb)
	}
}

// The sandbox on Linux allows Unix sockets as a whole (a path list has no effect), and
// denyRead hides the sockets that reach outside the run (docs/specs/cue-7.4/spike.md).
func TestLinuxHidesTheSocketsThatReachOutside(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "/tmp/ssh-abc/agent.7")
	sb := sandboxOf(t, job.Policy{})
	network := sb["network"].(map[string]any)
	if network["allowAllUnixSockets"] != true {
		t.Errorf("network = %v", network)
	}
	if _, ok := network["allowUnixSockets"]; ok {
		t.Errorf("a path list has no effect on Linux, but network has one: %v", network)
	}
	read := sb["filesystem"].(map[string]any)["denyRead"].([]string)
	for _, p := range []string{fmt.Sprintf("/run/user/%d", os.Getuid()), paths.ControlSocket(), "/tmp/ssh-abc/agent.7"} {
		if !slices.Contains(read, p) {
			t.Errorf("denyRead lacks %s: %v", p, read)
		}
	}
}

// The sockets in /tmp that exist at the start are hidden: a tmux server would run a run's
// keys outside the sandbox, and an SSH agent would sign for it.
func TestTmpSocketsHidesTmuxAndAgents(t *testing.T) {
	tmp := t.TempDir()
	listen := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
	}
	listen(filepath.Join(tmp, "tmux-1000", "default"))
	listen(filepath.Join(tmp, "ssh-XYZ", "agent.42"))
	listen(filepath.Join(tmp, "top.sock"))
	os.MkdirAll(filepath.Join(tmp, "plain"), 0o700)
	os.WriteFile(filepath.Join(tmp, "plain", "file"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(tmp, "file"), []byte("x"), 0o600)
	tmuxDir := t.TempDir()
	os.MkdirAll(filepath.Join(tmuxDir, "tmux-1000"), 0o700)

	got := tmpSockets(tmp, tmuxDir, 1000)
	for _, want := range []string{filepath.Join(tmp, "tmux-1000"), filepath.Join(tmp, "ssh-XYZ"), filepath.Join(tmp, "top.sock"), filepath.Join(tmuxDir, "tmux-1000")} {
		if !slices.Contains(got, want) {
			t.Errorf("tmpSockets lacks %s: %v", want, got)
		}
	}
	for _, bad := range []string{filepath.Join(tmp, "plain"), filepath.Join(tmp, "file")} {
		if slices.Contains(got, bad) {
			t.Errorf("tmpSockets hides %s, which holds no socket: %v", bad, got)
		}
	}
	// A relative TMUX_TMPDIR is ignored.
	if got := tmpSockets(t.TempDir(), "rel", 1000); len(got) != 0 {
		t.Errorf("tmpSockets = %v", got)
	}
}

func TestLinuxRunTempFolderIsWritable(t *testing.T) {
	st := settingsOf(job.Policy{})
	tmp := "/tmp/cue-run/tmp"
	write := st["sandbox"].(map[string]any)["filesystem"].(map[string]any)["allowWrite"].([]string)
	if !slices.Contains(write, tmp) {
		t.Errorf("allowWrite lacks %s: %v", tmp, write)
	}
	allow := st["permissions"].(map[string]any)["allow"].([]string)
	for _, want := range []string{"Write(/" + tmp + "/**)", "Edit(/" + tmp + "/**)"} {
		if !slices.Contains(allow, want) {
			t.Errorf("allow lacks %s", want)
		}
	}
}

func TestLinuxRunEnvSetsTheTempFolder(t *testing.T) {
	run := t.TempDir()
	env := RunEnv(Request{Job: &job.Job{Name: "j"}, RunID: "r", RunDir: run, BaseEnv: []string{"PATH=/bin", "TMPDIR=/tmp"}})
	tmp := filepath.Join(run, "tmp")
	for _, want := range []string{"TMPDIR=" + tmp, "CLAUDE_CODE_TMPDIR=" + tmp} {
		if !slices.Contains(env, want) {
			t.Errorf("env lacks %s: %v", want, env)
		}
	}
	if slices.Contains(env, "TMPDIR=/tmp") {
		t.Errorf("the shared TMPDIR stays: %v", env)
	}
}
