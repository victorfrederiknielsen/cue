package cli

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// esc is gate text that tries to draw on the terminal: a colour, a window title, a bell, a
// carriage return, and a line break.
const esc = "x\x1b[31mRED\x1b]0;pwned\x07\rback\nline"

// hasControl reports a control character other than the line breaks between output lines.
func hasControl(t *testing.T, out string) {
	t.Helper()
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.ContainsAny(l, "\x1b\x07\r\x08") {
			t.Errorf("a line holds a control character: %q", l)
		}
		if strings.Contains(l, "line") && !strings.Contains(l, "back line") {
			t.Errorf("a gate text broke a line: %q", l)
		}
	}
}

func TestCheckPrintsGateTextWithoutControlCharacters(t *testing.T) {
	res := daemon.CheckResult{Output: gate.Output{Items: []store.GateItem{{ID: "id" + esc, Title: "title" + esc}}, Gone: []string{"g" + esc}}}
	got := captureStdout(t, func() { printCheck(&out{}, "j", res) })
	hasControl(t, got)
	if !strings.Contains(got, "titlex[31mRED]0;pwned back line") {
		t.Fatalf("output:\n%s", got)
	}
	got = captureStdout(t, func() { printCheck(&out{}, "j", daemon.CheckResult{Error: "model gate: " + esc}) })
	hasControl(t, got)
}

func TestShowItemPrintsGateTextWithoutControlCharacters(t *testing.T) {
	f := &fakeDaemon{items: map[string]store.Item{
		"i1": {ID: "i1", Job: "build", Status: store.Waiting, SourceID: "s" + esc, Title: "t" + esc, Key: "k" + esc,
			Question: "q" + esc, Answer: "a" + esc, Error: "e" + esc, PRLink: "https://x/" + esc,
			Progress: &store.Progress{Text: "p" + esc, At: 1}, Data: []byte(`{"t":"\u001b[31m"}`)},
	}}
	c, _ := startFakeDaemon(t, f)
	var err error
	got := captureStdout(t, func() { err = cmdShow(c, &out{}, []string{"item:i1"}) })
	if err != nil {
		t.Fatal(err)
	}
	hasControl(t, got)
	for _, want := range []string{"source    sx[31mRED", "question  qx[31m", "error     ex[31m", "progress  px[31m"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestShowRunPrintsGateTextWithoutControlCharacters(t *testing.T) {
	d := runDetail{Run: store.Run{ID: "r1", Job: "j", Reason: "r" + esc},
		Items: []store.Item{{ID: "i1", SourceID: "s" + esc, Question: "q" + esc}, {ID: "i2", SourceID: "s", Error: "e" + esc}}}
	got := captureStdout(t, func() { printRun(d) })
	hasControl(t, got)
}

// short removes control characters and cuts on a rune boundary.
func TestShortCleansAndCutsOnARune(t *testing.T) {
	if got := short("a"+esc, 100); strings.ContainsAny(got, "\x1b\x07\r\n") {
		t.Fatalf("%q", got)
	}
	got := short(strings.Repeat("é", 40), 9)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 9 || !strings.HasSuffix(got, "…") {
		t.Fatalf("%q", got)
	}
}
