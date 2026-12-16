package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Tests of the push path (docs/specs/cue-11.2.md): the fan-out route POST /hooks, the
// resync checks, the check cap, and the sweep that backs up the forwarder.

// pushConfig is a daemon config with one forward entry. It also points CUE_HOME at a
// temporary folder, where the forwarder secret file goes.
func pushConfig(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	return config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20,
		Webhooks: config.Webhooks{Listen: "127.0.0.1:7460", Forward: []config.Forward{{Repo: "o/r"}}}}
}

// pushJob is a job with a 30 minute sweep, trigger.webhook for the given events, and a
// command gate. The gate appends its input to in.json and finds one item. The sweep is far
// away, so only a delivery or a resync makes a check due.
func pushJob(t *testing.T, name string, events ...string) (*job.Job, string) {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.json")
	script := filepath.Join(dir, "gate.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ncat >> "+in+"\necho >> "+in+"\necho '{\"version\":1,\"items\":[{\"id\":\"x\",\"title\":\"x\"}],\"summary\":\"found\"}'\n"), 0o755)
	return &job.Job{Name: name, Cwd: dir,
		Trigger: job.Trigger{Every: job.Duration(30 * time.Minute),
			Webhook: &job.Webhook{Secret: "github-hook", Signature: job.SignatureGitHub, Events: events}},
		Gate:  &job.Gate{Command: []string{script}, Timeout: job.Duration(10 * time.Second)},
		Limit: job.Limit{MaxRuns: 1, MaxItems: 1, MaxQueue: 1000, Priority: "normal"}}, in
}

// clock replaces the store's clock, and restores it when the test ends.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func fakeClock(t *testing.T, start time.Time) *clock {
	c := &clock{t: start}
	old := store.Now
	store.Now = func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
	t.Cleanup(func() { store.Now = old })
	return c
}

func (c *clock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }
func (c *clock) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

// idle waits until no check of the job runs.
func idle(t *testing.T, d *Daemon, name string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		d.mu.Lock()
		busy := d.gating[name]
		d.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the check of %s did not end", name)
}

// waitChecks waits until the job has n logged checks that are not hook rows, then returns
// them, oldest first.
func waitChecks(t *testing.T, d *Daemon, name string, n int) []store.GateCheck {
	t.Helper()
	for i := 0; i < 500; i++ {
		cs, _ := d.Store.Checks(name, 1000)
		var out []store.GateCheck
		for i := len(cs) - 1; i >= 0; i-- {
			if cs[i].Hook == "" {
				out = append(out, cs[i])
			}
		}
		if len(out) >= n {
			idle(t, d, name)
			return out
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s: fewer than %d checks", name, n)
	return nil
}

// fastJitter makes every resync due at once, and counts the resyncs that were armed.
func fastJitter(t *testing.T) *int {
	t.Helper()
	n := new(int)
	old := resyncJitter
	resyncJitter = func() time.Duration { *n++; return 0 }
	t.Cleanup(func() { resyncJitter = old })
	return n
}

// fanPost posts to POST /hooks and returns the status code and the per-job answers.
func fanPost(t *testing.T, h http.Handler, event, delivery string, body []byte, secret string) (int, []fanResult, HookResult) {
	t.Helper()
	r := httptest.NewRequest("POST", "/hooks", bytes.NewReader(body))
	r.Header.Set("X-GitHub-Event", event)
	r.Header.Set("X-GitHub-Delivery", delivery)
	r.Header.Set("X-Hub-Signature-256", SignHook(secret, body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var list []fanResult
	var one HookResult
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		json.Unmarshal(w.Body.Bytes(), &one)
	}
	return w.Code, list, one
}

// entrySecretOf returns the secret that the forwarder of a repository signs with.
func entrySecretOf(t *testing.T, d *Daemon, repo string) string {
	t.Helper()
	root, err := d.forwardSecret()
	if err != nil {
		t.Fatal(err)
	}
	return entrySecret(root, repo)
}

func statuses(list []fanResult) string {
	var s []string
	for _, r := range list {
		s = append(s, r.Job+"="+r.Status)
	}
	return strings.Join(s, " ")
}

// bodySeq makes each test body new, as the bodies of GitHub's deliveries are: a body that
// a job took before is a replay.
var bodySeq atomic.Int64

func pushBody(ref string) []byte {
	b, _ := json.Marshal(map[string]any{"ref": ref, "after": bodySeq.Add(1), "repository": map[string]any{"full_name": "o/r"}})
	return b
}

// One signed delivery makes one pending delivery for each job whose filter accepts it, and
// none for the others. A job without a gate, or without trigger.webhook, takes none.
func TestFanOutDeliversToTheJobsThatAccept(t *testing.T) {
	cfg := pushConfig(t)
	triage, _ := pushJob(t, "triage", "push")
	triage.Trigger.Webhook.When = map[string][]job.Scalar{"ref": {"refs/heads/main"}}
	council, _ := pushJob(t, "council", "push", "pull_request")
	build, _ := pushJob(t, "build", "pull_request", "pull_request_review", "check_suite")
	plain := testJob("plain", 1, 50, "normal") // no trigger.webhook
	nogate := prJob(50)                        // trigger.webhook, no gate
	d := testDaemon(t, cfg, triage, council, build, plain, nogate)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")

	code, list, _ := fanPost(t, h, "push", "d1", pushBody("refs/heads/main"), secret)
	if code != 202 || statuses(list) != "build=filtered council=pending triage=pending" {
		t.Fatalf("push to main: %d %s", code, statuses(list))
	}
	for name, want := range map[string]int{"triage": 1, "council": 1, "build": 0, "plain": 0, "pr": 0} {
		if got := d.Store.PendingDeliveries(name); got != want {
			t.Errorf("%s: %d pending deliveries, want %d", name, got, want)
		}
	}
	// A push to another branch is filtered by triage's `when`, and taken by the council.
	code, list, _ = fanPost(t, h, "push", "d2", pushBody("refs/heads/cue/x"), secret)
	if code != 202 || statuses(list) != "build=filtered council=pending triage=filtered" {
		t.Errorf("push to a branch: %d %s", code, statuses(list))
	}
	// Only the build job takes check_suite.
	code, list, _ = fanPost(t, h, "check_suite", "d3", []byte(`{"action":"completed","repository":{"full_name":"o/r"}}`), secret)
	if code != 202 || statuses(list) != "build=pending council=filtered triage=filtered" {
		t.Errorf("check_suite: %d %s", code, statuses(list))
	}
	// The delivery rows carry the source and the event: one row for each of the three
	// deliveries, the newest first, also for the ones that triage filtered.
	ds, _ := d.Store.Deliveries("triage", 5)
	if len(ds) != 3 || ds[0].Event != "check_suite" || ds[2].Source != "forward" || ds[2].Event != "push" || ds[2].Status != "pending" {
		t.Errorf("triage deliveries = %+v", ds)
	}
}

// The attack inputs of docs/specs/cue-11.2.md for POST /hooks.
func TestFanOutAttacks(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push", "pull_request")
	build, _ := pushJob(t, "build", "pull_request")
	d := testDaemon(t, cfg, council, build)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	body := pushBody("refs/heads/main")

	t.Run("bad signature", func(t *testing.T) {
		code, list, one := fanPost(t, h, "push", "bad-1", body, "wrong-secret")
		if code != 404 || list != nil || one.Status != "not found" {
			t.Fatalf("%d %+v %+v", code, list, one)
		}
		// The answer equals the answer for an unknown job: it reveals nothing.
		c2, r2 := post(t, h, "/hooks/nope", "push", "bad-1", body, github(hookSecret, body))
		if c2 != 404 || r2 != one {
			t.Errorf("unknown job: %d %+v, fan-out: %+v", c2, r2, one)
		}
		// Each refusal writes one rejected row for the job *: the unknown job does the same work.
		ds, _ := d.Store.Deliveries("*", 5)
		if len(ds) != 2 || ds[1].Status != store.DeliveryRejected || !strings.Contains(ds[1].Detail, "bad signature") ||
			ds[0].Status != store.DeliveryRejected || ds[0].Detail != "no job with trigger.webhook: nope" {
			t.Errorf("delivery rows = %+v", ds)
		}
		if d.Store.PendingDeliveries("council") != 0 {
			t.Error("a forged delivery is pending")
		}
	})
	t.Run("a job secret does not sign the fan-out route", func(t *testing.T) {
		if code, _, _ := fanPost(t, h, "push", "bad-2", body, "github-hook-secret"); code != 404 {
			t.Errorf("code %d", code)
		}
	})
	t.Run("body over 1 MB", func(t *testing.T) {
		big := bytes.Repeat([]byte("x"), MaxHookBody+1)
		if code, _, one := fanPost(t, h, "push", "big", big, secret); code != 413 || one.Status != "too large" {
			t.Errorf("%d %+v", code, one)
		}
		// The size check comes before the signature check.
		if code, _, _ := fanPost(t, h, "push", "big", big, "wrong"); code != 413 {
			t.Errorf("unsigned big body: %d", code)
		}
	})
	t.Run("not JSON", func(t *testing.T) {
		if code, _, one := fanPost(t, h, "push", "nj", []byte("not json"), secret); code != 422 {
			t.Errorf("%d %+v", code, one)
		}
		if code, _, _ := fanPost(t, h, "push", "nj2", []byte(`{"a":1} {"b":2}`), secret); code != 422 {
			t.Errorf("two values: %d", code)
		}
		if code, _, _ := fanPost(t, h, "push", "nj3", []byte("not json"), "wrong"); code != 404 {
			t.Errorf("unsigned: %d", code)
		}
	})
	t.Run("replayed delivery", func(t *testing.T) {
		code, list, _ := fanPost(t, h, "push", "replay", body, secret)
		if code != 202 || statuses(list) != "build=filtered council=pending" {
			t.Fatalf("first: %d %s", code, statuses(list))
		}
		code, list, _ = fanPost(t, h, "push", "replay", body, secret)
		if code != 200 || statuses(list) != "build=duplicate council=duplicate" {
			t.Errorf("replay: %d %s", code, statuses(list))
		}
		if n := d.Store.PendingDeliveries("council"); n != 1 {
			t.Errorf("%d pending deliveries after a replay", n)
		}
	})
	t.Run("an event that no job accepts", func(t *testing.T) {
		before, _ := d.Store.Checks("council", 10)
		d.Store.SetNextCheck("build", time.Now().Add(24*time.Hour).Unix(), 0)
		code, list, _ := fanPost(t, h, "issues", "iss", []byte(`{"action":"opened","repository":{"full_name":"o/r"}}`), secret)
		if code != 200 || statuses(list) != "build=filtered council=filtered" {
			t.Errorf("%d %s", code, statuses(list))
		}
		after, _ := d.Store.Checks("build", 10)
		if due, _ := d.dueGate("build", time.Now()); due {
			t.Error("a delivery that every job filtered made a check due")
		}
		if len(before) != 0 || len(after) != 0 {
			t.Errorf("checks %d %d", len(before), len(after))
		}
	})
}

// A daemon without webhooks.forward answers every delivery with the 404, even a signed one.
func TestFanOutNeedsAForwardEntry(t *testing.T) {
	cfg := pushConfig(t)
	cfg.Webhooks.Forward = nil
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	h := d.hookHandler()
	body := pushBody("refs/heads/main")
	// Even the secret that a past run left in the folder does not open the route.
	os.WriteFile(filepath.Join(os.Getenv("CUE_HOME"), "forward.secret"), []byte("old-secret\n"), 0o600)
	if code, _, one := fanPost(t, h, "push", "n1", body, "old-secret"); code != 404 || one.Status != "not found" {
		t.Errorf("%d %+v", code, one)
	}
	if d.Store.PendingDeliveries("council") != 0 {
		t.Error("a delivery was stored")
	}
}

// A ping marks the forwarder as connected and goes to no job. Other deliveries set the time
// of the last delivery.
func TestFanOutPingAndLastDelivery(t *testing.T) {
	cfg := pushConfig(t)
	cfg.Webhooks.Forward = []config.Forward{{Repo: "o/r"}, {Repo: "o/other"}}
	council, _ := pushJob(t, "council", "push", "ping")
	d := testDaemon(t, cfg, council)
	d.fwd = []*fwdState{{entry: cfg.Webhooks.Forward[0], running: true}, {entry: cfg.Webhooks.Forward[1], running: true}}
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	ping := []byte(`{"zen":"hi","repository":{"full_name":"o/other"}}`)
	if code, list, one := fanPost(t, h, "ping", "p1", ping, entrySecretOf(t, d, "o/other")); code != 200 || list != nil || one.Status != "ping" {
		t.Fatalf("ping: %d %+v %+v", code, list, one)
	}
	if d.Store.PendingDeliveries("council") != 0 {
		t.Error("a ping went to a job")
	}
	v := d.forwardStatus(time.Now())
	if v.Entries[0].ConnectedAt != 0 || v.Entries[1].ConnectedAt == 0 {
		t.Errorf("connected_at = %d %d", v.Entries[0].ConnectedAt, v.Entries[1].ConnectedAt)
	}
	fanPost(t, h, "push", "d1", pushBody("refs/heads/main"), secret)
	v = d.forwardStatus(time.Now())
	if v.Entries[0].LastDelivery == 0 || v.Entries[1].LastDelivery != 0 {
		t.Errorf("last_delivery_at = %d %d", v.Entries[0].LastDelivery, v.Entries[1].LastDelivery)
	}
}

// startCheck runs the check of a job that is due, as schedule does, and waits for it.
func startCheck(t *testing.T, d *Daemon, name string, n int, now time.Time) []store.GateCheck {
	t.Helper()
	d.schedule(now)
	return waitChecks(t, d, name, n)
}

// A delivery every 5 seconds for an hour: a job gets at most maxWebhookChecksPerHour
// webhook checks in an hour, one per webhookCheckGap. The deliveries after the last check
// stay pending, and the next sweep takes them.
func TestWebhookCheckCap(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	d.Store.SetNextCheck("council", t0.Add(24*time.Hour).Unix(), 0)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")

	for i := 0; i < 720; i++ {
		now := t0.Add(time.Duration(i) * 5 * time.Second)
		clk.set(now)
		code, _, _ := fanPost(t, h, "push", fmt.Sprintf("flood-%d", i), pushBody("refs/heads/main"), secret)
		if code != 202 {
			t.Fatalf("delivery %d: %d", i, code)
		}
		// This is what schedule does for a check that deliveries made due.
		if due, _ := d.dueGate("council", now); due {
			d.mu.Lock()
			d.gating["council"] = true
			d.mu.Unlock()
			d.runCheck("council", "webhook", false, false, store.ManualNone)
		}
	}
	end := t0.Add(time.Hour)
	if n := d.Store.CountChecks("council", "webhook", t0.Unix()); n != maxWebhookChecksPerHour {
		t.Fatalf("%d webhook checks in the hour, want %d", n, maxWebhookChecksPerHour)
	}
	// One check a minute takes the deliveries of that minute; the ones after the last
	// check stay pending.
	pending := d.Store.PendingDeliveries("council")
	if pending == 0 || pending > 12 {
		t.Fatalf("%d deliveries pending, want 1 to 12: the ones after the last check", pending)
	}
	// The sweep takes them, although the cap is spent. It is a check of kind interval that
	// finds deliveries, so it logs as webhook, and the cap does not stop it.
	clk.set(end)
	d.Store.SetNextCheck("council", end.Unix(), 0)
	cs := startCheck(t, d, "council", maxWebhookChecksPerHour+1, end)
	if last := cs[len(cs)-1]; last.Announced != 1 || last.Trigger != "webhook" {
		t.Errorf("sweep check = %+v", last)
	}
	if n := d.Store.PendingDeliveries("council"); n != 0 {
		t.Errorf("%d deliveries still pending after the sweep", n)
	}
}

// A forged flood: 500 deliveries in 10 seconds from a process that holds the secret cause
// one webhook check, and the rest wait for the gap.
func TestForgedFloodStaysUnderTheCap(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	d.Store.SetNextCheck("council", t0.Add(24*time.Hour).Unix(), 0)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	for i := 0; i < 500; i++ {
		now := t0.Add(time.Duration(i) * 20 * time.Millisecond)
		clk.set(now)
		fanPost(t, h, "push", fmt.Sprintf("forged-%d", i), pushBody("refs/heads/main"), secret)
		if due, _ := d.dueGate("council", now); due {
			d.mu.Lock()
			d.gating["council"] = true
			d.mu.Unlock()
			d.runCheck("council", "webhook", false, false, store.ManualNone)
		}
	}
	if n := d.Store.CountChecks("council", "webhook", t0.Unix()); n != 1 {
		t.Errorf("%d webhook checks, want 1", n)
	}
	if n := d.Store.PendingDeliveries("council"); n != 499 {
		t.Errorf("%d deliveries pending, want 499", n)
	}
}

// A burst over 6 minutes, such as a push that deletes 150 branches one by one, goes to one
// check a minute. It leaves the hour's cap almost unspent, so a person's review 10 minutes
// later starts a check at once and takes everything that waits.
func TestWebhookBurstLeavesTheCap(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	d.Store.SetNextCheck("council", t0.Add(24*time.Hour).Unix(), 0)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	deliver := func(id string, now time.Time) {
		clk.set(now)
		if code, _, _ := fanPost(t, h, "push", id, pushBody("refs/heads/main"), secret); code != 202 {
			t.Fatalf("delivery %s: %d", id, code)
		}
		if due, _ := d.dueGate("council", now); due {
			d.mu.Lock()
			d.gating["council"] = true
			d.mu.Unlock()
			d.runCheck("council", "webhook", false, false, store.ManualNone)
		}
	}
	for i := 0; i < 150; i++ {
		deliver(fmt.Sprintf("burst-%d", i), t0.Add(time.Duration(i)*2400*time.Millisecond))
	}
	burst := d.Store.CountChecks("council", "webhook", t0.Unix())
	if burst > 6 {
		t.Fatalf("%d webhook checks for the burst, want at most 6", burst)
	}
	deliver("review", t0.Add(16*time.Minute))
	if n := d.Store.CountChecks("council", "webhook", t0.Unix()); n != burst+1 {
		t.Errorf("%d webhook checks after the review, want %d", n, burst+1)
	}
	if n := d.Store.PendingDeliveries("council"); n != 0 {
		t.Errorf("%d deliveries pending after the review's check, want 0", n)
	}
}

// Backstop: a change that no delivery announced still starts a check on the sweep, with
// kind interval and announced = 0. With the forwarder down, it happens within 5 minutes.
func TestSweepBacksUpTheForwarder(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	d.Store.SetNextCheck("council", t0.Add(30*time.Minute).Unix(), 0)

	// Nothing happens before the sweep is due.
	d.schedule(t0.Add(29 * time.Minute))
	if cs, _ := d.Store.Checks("council", 5); len(cs) != 0 {
		t.Fatalf("a check ran before the sweep: %+v", cs)
	}
	now := t0.Add(30 * time.Minute)
	clk.set(now)
	cs := startCheck(t, d, "council", 1, now)
	if c := cs[0]; c.Trigger != "interval" || c.Announced != 0 || c.Result != "items" {
		t.Fatalf("sweep check = %+v", c)
	}
	if items, _ := d.Store.OpenItems("council"); len(items) != 1 {
		t.Errorf("%d items after the sweep", len(items))
	}
	if js, _ := d.Store.Job("council"); js.NextCheck != now.Add(30*time.Minute).Unix() {
		t.Errorf("the forwarder runs, so the next sweep is in 30 minutes: %d", js.NextCheck-now.Unix())
	}

	// The forwarder is down: the next check is within 5 minutes, and it runs.
	d.fwd = []*fwdState{{entry: config.Forward{Repo: "o/r"}, running: false}}
	d.Store.SetNextCheck("council", now.Unix(), 0)
	now2 := now.Add(time.Minute)
	clk.set(now2)
	cs = startCheck(t, d, "council", 2, now2)
	if c := cs[1]; c.Trigger != "interval" || c.Announced != 0 {
		t.Fatalf("second sweep check = %+v", c)
	}
	js, _ := d.Store.Job("council")
	if want := now2.Add(5 * time.Minute).Unix(); js.NextCheck != want {
		t.Fatalf("next check in %ds, want 300s", js.NextCheck-now2.Unix())
	}
	now3 := now2.Add(5 * time.Minute)
	clk.set(now3)
	if cs = startCheck(t, d, "council", 3, now3); cs[2].Trigger != "interval" {
		t.Errorf("third check = %+v", cs[2])
	}
	// j.NextTrigger is unchanged: it still says 30 minutes.
	if got := council.NextTrigger(now3).Sub(now3); got != 30*time.Minute {
		t.Errorf("NextTrigger = %v", got)
	}
}

// When the forwarder exits, a sweep that was 30 minutes away comes within 5 minutes.
func TestForwarderExitBringsTheSweepNear(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	plain := testJob("plain", 1, 50, "normal")
	d := testDaemon(t, cfg, council, plain)
	far := time.Now().Add(30 * time.Minute).Unix()
	d.Store.SetNextCheck("council", far, 0)
	d.Store.SetNextCheck("plain", far, 0)
	d.capNextChecks(5*time.Minute, "o/r")
	js, _ := d.Store.Job("council")
	if js.NextCheck > time.Now().Add(5*time.Minute).Unix() {
		t.Errorf("council next check is %ds away", js.NextCheck-time.Now().Unix())
	}
	if js, _ := d.Store.Job("plain"); js.NextCheck != far {
		t.Error("a job without a webhook changed")
	}
}

func TestForwarderDownRules(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	plain := testJob("plain", 1, 50, "normal")
	d := testDaemon(t, cfg, council, plain)
	if d.forwarderDown(council) {
		t.Error("down without a forward entry")
	}
	d.fwd = []*fwdState{{entry: config.Forward{Repo: "o/r"}, running: true}}
	if d.forwarderDown(council) {
		t.Error("down while the child runs")
	}
	d.fwd[0].running = false
	if !d.forwarderDown(council) || d.forwarderDown(plain) {
		t.Error("a webhook job counts as down; a job without a webhook does not")
	}
	d.fwd[0].problem = "bad repo"
	if d.forwarderDown(council) {
		t.Error("an invalid entry has no forwarder, so it is not down")
	}
}

// The daemon start and a forwarder start make one resync for each job with trigger.webhook
// and a gate. A job without either gets none.
func TestResyncOnStart(t *testing.T) {
	cfg := pushConfig(t)
	a, _ := pushJob(t, "a", "push")
	b, _ := pushJob(t, "b", "pull_request")
	d := testDaemon(t, cfg, a, b, testJob("plain", 1, 50, "normal"), prJob(50))
	n := fastJitter(t)
	d.resync("start")
	if *n != 2 {
		t.Fatalf("%d resyncs armed, want 2", *n)
	}
	for _, name := range []string{"a", "b"} {
		if !waitDue(d, name) {
			t.Errorf("%s: no resync due", name)
		}
	}
	for _, name := range []string{"plain", "pr"} {
		if d.resyncIsDue(name) {
			t.Errorf("%s has a resync", name)
		}
	}
	// A second resync within 5 minutes finds each job covered.
	d.resync("forwarder")
	if *n != 2 {
		t.Errorf("a second resync armed %d more", *n-2)
	}
}

func waitDue(d *Daemon, name string) bool {
	for i := 0; i < 300; i++ {
		if d.resyncIsDue(name) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// After a sleep of one hour, or of 15 seconds, each job gets one resync check, not one for
// each tick that it missed. A gap under 10 seconds is no sleep.
func TestResyncAfterSleep(t *testing.T) {
	for _, gap := range []time.Duration{time.Hour, 15 * time.Second} {
		t.Run(gap.String(), func(t *testing.T) {
			cfg := pushConfig(t)
			a, _ := pushJob(t, "a", "push")
			b, _ := pushJob(t, "b", "push")
			d := testDaemon(t, cfg, a, b)
			n := fastJitter(t)
			t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
			clk := fakeClock(t, t0)
			for _, name := range []string{"a", "b"} {
				d.Store.SetNextCheck(name, t0.Add(24*time.Hour).Unix(), 0)
			}
			d.noteTick(t0)
			d.noteTick(t0.Add(time.Second))
			d.noteTick(t0.Add(9 * time.Second))
			if *n != 0 {
				t.Fatalf("%d resyncs without a sleep", *n)
			}
			now := t0.Add(9*time.Second + gap)
			clk.set(now)
			d.noteTick(now)
			if *n != 2 {
				t.Fatalf("%d resyncs armed after a sleep of %v, want 2", *n, gap)
			}
			d.noteTick(now.Add(time.Second))
			if *n != 2 {
				t.Errorf("the next tick armed %d more", *n-2)
			}
			for _, name := range []string{"a", "b"} {
				if !waitDue(d, name) {
					t.Fatalf("%s: no resync due", name)
				}
			}
			d.schedule(now)
			for _, name := range []string{"a", "b"} {
				cs := waitChecks(t, d, name, 1)
				if len(cs) != 1 || cs[0].Trigger != "resync" || cs[0].Announced != 0 {
					t.Errorf("%s checks = %+v", name, cs)
				}
				// The resync leaves the sweep as it was.
				if js, _ := d.Store.Job(name); js.NextCheck != t0.Add(24*time.Hour).Unix() {
					t.Errorf("%s: the resync moved the next check", name)
				}
			}
			// A job that had its resync does not get a second one within 5 minutes.
			d.noteTick(now.Add(31 * time.Second))
			if *n != 2 {
				t.Errorf("a second sleep within 5 minutes armed %d more", *n-2)
			}
		})
	}
}

// The delay of a resync is random, from 0 to 30 seconds, so the starts spread.
func TestResyncJitterSpread(t *testing.T) {
	seen := map[time.Duration]bool{}
	for i := 0; i < 500; i++ {
		d := resyncJitter()
		if d < 0 || d >= 30*time.Second {
			t.Fatalf("jitter %v", d)
		}
		seen[d] = true
	}
	if len(seen) < 100 {
		t.Errorf("only %d different delays in 500", len(seen))
	}
}

// A resync waits while the job's check runs, and then starts as kind resync.
func TestResyncWaitsForARunningCheck(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	fastJitter(t)
	now := time.Now()
	d.Store.SetNextCheck("council", now.Add(24*time.Hour).Unix(), 0)
	d.mu.Lock()
	d.gating["council"] = true // a check of the job runs
	d.mu.Unlock()
	d.resync("start")
	if !waitDue(d, "council") {
		t.Fatal("no resync due")
	}
	d.schedule(now)
	if cs, _ := d.Store.Checks("council", 5); len(cs) != 0 {
		t.Fatalf("the resync started during a check: %+v", cs)
	}
	if !d.resyncIsDue("council") {
		t.Fatal("the resync was lost while the check ran")
	}
	d.mu.Lock()
	delete(d.gating, "council")
	d.mu.Unlock()
	d.schedule(now)
	cs := waitChecks(t, d, "council", 1)
	if cs[0].Trigger != "resync" || d.resyncIsDue("council") {
		t.Errorf("check = %+v, due %v", cs[0], d.resyncIsDue("council"))
	}
}

// 50 deliveries in one tick make one check for the job. A delivery that arrives while that
// check runs waits for the next check.
func TestBurstMakesOneCheck(t *testing.T) {
	cfg := pushConfig(t)
	council, in := pushJob(t, "council", "push")
	d := testDaemon(t, cfg, council)
	d.Store.SetNextCheck("council", time.Now().Add(24*time.Hour).Unix(), 0)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	for i := 0; i < 50; i++ {
		fanPost(t, h, "push", fmt.Sprintf("b-%d", i), pushBody("refs/heads/main"), secret)
	}
	cs := startCheck(t, d, "council", 1, time.Now())
	if len(cs) != 1 || cs[0].Trigger != "webhook" || cs[0].Announced != 1 {
		t.Fatalf("checks = %+v", cs)
	}
	for i := 0; i < 3; i++ {
		fanPost(t, h, "push", fmt.Sprintf("c-%d", i), pushBody("refs/heads/main"), secret)
	}
	if n := d.Store.PendingDeliveries("council"); n != 3 {
		t.Fatalf("%d deliveries pending, want 3", n)
	}
	cs = startCheck(t, d, "council", 2, time.Now().Add(webhookCheckGap))
	raw, _ := os.ReadFile(in)
	var lines [][]byte
	for _, l := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(l)) > 0 {
			lines = append(lines, l)
		}
	}
	if len(lines) != 2 {
		t.Fatalf("the gate ran %d times", len(lines))
	}
	var first, second gate.Input
	json.Unmarshal(lines[0], &first)
	json.Unmarshal(lines[1], &second)
	if len(first.Trigger.Events) != 50 || len(second.Trigger.Events) != 3 {
		t.Errorf("events: %d then %d, want 50 then 3", len(first.Trigger.Events), len(second.Trigger.Events))
	}
}

// A failed check marks its deliveries failed, and it leaves the sweep where it was: the
// sweep runs on time.
func TestFailedCheckLeavesTheSweep(t *testing.T) {
	cfg := pushConfig(t)
	council, _ := pushJob(t, "council", "push")
	script := filepath.Join(council.Cwd, "fail.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\necho broken >&2\nexit 1\n"), 0o755)
	council.Gate.Command = []string{script}
	d := testDaemon(t, cfg, council)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	sweep := t0.Add(30 * time.Minute)
	d.Store.SetNextCheck("council", sweep.Unix(), 0)
	h := d.hookHandler()
	secret := entrySecretOf(t, d, "o/r")
	fanPost(t, h, "push", "f1", pushBody("refs/heads/main"), secret)
	cs := startCheck(t, d, "council", 1, t0)
	if cs[0].Result != "failed" || cs[0].Trigger != "webhook" {
		t.Fatalf("check = %+v", cs[0])
	}
	ds, _ := d.Store.Deliveries("council", 5)
	if len(ds) != 1 || ds[0].Status != store.DeliveryFailed {
		t.Errorf("deliveries = %+v", ds)
	}
	if js, _ := d.Store.Job("council"); js.NextCheck != sweep.Unix() {
		t.Errorf("the sweep moved by %ds", js.NextCheck-sweep.Unix())
	}
	clk.set(sweep)
	cs = startCheck(t, d, "council", 2, sweep)
	if cs[1].Trigger != "interval" {
		t.Errorf("sweep check = %+v", cs[1])
	}
}

// The trigger kind resync reaches the gate: a protocol 1 gate reads it in its input, and a
// protocol 2 gate in the request of its check hook.
func TestResyncKindReachesTheGate(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"version":2,"types":"h1","items":[],"gone":[]}`), 0o644)
	for i, kind := range []string{"resync", "webhook"} {
		if res := d.runCheck(j.Name, kind, false, false, store.ManualNone); res.Error != "" {
			t.Fatalf("%s check: %s %s", kind, res.Error, res.Stderr)
		}
		var tr struct {
			Kind string `json:"kind"`
		}
		json.Unmarshal(reqOf(t, dir, i+1)["trigger"], &tr)
		if tr.Kind != kind {
			t.Errorf("protocol 2 gate got kind %q, want %q", tr.Kind, kind)
		}
	}
	cs, _ := d.Store.Checks(j.Name, 5)
	if len(cs) != 2 || cs[1].Trigger != "resync" || cs[0].Trigger != "webhook" {
		t.Errorf("checks = %+v", cs)
	}

	v1, in := pushJob(t, "v1", "push")
	d1 := testDaemon(t, pushConfig(t), v1)
	if res := d1.runCheck("v1", "resync", false, false, store.ManualNone); res.Error != "" {
		t.Fatal(res.Error)
	}
	raw, _ := os.ReadFile(in)
	if !strings.Contains(string(raw), `"trigger":{"kind":"resync"`) {
		t.Errorf("protocol 1 input = %s", raw)
	}
}

// forwardSecret makes forward.secret with mode 0600 and reads the same value after that.
func TestForwardSecretFile(t *testing.T) {
	cfg := pushConfig(t)
	d := testDaemon(t, cfg)
	s1, err := d.forwardSecret()
	if err != nil || len(s1) != 64 {
		t.Fatalf("secret %q, %v", s1, err)
	}
	file := filepath.Join(os.Getenv("CUE_HOME"), "forward.secret")
	st, err := os.Stat(file)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file %v, %v", st, err)
	}
	d2 := testDaemon(t, cfg)
	if s2, _ := d2.forwardSecret(); s2 != s1 {
		t.Error("the secret changed on the next start")
	}
	// An empty file gets a new secret.
	os.Remove(file)
	os.WriteFile(file, nil, 0o644)
	d3 := testDaemon(t, cfg)
	s3, _ := d3.forwardSecret()
	if len(s3) != 64 || s3 == s1 {
		t.Errorf("secret of an empty file = %q", s3)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
}
