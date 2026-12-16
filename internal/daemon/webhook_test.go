package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

const hookSecret = "s3cret"

func hookConfig(t *testing.T) config.Config {
	t.Setenv("CUE_TEST_HOOK_SECRET", hookSecret)
	return config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"hook": {Ref: "env:CUE_TEST_HOOK_SECRET"}}}
}

// prJob is a job without a gate that takes GitHub pull_request deliveries.
func prJob(maxQueue int) *job.Job {
	return &job.Job{Name: "pr", ItemID: "pr:{repo}#{pr}",
		Trigger: job.Trigger{Webhook: &job.Webhook{Secret: "hook", Signature: job.SignatureGitHub, Events: []string{"pull_request"},
			When:   map[string][]job.Scalar{"action": {"opened", "synchronize"}},
			Params: map[string]string{"pr": "pull_request.number", "repo": "repository.full_name"}}},
		Params: map[string]job.Param{"pr": {Required: true, Pattern: `^\d+$`}, "repo": {Required: true, Pattern: `^[\w.-]+/[\w.-]+$`}},
		Limit:  job.Limit{MaxRuns: 1, MaxItems: 1, MaxQueue: maxQueue, Priority: "normal"}}
}

func post(t *testing.T, h http.Handler, path, event, delivery string, body []byte, sign func(*http.Request)) (int, HookResult) {
	t.Helper()
	r := httptest.NewRequest("POST", path, bytes.NewReader(body))
	if event != "" {
		r.Header.Set("X-GitHub-Event", event)
	}
	if delivery != "" {
		r.Header.Set("X-GitHub-Delivery", delivery)
	}
	if sign != nil {
		sign(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var res HookResult
	json.Unmarshal(w.Body.Bytes(), &res)
	return w.Code, res
}

func github(secret string, body []byte) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("X-Hub-Signature-256", SignHook(secret, body)) }
}

func TestVerifyHook(t *testing.T) {
	body := []byte(`{"a":1}`)
	sig := SignHook(hookSecret, body)
	h := func(k, v string) http.Header { x := http.Header{}; x.Set(k, v); return x }
	cases := []struct {
		name, mode string
		header     http.Header
		want       bool
	}{
		{"github ok", job.SignatureGitHub, h("X-Hub-Signature-256", sig), true},
		{"github wrong secret", job.SignatureGitHub, h("X-Hub-Signature-256", SignHook("other", body)), false},
		{"github no prefix", job.SignatureGitHub, h("X-Hub-Signature-256", strings.TrimPrefix(sig, "sha256=")), false},
		{"github missing", job.SignatureGitHub, http.Header{}, false},
		{"github not hex", job.SignatureGitHub, h("X-Hub-Signature-256", "sha256=zz"), false},
		{"hmac ok", job.SignatureHMAC, h("X-Cue-Signature", sig), true},
		{"hmac bare hex", job.SignatureHMAC, h("X-Cue-Signature", strings.TrimPrefix(sig, "sha256=")), true},
		{"hmac in github header", job.SignatureHMAC, h("X-Hub-Signature-256", sig), false},
		{"token bearer", job.SignatureToken, h("Authorization", "Bearer "+hookSecret), true},
		{"token header", job.SignatureToken, h("X-Cue-Token", hookSecret), true},
		{"token wrong", job.SignatureToken, h("X-Cue-Token", "nope"), false},
		{"token empty", job.SignatureToken, h("Authorization", "Bearer "), false},
		{"unknown mode", "md5", h("X-Cue-Token", hookSecret), false},
	}
	for _, c := range cases {
		if got := VerifyHook(c.mode, hookSecret, c.header, body); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if VerifyHook(job.SignatureToken, "", http.Header{"X-Cue-Token": {""}}, body) {
		t.Error("an empty secret matched")
	}
}

func TestHookWithoutGate(t *testing.T) {
	d := testDaemon(t, hookConfig(t), prJob(50))
	h := d.hookHandler()
	body := []byte(`{"action":"opened","pull_request":{"number":12},"repository":{"full_name":"o/r"}}`)

	code, res := post(t, h, "/hooks/pr", "pull_request", "d1", body, github(hookSecret, body))
	if code != 202 || res.Status != store.DeliveryAccepted || res.Item == "" || res.Source != "pr:o/r#12" {
		t.Fatalf("first delivery: %d %+v", code, res)
	}
	it, err := d.Store.Item(res.Item)
	if err != nil || it.Status != store.Ready {
		t.Fatalf("item: %+v %v", it, err)
	}
	var data struct {
		Params  map[string]string `json:"params"`
		Webhook struct {
			Event   string          `json:"event"`
			Payload json.RawMessage `json:"payload"`
		} `json:"webhook"`
	}
	json.Unmarshal(it.Data, &data)
	if data.Params["pr"] != "12" || data.Webhook.Event != "pull_request" || !strings.Contains(string(data.Webhook.Payload), `"number":12`) {
		t.Errorf("item data = %s", it.Data)
	}

	// The same delivery again gets the first answer.
	code, again := post(t, h, "/hooks/pr", "pull_request", "d1", body, github(hookSecret, body))
	if code != 202 || !again.Duplicate || again.Item != res.Item {
		t.Errorf("duplicate: %d %+v", code, again)
	}
	// The same signed body with a new delivery ID is a replay: it gets the first answer.
	code, replay := post(t, h, "/hooks/pr", "pull_request", "d1-replay", body, github(hookSecret, body))
	if code != 202 || !replay.Duplicate || replay.Item != res.Item {
		t.Errorf("replay: %d %+v", code, replay)
	}
	// A new delivery for the same PR finds the item: no second run.
	next := []byte(`{"action":"opened","pull_request":{"number":12,"head":"b"},"repository":{"full_name":"o/r"}}`)
	code, known := post(t, h, "/hooks/pr", "pull_request", "d2", next, github(hookSecret, next))
	if code != 200 || known.Status != store.DeliveryKnown || known.Item != res.Item {
		t.Errorf("known: %d %+v", code, known)
	}

	other := []byte(`{"action":"closed","pull_request":{"number":13},"repository":{"full_name":"o/r"}}`)
	if code, res := post(t, h, "/hooks/pr", "pull_request", "d3", other, github(hookSecret, other)); code != 200 || res.Status != store.DeliveryFiltered {
		t.Errorf("filtered: %d %+v", code, res)
	}
	bad := []byte(`{"action":"opened","pull_request":{"number":"12; rm -rf /"},"repository":{"full_name":"o/r"}}`)
	if code, res := post(t, h, "/hooks/pr", "pull_request", "d4", bad, github(hookSecret, bad)); code != 422 || !strings.Contains(res.Detail, "does not match") {
		t.Errorf("bad param: %d %+v", code, res)
	}
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "d5", []byte("not json"), github(hookSecret, []byte("not json"))); code != 422 {
		t.Errorf("not JSON: %d", code)
	}

	// A bad signature and an unknown job look the same.
	c1, r1 := post(t, h, "/hooks/pr", "pull_request", "d6", body, github("wrong", body))
	c2, r2 := post(t, h, "/hooks/nope", "pull_request", "d6", body, github(hookSecret, body))
	if c1 != 404 || c2 != 404 || r1 != r2 {
		t.Errorf("bad signature %d %+v, unknown job %d %+v", c1, r1, c2, r2)
	}
	if code, _ := post(t, h, "/jobs", "", "", body, nil); code != 404 {
		t.Errorf("other path: %d", code)
	}

	ds, _ := d.Store.Deliveries("pr", 20)
	var got []string
	for _, x := range ds {
		got = append(got, x.Status)
	}
	want := "rejected rejected rejected filtered known duplicate duplicate accepted"
	if strings.Join(got, " ") != want {
		t.Errorf("delivery log = %q, want %q", strings.Join(got, " "), want)
	}
}

func TestHookBodyLimitAndQueueFull(t *testing.T) {
	d := testDaemon(t, hookConfig(t), prJob(1))
	h := d.hookHandler()
	big := bytes.Repeat([]byte("x"), MaxHookBody+1)
	if code, res := post(t, h, "/hooks/pr", "pull_request", "big", big, github(hookSecret, big)); code != 413 || res.Status != "too large" {
		t.Errorf("big body: %d %+v", code, res)
	}
	body := func(n int) []byte {
		b, _ := json.Marshal(map[string]any{"action": "opened", "pull_request": map[string]any{"number": n}, "repository": map[string]any{"full_name": "o/r"}})
		return b
	}
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "a", body(1), github(hookSecret, body(1))); code != 202 {
		t.Fatalf("first: %d", code)
	}
	code, res := post(t, h, "/hooks/pr", "pull_request", "b", body(2), github(hookSecret, body(2)))
	if code != 429 || res.Status != store.DeliveryQueueFull {
		t.Errorf("queue full: %d %+v", code, res)
	}
}

// A refused delivery leaves no mark: GitHub's redelivery sends the same delivery ID
// again, and it must then go through.
func TestHookRefusedDeliveryMayComeAgain(t *testing.T) {
	d := testDaemon(t, hookConfig(t), prJob(1))
	h := d.hookHandler()
	body := func(n int) []byte {
		b, _ := json.Marshal(map[string]any{"action": "opened", "pull_request": map[string]any{"number": n}, "repository": map[string]any{"full_name": "o/r"}})
		return b
	}
	// 404: a bad signature, then the same ID signed well.
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "g-1", body(1), github("wrong", body(1))); code != 404 {
		t.Fatalf("bad signature: %d", code)
	}
	if code, res := post(t, h, "/hooks/pr", "pull_request", "g-1", body(1), github(hookSecret, body(1))); code != 202 || res.Duplicate {
		t.Fatalf("redelivery after 404: %d %+v", code, res)
	}
	// 413: too large, then the same ID with a normal body.
	big := bytes.Repeat([]byte("x"), MaxHookBody+1)
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "g-2", big, github(hookSecret, big)); code != 413 {
		t.Fatalf("big body: %d", code)
	}
	// 429: the queue (max 1) is full with item 1.
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "g-2", body(2), github(hookSecret, body(2))); code != 429 {
		t.Fatalf("queue full: %d", code)
	}
	// 422: a param that fails its pattern.
	badParam := []byte(`{"action":"opened","pull_request":{"number":"x"},"repository":{"full_name":"o/r"}}`)
	if code, _ := post(t, h, "/hooks/pr", "pull_request", "g-3", badParam, github(hookSecret, badParam)); code != 422 {
		t.Fatalf("bad param: %d", code)
	}
	if _, ok := d.Store.DeliveryByID("pr", "g-2"); ok {
		t.Error("a 429 delivery is remembered")
	}
	if _, ok := d.Store.DeliveryByID("pr", "g-3"); ok {
		t.Error("a 422 delivery is remembered")
	}
	// Make room, then GitHub redelivers g-2 and it goes through.
	first, _ := d.Store.ItemBySource("pr", "pr:o/r#1")
	d.Store.DB.Exec(`UPDATE items SET status=? WHERE id=?`, store.Done, first.ID)
	if code, res := post(t, h, "/hooks/pr", "pull_request", "g-2", body(2), github(hookSecret, body(2))); code != 202 || res.Duplicate || res.Item == "" {
		t.Errorf("redelivery after 429: %d %+v", code, res)
	}
	// A filtered delivery is remembered: it got a 2xx, and the same ID gets the same answer.
	ping := []byte(`{"zen":"hi"}`)
	post(t, h, "/hooks/pr", "ping", "g-4", ping, github(hookSecret, ping))
	if code, res := post(t, h, "/hooks/pr", "ping", "g-4", ping, github(hookSecret, ping)); code != 200 || !res.Duplicate || res.Status != store.DeliveryFiltered {
		t.Errorf("filtered redelivery: %d %+v", code, res)
	}
}

func TestHookPausedJobKeepsItems(t *testing.T) {
	d := testDaemon(t, hookConfig(t), prJob(50))
	d.Store.SetPaused("pr", true)
	b := []byte(`{"action":"opened","pull_request":{"number":7},"repository":{"full_name":"o/r"}}`)
	res := d.Deliver("pr", HookRequest{Event: "pull_request", Delivery: "x", Data: b, Source: "fire"})
	if res.Code != 202 || res.Item == "" {
		t.Fatalf("paused: %+v", res)
	}
}

// gateJob is a job with a command gate that writes its input to a file and finds nothing.
func gateJob(t *testing.T, maxQueue int) (*job.Job, string) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.json")
	script := filepath.Join(dir, "gate.sh")
	os.WriteFile(script, []byte("#!/bin/sh\ncat >> "+in+"\necho >> "+in+"\necho '{\"version\":1,\"items\":[{\"id\":\"x\",\"title\":\"x\"}],\"summary\":\"saw it\"}'\n"), 0o755)
	return &job.Job{Name: "gh", Cwd: dir,
		Trigger: job.Trigger{Webhook: &job.Webhook{Secret: "hook", Signature: job.SignatureToken}},
		Gate:    &job.Gate{Command: []string{script}, Timeout: job.Duration(10 * time.Second)},
		Limit:   job.Limit{MaxRuns: 1, MaxItems: 1, MaxQueue: maxQueue, Priority: "normal"}}, in
}

func TestHookBatchesForGate(t *testing.T) {
	j, in := gateJob(t, 50)
	d := testDaemon(t, hookConfig(t), j)
	if due, _ := d.dueGate("gh", time.Now()); due {
		t.Fatal("a webhook-only job is due without deliveries")
	}
	for _, id := range []string{"1", "2", "3"} {
		res := d.Deliver("gh", HookRequest{Event: "push", Delivery: id, Data: []byte(`{"n":` + id + `}`), Source: "fire"})
		if res.Code != 202 || res.Status != store.DeliveryPending {
			t.Fatalf("delivery %s: %+v", id, res)
		}
	}
	if due, _ := d.dueGate("gh", time.Now()); !due {
		t.Fatal("pending deliveries did not make the gate due")
	}
	d.gating["gh"] = true
	res := d.runCheck("gh", "webhook", false, false, store.ManualNone)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	raw, _ := os.ReadFile(in)
	var got gate.Input
	if err := json.Unmarshal(bytes.TrimSpace(raw), &got); err != nil {
		t.Fatalf("gate input: %v\n%s", err, raw)
	}
	if got.Trigger.Kind != "webhook" || len(got.Trigger.Events) != 3 || got.Trigger.Events[2].Delivery != "3" || string(got.Trigger.Events[0].Payload) != `{"n":1}` {
		t.Errorf("trigger = %+v", got.Trigger)
	}
	if n := d.Store.PendingDeliveries("gh"); n != 0 {
		t.Errorf("%d deliveries still pending", n)
	}
	ds, _ := d.Store.Deliveries("gh", 10)
	for _, x := range ds {
		if x.Status != store.DeliveryAccepted || !strings.Contains(x.Detail, "saw it") {
			t.Errorf("delivery after check: %+v", x)
		}
	}
	if due, _ := d.dueGate("gh", time.Now()); due {
		t.Error("the gate is still due after it took every delivery")
	}
}

func TestHookGateQueueFull(t *testing.T) {
	j, _ := gateJob(t, 2)
	d := testDaemon(t, hookConfig(t), j)
	for i, want := range []int{202, 202, 429} {
		res := d.Deliver("gh", HookRequest{Event: "push", Delivery: string(rune('a' + i)), Data: []byte(`{}`), Source: "fire"})
		if res.Code != want {
			t.Errorf("delivery %d: %+v, want %d", i, res, want)
		}
	}
}

func TestHookRequeueAfterRestart(t *testing.T) {
	j, _ := gateJob(t, 50)
	d := testDaemon(t, hookConfig(t), j)
	d.Deliver("gh", HookRequest{Event: "push", Delivery: "1", Data: []byte(`{}`), Source: "fire"})
	if c, _ := d.Store.ClaimDeliveries("gh"); len(c) != 1 {
		t.Fatalf("claimed %d", len(c))
	}
	if n, _ := d.Store.RequeueDeliveries(); n != 1 || d.Store.PendingDeliveries("gh") != 1 {
		t.Errorf("requeue: %d, pending %d", n, d.Store.PendingDeliveries("gh"))
	}
}
