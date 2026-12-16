package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// noFloor sets hookRefusalFloor to 0 for one test.
func noFloor(t *testing.T) {
	old := hookRefusalFloor
	hookRefusalFloor = 0
	t.Cleanup(func() { hookRefusalFloor = old })
}

// rawHook sends one request to the webhook listener with the path as written, such as
// curl --path-as-is sends it, and returns the code, the Location header, and the body.
func rawHook(t *testing.T, h http.Handler, method, path string, header http.Header, body []byte) (int, string, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range header {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Header().Get("Location"), w.Body.String()
}

// Every path that is not POST /hooks/<job> or POST /hooks gets the same 404 as a bad
// signature: no redirect, also for a path with "..", ".", or "//".
func TestHookPathsGetTheSame404(t *testing.T) {
	noFloor(t)
	d := testDaemon(t, hookConfig(t), prJob(50))
	h := d.hookHandler()
	body := []byte(`{"action":"opened","pull_request":{"number":12},"repository":{"full_name":"o/r"}}`)
	_, want := post(t, h, "/hooks/pr", "pull_request", "x1", body, github("wrong", body))
	wantBody, _ := json.Marshal(want)
	for _, p := range []string{
		"/hooks/../jobs/pr/pause", "/hooks/./pr", "/hooks//pr", "/hooks/pr/", "/hooks/pr/..", "/hooks/", "//hooks/pr",
		"/jobs/pr/pause", "/", "/hooks/..%2Fjobs", "/hooks/pr%2F..%2F..%2Fjobs",
	} {
		code, loc, got := rawHook(t, h, "POST", p, nil, body)
		if code != 404 || loc != "" || strings.TrimSpace(got) != string(wantBody) {
			t.Errorf("POST %s: %d location %q body %q, want 404 %s", p, code, loc, got, wantBody)
		}
	}
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if code, loc, _ := rawHook(t, h, m, "/hooks/pr", nil, body); code != 404 || loc != "" {
			t.Errorf("%s /hooks/pr: %d %q", m, code, loc)
		}
	}
}

// A delivery ID or an event that is too long or holds a control character gets 400 before
// the job lookup: the same answer for a known and an unknown job, and no row.
func TestHookIDsAreChecked(t *testing.T) {
	noFloor(t)
	d := testDaemon(t, hookConfig(t), prJob(50))
	h := d.hookHandler()
	body := []byte(`{"action":"opened","pull_request":{"number":12},"repository":{"full_name":"o/r"}}`)
	long := strings.Repeat("a", maxHookID+1)
	for _, c := range []struct{ event, delivery string }{
		{"pull_request", long},
		{long, "d1"},
		{"pull_request", "d1\tx"},
		{"pull_request\x7f", "d1"},
		{"pull_request", "dé"},
	} {
		hd := http.Header{"X-Github-Event": {c.event}, "X-Github-Delivery": {c.delivery}, "X-Hub-Signature-256": {SignHook(hookSecret, body)}}
		c1, _, b1 := rawHook(t, h, "POST", "/hooks/pr", hd, body)
		c2, _, b2 := rawHook(t, h, "POST", "/hooks/nope", hd, body)
		c3, _, _ := rawHook(t, h, "POST", "/hooks", hd, body)
		if c1 != 400 || c2 != 400 || c3 != 400 || b1 != b2 {
			t.Errorf("event %.20q delivery %.20q: %d %q, unknown job %d %q, fan-out %d", c.event, c.delivery, c1, b1, c2, b2, c3)
		}
	}
	for _, j := range []string{"pr", "*"} {
		if ds, _ := d.Store.Deliveries(j, 10); len(ds) != 0 {
			t.Errorf("job %s: rows %+v", j, ds)
		}
	}
	if err := CheckHookIDs("pull_request", "72d3162e-cc78-11e3-81ab-4c9367dc0958"); err != nil {
		t.Errorf("a GitHub delivery: %v", err)
	}
}

// An unknown job takes at least as long as the floor, and a known job with a bad signature
// too, so the time does not show which jobs exist.
func TestHookRefusalTakesTheFloor(t *testing.T) {
	old := hookRefusalFloor
	hookRefusalFloor = 60 * time.Millisecond
	t.Cleanup(func() { hookRefusalFloor = old })
	d := testDaemon(t, hookConfig(t), prJob(50))
	h := d.hookHandler()
	body := []byte(`{}`)
	for _, p := range []string{"/hooks/pr", "/hooks/nope", "/hooks", "/x"} {
		start := time.Now()
		code, _, _ := rawHook(t, h, "POST", p, http.Header{"X-Hub-Signature-256": {SignHook("wrong", body)}}, body)
		if took := time.Since(start); code != 404 || took < hookRefusalFloor {
			t.Errorf("%s: %d after %v, want 404 after at least %v", p, code, took, hookRefusalFloor)
		}
	}
}

// Refused requests write at most maxRejectsPerMinute rows in a minute.
func TestRejectedRowsHaveACap(t *testing.T) {
	noFloor(t)
	d := testDaemon(t, hookConfig(t), prJob(50))
	h := d.hookHandler()
	body := []byte(`{}`)
	for i := 0; i < maxRejectsPerMinute+20; i++ {
		post(t, h, "/hooks/pr", "pull_request", fmt.Sprintf("f%d", i), body, github("wrong", body))
	}
	if ds, _ := d.Store.Deliveries("pr", 1000); len(ds) != maxRejectsPerMinute {
		t.Errorf("%d rows, want %d", len(ds), maxRejectsPerMinute)
	}
	var l rejectLimit
	t0 := time.Now()
	for i := 0; i < maxRejectsPerMinute; i++ {
		l.allow(t0)
	}
	if ok, first := l.allow(t0); ok || !first {
		t.Errorf("over the cap: %v %v", ok, first)
	}
	if ok, first := l.allow(t0); ok || first {
		t.Errorf("second over the cap: %v %v", ok, first)
	}
	if ok, _ := l.allow(t0.Add(time.Minute)); !ok {
		t.Error("the next minute is refused")
	}
}

// A signed body that a job took counts once for bodyReplayWindow: a replay with a new
// delivery ID or a new event gets the first answer. A token delivery and cue fire have no
// signed body, so the same body goes through again.
func TestSignedBodyReplayIsADuplicate(t *testing.T) {
	clk := fakeClock(t, time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local))
	pr := prJob(50)
	pr.ItemID = ""
	pr.Params = nil
	pr.Trigger.Webhook.Params = nil
	pr.Trigger.Webhook.Events = []string{"pull_request", "push"}
	tok := prJob(50)
	tok.Name, tok.ItemID, tok.Params = "tok", "", nil
	tok.Trigger.Webhook.Params, tok.Trigger.Webhook.Signature = nil, job.SignatureToken
	d := testDaemon(t, hookConfig(t), pr, tok)
	h := d.hookHandler()
	body := []byte(`{"action":"opened","pull_request":{"number":12},"repository":{"full_name":"o/r"}}`)

	code, first := post(t, h, "/hooks/pr", "pull_request", "d1", body, github(hookSecret, body))
	if code != 202 || first.Item == "" {
		t.Fatalf("first: %d %+v", code, first)
	}
	for _, c := range []struct{ event, delivery string }{{"pull_request", "d2"}, {"push", "d3"}, {"pull_request", ""}} {
		code, res := post(t, h, "/hooks/pr", c.event, c.delivery, body, github(hookSecret, body))
		if code != 202 || !res.Duplicate || res.Item != first.Item {
			t.Errorf("replay %s %q: %d %+v", c.event, c.delivery, code, res)
		}
	}
	if items, _ := d.Store.Items("pr", nil, 10); len(items) != 1 {
		t.Errorf("%d items, want 1", len(items))
	}
	// After the window the body is new work again.
	clk.set(clk.now().Add(bodyReplayWindow + time.Minute))
	if code, res := post(t, h, "/hooks/pr", "pull_request", "d4", body, github(hookSecret, body)); code != 202 || res.Duplicate {
		t.Errorf("after the window: %d %+v", code, res)
	}

	token := func(r *http.Request) { r.Header.Set("X-Cue-Token", hookSecret) }
	for _, id := range []string{"t1", "t2"} {
		if code, res := post(t, h, "/hooks/tok", "pull_request", id, body, token); code != 202 || res.Duplicate {
			t.Errorf("token %s: %d %+v", id, code, res)
		}
	}
	for _, id := range []string{"f1", "f2"} {
		if res := d.Deliver("pr", HookRequest{Event: "pull_request", Delivery: id, Data: body, Source: "fire"}); res.Code != 202 || res.Duplicate {
			t.Errorf("fire %s: %+v", id, res)
		}
	}
	ds, _ := d.Store.Deliveries("pr", 20)
	var got []string
	for _, x := range ds {
		got = append(got, x.Status)
	}
	if want := "accepted accepted accepted duplicate duplicate duplicate accepted"; strings.Join(got, " ") != want {
		t.Errorf("delivery log = %q, want %q", strings.Join(got, " "), want)
	}
	if !strings.HasPrefix(ds[3].Detail, "the same body as an earlier delivery") {
		t.Errorf("detail %q", ds[3].Detail)
	}
}
