package daemon

import (
	"os"
	"path/filepath"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
	"github.com/victorfrederiknielsen/cue/internal/usage"
)

// readUsage reads the token use of a run that ended at end: from its events, or for an
// attach, which records no events, from the part of the session transcript that the
// attach wrote.
func readUsage(r store.Run, end time.Time) usage.Usage {
	if r.Kind == store.KindAttach {
		home, _ := os.UserHomeDir()
		if p := usage.TranscriptPath(home, r.Session); p != "" {
			if u, err := usage.FromTranscript(p, time.Unix(r.Started, 0), end.Add(2*time.Second)); err == nil {
				return u
			}
		}
		return usage.Usage{Source: "none"}
	}
	u, err := usage.FromEvents(filepath.Join(paths.RunDir(r.ID), "events.jsonl"), r.Parent != "")
	if err != nil {
		return usage.Usage{Source: "none"}
	}
	return u
}

// backfillUsage records the token use of the ended runs that have no record yet.
func (d *Daemon) backfillUsage() {
	runs, err := d.Store.RunsWithoutUsage()
	if err != nil {
		d.logf("usage backfill: %v", err)
		return
	}
	for _, r := range runs {
		end := time.Unix(r.Ended, 0)
		if r.Ended == 0 {
			end = time.Unix(r.Started, 0).Add(time.Hour)
		}
		if err := d.Store.SetUsage(r.ID, readUsage(r, end)); err != nil {
			d.logf("usage backfill: run %s: %v", r.ID, err)
		}
	}
	if len(runs) > 0 {
		d.logf("usage backfill: %d runs", len(runs))
	}
}
