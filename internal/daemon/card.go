package daemon

import (
	"context"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// jobCard builds the card of a loaded job. Describe caches by file, so a normal request runs
// no new gate. A gate that cannot be described gives a card with no gate parts.
func (d *Daemon) jobCard(ctx context.Context, j *job.Job) *card.Card {
	var lc *job.Lifecycle
	var st *job.Stage
	name, stage := d.lifecycleOf(j.Name)
	if name != "" {
		d.mu.Lock()
		lc = d.lifecycles[name]
		d.mu.Unlock()
		if lc != nil && stage > 0 && stage <= len(lc.Stages) {
			st = &lc.Stages[stage-1]
		}
	}
	var decl *gate.CardDecl
	if j.Gate != nil && (j.Gate.File != "" || (len(j.Gate.Command) > 0 && j.Gate.Protocol == 2)) {
		if t, err := gate.Describe(ctx, j, d.Env); err == nil {
			decl = t.Card
		}
	}
	c := card.Build(j, decl, st, lc)
	return &c
}
