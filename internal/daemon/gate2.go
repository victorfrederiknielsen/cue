package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// check2State carries a protocol 2 check from the request to the commit.
type check2State struct {
	dry     bool
	version int64
	cursor  json.RawMessage
	opts    store.CommitOptions
	types   *gate.Types
}

// check2 runs the check hook of a protocol 2 gate. Before it builds the request, it reads
// the gate's types (Describe runs the gate again only when its files changed) and gives
// the current types hash to each open item whose data passes them. If the reply was
// written with other types, the gate changed during the check: cue reads the types again
// and runs the check once more, without counting a failure.
func (d *Daemon) check2(j *job.Job, trig gate.Trigger, st *check2State) (gate.Output, string, error) {
	ctx := context.Background()
	secrets, err := d.gateSecrets(j)
	if err != nil {
		return gate.Output{}, "", err
	}
	for try := 0; try < 2; try++ {
		t, err := gate.Describe(ctx, j, d.Env)
		if err != nil {
			return gate.Output{}, "", err
		}
		st.types = t
		if err := gate.CheckVars(j, t); err != nil {
			return gate.Output{}, "", fmt.Errorf("the job's vars do not fit the gate's types: %v", err)
		}
		open, err := d.Store.OpenItems(j.Name)
		if err != nil {
			return gate.Output{}, "", err
		}
		req := gate.Request{Hook: "check", Trigger: &trig, Open: []gate.OpenItem{}, Dry: st.dry, Features: []string{gate.FeatureRequests}}
		if notices, err := d.Store.Notices(j.Name); err == nil {
			req.Notices = notices
		}
		for _, it := range open {
			if it.Types != t.Hash && passes(it, t) {
				it.Types = t.Hash
				if !st.dry {
					d.Store.SetItemTypes(it.ID, t.Hash)
				}
			}
			req.Open = append(req.Open, gate.ItemOf(it))
		}
		cursor, version, exists, _ := d.Store.CursorState(j.Name)
		if !exists {
			cursor = json.RawMessage("null")
		}
		req.Cursor, st.cursor, st.version = cursor, cursor, version
		if req.Counters, err = d.Store.Counters(j.Name); err != nil {
			return gate.Output{}, "", err
		}
		req.Limits = j.Limit.Counters
		r, stderr, err := gate.Hook(ctx, j, req, d.Env, secrets, j.Gate.Timeout.D())
		if err != nil {
			return gate.Output{Cost: r.Cost}, stderr, err
		}
		if err := gate.CheckReply(&r, t); errors.Is(err, gate.ErrTypesChanged) {
			gate.ForgetTypes(j.Name)
			continue
		} else if err != nil {
			return gate.Output{Cost: r.Cost}, stderr, err
		}
		hooks := gateHooks(t)
		// max_revisions comes from the job file only: the reply has no field for it.
		st.opts = store.CommitOptions{Cursor: r.Cursor, KeepCursor: r.Cursor == nil, Types: t.Hash, Hooks: hooks,
			MaxRevisions: j.Limit.Revisions(), Noticed: r.Noticed, Limits: j.Limit.Counters}
		if !st.dry && hooks != 0 {
			// A job that moved to a gate with hooks: its open items get folders, and the
			// ready ones without a prepare result prepare first.
			d.Store.SetItemHooks(j.Name, t.Hash, hooks)
			if hooks&store.HookPrepare != 0 {
				d.Store.MarkUnprepared(j.Name, t.Hash, hooks)
			}
		}
		return gate.Output{Version: 2, Items: r.Items, Gone: r.Gone, Cursor: r.Cursor, Cost: r.Cost, Summary: r.Summary, Waiting: r.Waiting, WaitingSet: r.WaitingSet}, stderr, nil
	}
	return gate.Output{}, "", errors.New("the gate's types changed twice during one check")
}

// withRevision gives a gate the revision of an item's generation: which request started it,
// the job's limit, and who asked. It holds IDs and a validated login, and no text.
func (d *Daemon) withRevision(j *job.Job, it store.Item, o *gate.OpenItem) {
	if rr, ok := d.Store.RequestOf(it); ok {
		o.Revision = &gate.RevisionInfo{N: it.Revision, Max: j.Limit.Revisions(), Request: rr.ID, From: rr.From, By: rr.By}
	}
}

// passes reports whether an item's data, and its prepare result, fit the types.
func passes(it store.Item, t *gate.Types) bool {
	if t.Data.Validate(it.Data, "data") != nil {
		return false
	}
	if len(it.Prepared) > 0 && t.Prepared != nil && t.Prepared.Validate(it.Prepared, "prepared") != nil {
		return false
	}
	return true
}

// gateSecrets resolves the secrets that gate.env names.
func (d *Daemon) gateSecrets(j *job.Job) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range j.Gate.Env {
		v, err := d.Secret(n)
		if err != nil {
			return nil, fmt.Errorf("gate.env %s: %v", n, err)
		}
		out[n] = v
	}
	return out, nil
}
