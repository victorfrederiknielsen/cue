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
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Tests of the routing by repository (docs/specs/cue-45.md): one secret for each forward
// entry, the cross-check of the payload, trigger.webhook.repo, and the down state.

// routeDaemon is a daemon with the entries kit/a and kit/b, and one gate job for each. The
// job "any" has no repo.
func routeDaemon(t *testing.T) (*Daemon, http.Handler) {
	t.Helper()
	cfg := pushConfig(t)
	cfg.Webhooks.Forward = []config.Forward{{Repo: "kit/a"}, {Repo: "kit/b"}}
	a, _ := pushJob(t, "job-a", "push")
	a.Trigger.Webhook.Repo = "kit/a"
	b, _ := pushJob(t, "job-b", "push")
	b.Trigger.Webhook.Repo = "kit/b"
	any, _ := pushJob(t, "job-any", "push")
	d := testDaemon(t, cfg, a, b, any)
	d.fwd = []*fwdState{{entry: cfg.Webhooks.Forward[0], running: true}, {entry: cfg.Webhooks.Forward[1], running: true}}
	return d, d.hookHandler()
}

func repoBody(t *testing.T, repo any) []byte {
	t.Helper()
	m := map[string]any{"ref": "refs/heads/main", "after": bodySeq.Add(1)}
	if repo != nil {
		m["repository"] = repo
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func nameBody(t *testing.T, name string) []byte {
	t.Helper()
	return repoBody(t, map[string]any{"full_name": name})
}

// rawPost posts to path and returns the status code and the exact body bytes.
func rawPost(h http.Handler, path, event, delivery string, body []byte, secret string) (int, string) {
	r := httptest.NewRequest("POST", path, bytes.NewReader(body))
	r.Header.Set("X-GitHub-Event", event)
	r.Header.Set("X-GitHub-Delivery", delivery)
	r.Header.Set("X-Hub-Signature-256", SignHook(secret, body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestEntrySecret(t *testing.T) {
	a, b := entrySecret("root", "kit/a"), entrySecret("root", "kit/b")
	if a == "" || a == b || a == "root" {
		t.Errorf("secrets: %q %q", a, b)
	}
	if entrySecret("root", "Kit/A") != a {
		t.Error("a case variant gives another secret")
	}
	if entrySecret("other", "kit/a") == a {
		t.Error("the root secret does not change the entry secret")
	}
	if entrySecret("root", "kit/..") != "" || entrySecret("root", "Kit/a") != "" {
		t.Error("a name without a key got a secret")
	}
}

// A delivery for A starts no gate of a job for B.
func TestRoutingIsolatesRepositories(t *testing.T) {
	d, h := routeDaemon(t)
	// A scheduled job with no check yet is due. Move the next check of job-b away, so that
	// only a delivery can make its gate due.
	d.Store.SetNextCheck("job-b", time.Now().Add(24*time.Hour).Unix(), 0)
	code, body := rawPost(h, "/hooks", "push", "d1", nameBody(t, "kit/a"), entrySecretOf(t, d, "kit/a"))
	if code != 202 {
		t.Fatalf("code %d %s", code, body)
	}
	var list []fanResult
	json.Unmarshal([]byte(body), &list)
	got := map[string]string{}
	for _, r := range list {
		got[r.Job] = r.Status
	}
	if len(got) != 2 || got["job-a"] != "pending" || got["job-any"] != "pending" {
		t.Errorf("answers = %q", statuses(list))
	}
	if d.Store.PendingDeliveries("job-b") != 0 || d.Store.PendingDeliveries("job-a") != 1 || d.Store.PendingDeliveries("job-any") != 1 {
		t.Errorf("pending: a=%d b=%d any=%d", d.Store.PendingDeliveries("job-a"), d.Store.PendingDeliveries("job-b"), d.Store.PendingDeliveries("job-any"))
	}
	if due, _ := d.dueGate("job-b", time.Now()); due {
		t.Error("the gate of job-b is due")
	}
	if rows, _ := d.Store.Deliveries("job-a", 10); len(rows) != 1 || rows[0].Repo != "kit/a" {
		t.Errorf("job-a rows = %+v", rows)
	}
	if rows, _ := d.Store.Deliveries("job-b", 10); len(rows) != 0 {
		t.Errorf("job-b has rows: %+v", rows)
	}
}

// A case variant of the entry name in the payload passes, and the row holds the config value.
func TestRoutingStoresTheConfigValue(t *testing.T) {
	d, h := routeDaemon(t)
	if code, body := rawPost(h, "/hooks", "push", "d1", nameBody(t, "KIT/A"), entrySecretOf(t, d, "kit/a")); code != 202 {
		t.Fatalf("code %d %s", code, body)
	}
	rows, _ := d.Store.Deliveries("job-a", 10)
	if len(rows) != 1 || rows[0].Repo != "kit/a" {
		t.Errorf("rows = %+v", rows)
	}
}

// Every refusal of POST /hooks gets the same 404 with the same bytes, stores no delivery for
// a job, and logs a detail without the payload value.
func TestRoutingAttackInputs(t *testing.T) {
	d, h := routeDaemon(t)
	root, _ := d.forwardSecret()
	secretA := entrySecretOf(t, d, "kit/a")
	_, want := rawPost(h, "/hooks", "push", "ref", nameBody(t, "kit/a"), "wrong-secret")
	if !strings.Contains(want, "not found") {
		t.Fatalf("reference answer = %q", want)
	}
	long := "kit/" + strings.Repeat("z", 296)
	cases := []struct {
		name   string
		body   []byte
		secret string
	}{
		{"A secret, payload claims B", nameBody(t, "kit/b"), secretA},
		{"root secret", nameBody(t, "kit/a"), root},
		{"B secret, payload claims A", nameBody(t, "kit/a"), entrySecretOf(t, d, "kit/b")},
		{"repository missing", repoBody(t, nil), secretA},
		{"repository a number", repoBody(t, 7), secretA},
		{"repository a string", repoBody(t, "kit/a"), secretA},
		{"repository an object without name", repoBody(t, map[string]any{}), secretA},
		{"repository null", []byte(`{"repository":null}`), secretA},
		{"full_name a number", repoBody(t, map[string]any{"full_name": 5}), secretA},
		{"full_name null", repoBody(t, map[string]any{"full_name": nil}), secretA},
		{"full_name with dots", nameBody(t, "kit/../b"), secretA},
		{"full_name with a newline", nameBody(t, "kit/a\n"), secretA},
		{"full_name with the Kelvin sign", nameBody(t, "Kit/a"), secretA},
		{"full_name with a full-width slash", nameBody(t, "kit／a"), secretA},
		{"full_name of 300 bytes", nameBody(t, long), secretA},
	}
	for i, c := range cases {
		code, got := rawPost(h, "/hooks", "push", "atk-"+string(rune('a'+i)), c.body, c.secret)
		if code != 404 || got != want {
			t.Errorf("%s: %d %q, want 404 %q", c.name, code, got, want)
		}
	}
	for _, name := range []string{"job-a", "job-b", "job-any"} {
		if n := d.Store.PendingDeliveries(name); n != 0 {
			t.Errorf("%s has %d pending deliveries", name, n)
		}
	}
	rows, _ := d.Store.Deliveries("*", 100)
	if len(rows) != len(cases)+1 {
		t.Errorf("%d rows, want %d", len(rows), len(cases)+1)
	}
	for _, r := range rows {
		if r.Status != store.DeliveryRejected || r.Code != 404 {
			t.Errorf("row %+v", r)
		}
		if r.Detail != "bad signature (forwarder)" && r.Detail != "repository does not match the forward entry" {
			t.Errorf("detail %q", r.Detail)
		}
	}
}

// A ping may have no repository. A ping with a repository of another entry is refused.
func TestRoutingPing(t *testing.T) {
	d, h := routeDaemon(t)
	secretA := entrySecretOf(t, d, "kit/a")
	if code, body := rawPost(h, "/hooks", "ping", "p1", []byte(`{"zen":"hi"}`), secretA); code != 200 || !strings.Contains(body, "ping") {
		t.Errorf("ping without a repository: %d %q", code, body)
	}
	if code, _ := rawPost(h, "/hooks", "ping", "p2", repoBody(t, map[string]any{"full_name": "kit/b"}), secretA); code != 404 {
		t.Errorf("ping that claims B: %d", code)
	}
	v := d.forwardStatus(time.Now())
	if v.Entries[0].ConnectedAt == 0 || v.Entries[1].ConnectedAt != 0 {
		t.Errorf("connected_at = %d %d", v.Entries[0].ConnectedAt, v.Entries[1].ConnectedAt)
	}
}

// A delivery touches only the entry that signed it. No entry gets the touch of an unknown one.
func TestRoutingTouchesOnlyTheEntry(t *testing.T) {
	d, h := routeDaemon(t)
	rawPost(h, "/hooks", "push", "d1", nameBody(t, "kit/b"), entrySecretOf(t, d, "kit/b"))
	v := d.forwardStatus(time.Now())
	if v.Entries[0].LastDelivery != 0 || v.Entries[1].LastDelivery == 0 {
		t.Errorf("last_delivery_at = %d %d", v.Entries[0].LastDelivery, v.Entries[1].LastDelivery)
	}
	rawPost(h, "/hooks", "push", "d2", nameBody(t, "kit/zzz"), "wrong-secret")
	rawPost(h, "/hooks", "push", "d3", nameBody(t, "kit/zzz"), entrySecretOf(t, d, "kit/a"))
	if v := d.forwardStatus(time.Now()); v.Entries[0].LastDelivery != 0 {
		t.Error("a refused delivery touched an entry")
	}
}

// A verified delivery that no job takes writes one row with the job "*".
func TestRoutingUnrouted(t *testing.T) {
	cfg := pushConfig(t)
	cfg.Webhooks.Forward = []config.Forward{{Repo: "kit/a"}, {Repo: "kit/b"}}
	b, _ := pushJob(t, "job-b", "push")
	b.Trigger.Webhook.Repo = "kit/b"
	d := testDaemon(t, cfg, b)
	h := d.hookHandler()
	code, body := rawPost(h, "/hooks", "push", "u1", nameBody(t, "kit/a"), entrySecretOf(t, d, "kit/a"))
	if code != 200 || strings.TrimSpace(body) != "[]" {
		t.Errorf("answer %d %q", code, body)
	}
	rows, _ := d.Store.Deliveries("*", 10)
	if len(rows) != 1 || rows[0].Status != store.DeliveryUnrouted || rows[0].Repo != "kit/a" || rows[0].Detail != "no job for kit/a" {
		t.Errorf("rows = %+v", rows)
	}
	if d.Store.PendingDeliveries("job-b") != 0 {
		t.Error("job-b got the delivery")
	}
}

// A job with repo filters a payload of another repository on POST /hooks/{job}. cue fire
// still reaches it.
func TestJobRouteChecksTheRepository(t *testing.T) {
	cfg := hookConfig(t)
	cfg.Webhooks.Listen = "127.0.0.1:7460"
	j, _ := pushJob(t, "kit-job", "push")
	j.Trigger.Webhook.Secret = "hook"
	j.Trigger.Webhook.Repo = "kit/a"
	d := testDaemon(t, cfg, j)
	h := d.hookHandler()
	sign := func(body []byte) func(*http.Request) { return github(hookSecret, body) }

	other := nameBody(t, "kit/b")
	code, res := post(t, h, "/hooks/kit-job", "push", "j1", other, sign(other))
	if code != 200 || res.Status != store.DeliveryFiltered || res.Detail != "repository is not kit/a" {
		t.Errorf("payload of kit/b: %d %+v", code, res)
	}
	for i, body := range [][]byte{repoBody(t, nil), repoBody(t, 3), []byte(`{"repository":{"full_name":7}}`)} {
		if code, res := post(t, h, "/hooks/kit-job", "push", "j-x"+string(rune('a'+i)), body, sign(body)); code != 200 || res.Status != store.DeliveryFiltered {
			t.Errorf("body %s: %d %+v", body, code, res)
		}
	}
	if d.Store.PendingDeliveries("kit-job") != 0 {
		t.Error("a filtered delivery is pending")
	}
	same := nameBody(t, "Kit/A")
	if code, res := post(t, h, "/hooks/kit-job", "push", "j2", same, sign(same)); code != 202 || res.Status != store.DeliveryPending {
		t.Errorf("payload of kit/a: %d %+v", code, res)
	}
	rows, _ := d.Store.Deliveries("kit-job", 20)
	for _, r := range rows {
		if r.Repo != "" {
			t.Errorf("a job-route row has repo %q", r.Repo)
		}
	}
	fired := d.Deliver("kit-job", HookRequest{Event: "push", Delivery: "f1", Data: other, Source: "fire"})
	if fired.Code != 202 || fired.Status != store.DeliveryPending {
		t.Errorf("cue fire: %+v", fired)
	}
}

// A job with repo owner/* takes a payload of every repository of the owner, and filters the rest.
func TestJobRouteTakesAnOwnerWildcard(t *testing.T) {
	cfg := hookConfig(t)
	cfg.Webhooks.Listen = "127.0.0.1:7460"
	j, _ := pushJob(t, "kit-job", "push")
	j.Trigger.Webhook.Secret = "hook"
	j.Trigger.Webhook.Repo = "kit/*"
	d := testDaemon(t, cfg, j)
	h := d.hookHandler()
	sign := func(body []byte) func(*http.Request) { return github(hookSecret, body) }

	for i, name := range []string{"kit/a", "KIT/b-2"} {
		body := nameBody(t, name)
		if code, res := post(t, h, "/hooks/kit-job", "push", "w"+string(rune('a'+i)), body, sign(body)); code != 202 || res.Status != store.DeliveryPending {
			t.Errorf("payload of %s: %d %+v", name, code, res)
		}
	}
	for i, name := range []string{"kits/a", "other/kit", "kit/.."} {
		body := nameBody(t, name)
		if code, res := post(t, h, "/hooks/kit-job", "push", "x"+string(rune('a'+i)), body, sign(body)); code != 200 || res.Status != store.DeliveryFiltered {
			t.Errorf("payload of %s: %d %+v", name, code, res)
		}
	}
}

// A job without repo takes every repository, as before.
func TestJobWithoutRepoTakesEveryRepository(t *testing.T) {
	d, h := routeDaemon(t)
	for i, repo := range []string{"kit/a", "kit/b"} {
		if code, body := rawPost(h, "/hooks", "push", "any-"+string(rune('a'+i)), nameBody(t, repo), entrySecretOf(t, d, repo)); code != 202 {
			t.Fatalf("%s: %d %s", repo, code, body)
		}
	}
	if n := d.Store.PendingDeliveries("job-any"); n != 2 {
		t.Errorf("job-any has %d pending deliveries", n)
	}
}

// When the forwarder of A exits, job-b is not down and its next check does not move.
func TestRoutingDownStateIsPerRepository(t *testing.T) {
	d, _ := routeDaemon(t)
	jb, _ := d.Job("job-b")
	ja, _ := d.Job("job-a")
	jany, _ := d.Job("job-any")
	d.fwd[0].running = false
	if d.forwarderDown(jb) {
		t.Error("job-b is down because the forwarder of A exited")
	}
	if !d.forwarderDown(ja) || !d.forwarderDown(jany) {
		t.Error("job-a and job-any are not down")
	}
	far := time.Now().Add(30 * time.Minute).Unix()
	for _, n := range []string{"job-a", "job-b", "job-any"} {
		d.Store.SetNextCheck(n, far, 0)
	}
	d.capNextChecks(5*time.Minute, "Kit/A")
	limit := time.Now().Add(5 * time.Minute).Unix()
	for _, n := range []string{"job-a", "job-any"} {
		if js, _ := d.Store.Job(n); js.NextCheck > limit {
			t.Errorf("%s next check is %ds away", n, js.NextCheck-time.Now().Unix())
		}
	}
	if js, _ := d.Store.Job("job-b"); js.NextCheck != far {
		t.Error("the next check of job-b moved")
	}
}

// A new daemon on the same store shows the last delivery of each entry. The memory value of
// a running forwarder wins over the store.
func TestForwardStatusSurvivesRestart(t *testing.T) {
	d, h := routeDaemon(t)
	if code, body := rawPost(h, "/hooks", "push", "r1", nameBody(t, "kit/a"), entrySecretOf(t, d, "kit/a")); code != 202 {
		t.Fatalf("code %d %s", code, body)
	}
	rows, _ := d.Store.Deliveries("job-a", 10)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	at := rows[0].At

	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20,
		Webhooks: config.Webhooks{Listen: "127.0.0.1:7460", Forward: []config.Forward{{Repo: "kit/a"}, {Repo: "kit/b"}}}}
	d2 := testDaemon(t, cfg)
	d2.Store = d.Store
	d2.fwd = []*fwdState{{entry: cfg.Webhooks.Forward[0], running: true}, {entry: cfg.Webhooks.Forward[1], running: true}}
	v := d2.forwardStatus(time.Now())
	if v.Entries[0].LastDelivery != at || v.Entries[1].LastDelivery != 0 {
		t.Errorf("last_delivery_at = %d %d, want %d 0", v.Entries[0].LastDelivery, v.Entries[1].LastDelivery, at)
	}

	mem := time.Unix(at+100, 0)
	d2.fwd[0].lastDelivery = mem
	if v := d2.forwardStatus(time.Now()); v.Entries[0].LastDelivery != mem.Unix() {
		t.Errorf("memory value lost: %d, want %d", v.Entries[0].LastDelivery, mem.Unix())
	}
}

// A delivery every 5 seconds for an hour for A leaves B alone: B's check starts at once, and
// neither job has a delivery with the status queue full.
func TestBusyRepositoryLeavesQuietOne(t *testing.T) {
	d, h := routeDaemon(t)
	d.Store.SetPaused("job-any", true)
	t0 := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)
	clk := fakeClock(t, t0)
	for _, n := range []string{"job-a", "job-b"} {
		d.Store.SetNextCheck(n, t0.Add(24*time.Hour).Unix(), 0)
	}
	secretA := entrySecretOf(t, d, "kit/a")
	for i := 0; i < 720; i++ {
		now := t0.Add(time.Duration(i) * 5 * time.Second)
		clk.set(now)
		if code, _, _ := fanPost(t, h, "push", fmt.Sprintf("flood-%d", i), nameBody(t, "kit/a"), secretA); code != 202 {
			t.Fatalf("delivery %d: %d", i, code)
		}
		if due, _ := d.dueGate("job-a", now); due {
			d.mu.Lock()
			d.gating["job-a"] = true
			d.mu.Unlock()
			d.runCheck("job-a", "webhook", false, false, store.ManualNone)
		}
	}
	end := t0.Add(time.Hour)
	clk.set(end)
	if code, _, _ := fanPost(t, h, "push", "quiet-1", nameBody(t, "kit/b"), entrySecretOf(t, d, "kit/b")); code != 202 {
		t.Fatalf("delivery for kit/b: %d", code)
	}
	if due, _ := d.dueGate("job-b", end); !due {
		t.Fatal("the gate of job-b is not due")
	}
	cs := startCheck(t, d, "job-b", 1, end)
	if cs[0].Trigger != "webhook" || cs[0].Announced != 1 {
		t.Errorf("check of job-b = %+v", cs[0])
	}
	for _, n := range []string{"job-a", "job-b"} {
		rows, _ := d.Store.Deliveries(n, 5000)
		for _, r := range rows {
			if r.Status == store.DeliveryQueueFull {
				t.Fatalf("%s has a delivery with status %q: %+v", n, r.Status, r)
			}
		}
	}
	if rows, _ := d.Store.Deliveries("job-b", 10); len(rows) != 1 || rows[0].Status != store.DeliveryAccepted {
		t.Errorf("job-b rows = %+v", rows)
	}
}

// A gate input holds the repo of a delivery from a forward entry. A delivery of cue fire and a
// delivery on the job route have none.
func TestGateInputHasRepo(t *testing.T) {
	d, h := routeDaemon(t)
	ja, _ := d.Job("job-a")
	in := filepath.Join(ja.Cwd, "in.json")
	check := func() {
		t.Helper()
		d.mu.Lock()
		d.gating["job-a"] = true
		d.mu.Unlock()
		if res := d.runCheck("job-a", "webhook", false, false, store.ManualNone); res.Error != "" {
			t.Fatal(res.Error)
		}
	}
	if code, body := rawPost(h, "/hooks", "push", "g1", nameBody(t, "KIT/A"), entrySecretOf(t, d, "kit/a")); code != 202 {
		t.Fatalf("code %d %s", code, body)
	}
	check()
	fired := d.Deliver("job-a", HookRequest{Event: "push", Delivery: "f1", Data: nameBody(t, "kit/a"), Source: "fire"})
	if fired.Code != 202 {
		t.Fatalf("cue fire: %+v", fired)
	}
	check()
	// The job route takes a delivery that the job's own secret signs. It has no forward entry.
	t.Setenv("CUE_TEST_ROUTE_SECRET", "job-route-secret")
	cfg := d.cfg()
	cfg.Secrets = map[string]config.SecretSource{"github-hook": {Ref: "env:CUE_TEST_ROUTE_SECRET"}}
	d.setCfg(cfg)
	if code, body := rawPost(h, "/hooks/job-a", "push", "j1", nameBody(t, "kit/a"), "job-route-secret"); code != 202 {
		t.Fatalf("job route: %d %s", code, body)
	}
	check()

	raw, _ := os.ReadFile(in)
	var lines [][]byte
	for _, l := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(l)) > 0 {
			lines = append(lines, l)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("the gate ran %d times", len(lines))
	}
	var first gate.Input
	json.Unmarshal(lines[0], &first)
	if len(first.Trigger.Events) != 1 || first.Trigger.Events[0].Repo != "kit/a" {
		t.Errorf("first events = %+v", first.Trigger.Events)
	}
	for i, name := range []string{"cue fire", "job route"} {
		var got gate.Input
		json.Unmarshal(lines[i+1], &got)
		if len(got.Trigger.Events) != 1 || got.Trigger.Events[0].Repo != "" || bytes.Contains(lines[i+1], []byte(`"repo"`)) {
			t.Errorf("%s input = %s", name, lines[i+1])
		}
	}
}

// A job without repo takes every entry. A job with repo takes the entries with its key.
func TestRepoTakes(t *testing.T) {
	for _, c := range []struct {
		job, entry string
		want       bool
	}{
		{"", "kit/a", true},
		{"kit/a", "KIT/A", true},
		{"kit/a", "kit/b", false},
		{"kit/a", "", false},
		{"", "", true},
		{"Kit/a", "kit/a", false},
	} {
		if got := repoTakes(c.job, c.entry); got != c.want {
			t.Errorf("repoTakes(%q, %q) = %v", c.job, c.entry, got)
		}
	}
}
