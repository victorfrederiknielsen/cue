// Command cue starts skills on events.
package main

import (
	"os"

	"github.com/victorfrederiknielsen/cue/internal/cli"
	"github.com/victorfrederiknielsen/cue/internal/tui"
)

func main() {
	cli.TUI = tui.Run
	os.Exit(cli.Main(os.Args[1:]))
}
