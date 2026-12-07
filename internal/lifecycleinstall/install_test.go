package lifecycleinstall

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fixture is a source folder of a lifecycle "flow" with two jobs, and an empty jobs folder and
// cwd to install into.
type fixture struct {
	t    *testing.T
	src  string
	jobs string
	cwd  string
}

func jobBody(gate, skill string) string {
	return "version: 1\nskill: " + skill + "\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\ngate: {file: " + gate + "}\n"
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, src: filepath.Join(root, "src"), jobs: filepath.Join(root, "jobs"), cwd: filepath.Join(root, "cwd")}
	for _, d := range []string{f.src, f.jobs, f.cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.write("flow.lifecycle.yaml", "version: 1\nname: flow\ncwd: "+f.cwd+"\nstages:\n  - {job: j1, approve: merge, then: [j2]}\n  - {job: j2, approve: merge}\n")
	f.write("j1.yaml", jobBody("g1.gate.ts", "s1"))
	f.write("j2.yaml", jobBody("g2.gate.ts", "s1"))
	f.write("g1.gate.ts", "import { gate } from \"./.cue/gate.ts\";\nimport { x } from \"./lib.ts\";\n")
	f.write("g2.gate.ts", "import { x } from './lib.ts'\n")
	f.write("lib.ts", "import { u } from \"./util.ts\";\n")
	f.write("util.ts", "export const u = 1;\n")
	f.write("skills/s1/SKILL.md", "skill\n")
	f.write("skills/s1/guides/a.md", "guide a\n")
	return f
}

func (f *fixture) write(rel, body string) {
	f.t.Helper()
	p := filepath.Join(f.src, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) plan() (*Plan, error) {
	return PlanFor(f.src, "flow", Dest{JobsDir: f.jobs, Home: "/nohome"})
}

func (f *fixture) mustPlan() *Plan {
	f.t.Helper()
	p, err := f.plan()
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// installed returns a fixture after a first install.
func installedFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	if err := Apply(f.mustPlan()); err != nil {
		t.Fatal(err)
	}
	return f
}

func statuses(p *Plan) map[string]string {
	m := map[string]string{}
	for _, e := range p.Entries {
		m[e.Kind+":"+e.Label] = e.Status
	}
	return m
}

// snapshot reads every folder and file under the roots.
func snapshot(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				m[p] = "<dir>"
				return nil
			}
			b, err := os.ReadFile(p)
			m[p] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestFirstInstallThenSame(t *testing.T) {
	f := newFixture(t)
	p := f.mustPlan()
	want := []string{"lifecycle:flow", "job:j1", "job:j2", "gate:g1.gate.ts", "gate:lib.ts", "gate:util.ts", "gate:g2.gate.ts", "skill:s1"}
	var got []string
	for _, e := range p.Entries {
		got = append(got, e.Kind+":"+e.Label)
		if e.Status != StatusNew {
			t.Errorf("%s is %s on a first install", e.Label, e.Status)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	if p.Count(KindGate) != 4 || p.Count(KindSkill) != 1 || p.Count(KindJob) != 2 || len(p.Jobs) != 2 {
		t.Errorf("counts: %+v", p)
	}
	if e := p.Find(KindGate, "g1.gate.ts"); e == nil || !e.Gate {
		t.Errorf("g1.gate.ts is not marked as a gate: %+v", e)
	}
	if e := p.Find(KindGate, "lib.ts"); e == nil || e.Gate {
		t.Errorf("lib.ts is marked as a gate: %+v", e)
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(f.jobs, "flow.lifecycle.yaml"), filepath.Join(f.jobs, "j1.yaml"), filepath.Join(f.jobs, "j2.yaml"),
		filepath.Join(f.cwd, "g1.gate.ts"), filepath.Join(f.cwd, "lib.ts"), filepath.Join(f.cwd, "util.ts"), filepath.Join(f.cwd, "g2.gate.ts"),
		filepath.Join(f.cwd, ".claude", "skills", "s1", "SKILL.md"), filepath.Join(f.cwd, ".claude", "skills", "s1", "guides", "a.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("missing %s: %v", path, err)
		}
	}

	// A second run: every entry is the same, and no file's modification time changes.
	past := time.Unix(1_600_000_000, 0)
	var files []string
	for _, e := range p.Entries {
		if !e.Dir {
			files = append(files, e.Dst)
			os.Chtimes(e.Dst, past, past)
		}
	}
	p2 := f.mustPlan()
	for _, e := range p2.Entries {
		if e.Status != StatusSame {
			t.Errorf("%s is %s on a second run", e.Label, e.Status)
		}
	}
	before := snapshot(t, f.jobs, f.cwd)
	if err := Apply(p2); err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if fi, err := os.Stat(path); err != nil || !fi.ModTime().Equal(past) {
			t.Errorf("%s changed its modification time: %v %v", path, fi, err)
		}
	}
	if !reflect.DeepEqual(before, snapshot(t, f.jobs, f.cwd)) {
		t.Error("a second install changed files")
	}
}

func TestChangedEntries(t *testing.T) {
	cases := []struct {
		name   string
		change func(f *fixture)
		key    string
	}{
		{"a job", func(f *fixture) { f.write("j1.yaml", jobBody("g1.gate.ts", "s1")+"description: new\n") }, "job:j1"},
		{"a gate", func(f *fixture) { f.write("g2.gate.ts", "import { x } from './lib.ts'\n// new\n") }, "gate:g2.gate.ts"},
		{"an import", func(f *fixture) { f.write("util.ts", "export const u = 2;\n") }, "gate:util.ts"},
		{"a file added to a skill", func(f *fixture) { f.write("skills/s1/guides/b.md", "guide b\n") }, "skill:s1"},
		{"a file removed from a skill", func(f *fixture) {
			if err := os.Remove(filepath.Join(f.src, "skills", "s1", "guides", "a.md")); err != nil {
				f.t.Fatal(err)
			}
		}, "skill:s1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := installedFixture(t)
			c.change(f)
			p := f.mustPlan()
			for k, s := range statuses(p) {
				want := StatusSame
				if k == c.key {
					want = StatusChanged
				}
				if s != want {
					t.Errorf("%s is %s, want %s", k, s, want)
				}
			}
			if err := Apply(p); err != nil {
				t.Fatal(err)
			}
			// The skill folder equals the source, with no stale file.
			a, err := tree(filepath.Join(f.src, "skills", "s1"))
			if err != nil {
				t.Fatal(err)
			}
			b, err := tree(filepath.Join(f.cwd, ".claude", "skills", "s1"))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("skill folder = %v, want %v", b, a)
			}
			// No old skill folder or temporary file stays.
			entries, _ := os.ReadDir(filepath.Join(f.cwd, ".claude", "skills"))
			if len(entries) != 1 {
				t.Errorf("skills folder holds %d entries", len(entries))
			}
			for _, e := range p.Entries {
				if e.Status == StatusChanged && !e.Dir {
					got, _ := os.ReadFile(e.Dst)
					want, _ := os.ReadFile(e.Src)
					if string(got) != string(want) {
						t.Errorf("%s was not written", e.Dst)
					}
				}
			}
			if again := f.mustPlan(); again.Count(KindJob) != 2 {
				t.Error("the plan after the install is wrong")
			} else {
				for k, s := range statuses(again) {
					if s != StatusSame {
						t.Errorf("after the install %s is %s", k, s)
					}
				}
			}
		})
	}
}

// failRenameTo makes renameFn fail when the new name is path. It restores renameFn at the end.
func failRenameTo(t *testing.T, path string) {
	t.Helper()
	old := renameFn
	t.Cleanup(func() { renameFn = old })
	renameFn = func(from, to string) error {
		if to == path {
			return errors.New("rename refused")
		}
		return os.Rename(from, to)
	}
}

func TestAllOrNoneOnAFailedRename(t *testing.T) {
	t.Run("upgrade", func(t *testing.T) {
		f := installedFixture(t)
		f.write("j1.yaml", jobBody("g1.gate.ts", "s1")+"description: new\n")
		f.write("g1.gate.ts", "// changed\n")
		f.write("skills/s1/guides/b.md", "guide b\n")
		p := f.mustPlan()
		before := snapshot(t, f.jobs, f.cwd)
		// The third rename is the skill: the job and the gate are renamed before it.
		failRenameTo(t, filepath.Join(f.cwd, ".claude", "skills", "s1"))
		err := Apply(p)
		if err == nil || !strings.Contains(err.Error(), "rename refused") {
			t.Fatalf("err = %v", err)
		}
		if after := snapshot(t, f.jobs, f.cwd); !reflect.DeepEqual(before, after) {
			t.Errorf("files changed after the failure\nbefore: %v\nafter:  %v", before, after)
		}
	})
	t.Run("first install", func(t *testing.T) {
		f := newFixture(t)
		p := f.mustPlan()
		before := snapshot(t, f.jobs, f.cwd)
		failRenameTo(t, filepath.Join(f.jobs, "j2.yaml"))
		if err := Apply(p); err == nil {
			t.Fatal("no error")
		}
		if after := snapshot(t, f.jobs, f.cwd); !reflect.DeepEqual(before, after) {
			t.Errorf("files changed after the failure\nbefore: %v\nafter:  %v", before, after)
		}
	})
}

func TestAWriteThatFailsChangesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	f := newFixture(t)
	p := f.mustPlan()
	if err := os.Chmod(filepath.Join(f.src, "j2.yaml"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(f.src, "j2.yaml"), 0o644) })
	before := snapshot(t, f.jobs, f.cwd)
	if err := Apply(p); err == nil {
		t.Fatal("no error")
	}
	if after := snapshot(t, f.jobs, f.cwd); !reflect.DeepEqual(before, after) {
		t.Errorf("files or temporary files stay\nbefore: %v\nafter:  %v", before, after)
	}
}

func TestImportCycleEnds(t *testing.T) {
	f := newFixture(t)
	f.write("util.ts", "import { x } from \"./lib.ts\";\nimport { y } from \"./sub/deep.ts\";\n")
	f.write("sub/deep.ts", "import { u } from \"../util.ts\";\n")
	p := f.mustPlan()
	for _, label := range []string{"lib.ts", "util.ts", "sub/deep.ts"} {
		if p.Find(KindGate, label) == nil {
			t.Errorf("no entry for %s", label)
		}
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.cwd, "sub", "deep.ts")); err != nil {
		t.Error(err)
	}
}

// refused checks that a source stops the plan, and that no file is written.
func refused(t *testing.T, f *fixture, want string) {
	t.Helper()
	before := snapshot(t, f.jobs, f.cwd)
	p, err := f.plan()
	if err == nil {
		err = Apply(p)
	}
	if err == nil {
		t.Fatal("the install went through")
	}
	if want != "" && !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to contain %q", err, want)
	}
	if after := snapshot(t, f.jobs, f.cwd); !reflect.DeepEqual(before, after) {
		t.Errorf("files were written: %v", after)
	}
}

// Attack inputs 3, 4, 5, and 9.
func TestSourceAttacks(t *testing.T) {
	t.Run("gate.file climbs out of the cwd", func(t *testing.T) {
		f := newFixture(t)
		f.write("j1.yaml", jobBody("../../.ssh/x.gate.ts", "s1"))
		refused(t, f, "")
	})
	t.Run("gate.file is absolute", func(t *testing.T) {
		f := newFixture(t)
		f.write("j1.yaml", jobBody("/etc/x.gate.ts", "s1"))
		refused(t, f, "")
	})
	t.Run("gate.file starts with a tilde", func(t *testing.T) {
		f := newFixture(t)
		f.write("j1.yaml", jobBody("~/x.gate.ts", "s1"))
		refused(t, f, "")
	})
	t.Run("a gate imports a file outside the source", func(t *testing.T) {
		f := newFixture(t)
		f.write("g1.gate.ts", "import { s } from \"../../secret.ts\";\n")
		refused(t, f, "outside the source folder")
	})
	t.Run("a gate imports a file that does not exist", func(t *testing.T) {
		f := newFixture(t)
		f.write("g1.gate.ts", "import { s } from \"./missing.ts\";\n")
		refused(t, f, "missing.ts")
	})
	t.Run("a skill name climbs out", func(t *testing.T) {
		f := newFixture(t)
		f.write("j1.yaml", jobBody("g1.gate.ts", "../evil"))
		refused(t, f, "")
	})
	t.Run("a skill folder holds a symlink", func(t *testing.T) {
		f := newFixture(t)
		if err := os.Symlink("/etc/passwd", filepath.Join(f.src, "skills", "s1", "passwd")); err != nil {
			t.Fatal(err)
		}
		refused(t, f, "not a regular file")
	})
	t.Run("a gate is a symlink", func(t *testing.T) {
		f := newFixture(t)
		if err := os.Remove(filepath.Join(f.src, "g2.gate.ts")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/passwd", filepath.Join(f.src, "g2.gate.ts")); err != nil {
			t.Fatal(err)
		}
		refused(t, f, "")
	})
	t.Run("a handover problem", func(t *testing.T) {
		f := newFixture(t)
		f.write("flow.lifecycle.yaml", "version: 1\nname: flow\ncwd: "+f.cwd+"\nstages:\n  - {job: j1, approve: merge}\n  - {job: j2, approve: merge, then: [j1]}\n")
		refused(t, f, "handover")
	})
	t.Run("a broken job", func(t *testing.T) {
		f := newFixture(t)
		f.write("j2.yaml", "version: 1\nbogus: [\n")
		refused(t, f, "")
	})
	t.Run("a job file that the lifecycle names is missing", func(t *testing.T) {
		f := newFixture(t)
		if err := os.Remove(filepath.Join(f.src, "j2.yaml")); err != nil {
			t.Fatal(err)
		}
		refused(t, f, "j2")
	})
}

func TestUnknownLifecycleInSource(t *testing.T) {
	f := newFixture(t)
	_, err := PlanFor(f.src, "dev", Dest{JobsDir: f.jobs})
	if err == nil || !strings.Contains(err.Error(), `no lifecycle "dev" in `) || !strings.HasSuffix(err.Error(), "Known: flow") {
		t.Errorf("err = %v", err)
	}
	_, err = PlanFor(t.TempDir(), "dev", Dest{JobsDir: f.jobs})
	if err == nil || !strings.HasSuffix(err.Error(), "Known: none") {
		t.Errorf("err = %v", err)
	}
}

// Attack input 6: a name that is not a plain file name never reaches a path.
func TestPlainName(t *testing.T) {
	for _, bad := range []string{"", "../jobs/triage", "a/b", `a\b`, "..", ".hidden", "a..b"} {
		if err := PlainName(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
		f := newFixture(t)
		if _, err := PlanFor(f.src, bad, Dest{JobsDir: f.jobs}); err == nil {
			t.Errorf("PlanFor accepted %q", bad)
		}
	}
	for _, good := range []string{"dev-cue", "flow", "a_b.c"} {
		if err := PlainName(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

// The files of cue install equal the files of contrib/dev-cue/install.sh for the lifecycle.
func TestParityWithInstallSh(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	repo, err := filepath.Abs(filepath.Join("..", "..", "contrib", "dev-cue"))
	if err != nil {
		t.Fatal(err)
	}
	homeA, cfgA := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(homeA, ".local", "share", "cue-dev", "cue", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(t.TempDir(), "cue")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", filepath.Join(repo, "install.sh"))
	cmd.Env = []string{"HOME=" + homeA, "CUE_CONFIG=" + cfgA, "CUE=" + stub, "PATH=" + os.Getenv("PATH")}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}

	homeB, cfgB := t.TempDir(), t.TempDir()
	t.Setenv("HOME", homeB)
	p, err := PlanFor(repo, "dev-cue", Dest{JobsDir: filepath.Join(cfgB, "jobs"), Home: homeB})
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) < 10 {
		t.Fatalf("only %d entries", len(p.Entries))
	}
	for _, e := range p.Entries {
		other := strings.Replace(strings.Replace(e.Dst, cfgB, cfgA, 1), homeB, homeA, 1)
		if e.Dir {
			a, err1 := tree(e.Dst)
			b, err2 := tree(other)
			if err1 != nil || err2 != nil || !reflect.DeepEqual(a, b) {
				t.Errorf("%s: folders differ (%v, %v)", e.Label, err1, err2)
			}
			continue
		}
		a, err1 := os.ReadFile(e.Dst)
		b, err2 := os.ReadFile(other)
		if err1 != nil || err2 != nil || string(a) != string(b) {
			t.Errorf("%s: files differ (%v, %v)", e.Label, err1, err2)
		}
	}
}
