package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// `cue webhook forward status` prints one line for each entry, and "forwarder: off" when
// webhooks.forward is not set.
func TestPrintForward(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var b strings.Builder
	printForward(&b, daemon.ForwardView{}, now)
	if got := b.String(); got != "forwarder: off\n" {
		t.Errorf("off = %q", got)
	}
	b.Reset()
	printForward(&b, daemon.ForwardView{On: true, Entries: []daemon.ForwardEntryView{
		{Repo: "o/up", State: "up", StartedAt: now.Add(-3 * time.Hour).Unix(), LastDelivery: now.Add(-45 * time.Second).Unix(), Restarts: 2},
		{Repo: "o/silent", State: "up", Silent: true, StartedAt: now.Add(-50 * time.Minute).Unix(), Restarts: 0},
		{Repo: "o/down", State: "down", Restarts: 5},
		{Repo: "o/wait", State: "backing off", Restarts: 6},
		{Repo: "bad", State: "invalid", Problem: `repo "bad" is not owner/name`},
	}}, now)
	want := []string{
		"o/up  up  uptime 3h  last delivery 45s ago  restarts 2",
		"o/silent  up, silent  uptime 50m  last delivery none  restarts 0",
		"o/down  down  uptime —  last delivery none  restarts 5",
		"o/wait  backing off  uptime —  last delivery none  restarts 6",
		`bad  invalid: repo "bad" is not owner/name`,
	}
	if got := strings.TrimRight(b.String(), "\n"); got != strings.Join(want, "\n") {
		t.Errorf("status =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}
