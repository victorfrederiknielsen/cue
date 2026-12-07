package store

import "testing"

func TestOutcomeRoundTrip(t *testing.T) {
	o := Outcome{Line: "Wrote the spec for CUE-25", Result: "https://example.com/pull/9", NotDone: "no screenshots", Waits: "refuse an empty outcome?"}
	want := "Wrote the spec for CUE-25\nresult: https://example.com/pull/9\nnot done: no screenshots\nwaits: refuse an empty outcome?"
	if got := o.String(); got != want {
		t.Fatalf("String = %q, want %q", got, want)
	}
	if got := ParseOutcome(want); got != o {
		t.Fatalf("ParseOutcome = %+v, want %+v", got, o)
	}
}

func TestOutcomeStringWritesOnlyTheFieldsThatAreSet(t *testing.T) {
	if got := (Outcome{Line: "Done", Waits: "a?"}).String(); got != "Done\nwaits: a?" {
		t.Fatalf("String = %q", got)
	}
	if got := (Outcome{Line: "Done"}).String(); got != "Done" {
		t.Fatalf("String = %q", got)
	}
}

func TestOutcomeOldTextIsOneLine(t *testing.T) {
	old := "6 checks, 0 cards filed\n\nSecond line\nthird line"
	o := ParseOutcome(old)
	if o.Line != "6 checks, 0 cards filed Second line third line" || o.Result != "" || o.NotDone != "" || o.Waits != "" {
		t.Fatalf("ParseOutcome = %+v", o)
	}
}

func TestOutcomeUnknownLabelStaysInTheFirstLine(t *testing.T) {
	o := ParseOutcome("Did it\nnote: see below\nresult: u")
	if o.Line != "Did it note: see below" || o.Result != "u" {
		t.Fatalf("ParseOutcome = %+v", o)
	}
}

func TestOutcomeEmpty(t *testing.T) {
	if o := ParseOutcome(""); o != (Outcome{}) {
		t.Fatalf("ParseOutcome(\"\") = %+v", o)
	}
	if OutcomeLine("") != "" {
		t.Fatal("OutcomeLine of an empty text is not empty")
	}
}

func TestOutcomeLine(t *testing.T) {
	if got := OutcomeLine("Reviewed PR 9\nresult: u\nwaits: x"); got != "Reviewed PR 9" {
		t.Fatalf("OutcomeLine = %q", got)
	}
	if got := OutcomeLine("one plain line"); got != "one plain line" {
		t.Fatalf("OutcomeLine = %q", got)
	}
}
