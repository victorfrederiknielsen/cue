package cli

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cleanList is the answer of GET /clean.
type cleanList struct {
	Older   string              `json:"older"`
	Entries []daemon.CleanEntry `json:"entries"`
	Total   int64               `json:"total"`
}

// stdinIsTerminal reports whether stdin is a terminal. Tests replace it.
var stdinIsTerminal = func() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// humanSize writes a byte count with a unit, such as "1.5 MB".
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// cmdClean lists the folders that cue would delete, and deletes them after a confirm.
func cmdClean(c *client.Client, o *out, args []string) error {
	yes := false
	older := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--yes" || a == "-y":
			yes = true
		case a == "--older-than":
			if i+1 >= len(args) {
				return errors.New("--older-than needs a duration, such as 7d")
			}
			i++
			older = args[i]
		case strings.HasPrefix(a, "--older-than="):
			older = strings.TrimPrefix(a, "--older-than=")
		default:
			return fmt.Errorf("unknown argument %q; usage: cue clean [--older-than <dur>] [--yes]", a)
		}
	}
	path := "/clean"
	if older != "" {
		path += "?older=" + url.QueryEscape(older)
	}
	var list cleanList
	if err := c.Get(path, &list); err != nil {
		return err
	}
	if o.json && !yes {
		o.print(list, func() {})
		return nil
	}
	var refs []daemon.CleanRef
	var size int64
	for _, e := range list.Entries {
		if e.Hint == "" {
			refs = append(refs, daemon.CleanRef{Kind: e.Kind, ID: e.ID})
			size += e.Size
		}
	}
	if !o.json {
		for _, e := range list.Entries {
			fmt.Printf("%-7s %s  %s  %s\n", e.Kind, e.ID, humanSize(e.Size), e.Reason)
			if e.Hint != "" {
				fmt.Printf("        %s\n", e.Hint)
			}
		}
		if len(refs) > 0 {
			fmt.Printf("%d folders, %s\n", len(refs), humanSize(size))
		}
	}
	if len(refs) == 0 {
		o.print(daemon.CleanResult{Deleted: []daemon.CleanEntry{}, Skipped: []daemon.CleanSkip{}}, func() { fmt.Println("Nothing to clean.") })
		return nil
	}
	if !yes {
		if !stdinIsTerminal() {
			return errors.New("not deleted: run it in a terminal to confirm, or pass --yes")
		}
		fmt.Printf("Delete %d folders (%s)? [y/N] ", len(refs), humanSize(size))
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Nothing deleted.")
			return nil
		}
	}
	var res daemon.CleanResult
	if err := c.Post("/clean", daemon.CleanRequest{Older: older, Entries: refs}, &res); err != nil {
		return err
	}
	o.print(res, func() {
		fmt.Printf("Deleted %d folders (%s).\n", len(res.Deleted), humanSize(res.Freed))
		for _, s := range res.Skipped {
			fmt.Printf("skipped %s %s: %s\n", s.Kind, s.ID, s.Reason)
		}
	})
	return nil
}
