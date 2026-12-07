package store

import "strings"

// Outcome is the end state of one run, as `cue report summary` stores it in runs.summary.
// Line says what the run did. The other fields are optional: the result link, what the
// run could not do, and the decisions that wait for a person.
type Outcome struct{ Line, Result, NotDone, Waits string }

// The labels of the optional fields, each followed by a colon and one space in the text.
const (
	outcomeResult  = "result: "
	outcomeNotDone = "not done: "
	outcomeWaits   = "waits: "
)

// ParseOutcome reads the text of runs.summary. It never fails. A line after the first with
// a known label sets that field. Any other line joins the first line with a space, so an
// old summary of several lines is one line.
func ParseOutcome(s string) Outcome {
	var o Outcome
	for i, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if i == 0 {
			o.Line = l
			continue
		}
		switch {
		case strings.HasPrefix(l, outcomeResult):
			o.Result = strings.TrimSpace(l[len(outcomeResult):])
		case strings.HasPrefix(l, outcomeNotDone):
			o.NotDone = strings.TrimSpace(l[len(outcomeNotDone):])
		case strings.HasPrefix(l, outcomeWaits):
			o.Waits = strings.TrimSpace(l[len(outcomeWaits):])
		case l != "":
			o.Line = strings.TrimSpace(o.Line + " " + l)
		}
	}
	return o
}

// String is the text of the outcome: the first line, then each field that is set.
func (o Outcome) String() string {
	lines := []string{o.Line}
	if o.Result != "" {
		lines = append(lines, outcomeResult+o.Result)
	}
	if o.NotDone != "" {
		lines = append(lines, outcomeNotDone+o.NotDone)
	}
	if o.Waits != "" {
		lines = append(lines, outcomeWaits+o.Waits)
	}
	return strings.Join(lines, "\n")
}

// OutcomeLine is the first line of the outcome in s, on one line.
func OutcomeLine(s string) string { return ParseOutcome(s).Line }
