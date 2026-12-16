package protocol

import (
	"os"
	"testing"
)

func readSeqs(t *testing.T, journal string, after int64) []int64 {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(JournalFile(dir), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	es, err := ReadJournal(dir, after)
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, e := range es {
		seqs = append(seqs, e.Seq)
	}
	return seqs
}

// A line that does not parse is skipped when no sequence number is missing after it, and
// stops the read when one is: then the line was a torn entry.
func TestReadJournalSkipsOnlyALineThatHeldNoEntry(t *testing.T) {
	cases := []struct {
		name    string
		journal string
		after   int64
		want    []int64
	}{
		{"clean", `{"seq":1}` + "\n" + `{"seq":2}` + "\n", 0, []int64{1, 2}},
		{"garbage between entries", `{"seq":1}` + "\nnot json\n" + `{"seq":2}` + "\n" + `{"seq":3,"type":"exit"}` + "\n", 0, []int64{1, 2, 3}},
		{"garbage first", "not json\n" + `{"seq":1}` + "\n", 0, []int64{1}},
		{"torn entry in the middle", `{"seq":1}` + "\n" + `{"seq":2,"ty` + "\n" + `{"seq":3}` + "\n", 0, []int64{1}},
		{"torn last line", `{"seq":1}` + "\n" + `{"seq":2,"ty`, 0, []int64{1}},
		{"garbage before the applied entries", `{"seq":1}` + "\nnot json\n" + `{"seq":2}` + "\n" + `{"seq":3}` + "\n", 2, []int64{3}},
	}
	for _, c := range cases {
		got := readSeqs(t, c.journal, c.after)
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}
