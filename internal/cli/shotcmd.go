package cli

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/victorfrederiknielsen/cue/internal/shot"
)

// cmdShot is the hidden command `cue shot`. The gate of a council job calls it to render an
// ANSI text screen to a PNG. `cue shot --probe` prints the renderer version.
//
//	cue shot --cols N --rows N --in <file> --out <file>
//	cue shot --probe
func cmdShot(args []string) int {
	fs := flag.NewFlagSet("shot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	probe := fs.Bool("probe", false, "print the renderer version")
	cols := fs.Int("cols", 0, "columns: 80 or 100")
	rows := fs.Int("rows", 0, "rows: 24 or 30")
	in := fs.String("in", "", "the ANSI text file")
	out := fs.String("out", "", "the PNG file to write")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "cue shot: use --probe, or --cols N --rows N --in <file> --out <file>")
		return 2
	}
	if *probe {
		fmt.Println(shot.Version)
		return 0
	}
	if !shot.ValidSize(*cols, *rows) {
		fmt.Fprintln(os.Stderr, "cue shot: the size must be 80x24 or 100x30")
		return 2
	}
	if *in == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "cue shot: --in and --out are required")
		return 2
	}
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cue shot:", err)
		return 1
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, shot.MaxInput+1))
	if err != nil {
		fmt.Fprintln(os.Stderr, "cue shot:", err)
		return 1
	}
	png, err := shot.Render(data, *cols, *rows)
	if err != nil {
		fmt.Fprintln(os.Stderr, err) // the error starts with "shot: <rule>:"
		return 1
	}
	if err := os.WriteFile(*out, png, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "cue shot:", err)
		return 1
	}
	return 0
}
