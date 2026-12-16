package cli

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// git runs git in dir with a fixed identity and returns its trimmed output.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// commitFile writes a file in the checkout, commits it, and returns the commit.
func commitFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", name)
	git(t, dir, "commit", "-m", "add "+name)
	return git(t, dir, "rev-parse", "HEAD")
}

// updateRepo makes a bare origin and a checkout of it with two commits on main, both pushed. It
// returns the origin, the checkout (the current folder of the test), and the two commits.
func updateRepo(t *testing.T) (origin, checkout, first, second string) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(k, v)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	origin, checkout = filepath.Join(root, "origin.git"), filepath.Join(root, "checkout")
	git(t, root, "init", "--bare", "-b", "main", origin)
	git(t, root, "init", "-b", "main", checkout)
	git(t, checkout, "remote", "add", "origin", origin)
	first = commitFile(t, checkout, "one.txt", "one\n")
	second = commitFile(t, checkout, "two.txt", "two\n")
	git(t, checkout, "push", "origin", "main")
	t.Chdir(checkout)
	return origin, checkout, first, second
}

// updateCall is one command that cmdUpdate ran through updateRun.
type updateCall struct {
	dir, name string
	args      []string
}

// fakeUpdate replaces the build, the daemon install, and the lifecycle install. It records each
// call. A call whose label is in fail returns an error. The labels are build, daemon, and install.
type fakeUpdate struct {
	calls []updateCall
	fail  map[string]bool
	// dirty lists a file that must not be in the worktree at build time; seen is set when it is.
	dirty string
	seen  bool
}

func (f *fakeUpdate) label(c updateCall) string {
	switch {
	case c.name == "go":
		return "build"
	case len(c.args) > 0 && c.args[0] == "daemon":
		return "daemon"
	default:
		return "install"
	}
}

// install replaces the variables of update.go for one test.
func (f *fakeUpdate) install(t *testing.T, c *client.Client) {
	t.Helper()
	oldRun, oldClient, oldBin := updateRun, updateClient, updateBin
	t.Cleanup(func() { updateRun, updateClient, updateBin = oldRun, oldClient, oldBin })
	updateClient = func() (*client.Client, error) { return c, nil }
	updateBin = func() string { return "/fake/installed/cue" }
	updateRun = func(dir, name string, args ...string) error {
		call := updateCall{dir, name, args}
		f.calls = append(f.calls, call)
		l := f.label(call)
		if l == "build" {
			if f.dirty != "" {
				if _, err := os.Stat(filepath.Join(dir, f.dirty)); err == nil {
					f.seen = true
				}
			}
			if !f.fail[l] {
				if err := os.WriteFile(args[2], []byte("bin"), 0o755); err != nil {
					return err
				}
			}
		}
		if f.fail[l] {
			return errors.New("fake " + l + " failure")
		}
		return nil
	}
}

func (f *fakeUpdate) labels() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, f.label(c))
	}
	return out
}

// writeRecord writes the install record of a lifecycle, as cue install does.
func writeRecord(t *testing.T, name, from string) {
	t.Helper()
	if err := os.MkdirAll(paths.InstallsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lifecycleinstall.RecordFile(paths.InstallsDir(), name), []byte("from: "+from+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runUpdate runs cmdUpdate and returns its error and its output.
func runUpdate(t *testing.T, c *client.Client, args ...string) (error, string) {
	t.Helper()
	var err error
	got := captureStdout(t, func() { err = cmdUpdate(c, &out{}, args) })
	return err, got
}

// updateSetup starts a fake daemon with the lifecycles lcs and installs the fakes.
func updateSetup(t *testing.T, lcs ...string) (*client.Client, *fakeUpdate, *fakeDaemon) {
	t.Helper()
	f := &fakeDaemon{jobs: map[string]daemon.JobView{}}
	for _, n := range lcs {
		f.lcs = append(f.lcs, daemon.LifecycleView{Name: n, Jobs: []string{n + "-job"}})
		f.jobs[n+"-job"] = daemon.JobView{Name: n + "-job", Loaded: true}
	}
	c, _ := startFakeDaemon(t, f)
	u := &fakeUpdate{fail: map[string]bool{}}
	u.install(t, c)
	return c, u, f
}

// A checkout one commit behind origin/main is refused, and the message names both commits.
func TestUpdateRefusesAStaleCheckout(t *testing.T) {
	c, u, _ := updateSetup(t)
	_, checkout, first, second := updateRepo(t)
	git(t, checkout, "reset", "--hard", first)
	err, got := runUpdate(t, c)
	if err != errReported {
		t.Fatalf("err = %v\n%s", err, got)
	}
	if !strings.Contains(got, first) || !strings.Contains(got, second) || !strings.Contains(got, "Run git pull, or give --commit <sha>.") {
		t.Errorf("the message does not name both commits:\n%s", got)
	}
	if len(u.calls) != 0 {
		t.Errorf("a refused update ran %v", u.calls)
	}
}

// --commit of an older commit on main passes: the worktree is that commit.
func TestUpdateCommitOlderOnMainPasses(t *testing.T) {
	c, u, _ := updateSetup(t)
	_, checkout, first, _ := updateRepo(t)
	git(t, checkout, "reset", "--hard", first)
	err, got := runUpdate(t, c, "--commit", first)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, got)
	}
	if got := u.labels(); len(got) != 2 || got[0] != "build" || got[1] != "daemon" {
		t.Errorf("calls = %v", got)
	}
	if !strings.Contains(got, "commit "+first[:12]) {
		t.Errorf("output:\n%s", got)
	}
}

// --commit of a commit that is not on origin/main is refused, and so is a value that starts
// with a dash.
func TestUpdateCommitNotOnMainIsRefused(t *testing.T) {
	c, u, _ := updateSetup(t)
	_, checkout, _, _ := updateRepo(t)
	git(t, checkout, "checkout", "-b", "side")
	side := commitFile(t, checkout, "side.txt", "side\n")
	err, got := runUpdate(t, c, "--commit", side)
	if err != errReported || !strings.Contains(got, "is not on origin/main") {
		t.Fatalf("err = %v\n%s", err, got)
	}
	err, got = runUpdate(t, c, "--commit", "--upload-pack=evil")
	if err == nil || err == errReported {
		t.Fatalf("a value that starts with a dash: err = %v\n%s", err, got)
	}
	err, _ = runUpdate(t, c, "--commit=-x")
	if err == nil || err == errReported {
		t.Errorf("--commit=-x: err = %v", err)
	}
	if len(u.calls) != 0 {
		t.Errorf("a refused update ran %v", u.calls)
	}
}

// A failed fetch refuses, with and without --commit.
func TestUpdateFailedFetchIsRefused(t *testing.T) {
	c, u, _ := updateSetup(t)
	origin, _, first, _ := updateRepo(t)
	if err := os.RemoveAll(origin); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--commit", first}} {
		err, got := runUpdate(t, c, args...)
		if err != errReported || !strings.Contains(got, "git fetch origin main failed") {
			t.Errorf("%v: err = %v\n%s", args, err, got)
		}
	}
	if len(u.calls) != 0 {
		t.Errorf("a refused update ran %v", u.calls)
	}
}

// Uncommitted changes print a note and never reach the build.
func TestUpdateDirtyTreeDoesNotReachTheBuild(t *testing.T) {
	c, u, _ := updateSetup(t)
	_, checkout, _, _ := updateRepo(t)
	if err := os.WriteFile(filepath.Join(checkout, "marker.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "two.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u.dirty = "marker.txt"
	err, got := runUpdate(t, c)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, got)
	}
	if !strings.Contains(got, "uncommitted changes in your checkout are not installed.") {
		t.Errorf("no note:\n%s", got)
	}
	if len(u.calls) == 0 || u.seen {
		t.Errorf("seen = %v, calls = %v", u.seen, u.calls)
	}
	if b, _ := os.ReadFile(filepath.Join(checkout, "marker.txt")); string(b) != "dirty\n" {
		t.Error("the update changed the checkout")
	}
}

// The steps run in order, and the worktree and the build folder are gone at the end.
func TestUpdateStepOrderAndCleanup(t *testing.T) {
	c, u, _ := updateSetup(t, "flow")
	_, checkout, _, _ := updateRepo(t)
	writeRecord(t, "flow", filepath.Join(checkout, "contrib", "flow"))
	if err := os.MkdirAll(filepath.Join(checkout, "contrib", "flow"), 0o755); err != nil {
		t.Fatal(err)
	}
	err, got := runUpdate(t, c)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, got)
	}
	if l := strings.Join(u.labels(), ","); l != "build,daemon,install" {
		t.Fatalf("order = %s", l)
	}
	wt := u.calls[0].dir
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree stays: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(u.calls[0].args[2])); !os.IsNotExist(err) {
		t.Errorf("the build folder stays: %v", err)
	}
	if list := git(t, checkout, "worktree", "list"); strings.Count(list, "\n") != 0 {
		t.Errorf("git still lists a worktree:\n%s", list)
	}
	if u.calls[1].name != u.calls[0].args[2] {
		t.Errorf("the daemon install runs %s, not the build %s", u.calls[1].name, u.calls[0].args[2])
	}
	if u.calls[2].name != "/fake/installed/cue" {
		t.Errorf("the lifecycle install runs %s", u.calls[2].name)
	}
}

// The worktree is removed after a failed build, a failed daemon install, and a failed lifecycle
// install, and the command exits 1.
func TestUpdateRemovesTheWorktreeAfterAFailure(t *testing.T) {
	for _, step := range []string{"build", "daemon", "install"} {
		t.Run(step, func(t *testing.T) {
			c, u, _ := updateSetup(t, "flow")
			_, checkout, _, _ := updateRepo(t)
			from := filepath.Join(checkout, "contrib", "flow")
			if err := os.MkdirAll(from, 0o755); err != nil {
				t.Fatal(err)
			}
			writeRecord(t, "flow", from)
			u.fail[step] = true
			err, got := runUpdate(t, c)
			if err != errReported {
				t.Fatalf("err = %v\n%s", err, got)
			}
			if !strings.Contains(got, "fake "+step+" failure") {
				t.Errorf("the reason is not printed:\n%s", got)
			}
			if _, err := os.Stat(u.calls[0].dir); !os.IsNotExist(err) {
				t.Errorf("the worktree stays: %v", err)
			}
			if list := git(t, checkout, "worktree", "list"); strings.Count(list, "\n") != 0 {
				t.Errorf("git still lists a worktree:\n%s", list)
			}
			if step != "install" && len(u.calls) > map[string]int{"build": 1, "daemon": 2}[step] {
				t.Errorf("the command went on after %s: %v", step, u.labels())
			}
		})
	}
}

// A lifecycle with no record, and one with a record folder outside the repository, are skipped
// with a line. The others install, with --from in the worktree and --record-from at the record.
func TestUpdateInstallsOnlyTheLifecyclesOfTheCheckout(t *testing.T) {
	c, u, _ := updateSetup(t, "norec", "outside", "inside", "gone")
	_, checkout, _, _ := updateRepo(t)
	outside := t.TempDir()
	inside := filepath.Join(checkout, "contrib", "inside")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(checkout, "contrib", "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRecord(t, "outside", outside)
	writeRecord(t, "inside", inside)
	writeRecord(t, "gone", gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	err, got := runUpdate(t, c)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, got)
	}
	for _, want := range []string{
		"skipped lifecycle:norec: no install record",
		"skipped lifecycle:outside: installed from " + outside + ", outside this checkout",
		"skipped lifecycle:gone: the install folder is gone",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if l := strings.Join(u.labels(), ","); l != "build,daemon,install" {
		t.Fatalf("order = %s", l)
	}
	call := u.calls[2]
	wt := u.calls[0].dir
	want := []string{"install", "lifecycle:inside", "--from", filepath.Join(wt, "contrib", "inside"), "--record-from", inside, "--yes"}
	if strings.Join(call.args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("args = %q, want %q", call.args, want)
	}
}

// A hold after the reload prints the text with the run, and the command exits 1.
func TestUpdatePrintsHolds(t *testing.T) {
	c, _, f := updateSetup(t, "flow")
	_, checkout, _, _ := updateRepo(t)
	from := filepath.Join(checkout, "contrib", "flow")
	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRecord(t, "flow", from)
	f.jobs["flow-job"] = daemon.JobView{Name: "flow-job", Loaded: true, State: store.JobState{Conditions: map[string]string{
		"invalid": "the gate protocol changes from 1 to 2; cue keeps the old gate until run r9x ends (pause the job first)"}}}
	err, got := runUpdate(t, c)
	if err != errReported || !strings.Contains(got, "▲ job:flow-job holds: the gate protocol changes from 1 to 2") || !strings.Contains(got, "run r9x") {
		t.Errorf("err = %v\n%s", err, got)
	}
}

// Outside a repository the command refuses with the archive message.
func TestUpdateOutsideARepository(t *testing.T) {
	c, u, _ := updateSetup(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	t.Chdir(dir)
	err, got := runUpdate(t, c)
	if err != errReported || !strings.Contains(got, "cue update needs a checkout of cue. An archive install updates from a release.") {
		t.Errorf("err = %v\n%s", err, got)
	}
	if len(u.calls) != 0 {
		t.Errorf("ran %v", u.calls)
	}
}

// With the daemon down, the command stops at step 1, before any git call.
func TestUpdateStopsWithTheDaemonDown(t *testing.T) {
	home, err := os.MkdirTemp("", "cue")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("CUE_HOME", home)
	t.Setenv("CUE_CONFIG", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "client.token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := client.New()
	if err != nil {
		t.Fatal(err)
	}
	u := &fakeUpdate{fail: map[string]bool{}}
	u.install(t, c)
	err, got := runUpdate(t, c)
	if err == nil || err == errReported || len(u.calls) != 0 {
		t.Errorf("err = %v, calls = %v\n%s", err, u.calls, got)
	}
}

// A usage mistake is an error before any call.
func TestUpdateUsage(t *testing.T) {
	c, u, _ := updateSetup(t)
	for _, args := range [][]string{{"--commit"}, {"--commit="}, {"--bogus"}, {"x"}} {
		if err, _ := runUpdate(t, c, args...); err == nil || err == errReported {
			t.Errorf("%v: err = %v", args, err)
		}
	}
	if len(u.calls) != 0 {
		t.Errorf("ran %v", u.calls)
	}
}

// No job file, gate, or skill of contrib/ or test/ names cue update: no run may call it.
// A symlink is skipped: a link into the kit can have no target yet. test/service-e2e.sh is
// the one file that names the command, because it tests the command itself.
func TestNoJobRunsCueUpdate(t *testing.T) {
	for _, root := range []string{"../../contrib", "../../test"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
				return err
			}
			if filepath.Ext(p) == ".md" && !strings.Contains(p, "SKILL") {
				return nil
			}
			if filepath.Base(p) == "service-e2e.sh" {
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			if strings.Contains(string(b), "cue update") {
				t.Errorf("%s names cue update", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
