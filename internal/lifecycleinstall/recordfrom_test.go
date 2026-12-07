package lifecycleinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyFolder copies the regular files of src into dst.
func copyFolder(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// PlanFor with RecordFrom writes that folder into the record. Without it, the record names the
// source folder as before.
func TestPlanForRecordFrom(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	d := f.dest()
	d.RecordFrom = other
	p, err := PlanFor(f.src, "flow", d)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.Find(KindRecord, "flow").Data); got != "from: "+other+"\n" {
		t.Errorf("record = %q", got)
	}
	if s := p.Find(KindSource, "flow"); s == nil || !strings.Contains(string(s.Data), testCommit) {
		t.Errorf("the source file has no commit: %v", s)
	}
	p, err = PlanFor(f.src, "flow", f.dest())
	if err != nil {
		t.Fatal(err)
	}
	if got := string(p.Find(KindRecord, "flow").Data); got != "from: "+f.src+"\n" {
		t.Errorf("record without RecordFrom = %q", got)
	}
}

// PlanFor refuses a RecordFrom that is relative, holds .., is not clean, or is not a folder.
func TestPlanForRecordFromIsChecked(t *testing.T) {
	f := newFixture(t)
	good := t.TempDir()
	file := filepath.Join(good, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"rel/dir", good + "/../x", good + "/./", filepath.Join(good, "missing"), file} {
		d := f.dest()
		d.RecordFrom = bad
		if _, err := PlanFor(f.src, "flow", d); err == nil {
			t.Errorf("RecordFrom %q is accepted", bad)
		}
	}
}

// After an install with RecordFrom, Drift reads the record folder and not the build folder: it
// still reports the install as the same when the build folder is gone.
func TestDriftReadsTheRecordFolder(t *testing.T) {
	f := newFixture(t)
	rec := t.TempDir()
	copyFolder(t, f.src, rec)
	d := f.dest()
	d.RecordFrom = rec
	p, err := PlanFor(f.src, "flow", d)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
	writeKitSum(t, f.cwd)
	if err := os.RemoveAll(f.src); err != nil {
		t.Fatal(err)
	}
	if r := f.drift(); r.State != StateSame {
		t.Errorf("state = %s (%s)", r.State, r.Err)
	}
	// An edit in the record folder is drift, so the drift check reads that folder.
	if err := os.WriteFile(filepath.Join(rec, "skills", "s1", "SKILL.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := f.drift(); r.State == StateSame {
		t.Error("an edit in the record folder is not drift")
	}
}
