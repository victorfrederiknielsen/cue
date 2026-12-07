// Package flow draws a lifecycle as a graph: one node for each job, one hand-over line for each
// target of its `then` list, one kind line for each item kind of the job's gate, and the count
// of items at each node. It returns lines of segments. A segment has a role, so that a screen
// can give each role one style, and Plain joins the texts for a terminal without styles.
package flow

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// The roles of a segment.
const (
	RoleGlyph   = "glyph"   // the state glyph of a node, when it is not a problem, a wait, or a run
	RoleStage   = "stage"   // the stage number
	RoleJob     = "job"     // the job name of a node
	RoleApprove = "approve" // the approve word of a node
	RoleArrow   = "arrow"   // → of a hand-over, ↺ of a kind line
	RoleTarget  = "target"  // the job that a hand-over reaches, or "end"
	RoleEdge    = "edge"    // the text of a hand-over
	RoleKind    = "kind"    // the name of an item kind
	RoleDoc     = "doc"     // the description of an item kind
	RoleWait    = "wait"    // items that wait for a person
	RoleRun     = "run"     // items that run
	RoleCount   = "count"   // another count, and the marks between counts
	RoleProblem = "problem" // a problem of a lifecycle, and the glyph of a job that has one
)

// Seg is a piece of a line with one role.
type Seg struct {
	Role string
	Text string
}

// Line is one line of the graph.
type Line []Seg

// Plain returns the text of the line without styles.
func (l Line) Plain() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return b.String()
}

// width returns the width of the line in columns, one for each rune.
func (l Line) width() int { return utf8.RuneCountInString(l.Plain()) }

const (
	indent   = "    "
	approveW = 7
	// Spinner is the glyph of a running job in plain text: the first frame of the spinner of
	// the TUI.
	Spinner = "⠋"
)

// EdgeText returns the words of a hand-over for the approve word of its stage. Approve is a
// label: cue cannot tell a merge from a review, so the text says only what the label says.
func EdgeText(approve string) string {
	switch approve {
	case "merge":
		return "after you merge its PR"
	case "review":
		return "after a review passes"
	}
	return "after the run ends"
}

// JobGlyph returns the state glyph of a job and the role of its segment. The first rule that
// matches wins: ✗ for a job that did not load, ▲ for a hold or a condition, ⏸ for a paused job,
// ? for an item that waits, a spinner for a running job, and ● otherwise. In plain text the
// spinner is its first frame.
func JobGlyph(j daemon.JobView) (glyph, role string) {
	switch {
	case !j.Loaded:
		return "✗", RoleProblem
	case len(j.State.Holds) > 0 || len(j.State.Conditions) > 0:
		return "▲", RoleProblem
	case j.State.Paused:
		return "⏸", RoleGlyph
	case j.Counts["waiting"] > 0:
		return "?", RoleWait
	case len(j.Running) > 0:
		return Spinner, RoleRun
	}
	return "●", RoleGlyph
}

// Graph returns the lines of a lifecycle graph that fit in width columns, with these rules:
//  1. It never cuts a job name, a stage number, an arrow, or a count.
//  2. A line that is too wide loses the end of its doc text first, and then of its edge text,
//     each with "…".
//  3. A line that still does not fit stays as it is.
//
// A lifecycle with problems has a problem line for each problem and no edge and no kind line.
func Graph(lc daemon.LifecycleView, jobs []daemon.JobView, width int) []Line {
	byName := map[string]daemon.JobView{}
	for _, j := range jobs {
		byName[j.Name] = j
	}
	var out []Line
	for _, p := range lc.Problems {
		out = append(out, Line{{RoleProblem, "▲ lifecycle: " + clean(p)}})
	}
	nameW := len("end") // the target of a stage with no then
	for _, s := range lc.Stages {
		nameW = max(nameW, utf8.RuneCountInString(s.Job))
	}
	numW := len(fmt.Sprint(len(lc.Stages)))
	for _, s := range lc.Stages {
		numW = max(numW, len(fmt.Sprint(s.Stage)))
	}
	for _, s := range lc.Stages {
		out = append(out, nodeLine(s, byName[s.Job], nameW, numW))
		if len(lc.Problems) > 0 {
			continue
		}
		kindW := 0
		for _, k := range s.Kinds {
			kindW = max(kindW, utf8.RuneCountInString(clean(k.Name)))
		}
		for _, k := range s.Kinds {
			out = append(out, fitCut(kindLine(k, kindW), width))
		}
		targets := s.Then
		if len(targets) == 0 {
			targets = []string{"end"}
		}
		for _, t := range targets {
			out = append(out, fitCut(handoverLine(t, s.Approve, nameW), width))
		}
	}
	return out
}

func nodeLine(s daemon.StageView, j daemon.JobView, nameW, numW int) Line {
	glyph, role := JobGlyph(j)
	l := Line{
		{role, glyph + " "},
		{RoleStage, fmt.Sprintf("%*d ", numW, s.Stage)},
		{RoleJob, pad(s.Job, nameW+2)},
	}
	if s.Approve != "" {
		l = append(l, Seg{RoleApprove, pad(s.Approve, approveW+1)})
	}
	return append(l, counts(j)...)
}

// counts returns the segments of the counts of a node: running, waits for you, queued, and
// stuck, each above 0, or a dash.
func counts(j daemon.JobView) []Seg {
	type part struct {
		role string
		n    int
		text string
	}
	parts := []part{
		{RoleRun, len(j.Running), "running"},
		{RoleWait, j.Counts["waiting"], "waits for you"},
		{RoleCount, j.Queued, "queued"},
		{RoleCount, j.Counts["stuck"] + j.Counts["unsure"], "stuck"},
	}
	var out []Seg
	for _, p := range parts {
		if p.n <= 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, Seg{RoleCount, " · "})
		}
		out = append(out, Seg{p.role, fmt.Sprintf("%d %s", p.n, p.text)})
	}
	if len(out) == 0 {
		return []Seg{{RoleCount, "—"}}
	}
	return out
}

func kindLine(k daemon.KindView, kindW int) Line {
	name, doc := clean(k.Name), clean(k.Doc)
	if doc == "" {
		return Line{{RoleCount, indent}, {RoleArrow, "↺ "}, {RoleKind, name}}
	}
	return Line{{RoleCount, indent}, {RoleArrow, "↺ "}, {RoleKind, pad(name, kindW+2)}, {RoleDoc, doc}}
}

func handoverLine(target, approve string, nameW int) Line {
	return Line{{RoleCount, indent}, {RoleArrow, "→ "}, {RoleTarget, pad(target, nameW+2)}, {RoleEdge, EdgeText(approve)}}
}

// fitCut cuts the doc segment of a line, and then its edge segment, to make the line fit.
func fitCut(l Line, width int) Line {
	for _, role := range []string{RoleDoc, RoleEdge} {
		over := l.width() - width
		if over <= 0 {
			return l
		}
		for i := range l {
			if l[i].Role != role {
				continue
			}
			keep := utf8.RuneCountInString(l[i].Text) - over - 1
			if keep < 0 {
				break // even "…" alone does not help; try the next role
			}
			rs := []rune(l[i].Text)
			cut := rs[:keep]
			// Cut at the end of a word when the cut falls inside one.
			if rs[keep] != ' ' {
				if k := strings.LastIndex(string(cut), " "); k > 0 {
					cut = []rune(string(cut)[:k])
				}
			}
			l[i].Text = strings.TrimRight(string(cut), " ") + "…"
		}
	}
	return l
}

// pad adds spaces to the end of s up to w runes.
func pad(s string, w int) string {
	if n := utf8.RuneCountInString(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

var (
	csi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	osc = regexp.MustCompile("\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)?")
)

// clean removes escape sequences and control characters from text that a gate wrote, so that
// it cannot move the cursor or set a title of the terminal. A newline and a tab become a space.
func clean(s string) string {
	s = osc.ReplaceAllString(csi.ReplaceAllString(s, ""), "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}
