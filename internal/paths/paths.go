// Package paths holds the file locations that cue uses.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// Root returns the state directory. CUE_HOME overrides it, so tests and second
// installations can run side by side.
func Root() string {
	if h := os.Getenv("CUE_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "cue")
}

// ConfigDir returns the configuration directory. CUE_CONFIG overrides it.
func ConfigDir() string {
	if c := os.Getenv("CUE_CONFIG"); c != "" {
		return c
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "cue")
}

// ShareDir returns the data directory: files that runs may read, such as the snapshots of
// cue init. Runs can never read Root, so these files live apart from it. CUE_SHARE
// overrides it.
func ShareDir() string {
	if s := os.Getenv("CUE_SHARE"); s != "" {
		return s
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "cue")
}

// InitDir holds the workspaces of cue init, and the cwd of its audit job.
func InitDir() string { return filepath.Join(ShareDir(), "init") }

func JobsDir() string    { return filepath.Join(ConfigDir(), "jobs") }
func ConfigFile() string { return filepath.Join(ConfigDir(), "config.yaml") }

// InstallsDir holds one record for each installed lifecycle: the folder that cue install read.
func InstallsDir() string     { return filepath.Join(ConfigDir(), "installs") }
func DB() string              { return filepath.Join(Root(), "cue.db") }
func ControlSocket() string   { return filepath.Join(Root(), "control.sock") }
func ClientToken() string     { return filepath.Join(Root(), "client.token") }
func ForwardSecret() string   { return filepath.Join(Root(), "forward.secret") }
func Heartbeat() string       { return filepath.Join(Root(), "heartbeat") }
func DaemonLock() string      { return filepath.Join(Root(), "daemon.lock") }
func DaemonLog() string       { return filepath.Join(Root(), "daemon.log") }
func RunsDir() string         { return filepath.Join(Root(), "runs") }
func RunDir(id string) string { return filepath.Join(RunsDir(), id) }

// IsRunID reports whether name has the form of a run ID: one lower-case letter and four
// characters of the ID alphabet, such as r7f3a.
func IsRunID(name string) bool {
	if len(name) != 5 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for _, c := range []byte(name[1:]) {
		if (c < 'a' || c > 'z') && (c < '2' || c > '9') {
			return false
		}
	}
	return true
}
func ItemsDir() string { return filepath.Join(Root(), "items") }

// ItemDir is the folder of one generation of an item of a protocol 2 gate. cue creates it
// before the prepare hook and removes it after the ended hook.
func ItemDir(job, uid string, gen int) string {
	return filepath.Join(ItemsDir(), job, fmt.Sprintf("%s-%d", uid, gen))
}

// ItemOut is the folder in an item folder that a run may write.
func ItemOut(dir string) string { return filepath.Join(dir, "out") }

// EnsureDirs creates the state and config directories with private modes.
func EnsureDirs() error {
	for _, d := range []string{Root(), RunsDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
	}
	return os.MkdirAll(JobsDir(), 0o755)
}
