package lifecycleinstall

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
)

const testCommit = "4f2a9c1e0b7d5a6c8e9f00112233445566778899"

// writeKitSum writes the kit hash list that cue install writes into a gate folder.
func writeKitSum(t *testing.T, dir string) {
	t.Helper()
	sums := map[string]string{}
	for name, b := range kit.Files() {
		sums[name] = kit.Sum(b)
	}
	b, _ := json.Marshal(sums)
	if err := os.MkdirAll(filepath.Join(dir, ".cue"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".cue", "kit.sum"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) installsDir() string { return filepath.Join(filepath.Dir(f.jobs), "installs") }

func (f *fixture) dest() Dest {
	return Dest{JobsDir: f.jobs, Home: "/nohome", InstallsDir: f.installsDir(), Commit: testCommit}
}

// installWithSource installs the fixture with a record, a source file, and the kit sums.
func (f *fixture) installWithSource() {
	f.t.Helper()
	p, err := PlanFor(f.src, "flow", f.dest())
	if err != nil {
		f.t.Fatal(err)
	}
	if err := Apply(p); err != nil {
		f.t.Fatal(err)
	}
	writeKitSum(f.t, f.cwd)
}

func (f *fixture) drift() Report { return Drift(f.installsDir(), "flow", f.dest()) }

// An install writes the source file with the commit and one hash for each file.
func TestInstallWritesTheSourceFile(t *testing.T) {
	f := newFixture(t)
	nowFn = func() time.Time { return time.Date(2026, 11, 10, 9, 12, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFn = time.Now })
	f.installWithSource()
	s, err := ReadSource(f.installsDir(), "flow")
	if err != nil {
		t.Fatal(err)
	}
	if s.Commit != testCommit || s.Modified || s.Installed != "2026-11-10T09:12:00Z" {
		t.Errorf("source = %+v", s)
	}
	p := f.mustPlan()
	if len(s.Files) != len(p.Entries) {
		t.Fatalf("%d files, want %d (the plan has no record and no source)", len(s.Files), len(p.Entries))
	}
	byDst := map[string]string{}
	for _, sf := range s.Files {
		if len(sf.SHA256) != 64 {
			t.Errorf("hash of %s = %q", sf.Dst, sf.SHA256)
		}
		byDst[sf.Dst] = sf.SHA256
	}
	job1 := filepath.Join(f.jobs, "j1.yaml")
	if want := hashHex([]byte(readFile(t, job1))); byDst[job1] != want {
		t.Errorf("hash of j1.yaml = %s, want %s", byDst[job1], want)
	}
	skill := filepath.Join(f.cwd, ".claude", "skills", "s1")
	if byDst[skill] == "" {
		t.Errorf("the skill folder has no line: %v", byDst)
	}
	// A skill folder has one line; its files have none.
	for dst := range byDst {
		if strings.HasPrefix(dst, skill+string(filepath.Separator)) {
			t.Errorf("a file of the skill has a line: %s", dst)
		}
	}
}

// A second install of the same folder at the same commit leaves the source file alone.
func TestSecondInstallLeavesTheSourceFile(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	nowFn = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFn = time.Now })
	p, err := PlanFor(f.src, "flow", f.dest())
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(p)["source:flow"]; st != StatusSame {
		t.Errorf("source status = %s, want same", st)
	}
	d := f.dest()
	d.Commit = "ffff"
	p, _ = PlanFor(f.src, "flow", d)
	if st := statuses(p)["source:flow"]; st != StatusChanged {
		t.Errorf("source status at another commit = %s, want changed", st)
	}
}

// A skill folder hash covers the contents.
func TestSkillHashFollowsTheContents(t *testing.T) {
	f := newFixture(t)
	skill := filepath.Join(f.cwd, ".claude", "skills", "s1")
	hash := func() string {
		s, err := sourceBytesFor(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, sf := range s.Files {
			if sf.Dst == skill {
				return sf.SHA256
			}
		}
		t.Fatal("no skill line")
		return ""
	}
	before := hash()
	f.write("skills/s1/guides/a.md", "guide b\n")
	if after := hash(); after == before {
		t.Error("the skill hash did not change with a file")
	}
}

// sourceBytesFor plans the fixture with an installs folder and decodes the source entry.
func sourceBytesFor(f *fixture) (Source, error) {
	p, err := PlanFor(f.src, "flow", f.dest())
	if err != nil {
		return Source{}, err
	}
	var s Source
	err = yaml.Unmarshal(p.Find(KindSource, "flow").Data, &s)
	return s, err
}

// An install with no source file: state same, commit "", and the text says so.
func TestDriftWithoutASourceFile(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	if err := os.Remove(SourceFile(f.installsDir(), "flow")); err != nil {
		t.Fatal(err)
	}
	r := f.drift()
	if r.State != StateSame || r.Commit != "" || r.Err != "" {
		t.Fatalf("report = %+v", r)
	}
	if got := strings.Join(r.Lines(), "\n"); !strings.Contains(got, "source commit unknown") || !strings.Contains(got, "drift: none") {
		t.Errorf("lines = %q", got)
	}
}

// A clean install shows the commit and no drift.
func TestDriftSame(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	r := f.drift()
	if r.State != StateSame || r.Commit != testCommit || len(r.Changed)+len(r.Removed)+len(r.Kit) != 0 {
		t.Fatalf("report = %+v", r)
	}
	lines := r.Lines()
	if !strings.HasPrefix(lines[0], "installed from 4f2a9c1e0b7d (") || lines[1] != "drift: none" || len(lines) != 2 {
		t.Errorf("lines = %q", lines)
	}
}

// The record entry and the source entry never appear in Changed, whatever the commit.
func TestDriftIgnoresRecordAndSource(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	d := f.dest()
	d.Commit = "another"
	r := Drift(f.installsDir(), "flow", d)
	if r.State != StateSame || len(r.Changed) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

// An edit of a source gate gives one changed entry, and the report keeps the recorded commit.
func TestDriftAfterAnEditOfTheSource(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	f.write("g2.gate.ts", "import { x } from './lib.ts'\n// edited\n")
	r := f.drift()
	if r.State != StateDrift || r.Commit != testCommit || len(r.Changed) != 1 || r.Changed[0].Kind != KindGate || r.Changed[0].Label != "g2.gate.ts" {
		t.Fatalf("report = %+v", r)
	}
	lines := r.Lines()
	if lines[1] != "drift: 1 file differs from the source folder: gate:g2.gate.ts" {
		t.Errorf("lines = %q", lines)
	}
}

// A file that the source folder no longer imports is in Removed.
func TestDriftRemoved(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	f.write("lib.ts", "export const l = 1;\n")
	r := f.drift()
	want := filepath.Join(f.cwd, "util.ts")
	if len(r.Removed) != 1 || r.Removed[0] != want {
		t.Fatalf("removed = %v, want [%s]", r.Removed, want)
	}
	if r.State != StateDrift {
		t.Errorf("state = %s", r.State)
	}
}

// With the source folder gone, the state is source-missing, and it is not drift.
func TestDriftSourceMissing(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	if err := os.RemoveAll(f.src); err != nil {
		t.Fatal(err)
	}
	r := f.drift()
	if r.State != StateSourceMissing || len(r.Changed) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if got := strings.Join(r.Lines(), "\n"); strings.Contains(got, "differ") {
		t.Errorf("lines = %q", got)
	}
}

// A lifecycle with no record has the state no-record.
func TestDriftNoRecord(t *testing.T) {
	f := newFixture(t)
	if r := f.drift(); r.State != StateNoRecord {
		t.Errorf("state = %s", r.State)
	}
}

// A gate folder whose kit.sum differs from the embedded kit is in Kit.
func TestDriftKit(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	if err := os.WriteFile(filepath.Join(f.cwd, ".cue", "kit.sum"), []byte(`{"gate.ts":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := f.drift()
	if r.State != StateDrift || len(r.Kit) != 1 || r.Kit[0] != f.cwd {
		t.Fatalf("report = %+v", r)
	}
	lines := r.Lines()
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "kit: differs from cue ") || !strings.HasSuffix(last, "in 1 gate folder") {
		t.Errorf("lines = %q", lines)
	}
}

// Drift writes nothing.
func TestDriftWritesNothing(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	f.write("g2.gate.ts", "import { x } from './lib.ts'\n// edited\n")
	before := snapshotTree(t, filepath.Dir(f.jobs))
	f.drift()
	if after := snapshotTree(t, filepath.Dir(f.jobs)); after != before {
		t.Errorf("Drift changed files:\n%s\n---\n%s", before, after)
	}
}

func snapshotTree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			fi, _ := d.Info()
			b.WriteString(p + " " + fi.ModTime().String() + "\n")
		}
		return nil
	})
	return b.String()
}

// ReadSource refuses a symlink and a name that is not plain, and reads a file with a field that
// it does not know.
func TestReadSource(t *testing.T) {
	root := t.TempDir()
	installs := filepath.Join(root, "installs")
	if err := os.MkdirAll(filepath.Join(installs, "source"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSource(installs, "none"); !errors.Is(err, ErrNoSource) {
		t.Errorf("a missing file: %v", err)
	}
	good := SourceFile(installs, "good")
	if err := os.WriteFile(good, []byte("commit: abc\nlater: field\nfiles: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := ReadSource(installs, "good"); err != nil || s.Commit != "abc" {
		t.Errorf("a later field: %+v, %v", s, err)
	}
	if err := os.Symlink(good, SourceFile(installs, "link")); err != nil {
		t.Skip("no symlinks")
	}
	if _, err := ReadSource(installs, "link"); err == nil || errors.Is(err, ErrNoSource) {
		t.Errorf("a symlinked source file: %v", err)
	}
	if err := os.WriteFile(SourceFile(installs, "bad"), []byte("files: [x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSource(installs, "bad"); err == nil || errors.Is(err, ErrNoSource) {
		t.Errorf("a broken file: %v", err)
	}
	for _, name := range []string{"../good", "a/b", "", ".hidden"} {
		if _, err := ReadSource(installs, name); err == nil || errors.Is(err, ErrNoSource) {
			t.Errorf("ReadSource(%q) = %v, want a refusal", name, err)
		}
	}
}

// The record that this change writes is the record that an older binary reads: one field, from.
func TestRecordIsUnchanged(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	abs, _ := filepath.Abs(f.src)
	if got := readFile(t, RecordFile(f.installsDir(), "flow")); got != "from: "+abs+"\n" {
		t.Errorf("record = %q", got)
	}
	if from, err := ReadRecord(f.installsDir(), "flow"); err != nil || from != abs {
		t.Errorf("ReadRecord = %q, %v", from, err)
	}
}
