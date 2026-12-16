package harness

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// systemSockets are sockets outside the user's runtime folder that a run must not reach.
var systemSockets = []string{"/run/dbus/system_bus_socket", "/run/docker.sock", "/run/containerd/containerd.sock",
	"/run/podman/podman.sock", "/tmp/.X11-unix"}

// platformSandbox adds the settings that only Linux has. There is no
// enableWeakerNetworkIsolation: Linux has no trust service, so policy.system_tls does
// nothing.
//
// The sandbox of Claude Code on Linux refuses socket(AF_UNIX) with seccomp, so a path in
// allowUnixSockets has no effect, and cue report could not reach report.sock. The run
// may use Unix sockets, and denyRead hides every socket that reaches something outside
// the run: the user's runtime folder (the session bus and the systemd user manager), the
// file that SSH_AUTH_SOCK names, the control socket, and the sockets in /tmp
// (tmpSockets). A hidden file gives ENOENT or
// ECONNREFUSED on connect (docs/specs/cue-7.4/spike.md, Q1 to Q4). The guard socket is
// next to the run folder, in the state folder that denyRead hides (protocol.GuardSock).
func platformSandbox(sandbox map[string]any, pol job.Policy, runDir string) {
	network := sandbox["network"].(map[string]any)
	delete(network, "allowUnixSockets")
	network["allowAllUnixSockets"] = true
	fs := sandbox["filesystem"].(map[string]any)
	hidden := fs["denyRead"].([]string)
	hidden = append(hidden, fmt.Sprintf("/run/user/%d", os.Getuid()), paths.ControlSocket())
	if s := os.Getenv("SSH_AUTH_SOCK"); s != "" && filepath.IsAbs(s) {
		hidden = append(hidden, s)
	}
	// System sockets that reach the system bus, a container engine, or the X server. Only
	// the ones that exist are listed: the spike did not test a missing path in denyRead.
	for _, s := range systemSockets {
		if _, err := os.Stat(s); err == nil {
			hidden = append(hidden, s)
		}
	}
	hidden = append(hidden, tmpSockets("/tmp", os.Getenv("TMUX_TMPDIR"), os.Getuid())...)
	fs["denyRead"] = hidden
}

// tmpSockets returns the sockets in the shared temp folder that exist when the run starts,
// and the folders that hold them: the user's tmux server (tmux-<uid>/default), an SSH agent
// that systemd did not name in SSH_AUTH_SOCK (ssh-*/agent.*), and any other socket at the
// top of tmp or one folder down. A run may use Unix sockets on Linux, so a socket that
// is not hidden is one it can reach. A tmux server would run its keys outside the sandbox.
// tmuxDir is $TMUX_TMPDIR: tmux keeps its folder there when it is set.
func tmpSockets(tmp, tmuxDir string, uid int) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if tmuxDir != "" && filepath.IsAbs(tmuxDir) {
		if p := filepath.Join(tmuxDir, fmt.Sprintf("tmux-%d", uid)); exists(p) {
			add(p)
		}
	}
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		p := filepath.Join(tmp, e.Name())
		switch {
		case e.Type()&os.ModeSocket != 0:
			add(p)
		case e.IsDir():
			kids, _ := os.ReadDir(p)
			for _, k := range kids {
				if k.Type()&os.ModeSocket != 0 {
					add(p)
					break
				}
			}
		}
	}
	return out
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}
