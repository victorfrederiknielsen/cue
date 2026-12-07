package cli

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// boardTitleWidth and boardWhatWidth cut the TITLE and WHAT cells, unless --wide is set.
const (
	boardTitleWidth = 40
	boardWhatWidth  = 60
)

// boardArgs parses the arguments of cue board.
func boardArgs(args []string) (lifecycle string, all, wide bool, err error) {
	for _, a := range args {
		switch {
		case a == "--all":
			all = true
		case a == "--wide":
			wide = true
		case strings.HasPrefix(a, "-"):
			return "", false, false, fmt.Errorf("board: unknown flag %q (cue board [lifecycle:<name>] [--all] [--wide] [--json])", a)
		case lifecycle != "":
			return "", false, false, fmt.Errorf("board: give one lifecycle (cue board [lifecycle:<name>] [--all] [--wide] [--json])")
		default:
			kind, name := ref(a, "lifecycle")
			if kind != "lifecycle" || name == "" {
				return "", false, false, fmt.Errorf("board: %q is not a lifecycle (cue board [lifecycle:<name>])", a)
			}
			lifecycle = name
		}
	}
	return lifecycle, all, wide, nil
}

// getBoard reads GET /board. ok is false when the daemon is older than this cue and has no
// board route.
func getBoard(c *client.Client, lifecycle string, all bool) (b daemon.Board, ok bool, err error) {
	q := url.Values{}
	if lifecycle != "" {
		q.Set("lifecycle", lifecycle)
	}
	if all {
		q.Set("all", "1")
	}
	path := "/board"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if err := c.Get(path, &b); err != nil {
		if strings.HasPrefix(err.Error(), "404") {
			return b, false, nil
		}
		return b, false, err
	}
	return b, true, nil
}

func cmdBoard(c *client.Client, o *out, args []string) error {
	lifecycle, all, wide, err := boardArgs(args)
	if err != nil {
		return err
	}
	b, ok, err := getBoard(c, lifecycle, all)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("this daemon is older than this cue and has no board. Restart it: cue daemon install")
	}
	o.print(b, func() { writeBoard(os.Stdout, b, wide, all) })
	return nil
}

// boardLine is the board line of cue show lifecycle:<name>, or "" when the board has none.
func boardLine(b daemon.Board, name string) string {
	for _, l := range b.Lifecycles {
		if l.Name != name || l.Error != "" {
			continue
		}
		if !l.Keyed && l.Items > 0 {
			return "board  none: the items have no key"
		}
		tasks, waits, _, _ := l.Counts()
		return fmt.Sprintf("board  %s · %d wait for you · cue board %s", countOf(tasks, "task"), waits, name)
	}
	return ""
}

// countOf writes a count and its noun: "1 task", "9 tasks".
func countOf(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// boardText removes the control characters of a text, so that a gate cannot draw on the
// terminal.
func boardText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// boardCut cuts a text to n characters, with an ellipsis. A width of 0 cuts nothing.
func boardCut(s string, n int) string {
	s = boardText(s)
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// boardDash gives "—" for an empty cell.
func boardDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// boardWaitKind is the word of a wait in the KIND column.
func boardWaitKind(kind string) string {
	if kind == "needs_you" {
		return "question"
	}
	return kind
}

// boardPR is the PR cell of a row: its number, or "—".
func boardPR(link string) string {
	if link == "" {
		return "—"
	}
	if n := daemon.PRNumber(link); n != "" {
		return "#" + n
	}
	return "link"
}

// boardStageCell is the STAGE cell: the stage, and the count of the other open stages.
func boardStageCell(r daemon.BoardRow) string {
	open := 0
	for _, s := range r.Stages {
		if s.Status != "done" {
			open++
		}
	}
	if r.Status != "done" && open > 1 {
		return fmt.Sprintf("%s +%d", r.Stage, open-1)
	}
	return r.Stage
}

// writeBoard writes the board of each lifecycle. With no lifecycle that has rows or waits,
// each lifecycle prints its short form.
func writeBoard(dst io.Writer, b daemon.Board, wide, all bool) {
	if len(b.Lifecycles) == 0 {
		fmt.Fprintln(dst, "No lifecycle. A board shows the tasks of a lifecycle: see cue show lifecycle.")
		return
	}
	show := b.Lifecycles
	var busy []daemon.BoardLifecycle
	for _, l := range b.Lifecycles {
		if len(l.Rows) > 0 || len(l.Waits) > 0 {
			busy = append(busy, l)
		}
	}
	if len(busy) > 0 && len(b.Lifecycles) > 1 {
		show = busy
	}
	for i, l := range show {
		if i > 0 {
			fmt.Fprintln(dst)
		}
		writeBoardLifecycle(dst, l, wide, all)
	}
}

func writeBoardLifecycle(dst io.Writer, l daemon.BoardLifecycle, wide, all bool) {
	if l.Error != "" {
		fmt.Fprintf(dst, "%s · broken: %s\n", l.Name, boardCut(l.Error, 0))
		return
	}
	tasks, waits, flight, done := l.Counts()
	if !l.Keyed && l.Items > 0 {
		fmt.Fprintf(dst, "%s · its items have no key, so cue cannot group them into tasks.\n", l.Name)
		fmt.Fprintf(dst, "The gate of each stage sets the key of its items. %s in %s.\n", countOf(l.Items, "item"), countOf(l.Jobs, "job"))
	} else if tasks == 0 && waits == 0 {
		fmt.Fprintf(dst, "%s · 0 tasks\nNothing waits for you. Nothing is in flight.\n", l.Name)
		return
	} else {
		fmt.Fprintf(dst, "%s · %s · %d wait for you · %d in flight · %d done today\n", l.Name, countOf(tasks, "task"), waits, flight, done)
	}
	titleWidth, whatWidth := boardTitleWidth, boardWhatWidth
	if wide {
		titleWidth, whatWidth = 0, 0
	}
	if len(l.Waits) > 0 {
		fmt.Fprintln(dst, "\nWAITS FOR YOU")
		w := tabwriter.NewWriter(dst, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "KIND\tTASK\tSTAGE\tWHAT\tAGE\tACTION")
		for _, x := range l.Waits {
			what := boardText(x.What)
			if x.Kind == "merge" && x.PRSeenAt != 0 {
				what += " · seen " + ago(x.PRSeenAt) + " ago"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", boardText(boardWaitKind(x.Kind)), boardDash(boardText(x.Task)), boardText(x.Stage),
				boardCut(what, whatWidth), ago(x.At), boardDash(boardText(x.Command)))
		}
		w.Flush()
	}
	var flightRows, doneRows []daemon.BoardRow
	for _, r := range l.Rows {
		if r.Status == "done" {
			doneRows = append(doneRows, r)
		} else {
			flightRows = append(flightRows, r)
		}
	}
	if len(flightRows) > 0 {
		fmt.Fprintln(dst, "\nIN FLIGHT")
		w := tabwriter.NewWriter(dst, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "TASK\tSTAGE\tSTATUS\tRUN\tPR\tAGE\tTITLE")
		for _, r := range flightRows {
			writeBoardRow(w, r, r.At, titleWidth)
		}
		w.Flush()
	}
	if len(doneRows) > 0 {
		heading := "DONE IN THE LAST 24H"
		if all {
			heading = "DONE"
		}
		fmt.Fprintf(dst, "\n%s\n", heading)
		w := tabwriter.NewWriter(dst, 2, 4, 2, ' ', 0)
		for _, r := range doneRows {
			writeBoardRow(w, r, r.DoneAt, titleWidth)
		}
		w.Flush()
	}
}

func writeBoardRow(w io.Writer, r daemon.BoardRow, at int64, titleWidth int) {
	fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", boardText(r.Task), boardText(boardStageCell(r)), boardText(r.Status),
		boardDash(boardText(r.Run)), boardPR(boardText(r.PRLink)), ago(at), boardCut(r.Title, titleWidth))
}
