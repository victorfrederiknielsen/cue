package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

func recordFromDaemon() *fakeDaemon {
	return &fakeDaemon{
		lcs:  []daemon.LifecycleView{{Name: "flow", Jobs: []string{"a"}}},
		jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}},
	}
}

// --record-from writes a record that names the other folder, and the source file keeps the
// commit of the --from folder. Both forms of the flag work.
func TestInstallRecordFrom(t *testing.T) {
	for _, form := range []func(string) []string{
		func(d string) []string { return []string{"--record-from", d} },
		func(d string) []string { return []string{"--record-from=" + d} },
	} {
		c, _ := startFakeDaemon(t, recordFromDaemon())
		src, _ := installSource(t, t.TempDir())
		other, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		args := append([]string{"lifecycle:flow", "--from", src, "--yes"}, form(other)...)
		got := captureStdout(t, func() { err = cmdInstall(c, &out{}, args) })
		if err != nil {
			t.Fatalf("install: %v\n%s", err, got)
		}
		from, err := lifecycleinstall.ReadRecord(paths.InstallsDir(), "flow")
		if err != nil || from != other {
			t.Errorf("record = %q, %v; want %s", from, err, other)
		}
		if _, err := lifecycleinstall.ReadSource(paths.InstallsDir(), "flow"); err != nil {
			t.Errorf("source file: %v", err)
		}
	}
}

// --record-from with a relative path, a .. path, or a missing folder is refused, and nothing is
// written.
func TestInstallRecordFromIsChecked(t *testing.T) {
	c, jobsDir := startFakeDaemon(t, recordFromDaemon())
	src, _ := installSource(t, t.TempDir())
	good := t.TempDir()
	for _, bad := range []string{"relative/dir", good + "/../x", filepath.Join(good, "missing"), good + "/./sub"} {
		var err error
		captureStdout(t, func() {
			err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--record-from", bad, "--yes"})
		})
		if err == nil {
			t.Errorf("--record-from %q is accepted", bad)
		}
		if ents, _ := os.ReadDir(jobsDir); len(ents) != 0 {
			t.Errorf("--record-from %q wrote into the jobs folder", bad)
		}
		if _, err := os.Stat(paths.InstallsDir()); !os.IsNotExist(err) {
			t.Errorf("--record-from %q wrote the installs folder: %v", bad, err)
		}
	}
	var err error
	captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--record-from"}) })
	if err == nil {
		t.Error("--record-from with no value is accepted")
	}
}

// The hidden flag is not in the usage text.
func TestRecordFromIsHidden(t *testing.T) {
	if strings.Contains(usage, "record-from") {
		t.Error("usage names --record-from")
	}
	if !strings.Contains(usage, "cue update [--commit <sha>]") {
		t.Error("usage has no cue update")
	}
}
