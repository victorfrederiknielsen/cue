package lifecycleinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// planWithRecord plans the install of the fixture with a record folder next to the jobs folder.
func (f *fixture) planWithRecord() (*Plan, string) {
	f.t.Helper()
	installs := filepath.Join(filepath.Dir(f.jobs), "installs")
	p, err := PlanFor(f.src, "flow", Dest{JobsDir: f.jobs, Home: "/nohome", InstallsDir: installs})
	if err != nil {
		f.t.Fatal(err)
	}
	return p, installs
}

// The plan has one record, before the source file, with the absolute source folder. Apply writes
// it with the other files, and ReadRecord reads it.
func TestPlanAddsTheRecord(t *testing.T) {
	f := newFixture(t)
	p, installs := f.planWithRecord()
	if s := p.Entries[len(p.Entries)-1]; s.Kind != KindSource {
		t.Fatalf("last entry = %+v, want the source file", s)
	}
	last := p.Entries[len(p.Entries)-2]
	if last.Kind != KindRecord || last.Label != "flow" || last.Dst != filepath.Join(installs, "flow.yaml") || last.Status != StatusNew {
		t.Fatalf("last entry = %+v", last)
	}
	abs, _ := filepath.Abs(f.src)
	if want := "from: " + abs + "\n"; string(last.Data) != want {
		t.Errorf("record = %q, want %q", last.Data, want)
	}
	if p.Count(KindRecord) != 1 || p.Count(KindLifecycle) != 1 || p.Count(KindJob) != 2 {
		t.Errorf("counts: %+v", p)
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	from, err := ReadRecord(installs, "flow")
	if err != nil || from != abs {
		t.Errorf("ReadRecord = %q, %v; want %q", from, err, abs)
	}
}

// A plan with no InstallsDir has no record, as the plan of cue install did before.
func TestPlanWithoutAnInstallsDirHasNoRecord(t *testing.T) {
	f := newFixture(t)
	if p := f.mustPlan(); p.Count(KindRecord) != 0 {
		t.Errorf("record in %+v", p)
	}
}

// A second install of the same folder leaves the record as it is. A record with other bytes
// shows as changed.
func TestSecondInstallLeavesTheRecord(t *testing.T) {
	f := newFixture(t)
	p, installs := f.planWithRecord()
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(installs, "flow.yaml")
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(rec, old, old); err != nil {
		t.Fatal(err)
	}
	p, _ = f.planWithRecord()
	if st := statuses(p)["record:flow"]; st != StatusSame {
		t.Fatalf("record status = %s, want same", st)
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(rec); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the record was written again: %v, %v", fi, err)
	}
	if err := os.WriteFile(rec, []byte("from: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _ = f.planWithRecord()
	if st := statuses(p)["record:flow"]; st != StatusChanged {
		t.Errorf("record status = %s, want changed", st)
	}
}

// compare reads the Data of an entry when it has some, and Src otherwise.
func TestCompareReadsData(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "x.yaml")
	if err := os.WriteFile(dst, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		data []byte
		want string
	}{{[]byte("a\n"), StatusSame}, {[]byte("b\n"), StatusChanged}} {
		got, err := compare(Entry{Dst: dst, Data: c.data})
		if err != nil || got != c.want {
			t.Errorf("compare(%q) = %s, %v; want %s", c.data, got, err, c.want)
		}
	}
	if got, err := compare(Entry{Dst: dst + ".new", Data: []byte("a\n")}); err != nil || got != StatusNew {
		t.Errorf("compare of a missing file = %s, %v", got, err)
	}
}

// ReadRecord refuses each record that is not safe.
func TestReadRecordRefusals(t *testing.T) {
	root := t.TempDir()
	installs := filepath.Join(root, "installs")
	if err := os.MkdirAll(installs, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(installs, name+".yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good", "from: "+dir+"\n")
	if from, err := ReadRecord(installs, "good"); err != nil || from != dir {
		t.Fatalf("a good record: %q, %v", from, err)
	}
	if _, err := ReadRecord(installs, "missing"); !errors.Is(err, ErrNoRecord) {
		t.Errorf("a missing record: %v, want ErrNoRecord", err)
	}
	write("relative", "from: src\n")
	write("dots", "from: "+dir+"/../src\n")
	write("unclean", "from: "+dir+"/\n")
	write("empty", "from: \"\"\n")
	write("nofrom", "other: x\n")
	write("extra", "from: "+dir+"\nextra: x\n")
	write("notdir", "from: "+file+"\n")
	write("gone", "from: "+filepath.Join(root, "gone")+"\n")
	write("broken", "from: [x\n")
	for _, name := range []string{"relative", "dots", "unclean", "empty", "nofrom", "extra", "notdir", "gone", "broken"} {
		if from, err := ReadRecord(installs, name); err == nil || errors.Is(err, ErrNoRecord) {
			t.Errorf("record %s: %q, %v; want a refusal", name, from, err)
		}
	}
	// A record that is a symlink.
	if err := os.Symlink(filepath.Join(installs, "good.yaml"), filepath.Join(installs, "link.yaml")); err == nil {
		if _, err := ReadRecord(installs, "link"); err == nil || errors.Is(err, ErrNoRecord) {
			t.Errorf("a symlinked record: %v", err)
		}
	}
	// A name that is not a plain name never leaves the folder.
	for _, name := range []string{"../good", "a/b", "", ".hidden"} {
		if _, err := ReadRecord(installs, name); err == nil || errors.Is(err, ErrNoRecord) {
			t.Errorf("ReadRecord(%q) = %v, want a refusal", name, err)
		}
	}
}

// Apply undoes the record when a later entry fails, and removes the folder that it made.
func TestApplyUndoesTheRecordWhenALaterEntryFails(t *testing.T) {
	root := t.TempDir()
	installs := filepath.Join(root, "installs")
	jobs := filepath.Join(root, "jobs")
	if err := os.MkdirAll(jobs, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := Entry{Kind: KindRecord, Label: "flow", Dst: filepath.Join(installs, "flow.yaml"), Data: []byte("from: /x\n"), Status: StatusNew}
	j := Entry{Kind: KindJob, Label: "j1", Dst: filepath.Join(jobs, "j1.yaml"), Data: []byte("x\n"), Status: StatusNew}
	failRenameTo(t, j.Dst)
	err := Apply(&Plan{Entries: []Entry{rec, j}})
	if err == nil || !strings.Contains(err.Error(), "rename refused") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(installs); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installs folder stays: %v", err)
	}
	if entries, _ := os.ReadDir(jobs); len(entries) != 0 {
		t.Errorf("the jobs folder has %d entries", len(entries))
	}
}
