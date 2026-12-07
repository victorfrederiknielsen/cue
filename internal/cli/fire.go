package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cmdFire sends one delivery to a webhook job through the control socket. It needs no
// signature: only you can reach the socket.
func cmdFire(c *client.Client, o *out, args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New("give job:<name>, then --data <json> | @<file> | - [--event <name>] [--delivery <id>]")
	}
	_, name := ref(args[0], "job")
	fs := flag.NewFlagSet("fire", flag.ContinueOnError)
	data := fs.String("data", "{}", "the payload: JSON, @file, or - for stdin")
	event := fs.String("event", "", "the event name, as X-GitHub-Event would give it")
	delivery := fs.String("delivery", "", "a delivery ID; the same ID again is a duplicate")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	raw, err := readData(*data)
	if err != nil {
		return err
	}
	if !json.Valid(raw) {
		return errors.New("--data is not JSON")
	}
	var res daemon.HookResult
	if err := c.Post("/jobs/"+name+"/fire", map[string]any{"event": *event, "delivery": *delivery, "data": json.RawMessage(raw)}, &res); err != nil {
		return err
	}
	o.print(res, func() { fmt.Println(fireText(name, res)) })
	if res.Code >= 400 {
		return fmt.Errorf("job:%s refused the delivery (%d)", name, res.Code)
	}
	return nil
}

func readData(s string) ([]byte, error) {
	switch {
	case s == "-":
		return io.ReadAll(io.LimitReader(os.Stdin, daemon.MaxHookBody+1))
	case strings.HasPrefix(s, "@"):
		return os.ReadFile(strings.TrimPrefix(s, "@"))
	}
	return []byte(s), nil
}

func fireText(name string, r daemon.HookResult) string {
	what := r.Status
	if r.Duplicate {
		what = "duplicate of a delivery that was " + r.Status
	}
	line := fmt.Sprintf("%d %s", r.Code, what)
	if r.Detail != "" {
		line += ": " + r.Detail
	}
	if r.Item != "" {
		line += fmt.Sprintf(" · item:%s", r.Item)
		if r.Source != "" {
			line += " (" + r.Source + ")"
		}
	}
	if r.Status == "pending" {
		line += fmt.Sprintf(" · see it with: cue items job:%s", name)
	}
	return line
}
