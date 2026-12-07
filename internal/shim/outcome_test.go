package shim

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

func summaryReq(text string) protocol.Request {
	return protocol.Request{Op: "report", Verb: "summary", Text: text}
}

// summaryEntries reads the summary entries of the shim's journal.
func summaryEntries(t *testing.T, s *shim) []protocol.Entry {
	t.Helper()
	es, err := protocol.ReadJournal(s.dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []protocol.Entry
	for _, e := range es {
		if e.Type == protocol.EReport && e.Verb == "summary" {
			out = append(out, e)
		}
	}
	return out
}

func TestSummaryRefusesABadOutcomeAndWritesNothing(t *testing.T) {
	s := progressShim(t)
	for _, c := range []struct{ text, want string }{
		{"", "the outcome line is empty"},
		{" \nresult: u", "the outcome line is empty"},
		{strings.Repeat("x", 121), "the outcome line has 121 characters; at most 120"},
		{"ok\nresult: " + strings.Repeat("x", 301), "the result field has 301 characters; at most 300"},
		{"ok\nnot done: " + strings.Repeat("x", 301), "the not done field has 301 characters; at most 300"},
		{"ok\nwaits: " + strings.Repeat("x", 301), "the waits field has 301 characters; at most 300"},
	} {
		r := s.handleReport(summaryReq(c.text), 0)
		if r.OK || !strings.Contains(r.Error, c.want) {
			t.Errorf("%.30q: response = %+v, want error %q", c.text, r, c.want)
		}
	}
	if es := summaryEntries(t, s); len(es) != 0 {
		t.Fatalf("entries = %+v", es)
	}
}

func TestSummaryWritesAValidOutcome(t *testing.T) {
	s := progressShim(t)
	text := strings.Repeat("é", 120) + "\nresult: " + strings.Repeat("y", 300) + "\nwaits: refuse it?"
	if r := s.handleReport(summaryReq(text), 0); !r.OK {
		t.Fatalf("response = %+v", r)
	}
	es := summaryEntries(t, s)
	if len(es) != 1 || es[0].Text != text {
		t.Fatalf("entries = %+v", es)
	}
}

func TestSummaryWritesOnlyTheFieldsThatAreGiven(t *testing.T) {
	s := progressShim(t)
	if r := s.handleReport(summaryReq("Reviewed PR 9\n\n"), 0); !r.OK {
		t.Fatalf("response = %+v", r)
	}
	if es := summaryEntries(t, s); len(es) != 1 || es[0].Text != "Reviewed PR 9" {
		t.Fatalf("entries = %+v", es)
	}
}
