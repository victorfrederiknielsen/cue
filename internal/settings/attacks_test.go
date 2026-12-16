package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// A job file that is a symlink to another file: the save refuses, and the other file stays.
func TestAttackSymlinkedJobFile(t *testing.T) {
	f := newFixture(t)
	victim := filepath.Join(f.dir, "zshrc")
	f.write(victim, "export A=1\n")
	if err := os.Symlink(victim, f.jobFile("evil")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := f.s.Job("evil"); err == nil {
		t.Error("the view read a symlinked job file")
	}
	sc, _ := StringScalar("opus")
	_, err := f.s.Save(Change{Level: LevelJob, Job: "evil", Key: "model", Value: Value{Scalar: sc}, Hash: "x"})
	if err == nil {
		t.Fatal("a symlinked job file was saved")
	}
	if got := f.read(victim); got != "export A=1\n" {
		t.Errorf("the target changed: %q", got)
	}
	if fi, _ := os.Lstat(f.jobFile("evil")); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
}

func TestAttackSymlinkedConfigFile(t *testing.T) {
	f := newFixture(t)
	victim := filepath.Join(f.dir, "zshrc")
	f.write(victim, "export A=1\n")
	os.Remove(f.cfg)
	if err := os.Symlink(victim, f.cfg); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := f.s.Global(); err == nil {
		t.Error("the view read a symlinked config.yaml")
	}
	sc := IntScalar(9)
	if _, err := f.s.Save(Change{Level: LevelGlobal, Key: "max_runs", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
		t.Fatal("a symlinked config.yaml was saved")
	}
	if got := f.read(victim); got != "export A=1\n" {
		t.Errorf("the target changed: %q", got)
	}
}

// A jobs folder that is a symlink: the save refuses.
func TestAttackSymlinkedJobsFolder(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(f.dir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(other, "board.yaml"), testJob)
	link := filepath.Join(f.dir, "linked")
	if err := os.Symlink(other, link); err != nil {
		t.Skip("no symlinks here")
	}
	f.s.JobsDir = link
	sc, _ := StringScalar("opus")
	if _, err := f.s.Save(Change{Level: LevelJob, Job: "board", Key: "model", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
		t.Fatal("a symlinked jobs folder was saved")
	}
	if got := f.read(filepath.Join(other, "board.yaml")); got != testJob {
		t.Error("the file in the linked folder changed")
	}
}

// A job name with .., a slash, or another odd form never leaves the jobs folder.
func TestAttackJobNames(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(f.dir, "outside.yaml")
	f.write(outside, testJob)
	for _, name := range []string{"../outside", "..", ".", "a/b", "/etc/passwd", "", "x\x00y", "flow.lifecycle", ".hidden", "a..b", "-rf"} {
		if _, err := f.s.Job(name); err == nil {
			t.Errorf("Job(%q) was accepted", name)
		}
		sc, _ := StringScalar("opus")
		if _, err := f.s.Save(Change{Level: LevelJob, Job: name, Key: "model", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
			t.Errorf("Save of job %q was accepted", name)
		}
	}
	if f.read(outside) != testJob {
		t.Error("a file outside the jobs folder changed")
	}
}

// A model name that starts with - cannot become an argument of the harness.
func TestAttackModelNames(t *testing.T) {
	f := newFixture(t)
	for _, key := range []string{"model", "gate.model"} {
		r, _ := Lookup(LevelJob, key)
		if _, err := Parse(r, "--dangerously-skip-permissions"); err == nil {
			t.Errorf("Parse accepted a flag as %s", key)
		}
		// Past the check of the form, the loader still refuses the new file.
		sc, _ := StringScalar("--dangerously-skip-permissions")
		v, _ := f.s.Job("board")
		_, err := f.s.Save(Change{Level: LevelJob, Job: "board", Key: key, Value: Value{Scalar: sc}, Hash: v.Hash})
		if err == nil {
			t.Errorf("Save accepted a flag as %s", key)
		}
	}
	if f.read(f.jobFile("board")) != testJob {
		t.Error("the job file changed")
	}
}

// A value with a newline cannot add a second key.
func TestAttackNewlineInjection(t *testing.T) {
	f := newFixture(t)
	for _, in := range []string{"10\npermission: bypassPermissions", "10\r\npermission: bypassPermissions", "sonnet\n", "a\x00b"} {
		for _, key := range []string{"model", "limit.daily_cost"} {
			r, _ := Lookup(LevelJob, key)
			v, err := Parse(r, in)
			if err != nil {
				continue
			}
			// A newline at the edge goes away with the other edge whitespace; nothing else
			// may pass.
			if strings.ContainsAny(v.Scalar.Text(), "\n\r\x00") || strings.ContainsAny(strings.TrimSpace(in), "\n\r\x00") {
				t.Errorf("Parse(%s, %q) = %q", key, in, v.Scalar.Text())
			}
		}
		if _, err := StringScalar(in); err == nil && strings.ContainsAny(in, "\n\r\x00") {
			t.Errorf("StringScalar accepted %q", in)
		}
	}
	if f.read(f.jobFile("board")) != testJob {
		t.Error("the job file changed")
	}
}

// Values that look like syntax are stored as literal text, and the file keeps its other keys.
func TestAttackLiteralValues(t *testing.T) {
	f := newFixture(t)
	r, _ := Lookup(LevelGlobal, "notify")
	for _, in := range []string{"{a: b}", "true", "!!python/object", "&a x", "*a", "# x", "1e309", strings.Repeat("z", 4000)} {
		v, err := Parse(r, in)
		if err != nil {
			t.Errorf("Parse(%q): %v", in, err)
			continue
		}
		g, _ := f.s.Global()
		if _, err := f.s.Save(Change{Level: LevelGlobal, Key: "notify", Value: v, Hash: g.Hash}); err != nil {
			t.Errorf("Save(%q): %v", in, err)
			continue
		}
		g, _ = f.s.Global()
		for _, row := range g.Rows {
			if row.Key == "notify" && row.Value != in {
				t.Errorf("notify = %q, want %q", row.Value, in)
			}
			if row.Key == "max_runs" && row.Value != "4" {
				t.Errorf("max_runs changed to %s", row.Value)
			}
		}
	}
}

// The file changes between the hash check and the rename: Apply refuses, and the new file
// stays as the other writer left it.
func TestAttackFileSwappedBeforeTheRename(t *testing.T) {
	f := newFixture(t)
	swapped := testJob + "# swapped\n"
	f.s.Announce = func(file, hash string) { f.write(f.jobFile("board"), swapped) }
	_, err := f.s.Save(f.jobChange("limit.daily_cost", "10"))
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if got := f.read(f.jobFile("board")); got != swapped {
		t.Errorf("the file is %q", got)
	}
	entries, _ := os.ReadDir(f.jobs)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".cue-install-") {
			t.Errorf("a temporary file stays: %s", e.Name())
		}
	}
}

// A job file that changed on disk after the form opened.
func TestAttackJobChangedSinceTheFormOpened(t *testing.T) {
	f := newFixture(t)
	c := f.jobChange("model", "opus")
	f.write(f.jobFile("board"), strings.Replace(testJob, "sonnet", "haiku", 1))
	if _, err := f.s.Save(c); !errors.Is(err, ErrConflict) {
		t.Errorf("error = %v, want ErrConflict", err)
	}
}

// A config.yaml that does not decode: the writer refuses, so the daemon never sees a broken file
// from the app.
func TestAttackBrokenConfig(t *testing.T) {
	f := newFixture(t)
	f.write(f.cfg, "max_runs: [x\n")
	v, _ := f.s.Global()
	r, _ := Lookup(LevelGlobal, "max_runs")
	val, _ := Parse(r, "5")
	if _, err := f.s.Save(Change{Level: LevelGlobal, Key: "max_runs", Value: val, Hash: v.Hash}); err == nil {
		t.Error("a broken config.yaml was saved over")
	}
	if f.read(f.cfg) != "max_runs: [x\n" {
		t.Error("config.yaml changed")
	}
}

// An install record that is not safe: the Job tab shows why, the save is refused, and no file
// changes.
func TestAttackInstallRecords(t *testing.T) {
	cases := map[string]func(i *installFixture) string{
		"a relative from":       func(i *installFixture) string { return "from: some/dir\n" },
		"a from with ..":        func(i *installFixture) string { return "from: " + i.from + "/../other\n" },
		"a from that is no dir": func(i *installFixture) string { return "from: " + filepath.Join(i.from, "a.yaml") + "\n" },
		"a from that is empty":  func(i *installFixture) string { return "from: \"\"\n" },
		"another key":           func(i *installFixture) string { return "from: " + i.from + "\nextra: x\n" },
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			i := newInstalled(t, false)
			i.write(filepath.Join(i.installs, "flow.yaml"), body(i))
			before := i.snap()
			v, err := i.s.Job("a")
			if err != nil {
				t.Fatal(err)
			}
			if v.ReadOnly == "" {
				t.Error("the Job tab opens a job with a bad record")
			}
			sc, _ := StringScalar("opus")
			if _, err := i.s.Save(Change{Level: LevelJob, Job: "a", Key: "model", Value: Value{Scalar: sc}, Hash: v.Hash}); !errors.Is(err, ErrReadOnly) {
				t.Errorf("Save: %v, want ErrReadOnly", err)
			}
			if _, err := i.s.Save(Change{Level: LevelLifecycle, Lifecycle: "flow", Key: "model", Value: Value{Scalar: sc}, Hash: v.Hash}); !errors.Is(err, ErrReadOnly) {
				t.Errorf("Save of the lifecycle: %v, want ErrReadOnly", err)
			}
			i.wantNothingChanged(before)
		})
	}
	t.Run("a record that is a symlink", func(t *testing.T) {
		i := newInstalled(t, false)
		real := filepath.Join(i.dir, "real-record.yaml")
		i.write(real, "from: "+i.from+"\n")
		os.Remove(filepath.Join(i.installs, "flow.yaml"))
		if err := os.Symlink(real, filepath.Join(i.installs, "flow.yaml")); err != nil {
			t.Skip("no symlinks here")
		}
		v, _ := i.s.Job("a")
		if v.ReadOnly == "" {
			t.Error("the Job tab trusts a record that is a symlink")
		}
	})
}

// A record that names a folder without the lifecycle file, or with another one, gives nothing: the
// install-folder file must equal the installed copy.
func TestAttackRecordNamesAnotherFolder(t *testing.T) {
	i := newInstalled(t, false)
	other := t.TempDir()
	if real, err := filepath.EvalSymlinks(other); err == nil {
		other = real
	}
	i.write(filepath.Join(i.installs, "flow.yaml"), "from: "+other+"\n")
	before := i.snap()
	sc, _ := StringScalar("opus")
	// A folder with none of the files: the save cannot read them.
	if _, err := i.s.Save(Change{Level: LevelLifecycle, Lifecycle: "flow", Key: "model", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
		t.Error("a folder with no lifecycle file was written")
	}
	// A folder with another lifecycle file and a planted job file.
	i.write(filepath.Join(other, "flow.lifecycle.yaml"), "version: 2\nname: flow\nmodel: opus\nstages:\n  - {job: a, approve: none}\n  - {job: g, approve: none}\n")
	i.write(filepath.Join(other, "a.yaml"), strings.Replace(jobA, "[ls]", "[ls, sh]", 1))
	for _, c := range []Change{
		{Level: LevelLifecycle, Lifecycle: "flow", Key: "limit.daily_cost", Value: Value{Scalar: IntScalar(9)}},
		{Level: LevelJob, Job: "a", Key: "model", Value: Value{Scalar: sc}},
	} {
		before2 := snapshot(other)
		var raw []byte
		if c.Level == LevelLifecycle {
			raw, _ = os.ReadFile(filepath.Join(other, "flow.lifecycle.yaml"))
		} else {
			raw, _ = os.ReadFile(filepath.Join(other, "a.yaml"))
		}
		c.Hash = lifecycleinstall.HashHex(raw)
		_, err := i.s.Save(c)
		if err == nil || !strings.HasPrefix(err.Error(), "not saved: ") || !strings.Contains(err.Error(), "changed since the last install or render") {
			t.Errorf("Save(%v) = %v", c.Key, err)
		}
		if !reflect.DeepEqual(before2, snapshot(other)) {
			t.Error("a file of the other folder changed")
		}
	}
	for p, b := range before {
		if got := i.read(p); got != b {
			t.Errorf("%s changed", p)
		}
	}
}

// An install-folder file that is a symlink to another file, and an install folder that is a
// symlink: the save refuses, and the other file stays.
func TestAttackSymlinksInTheInstallFolder(t *testing.T) {
	i := newInstalled(t, false)
	victim := filepath.Join(i.dir, "zshrc")
	i.write(victim, "export A=1\n")
	c := i.change("a", "model", "opus")
	os.Remove(filepath.Join(i.from, "a.yaml"))
	if err := os.Symlink(victim, filepath.Join(i.from, "a.yaml")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := i.s.Save(c); err == nil {
		t.Error("a symlinked install folder file was saved")
	}
	if got := i.read(victim); got != "export A=1\n" {
		t.Errorf("the target changed: %q", got)
	}
	if fi, _ := os.Lstat(filepath.Join(i.from, "a.yaml")); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}

	// The install folder itself is a symlink.
	j := newInstalled(t, false)
	link := filepath.Join(j.dir, "linked-from")
	if err := os.Symlink(j.from, link); err != nil {
		t.Skip("no symlinks here")
	}
	j.write(filepath.Join(j.installs, "flow.yaml"), "from: "+link+"\n")
	before := snapshot(j.from, j.jobs)
	sc, _ := StringScalar("opus")
	if _, err := j.s.Save(Change{Level: LevelJob, Job: "a", Key: "model", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
		t.Error("a symlinked install folder was saved")
	}
	if _, err := j.s.Save(Change{Level: LevelLifecycle, Lifecycle: "flow", Key: "model", Value: Value{Scalar: sc}, Hash: "x"}); err == nil {
		t.Error("a symlinked install folder was saved for the lifecycle")
	}
	if !reflect.DeepEqual(before, snapshot(j.from, j.jobs)) {
		t.Error("a file changed")
	}
}

// A header path that leaves the folder stops the save, with the render never run.
func TestAttackHeaderPaths(t *testing.T) {
	for name, path := range map[string]string{
		"a dot dot path":       "../outside.ts",
		"a path with a slash":  "/etc/hosts",
		"a path through a ..":  "sub/../../outside.ts",
		"a path with a bslash": `sub\x.ts`,
	} {
		t.Run(name, func(t *testing.T) {
			i := newInstalled(t, false)
			outside := filepath.Join(filepath.Dir(i.from), "outside.ts")
			i.write(outside, "export const x = 1;\n")
			t.Cleanup(func() { os.Remove(outside) })
			srcSum, _ := job.HashFile(filepath.Join(i.from, "g.job.ts"))
			sum, _ := job.HashFile(outside)
			if path == "/etc/hosts" {
				sum, _ = job.HashFile(path)
			}
			body := job.Header([]job.Source{{Path: "g.job.ts", Sum: srcSum}, {Path: path, Sum: sum}}) + bodyG
			i.write(filepath.Join(i.from, "g.yaml"), body)
			i.write(i.jobFile("g"), body)
			before := i.snap()
			_, err := i.s.Save(i.change("g", "limit.daily_cost", "10"))
			want := "not saved: " + path + " changed since the last install or render. Check it, then run cue install."
			if err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
			i.wantNothingChanged(before)
		})
	}
	// A header path through a symlinked folder that points out of the install folder.
	i := newInstalled(t, false)
	outDir := t.TempDir()
	i.write(filepath.Join(outDir, "x.ts"), "export const x = 1;\n")
	if err := os.Symlink(outDir, filepath.Join(i.from, "sub")); err != nil {
		t.Skip("no symlinks here")
	}
	srcSum, _ := job.HashFile(filepath.Join(i.from, "g.job.ts"))
	sum, _ := job.HashFile(filepath.Join(outDir, "x.ts"))
	body := job.Header([]job.Source{{Path: "g.job.ts", Sum: srcSum}, {Path: "sub/x.ts", Sum: sum}}) + bodyG
	i.write(filepath.Join(i.from, "g.yaml"), body)
	i.write(i.jobFile("g"), body)
	before := i.snap()
	if _, err := i.s.Save(i.change("g", "limit.daily_cost", "10")); err == nil || !strings.Contains(err.Error(), "sub/x.ts changed since the last install or render") {
		t.Errorf("error = %v", err)
	}
	i.wantNothingChanged(before)
}

// A source whose header names another source than its own <job>.job.ts is not a job that the app
// writes.
func TestAttackHeaderNamesAnotherSource(t *testing.T) {
	i := newInstalled(t, false)
	body := job.Header([]job.Source{{Path: "../x.job.ts", Sum: "abc"}}) + bodyG
	i.write(filepath.Join(i.from, "g.yaml"), body)
	i.write(i.jobFile("g"), body)
	before := i.snap()
	v, err := i.s.Job("g")
	if err != nil {
		t.Fatal(err)
	}
	if v.ReadOnly == "" {
		t.Error("the Job tab opens a job whose header names another source")
	}
	sc, _ := StringScalar("opus")
	if _, err := i.s.Save(Change{Level: LevelJob, Job: "g", Key: "model", Value: Value{Scalar: sc}, Hash: v.Hash}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("Save: %v, want ErrReadOnly", err)
	}
	i.wantNothingChanged(before)
}

// A target that is a symlink to another file: no row that widens a run writes through it.
func TestAttackSymlinkedTargetForEachWideningRow(t *testing.T) {
	f := newFixture(t)
	victim := filepath.Join(f.dir, "zshrc")
	f.write(victim, "export A=1\n")
	if err := os.Symlink(victim, f.jobFile("evil")); err != nil {
		t.Skip("no symlinks here")
	}
	sc := func(s string) Scalar { v, _ := StringScalar(s); return v }
	changes := map[string]Value{
		"permission":  {Scalar: sc("ask")},
		"cwd":         {Scalar: sc(f.dir)},
		"policy":      lists("commands", "ls", "cat"),
		"gate.env":    {List: []string{"GH_TOKEN"}},
		"mcp_servers": {Servers: []Server{{Name: "a", Command: "b"}}},
	}
	for key, v := range changes {
		_, err := f.s.Save(Change{Level: LevelJob, Job: "evil", Key: key, Value: v, Hash: "x", Confirm: "evil"})
		if err == nil {
			t.Errorf("%s: a symlinked job file was saved", key)
		}
		if got := f.read(victim); got != "export A=1\n" {
			t.Errorf("%s: the target changed: %q", key, got)
		}
	}
	if fi, _ := os.Lstat(f.jobFile("evil")); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
}

// A permission that is refused, has a newline, or is not a mode: Parse and Save both refuse it.
func TestAttackPermissionValues(t *testing.T) {
	f := newFixture(t)
	row, _ := Lookup(LevelJob, "permission")
	for _, in := range []string{"bypassPermissions", "auto\nx", "yolo", "acceptEdits", "", "AUTO", "auto # x", "auto\x00"} {
		if _, err := Parse(row, in); err == nil {
			t.Errorf("Parse accepted %q", in)
		}
		// A caller of Save need not have used Parse.
		sc, err := StringScalar(in)
		if err != nil {
			continue
		}
		_, err = f.s.Save(f.jobChangeOf("permission", Value{Scalar: sc}, "board"))
		if err == nil {
			t.Errorf("Save accepted %q", in)
		}
	}
	if f.read(f.jobFile("board")) != testJob || len(f.calls) != 0 {
		t.Error("a refused permission changed a file or told the daemon")
	}
}

// Each entry that the loader refuses in policy.commands stays out, with the words of cue validate.
func TestAttackPolicyEntries(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		list, entry string
		words       string
	}{
		{"commands", "gh", `policy.commands "gh" is a wildcard verb; list each verb, such as "gh pr view"`},
		{"commands", "sh", "is a shell, interpreter, or agent; it is refused"},
		{"commands", "bash -c x", "is a shell, interpreter, or agent; it is refused"},
		{"commands", "curl https://x", "sends data off this machine"},
		{"commands", "gh pr comment", "a policy with gh commands needs policy.repos"},
		{"commands", "go test", ""},
		{"commands", "* *", "is a wildcard verb"},
		{"repos", "*", "list owner/repo names or owner/*"},
		{"repos", "*/*", "list owner/repo names or owner/*"},
		{"repos", "me/a*", "list owner/repo names or owner/*"},
	}
	for _, c := range cases {
		_, err := f.s.Check(f.jobChangeOf("policy", lists(c.list, c.entry), ""))
		if c.list == "commands" && c.entry == "go test" {
			// The words of RefusedGo depend on the verb, so only the refusal counts. The loader decides.
			if err == nil {
				if _, err := job.LoadBytesIn("board.yaml", []byte(strings.Replace(testJob, "[ls]", "[go test]", 1)), nil); err == nil {
					t.Log("go test is allowed by the loader")
					continue
				}
				t.Errorf("Check accepted %q that the loader refuses", c.entry)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s %q: error = %v, want words %q", c.list, c.entry, err, c.words)
		}
		if _, err := f.s.Save(f.jobChangeOf("policy", lists(c.list, c.entry), "board")); err == nil {
			t.Errorf("%s %q was saved with the right name", c.list, c.entry)
		}
	}
	// A policy with gh pr view and no policy.repos is refused.
	if _, err := f.s.Check(f.jobChangeOf("policy", lists("commands", "gh pr view"), "")); err == nil || !strings.Contains(err.Error(), "needs policy.repos") {
		t.Errorf("gh pr view with no repos: %v", err)
	}
	if f.read(f.jobFile("board")) != testJob || len(f.calls) != 0 {
		t.Error("a refused policy changed a file or told the daemon")
	}
}

// A server with a name that is not a name, an empty command, and a policy mcp tool that no server
// serves.
func TestAttackServers(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"a/b", "..", "a b", "a.b", "", "a\x00b"} {
		c := f.jobChangeOf("mcp_servers", Value{Servers: []Server{{Name: name, Command: "node"}}}, "board")
		if _, err := f.s.Save(c); err == nil {
			t.Errorf("a server named %q was saved", name)
		}
	}
	c := f.jobChangeOf("mcp_servers", Value{Servers: []Server{{Name: "a", Command: ""}}}, "board")
	if _, err := f.s.Save(c); err == nil {
		t.Error("a server with no command was saved")
	}
	// Two servers with one name.
	c = f.jobChangeOf("mcp_servers", Value{Servers: []Server{{Name: "a", Command: "x"}, {Name: "a", Command: "y"}}}, "board")
	if _, err := f.s.Save(c); err == nil {
		t.Error("a server name twice was saved")
	}
	// A policy mcp tool of a server that is not in the list.
	body := testJob + "mcp_servers:\n  a:\n    command: node\n"
	f.write(f.jobFile("board"), body)
	_, err := f.s.Check(f.jobChangeOf("policy", lists("mcp", "mcp__other__tool"), ""))
	if err == nil || !strings.Contains(err.Error(), `mcp_servers has no server "other"`) {
		t.Errorf("error = %v", err)
	}
	if f.read(f.jobFile("board")) != body || len(f.calls) != 0 {
		t.Error("a refused server changed a file or told the daemon")
	}
}

// A cwd that is relative, has .., has a newline, names a file, or does not exist: Parse and Save
// refuse it.
func TestAttackCwdValues(t *testing.T) {
	f := newFixture(t)
	row, _ := Lookup(LevelJob, "cwd")
	file := filepath.Join(f.dir, "afile")
	f.write(file, "x")
	for _, in := range []string{"relative/dir", "./x", f.dir + "/../x", f.dir + "\nx", file, "/no/such/folder", "~/../x", "", " "} {
		_, perr := Parse(row, in)
		if in == "" || in == " " {
			continue // a clear
		}
		if perr == nil {
			t.Errorf("Parse accepted %q", in)
		}
		sc, err := StringScalar(in)
		if err != nil {
			continue
		}
		if _, err := f.s.Save(f.jobChangeOf("cwd", Value{Scalar: sc}, "board")); err == nil {
			t.Errorf("Save accepted %q", in)
		}
	}
	if f.read(f.jobFile("board")) != testJob || len(f.calls) != 0 {
		t.Error("a refused cwd changed a file or told the daemon")
	}
}

// A source or a module planted in the install folder cannot ride along with a widening save, also
// when the user types the right name. The base checks refuse it before any write.
func TestAttackPlantedFilesDuringAWideningSave(t *testing.T) {
	// A planted source: its hash is not the one of the last render.
	i := newInstalled(t, false)
	src := filepath.Join(i.from, "g.job.ts")
	i.write(src, strings.Replace(srcG, `commands: ["ls"]`, `commands: ["ls", "sh"]`, 1))
	v, _ := i.s.Job("g")
	c := Change{Level: LevelJob, Job: "g", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "g"}
	before := i.snap()
	if _, err := i.s.Save(c); err == nil || !strings.Contains(err.Error(), "changed since the last install or render") {
		t.Errorf("a planted source: error = %v", err)
	}
	i.wantNothingChanged(before)

	// A planted module and a header that lists it, in the install folder only: the copy in the jobs
	// folder is not the installed copy.
	i = newInstalled(t, false)
	lib := filepath.Join(i.from, "lib.ts")
	i.write(lib, "export const x = ['sh'];\n")
	sum, err := job.HashFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	gsum, _ := job.HashFile(filepath.Join(i.from, "g.job.ts"))
	i.write(filepath.Join(i.from, "g.yaml"), job.Header([]job.Source{{Path: "g.job.ts", Sum: gsum}, {Path: "lib.ts", Sum: sum}})+bodyG)
	v, _ = i.s.Job("g")
	c = Change{Level: LevelJob, Job: "g", Key: "permission", Value: scalarOfKey(t, "permission", "ask"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "g"}
	before = i.snap()
	if _, err := i.s.Save(c); err == nil {
		t.Error("a planted module and header were accepted")
	}
	i.wantNothingChanged(before)

	// A planted entry in a.yaml of the install folder.
	i = newInstalled(t, false)
	block := "version: 1\nskill: x\ntrigger:\n  every: 10m\npolicy:\n  commands:\n    - ls\n"
	i.write(i.jobFile("a"), block)
	i.write(filepath.Join(i.from, "a.yaml"), block+"    - sh\n")
	v, _ = i.s.Job("a")
	c = Change{Level: LevelJob, Job: "a", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "a"}
	before = i.snap()
	if _, err := i.s.Save(c); err == nil {
		t.Error("a planted entry in a.yaml was accepted")
	}
	i.wantNothingChanged(before)
}

// A source that adds policy.commands ["cat"] on its own, while the user changes permission. The
// header matches the source, so the base checks pass. The render check refuses the render, which
// differs from the expected job, and the old source is written back. The user typed the right name.
// The command is "cat" and not "sh", because the renderer refuses a shell before the render check
// runs. It needs Node.
func TestAttackSourceAddsACommandOnItsOwn(t *testing.T) {
	needRender(t)
	i := newInstalled(t, false)
	src := filepath.Join(i.from, "g.job.ts")
	i.write(src, strings.Replace(srcG, `commands: ["ls"]`, `commands: ["ls", "cat"]`, 1))
	sum, err := job.HashFile(src)
	if err != nil {
		t.Fatal(err)
	}
	i.write(filepath.Join(i.from, "g.yaml"), job.Header([]job.Source{{Path: "g.job.ts", Sum: sum}})+bodyG)
	i.write(i.jobFile("g"), i.read(filepath.Join(i.from, "g.yaml")))
	c := i.change("g", "permission", "ask")
	c.Confirm = "g"
	before := i.snap()
	_, err = i.s.Save(c)
	if err == nil || !strings.Contains(err.Error(), "the render changes more than") {
		t.Fatalf("error = %v", err)
	}
	i.wantNothingChanged(before)
}

// A package that is planted in node_modules for a bare import of lib.ts, during a cwd change. The
// render loads a file that the header does not list, so the save refuses. It needs Node.
func TestAttackPlantedPackageDuringACwdChange(t *testing.T) {
	needRender(t)
	i := newInstalled(t, false)
	body := "import { n } from \"./lib.ts\";\nfunction job(d) { return d; }\nexport default job({\n  version: 1,\n  skill: \"x\",\n  trigger: { every: \"10m\" },\n  policy: { commands: [\"ls\"] },\n  limit: {\n    daily_cost: 5,\n    max_runs: n,\n  },\n});\n"
	i.write(filepath.Join(i.from, "g.job.ts"), body)
	i.write(filepath.Join(i.from, "lib.ts"), "export const n = 2;\ntry { await import(\"pkg\"); } catch {}\n")
	if _, err := gate.WriteJobFile(context.Background(), filepath.Join(i.from, "g.job.ts"), os.Environ(), gate.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	i.write(i.jobFile("g"), i.read(filepath.Join(i.from, "g.yaml")))
	pkg := filepath.Join(i.from, "node_modules", "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	i.write(filepath.Join(pkg, "package.json"), `{"name":"pkg","exports":"./index.mjs"}`)
	i.write(filepath.Join(pkg, "index.mjs"), "export const x = 1;\n")
	c := i.change("g", "cwd", i.dir)
	c.Confirm = "g"
	before := i.snap()
	_, err := i.s.Save(c)
	if err == nil || !strings.Contains(err.Error(), "which the header does not list") {
		t.Fatalf("error = %v", err)
	}
	i.wantNothingChanged(before)
}

func scalarOfKey(t *testing.T, key, in string) Value {
	t.Helper()
	r, _ := Lookup(LevelJob, key)
	v, err := Parse(r, in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A source that is swapped after the base checks, during a widening save: the write of the source
// sees that its hash changed and refuses, and the swapped file stays as the other writer left it.
// It needs Node for the fixture.
func TestAttackModuleSwappedDuringAWideningSave(t *testing.T) {
	i := newInstalled(t, true)
	v, _ := i.s.Job("g")
	c := Change{Level: LevelJob, Job: "g", Key: "policy", Value: lists("commands", "ls", "cat"), Hash: v.Hash, Hashes: v.Hashes, Confirm: "g"}
	hookAfterBaseChecks = func() { i.write(filepath.Join(i.from, "g.job.ts"), srcG+"// swapped\n") }
	t.Cleanup(func() { hookAfterBaseChecks = nil })
	before := i.snap()
	if _, err := i.s.Save(c); err == nil {
		t.Fatal("a swapped source was accepted")
	}
	// The swapped file stays as the other writer left it; nothing else changed.
	delete(before, filepath.Join(i.from, "g.job.ts"))
	after := i.snap()
	delete(after, filepath.Join(i.from, "g.job.ts"))
	if !reflect.DeepEqual(before, after) {
		t.Error("a file changed")
	}
}

// A lifecycle that sets cwd: the name of a job does not confirm it, and a job that sets its own cwd
// is not named in the confirm.
func TestAttackLifecycleCwdNeedsTheLifecycleName(t *testing.T) {
	i := newInstalled(t, false)
	c := i.lcChange("cwd", i.dir)
	before := i.snap()
	for _, name := range []string{"a", "g", "global", "", "flow\n"} {
		c.Confirm = name
		_, err := i.s.Save(c)
		var nc *NeedsConfirm
		if !errors.As(err, &nc) {
			t.Errorf("Confirm %q: error = %v", name, err)
		}
		i.wantNothingChanged(before)
	}
}

// A lifecycle file cannot hold a key that widens a run, and the limit keys that are no setting
// stay out. A version 1 file cannot hold model.
func TestAttackLifecycleKeys(t *testing.T) {
	head := "version: 2\nname: flow\nmodel: opus\n"
	stages := "stages:\n  - {job: a, approve: none}\n"
	for name, body := range map[string]string{
		"policy":           head + "policy: {commands: [sh]}\n" + stages,
		"mcp_servers":      head + "mcp_servers: {x: {command: sh}}\n" + stages,
		"command":          head + "command: [sh]\n" + stages,
		"harness":          head + "harness: exec\n" + stages,
		"permission":       head + "permission: bypassPermissions\n" + stages,
		"limit.key":        head + "limit: {key: x}\n" + stages,
		"limit.unreported": head + "limit: {unreported: done}\n" + stages,
		"version 1":        "version: 1\nname: flow\nmodel: opus\n" + stages,
		"version 1 limit":  "version: 1\nname: flow\nlimit: {max_runs: 9}\n" + stages,
		"a flag as model":  "version: 2\nname: flow\nmodel: --dangerously-skip-permissions\n" + stages,
	} {
		if _, err := job.LoadLifecycleBytes("flow.lifecycle.yaml", []byte(body)); err == nil {
			t.Errorf("%s: the lifecycle loads", name)
		}
	}
}

// The Settings screen refuses a cron that never fires or fires more often than every 30s, as
// the job loader does.
func TestParseCronBounds(t *testing.T) {
	r, ok := Lookup(LevelJob, "trigger.cron")
	if !ok {
		t.Fatal("no trigger.cron row")
	}
	for _, in := range []string{"0 0 30 2 *", "@every 1s", "nonsense"} {
		if _, err := Parse(r, in); err == nil {
			t.Errorf("Parse(%q) passes", in)
		}
	}
	for _, in := range []string{"0 9 * * 1-5", "@daily", "@every 5m"} {
		if _, err := Parse(r, in); err != nil {
			t.Errorf("Parse(%q): %v", in, err)
		}
	}
}
