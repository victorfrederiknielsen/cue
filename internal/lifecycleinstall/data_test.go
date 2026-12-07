package lifecycleinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dataPlan(entries ...Entry) *Plan { return &Plan{Entries: entries} }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An entry with Data writes those bytes and does not read Src.
func TestApplyWritesData(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "sub", "a.yaml")
	err := Apply(dataPlan(Entry{Kind: KindJob, Label: "a", Src: filepath.Join(dir, "missing"), Dst: dst, Data: []byte("x: 1\n"), Status: StatusNew}))
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dst); got != "x: 1\n" {
		t.Errorf("file = %q", got)
	}
	fi, _ := os.Stat(dst)
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

// Empty data is data: the file is empty, and Src is not read.
func TestApplyWritesEmptyData(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.yaml")
	if err := Apply(dataPlan(Entry{Kind: KindJob, Dst: dst, Data: []byte{}, Status: StatusNew})); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dst); got != "" {
		t.Errorf("file = %q", got)
	}
}

// A changed file keeps its mode.
func TestApplyDataKeepsTheMode(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(dst, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Apply(dataPlan(Entry{Kind: KindJob, Dst: dst, Data: []byte("new\n"), Status: StatusChanged})); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dst); got != "new\n" {
		t.Errorf("file = %q", got)
	}
	if fi, _ := os.Stat(dst); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

// An entry that is the same stays as it is, with its modification time.
func TestApplyDataLeavesTheSameEntryAlone(t *testing.T) {
	dir := t.TempDir()
	same, other := filepath.Join(dir, "same.yaml"), filepath.Join(dir, "other.yaml")
	if err := os.WriteFile(same, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := time.Unix(1_600_000_000, 0)
	os.Chtimes(same, mt, mt)
	err := Apply(dataPlan(
		Entry{Kind: KindJob, Dst: same, Data: []byte("same\n"), Status: StatusSame},
		Entry{Kind: KindJob, Dst: other, Data: []byte("other\n"), Status: StatusNew},
	))
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(same)
	if !fi.ModTime().Equal(mt) {
		t.Errorf("the same entry was rewritten: %v", fi.ModTime())
	}
	if readFile(t, other) != "other\n" {
		t.Error("the other entry is not written")
	}
}

// A failure undoes every entry, the ones with Data too.
func TestApplyDataUndoesAllOnAFailure(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(a, []byte("a old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	failRenameTo(t, b)
	err := Apply(dataPlan(
		Entry{Kind: KindJob, Dst: a, Data: []byte("a new\n"), Status: StatusChanged},
		Entry{Kind: KindJob, Dst: b, Data: []byte("b new\n"), Status: StatusNew},
	))
	if err == nil || !strings.Contains(err.Error(), "rename refused") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, a); got != "a old\n" {
		t.Errorf("a = %q after the failure", got)
	}
	if _, err := os.Stat(b); err == nil {
		t.Error("b exists after the failure")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".cue-install-") {
			t.Errorf("a temporary file stays: %s", e.Name())
		}
	}
}

// OldHash: a file that changed after the caller read it makes Apply refuse.
func TestApplyRefusesAFileThatChanged(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(dst, []byte("read by the caller\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := HashHex([]byte("read by the caller\n"))
	old := beforeRenameFn
	t.Cleanup(func() { beforeRenameFn = old })
	beforeRenameFn = func(p string) { os.WriteFile(p, []byte("swapped\n"), 0o644) }
	err := Apply(dataPlan(Entry{Kind: KindJob, Dst: dst, Data: []byte("new\n"), Status: StatusChanged, OldHash: hash}))
	if err == nil || !strings.Contains(err.Error(), "changed on disk") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, dst); got != "swapped\n" {
		t.Errorf("file = %q", got)
	}
}

func TestApplyAcceptsAFileThatDidNotChange(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(dst, []byte("read\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Apply(dataPlan(Entry{Kind: KindJob, Dst: dst, Data: []byte("new\n"), Status: StatusChanged, OldHash: HashHex([]byte("read\n"))}))
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dst); got != "new\n" {
		t.Errorf("file = %q", got)
	}
}

// An entry with no Data still copies Src.
func TestApplyWithoutDataCopiesSrc(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src.yaml"), filepath.Join(dir, "dst.yaml")
	if err := os.WriteFile(src, []byte("from src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Apply(dataPlan(Entry{Kind: KindJob, Src: src, Dst: dst, Status: StatusNew})); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dst); got != "from src\n" {
		t.Errorf("file = %q", got)
	}
}
