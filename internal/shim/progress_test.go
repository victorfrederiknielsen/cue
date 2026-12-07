package shim

import (
	"io"
	"log"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

func progressShim(t *testing.T) *shim {
	t.Helper()
	s := &shim{dir: t.TempDir(), log: log.New(io.Discard, "", 0), items: map[string]string{"i1": "i1", "CUE-6": "i1"},
		spec: protocol.Spec{RunID: "r1"}}
	if err := s.openJournal(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.journal.Close() })
	return s
}

func progressReq(item, text string, step bool) protocol.Request {
	return protocol.Request{Op: "report", Verb: "progress", Item: item, Text: text, Step: step}
}

// progressEntries reads the progress entries of the shim's journal.
func progressEntries(t *testing.T, s *shim) []protocol.Entry {
	t.Helper()
	es, err := protocol.ReadJournal(s.dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []protocol.Entry
	for _, e := range es {
		if e.Type == protocol.EReport && e.Verb == "progress" {
			out = append(out, e)
		}
	}
	return out
}

func TestProgressRefusesAnItemNotInTheRun(t *testing.T) {
	s := progressShim(t)
	r := s.handleReport(progressReq("i9", "x", false), 0)
	if r.OK || !strings.Contains(r.Error, "not in this run") {
		t.Fatalf("response = %+v", r)
	}
	if es := progressEntries(t, s); len(es) != 0 {
		t.Fatalf("entries = %+v", es)
	}
}

func TestProgressWritesOneCleanLine(t *testing.T) {
	s := progressShim(t)
	for _, in := range []string{"Round 1\nof 2\tdone", "\x1b[31mred", "step"} {
		if r := s.handleReport(progressReq("item:i1", in, in == "step"), 0); !r.OK {
			t.Fatalf("%q: %+v", in, r)
		}
	}
	es := progressEntries(t, s)
	if len(es) != 3 {
		t.Fatalf("entries = %+v", es)
	}
	if es[0].Text != "Round 1 of 2 done" || es[0].Item != "i1" || es[0].Step {
		t.Fatalf("newline entry = %+v", es[0])
	}
	if strings.ContainsRune(es[1].Text, 0x1b) || es[1].Text != "[31mred" {
		t.Fatalf("ESC entry = %q", es[1].Text)
	}
	if !es[2].Step {
		t.Fatal("the step entry has no Step")
	}
}

func TestProgressCutsAt200Characters(t *testing.T) {
	s := progressShim(t)
	s.handleReport(progressReq("i1", strings.Repeat("x", 10*1024), false), 0)
	// A 3-byte rune at the cut: 199 ASCII characters, then "€€".
	s.handleReport(progressReq("i1", strings.Repeat("a", 199)+"€€", false), 0)
	es := progressEntries(t, s)
	if n := utf8.RuneCountInString(es[0].Text); n != 201 || !strings.HasSuffix(es[0].Text, "…") {
		t.Fatalf("10 KB text = %d characters, %q at the end", n, es[0].Text[len(es[0].Text)-6:])
	}
	want := strings.Repeat("a", 199) + "€…"
	if es[1].Text != want || !utf8.ValidString(es[1].Text) {
		t.Fatalf("rune cut = %q", es[1].Text)
	}
	if head("short", 200) != "short" {
		t.Fatal("head changed a short text")
	}
}

func TestProgressStoresAtMost500Entries(t *testing.T) {
	s := progressShim(t)
	for i := 0; i < protocol.MaxProgress+1; i++ {
		if r := s.handleReport(progressReq("i1", "x", false), 0); !r.OK {
			t.Fatalf("report %d: %+v", i+1, r)
		}
	}
	es := progressEntries(t, s)
	if len(es) != protocol.MaxProgress {
		t.Fatalf("%d entries", len(es))
	}
	if es[len(es)-1].Text != "" || es[len(es)-2].Text != "x" {
		t.Fatal("the 500th entry does not have an empty text")
	}
	// A shim that restarts counts the entries that the journal holds.
	s.journal.Close()
	s2 := &shim{dir: s.dir, log: s.log, items: s.items, spec: s.spec}
	if err := s2.openJournal(); err != nil {
		t.Fatal(err)
	}
	defer s2.journal.Close()
	s2.handleReport(progressReq("i1", "x", false), 0)
	if es := progressEntries(t, s2); len(es) != protocol.MaxProgress {
		t.Fatalf("after a restart: %d entries", len(es))
	}
}
