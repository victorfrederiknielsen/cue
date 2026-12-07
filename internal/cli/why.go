package cli

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cmdWhy prints why an item or a job does not move: one cause, the evidence, and the action.
func cmdWhy(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "a ref, such as item:<id>")
	if err != nil {
		return err
	}
	kind, id := ref(a, "")
	if kind == "" {
		// A bare ID is a guess, as in cue show.
		switch {
		case strings.HasPrefix(id, "i"):
			kind = "item"
		default:
			kind = "job"
		}
	}
	if kind != "item" && kind != "job" {
		return fmt.Errorf("give an item or a job, such as item:<id> or job:<name>")
	}
	var w daemon.Why
	if err := c.Get("/why?ref="+url.QueryEscape(kind+":"+id), &w); err != nil {
		return err
	}
	o.print(w, func() {
		for _, l := range w.Lines() {
			fmt.Println(l)
		}
	})
	return nil
}
