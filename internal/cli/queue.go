package cli

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cmdQueue lists what waits for a slot, in the order it will start.
func cmdQueue(c *client.Client, o *out, args []string) error {
	job := ""
	for _, a := range args {
		if k, v := ref(a, "job"); k == "job" && !strings.HasPrefix(a, "-") {
			job = v
		}
	}
	var q daemon.QueueView
	if err := c.Get("/queue?job="+url.QueryEscape(job), &q); err != nil {
		return err
	}
	o.print(q, func() {
		fmt.Println(QueueHeadline(q))
		if len(q.Entries) == 0 {
			if job != "" {
				fmt.Printf("nothing of job:%s waits\n", job)
			} else {
				fmt.Println("nothing waits")
			}
			return
		}
		w := table()
		fmt.Fprintln(w, "POS\tJOB\tITEM\tWAITING\tWHY")
		for _, e := range q.Entries {
			pos := "-"
			if e.Pos > 0 {
				pos = fmt.Sprint(e.Pos)
			}
			waiting := "—"
			if e.Since > 0 {
				waiting = ago(e.Since)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", pos, e.Job, short(QueueItem(e), 56), waiting, e.Why)
		}
		w.Flush()
	})
	return nil
}

// QueueHeadline is the first line of cue queue: the slots in use and what waits.
func QueueHeadline(q daemon.QueueView) string {
	parts := []string{fmt.Sprintf("%d/%d running", q.Running, q.Slots)}
	if q.Borrowed > 0 {
		parts = append(parts, fmt.Sprintf("%d borrowed by attaches", q.Borrowed))
	}
	if q.Gates > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d model gates", q.Gates, q.MaxGates))
	}
	parts = append(parts, fmt.Sprintf("%d queued", q.Queued))
	if q.MaxRunsPerHour > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d runs this hour", q.RunsLastHour, q.MaxRunsPerHour))
	}
	return strings.Join(parts, " · ")
}

// QueueItem names what a queue entry starts: the key and the title of its oldest item.
func QueueItem(e daemon.QueueEntry) string {
	switch e.Kind {
	case daemon.QReply:
		return "reply to run:" + e.Run
	case daemon.QGate:
		return "gate check"
	}
	s := e.Title
	if e.Key != "" && e.Key != e.Job && e.Key != e.Title {
		s = e.Key + " · " + e.Title
	}
	if s == "" {
		s = "item:" + e.Item
	}
	if e.Items > 1 {
		s += fmt.Sprintf(" (+%d)", e.Items-1)
	}
	if e.Kind == daemon.QManual {
		s += " [manual]"
	}
	return s
}
