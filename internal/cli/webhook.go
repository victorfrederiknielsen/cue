package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cmdWebhook runs `cue webhook forward status`.
func cmdWebhook(c *client.Client, o *out, args []string) error {
	if len(args) != 2 || args[0] != "forward" || args[1] != "status" {
		return errors.New("use: cue webhook forward status")
	}
	var v daemon.ForwardView
	if err := c.Get("/webhook/forward", &v); err != nil {
		return err
	}
	o.print(v, func() { printForward(os.Stdout, v, time.Now()) })
	return nil
}

// printForward writes one line for each forward entry: repo, state, uptime, last delivery,
// and restarts. It writes "forwarder: off" when webhooks.forward is not set.
func printForward(w io.Writer, v daemon.ForwardView, now time.Time) {
	if !v.On {
		fmt.Fprintln(w, "forwarder: off")
		return
	}
	for _, e := range v.Entries {
		fmt.Fprintf(w, "%s  %s\n", e.Repo, forwardDetail(e, now))
	}
}

// since writes the time from ts to now as 45s, 12m, 3h, or 2d.
func since(now time.Time, ts int64) string {
	d := now.Sub(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(max(d, 0).Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
