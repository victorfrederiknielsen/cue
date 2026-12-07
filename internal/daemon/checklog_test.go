package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// replyJob is a job with a command gate that prints the file reply.json.
func replyJob(t *testing.T) (*job.Job, func(string)) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "gate.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ncat > /dev/null\ncat \""+filepath.Join(dir, "reply.json")+"\"\n"), 0o755)
	j := &job.Job{Name: "gh", Cwd: dir,
		Trigger: job.Trigger{Every: job.Duration(time.Minute), Webhook: &job.Webhook{Secret: "hook", Signature: job.SignatureToken}},
		Gate:    &job.Gate{Command: []string{script}, Timeout: job.Duration(10 * time.Second)},
		Limit:   job.Limit{MaxRuns: 1, MaxItems: 5, MaxQueue: 50, Priority: "normal"}}
	return j, func(s string) { os.WriteFile(filepath.Join(dir, "reply.json"), []byte(s), 0o644) }
}

func TestCheckLogMeasurements(t *testing.T) {
	defer func(f func() time.Time) { store.Now = f }(store.Now)
	at := func(sec int64) { store.Now = func() time.Time { return time.Unix(sec, 0) } }
	j, reply := replyJob(t)
	d := testDaemon(t, hookConfig(t), j)
	const quiet = `{"version":1,"items":[]}`

	// A quiet interval check records its kind and start, and no change time.
	at(1000)
	reply(quiet)
	d.runCheck("gh", "interval", false, false, store.ManualNone)

	// An interval check that starts work gets the previous check's start as change_at.
	at(1060)
	reply(`{"version":1,"items":[{"id":"a","title":"a"}]}`)
	d.runCheck("gh", "interval", false, false, store.ManualNone)

	// A check with deliveries is a webhook check. change_at is the earliest delivery.
	at(1100)
	d.Deliver("gh", HookRequest{Event: "push", Delivery: "d1", Data: []byte(`{"n":1}`), Source: "fire"})
	at(1110)
	d.Deliver("gh", HookRequest{Event: "push", Delivery: "d2", Data: []byte(`{"n":2}`), Source: "fire"})
	at(1120)
	reply(`{"version":1,"items":[{"id":"a","title":"a"},{"id":"b","title":"b"}]}`)
	d.runCheck("gh", "interval", false, false, store.ManualNone)

	// A failed gate logs its kind and its duration, and no change time.
	at(1200)
	reply(`not json`)
	if res := d.runCheck("gh", "interval", false, false, store.ManualNone); res.Error == "" {
		t.Fatal("the bad reply did not fail the check")
	}

	// A dry check logs its trigger and no change time, even when it finds an item.
	at(1300)
	reply(`{"version":1,"items":[{"id":"c","title":"c"}]}`)
	d.runCheck("gh", "manual", true, false, store.ManualNone)

	cs, err := d.Store.Checks("gh", 10)
	if err != nil || len(cs) != 5 {
		t.Fatalf("checks = %+v, %v", cs, err)
	}
	for i, c := range cs { // newest first
		if c.Hook != "" {
			t.Errorf("row %d is a hook row", i)
		}
	}
	quietRow, items, webhook, failed, dry := cs[4], cs[3], cs[2], cs[1], cs[0]
	if quietRow.Result != "quiet" || quietRow.Trigger != "interval" || quietRow.StartedAt != 1000 || quietRow.ChangeAt != 0 || quietRow.Announced != 0 {
		t.Errorf("quiet check = %+v", quietRow)
	}
	if items.Result != "items" || items.Trigger != "interval" || items.StartedAt != 1060 || items.ChangeAt != 1000 || items.Announced != 0 {
		t.Errorf("interval check that starts work = %+v", items)
	}
	if webhook.Result != "items" || webhook.Trigger != "webhook" || webhook.StartedAt != 1120 || webhook.ChangeAt != 1100 || webhook.Announced != 1 {
		t.Errorf("webhook check = %+v", webhook)
	}
	if failed.Result != "failed" || failed.Trigger != "interval" || failed.StartedAt != 1200 || failed.ChangeAt != 0 || failed.DurationMS <= 0 {
		t.Errorf("failed check = %+v", failed)
	}
	if !dry.Dry || dry.Trigger != "manual" || dry.StartedAt != 1300 || dry.ChangeAt != 0 {
		t.Errorf("dry check = %+v", dry)
	}
}
