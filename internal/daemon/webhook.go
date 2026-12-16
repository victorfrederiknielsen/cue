package daemon

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// MaxHookBody is the largest webhook body that cue takes.
const MaxHookBody = 1 << 20

// Limits of the webhook listener.
const (
	// maxHookHeaderBytes caps the request line and the headers of a webhook request.
	maxHookHeaderBytes = 64 << 10
	// maxHookID caps the event name and the delivery ID of a delivery, in bytes.
	maxHookID = 200
	// maxRejectsPerMinute caps the rows that refused webhook requests write in one minute.
	maxRejectsPerMinute = 60
	// bodyReplayWindow is how long a signed body counts as taken by a job.
	bodyReplayWindow = 24 * time.Hour
)

// hookRefusalFloor is the shortest time from the start of a refused webhook request to its
// 404. Tests set it to 0.
var hookRefusalFloor = 100 * time.Millisecond

// HookRequest is one delivery for a job: from the webhook listener or from cue fire.
type HookRequest struct {
	Event    string          `json:"event"`
	Delivery string          `json:"delivery"`
	Data     json.RawMessage `json:"data"`
	Source   string          `json:"-"`
	// Signed is true when the listener checked an HMAC signature of the body: the github
	// and hmac modes, and the fan-out route. Deliver then refuses a replay of the body.
	Signed bool `json:"-"`
	// Repo is the repository of the forward entry that verified the delivery, from the
	// config. It is empty on the job route and for cue fire.
	Repo string `json:"-"`
}

// HookResult is what cue answers to a delivery.
type HookResult struct {
	Code      int    `json:"code"`
	Status    string `json:"status"`
	Detail    string `json:"detail,omitempty"`
	Item      string `json:"item,omitempty"`
	Source    string `json:"source,omitempty"`
	Delivery  string `json:"delivery,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

// serveWebhooks starts the webhook listener when the config names an address.
func (d *Daemon) serveWebhooks() (*http.Server, error) {
	d.mu.Lock()
	addr := d.cfg().Webhooks.Listen
	d.mu.Unlock()
	if addr == "" {
		return nil, nil
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if host, _, err := net.SplitHostPort(l.Addr().String()); err == nil {
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			d.logf("webhook listener on %s is not loopback-only; every job still needs its secret", l.Addr())
		}
	}
	srv := &http.Server{Handler: d.hookHandler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		MaxHeaderBytes: maxHookHeaderBytes}
	go srv.Serve(l)
	d.logf("webhook listener on http://%s/hooks/<job>", l.Addr())
	return srv, nil
}

// hookHandler serves POST /hooks/<job> and POST /hooks, and nothing else. An unknown job,
// a job without trigger.webhook, a missing secret, a bad signature, and every other path
// get the same 404, so a caller cannot learn which jobs exist.
func (d *Daemon) hookHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hooks/{job}", d.jobHook)
	mux.HandleFunc("POST /hooks", d.fanOut)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { hookRefuse(w, time.Now()) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The mux answers a path such as /hooks/../jobs/x with a redirect to its clean form.
		// A path that is not clean gets the 404 instead, and never reaches the mux.
		if r.URL.Path != path.Clean(r.URL.Path) {
			hookRefuse(w, time.Now())
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// jobHook serves POST /hooks/<job>. A refusal does the same work for every job name: one
// signature check and one rejected row.
func (d *Daemon) jobHook(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	name := r.PathValue("job")
	raw, ok := readHookBody(w, r)
	if !ok {
		return
	}
	req, ok := hookRequest(w, r, raw, "webhook")
	if !ok {
		return
	}
	var wh *job.Webhook
	if j, ok := d.Job(name); ok {
		wh = j.Trigger.Webhook
	}
	if wh == nil {
		VerifyHook(job.SignatureGitHub, "no job", r.Header, raw)
		d.logRejected("*", req, "no job with trigger.webhook: "+hookJobName(name))
		hookRefuse(w, start)
		return
	}
	secret, err := d.Secret(wh.Secret)
	if err != nil {
		d.logf("job %s: webhook refused: %v", name, err)
		d.logRejected(name, req, "the secret "+wh.Secret+" cannot be read")
		hookRefuse(w, start)
		return
	}
	if !VerifyHook(wh.Signature, secret, r.Header, raw) {
		d.logRejected(name, req, "bad signature ("+wh.Signature+")")
		hookRefuse(w, start)
		return
	}
	req.Signed = wh.Signature != job.SignatureToken
	hookReply(w, d.Deliver(name, req))
}

// hookJobName returns the job name of a refused request for its row: the name when it is a
// valid job name of at most 100 bytes, and a placeholder otherwise.
func hookJobName(name string) string {
	if len(name) <= 100 && job.ValidName(name) {
		return name
	}
	return "(not a valid job name)"
}

// readHookBody reads a request body of at most MaxHookBody bytes. It answers 413 or 400,
// and returns false, when it cannot.
func readHookBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxHookBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			hookReply(w, HookResult{Code: 413, Status: "too large", Detail: fmt.Sprintf("the body is over %d bytes", MaxHookBody)})
			return nil, false
		}
		hookReply(w, HookResult{Code: 400, Status: "bad request", Detail: err.Error()})
		return nil, false
	}
	return raw, true
}

// hookRequest reads the event and the delivery ID of a request. It answers 400, and
// returns false, when one of them fails CheckHookIDs. The check comes before the job
// lookup, so its answer is the same for every job.
func hookRequest(w http.ResponseWriter, r *http.Request, raw []byte, source string) (HookRequest, bool) {
	req := HookRequest{Event: hookEvent(r), Delivery: hookDelivery(r), Data: raw, Source: source}
	if err := CheckHookIDs(req.Event, req.Delivery); err != nil {
		hookReply(w, HookResult{Code: 400, Status: "bad request", Detail: err.Error()})
		return req, false
	}
	return req, true
}

// CheckHookIDs checks the event name and the delivery ID of a delivery: each is at most
// maxHookID bytes of printable ASCII.
func CheckHookIDs(event, delivery string) error {
	for _, f := range []struct{ name, v string }{{"event", event}, {"delivery ID", delivery}} {
		if len(f.v) > maxHookID {
			return fmt.Errorf("the %s is over %d bytes", f.name, maxHookID)
		}
		for i := 0; i < len(f.v); i++ {
			if c := f.v[i]; c < 0x20 || c > 0x7e {
				return fmt.Errorf("the %s holds a byte that is not printable ASCII", f.name)
			}
		}
	}
	return nil
}

// hookRefuse answers 404, no sooner than hookRefusalFloor after start, so the time of a
// refusal does not show which check refused the request.
func hookRefuse(w http.ResponseWriter, start time.Time) {
	if wait := hookRefusalFloor - time.Since(start); wait > 0 {
		time.Sleep(wait)
	}
	hookReply(w, HookResult{Code: 404, Status: "not found"})
}

// fanResult is the answer of POST /hooks for one job.
type fanResult struct {
	Job    string `json:"job"`
	Status string `json:"status"`
}

// fanOut serves POST /hooks: one delivery from the forwarder, for every job that takes it.
// It checks the forwarder secret once, then passes the delivery to Deliver for each job with
// trigger.webhook and a gate. Deliver applies the job's filters. Every refusal of the
// signature, and a daemon without webhooks.forward, get the 404 of the job route.
func (d *Daemon) fanOut(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	notFound := func() { hookRefuse(w, start) }
	raw, ok := readHookBody(w, r)
	if !ok {
		return
	}
	req, ok := hookRequest(w, r, raw, "forward")
	if !ok {
		return
	}
	if !d.forwardOn() {
		d.logRejected("*", req, "webhooks.forward is not set")
		notFound()
		return
	}
	root, err := d.forwardSecret()
	if err != nil {
		d.logf("forwarder secret: %v", err)
		d.logRejected("*", req, "the forwarder secret cannot be read")
		notFound()
		return
	}
	// The entry whose own secret verifies the delivery names its repository. Every entry is
	// checked, so the time does not show which one matched.
	var entry config.Forward
	verified := false
	for _, e := range d.forwardEntries() {
		if VerifyHook(job.SignatureGitHub, entrySecret(root, e.Repo), r.Header, raw) && !verified {
			entry, verified = e, true
		}
	}
	if !verified {
		d.logRejected("*", req, "bad signature (forwarder)")
		notFound()
		return
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var payload any
	if err := dec.Decode(&payload); err != nil || dec.More() {
		d.Store.LogDelivery(store.Delivery{Job: "*", Delivery: req.Delivery, Event: req.Event, Source: req.Source,
			Status: store.DeliveryRejected, Detail: "the body is not one JSON value", Code: 422})
		d.events.publish("checks", "*")
		hookReply(w, HookResult{Code: 422, Status: store.DeliveryRejected, Detail: "the body is not one JSON value"})
		return
	}
	// The payload repository is only a cross-check against the entry. A ping without a
	// repository passes. Every other mismatch gets the 404 of a bad signature, and the
	// detail holds no value of the payload.
	if name, present, valid := payloadRepo(payload); !valid || (!present && req.Event != "ping") || (present && !job.SameRepo(name, entry.Repo)) {
		d.logRejected("*", req, "repository does not match the forward entry")
		notFound()
		return
	}
	req.Repo = entry.Repo
	req.Signed = true
	// The forwarder sends a ping when it connects. It marks the entry as connected and goes
	// to no job.
	if req.Event == "ping" {
		d.fwdTouch(entry, func(s *fwdState) { s.connectedAt = time.Now() })
		hookReply(w, HookResult{Code: 200, Status: "ping"})
		return
	}
	d.fwdTouch(entry, func(s *fwdState) { s.lastDelivery = time.Now() })
	results := []fanResult{}
	took := false
	for _, name := range d.jobNames() {
		j, ok := d.Job(name)
		if !ok || j.Trigger.Webhook == nil || j.Gate == nil || !repoTakes(j.Trigger.Webhook.Repo, entry.Repo) {
			continue
		}
		res := d.Deliver(name, req)
		status := res.Status
		if res.Duplicate {
			status = store.DeliveryDuplicate
		} else if res.Code == 202 {
			took = true
		}
		results = append(results, fanResult{Job: name, Status: status})
	}
	if len(results) == 0 {
		d.Store.LogDelivery(store.Delivery{Job: "*", Delivery: req.Delivery, Event: req.Event, Source: req.Source,
			Status: store.DeliveryUnrouted, Detail: "no job for " + entry.Repo, Code: 200, Repo: entry.Repo})
		d.events.publish("checks", "*")
	}
	code := 200
	if took {
		code = 202
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(results)
}

// payloadRepo reads repository.full_name of a decoded payload. present is false when the
// payload has no repository key. valid is false when the repository is not an object with a
// string full_name.
func payloadRepo(payload any) (name string, present, valid bool) {
	m, _ := payload.(map[string]any)
	r, has := m["repository"]
	if !has {
		return "", false, true
	}
	rm, ok := r.(map[string]any)
	if !ok {
		return "", true, false
	}
	name, ok = rm["full_name"].(string)
	return name, true, ok
}

func hookReply(w http.ResponseWriter, res HookResult) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Code)
	json.NewEncoder(w).Encode(res)
}

func hookEvent(r *http.Request) string {
	for _, h := range []string{"X-GitHub-Event", "X-Cue-Event"} {
		if v := r.Header.Get(h); v != "" {
			return v
		}
	}
	return ""
}

func hookDelivery(r *http.Request) string {
	for _, h := range []string{"X-GitHub-Delivery", "X-Cue-Delivery", "Idempotency-Key"} {
		if v := r.Header.Get(h); v != "" {
			return v
		}
	}
	return ""
}

// VerifyHook checks a request's signature or token with constant-time compares.
//   - github: X-Hub-Signature-256 is sha256=<hex HMAC-SHA256 of the body>.
//   - hmac:   X-Cue-Signature is the same, with or without the sha256= prefix.
//   - token:  Authorization is Bearer <secret>, or X-Cue-Token is the secret.
func VerifyHook(mode, secret string, h http.Header, body []byte) bool {
	if secret == "" {
		return false
	}
	switch mode {
	case job.SignatureGitHub, job.SignatureHMAC:
		header := "X-Hub-Signature-256"
		if mode == job.SignatureHMAC {
			header = "X-Cue-Signature"
		}
		got := h.Get(header)
		if mode == job.SignatureGitHub && !strings.HasPrefix(got, "sha256=") {
			return false
		}
		sig, err := hex.DecodeString(strings.TrimPrefix(got, "sha256="))
		if err != nil || len(sig) == 0 {
			return false
		}
		m := hmac.New(sha256.New, []byte(secret))
		m.Write(body)
		return hmac.Equal(sig, m.Sum(nil))
	case job.SignatureToken:
		got := h.Get("X-Cue-Token")
		if a := h.Get("Authorization"); got == "" && strings.HasPrefix(a, "Bearer ") {
			got = strings.TrimPrefix(a, "Bearer ")
		}
		return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
	}
	return false
}

// SignHook returns the sha256=<hex> signature of a body, as GitHub sends it.
func SignHook(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// rejectLimit counts the rows of refused webhook requests in the current minute.
type rejectLimit struct {
	mu    sync.Mutex
	start time.Time
	n     int
}

// allow reports whether a refused request may write its row: at most maxRejectsPerMinute
// rows a minute. first is true for the first request over the cap in a minute.
func (l *rejectLimit) allow(now time.Time) (ok, first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.start) >= time.Minute || now.Before(l.start) {
		l.start, l.n = now, 0
	}
	l.n++
	return l.n <= maxRejectsPerMinute, l.n == maxRejectsPerMinute+1
}

// logRejected writes the row of a refused webhook request, within the cap of rejectLimit.
func (d *Daemon) logRejected(name string, req HookRequest, why string) {
	ok, first := d.rejects.allow(time.Now())
	if first {
		d.logf("webhook: over %d refused requests in a minute; no more rows for them this minute", maxRejectsPerMinute)
	}
	if !ok {
		return
	}
	d.Store.LogDelivery(store.Delivery{Job: name, Delivery: req.Delivery, Event: req.Event, Source: req.Source,
		Status: store.DeliveryRejected, Detail: why, Code: 404})
	d.events.publish("checks", name)
}

// Deliver takes one checked delivery for a job. A job with a gate stores it for the
// gate's next check; a job without one stores an item from it at once. A paused job, or
// one on hold, still takes deliveries: they wait until it runs again.
func (d *Daemon) Deliver(name string, req HookRequest) HookResult {
	d.hookMu.Lock()
	defer d.hookMu.Unlock()
	j, ok := d.Job(name)
	if !ok || j.Trigger.Webhook == nil {
		return HookResult{Code: 404, Status: "not found", Detail: "job " + name + " has no trigger.webhook"}
	}
	if prev, ok := d.Store.DeliveryByID(name, req.Delivery); ok {
		res := HookResult{Code: prev.Code, Status: prev.Status, Detail: prev.Detail, Item: prev.Item, Delivery: req.Delivery, Duplicate: true}
		d.Store.LogDelivery(store.Delivery{Job: name, Delivery: req.Delivery, Event: req.Event, Source: req.Source,
			Status: store.DeliveryDuplicate, Detail: fmt.Sprintf("already %s", prev.Status), Item: prev.Item, Code: prev.Code})
		d.events.publish("checks", name)
		return res
	}
	// A signed body that the job took counts once: a replay with a new delivery ID or a new
	// event, which the signature does not cover, gets the first answer.
	hash := ""
	if req.Signed {
		sum := sha256.Sum256(req.Data)
		hash = hex.EncodeToString(sum[:])
		if prev, ok := d.Store.DeliveryByBody(name, hash, store.Now().Add(-bodyReplayWindow)); ok {
			res := HookResult{Code: prev.Code, Status: prev.Status, Detail: prev.Detail, Item: prev.Item, Delivery: req.Delivery, Duplicate: true}
			d.Store.LogDelivery(store.Delivery{Job: name, Delivery: req.Delivery, Event: req.Event, Source: req.Source,
				Status: store.DeliveryDuplicate, Detail: fmt.Sprintf("the same body as an earlier delivery, already %s", prev.Status),
				Item: prev.Item, Code: prev.Code, Repo: req.Repo})
			d.events.publish("checks", name)
			return res
		}
	}
	res := d.deliver(j, req)
	res.Delivery = req.Delivery
	row := store.Delivery{Job: name, Delivery: req.Delivery, Event: req.Event, Source: req.Source,
		Status: res.Status, Detail: res.Detail, Item: res.Item, Code: res.Code, Repo: req.Repo, BodyHash: hash}
	if res.Status != store.DeliveryQueueFull && res.Status != store.DeliveryRejected {
		row.Body = req.Data
	}
	d.Store.LogDelivery(row)
	d.events.publish("checks", name)
	if res.Item != "" {
		d.events.publish("items", name)
		d.poke()
	}
	return res
}

func (d *Daemon) deliver(j *job.Job, req HookRequest) HookResult {
	wh := j.Trigger.Webhook
	dec := json.NewDecoder(strings.NewReader(string(req.Data)))
	dec.UseNumber()
	var payload any
	if err := dec.Decode(&payload); err != nil || dec.More() {
		return HookResult{Code: 422, Status: store.DeliveryRejected, Detail: "the body is not one JSON value"}
	}
	if wh.Repo != "" && req.Source != "fire" {
		have := req.Repo
		if have == "" {
			if name, _, _ := payloadRepo(payload); name != "" {
				have = name
			}
		}
		if !job.RepoMatch(wh.Repo, have) {
			return HookResult{Code: 200, Status: store.DeliveryFiltered, Detail: "repository is not " + wh.Repo}
		}
	}
	if ok, why := wh.Match(req.Event, payload); !ok {
		return HookResult{Code: 200, Status: store.DeliveryFiltered, Detail: why}
	}
	ready := d.Store.ReadyCount(j.Name)
	if j.Gate != nil {
		pending := d.Store.PendingDeliveries(j.Name)
		if ready+pending >= j.Limit.MaxQueue {
			return HookResult{Code: 429, Status: store.DeliveryQueueFull,
				Detail: fmt.Sprintf("%d ready items and %d waiting deliveries; limit.max_queue is %d", ready, pending, j.Limit.MaxQueue)}
		}
		return HookResult{Code: 202, Status: store.DeliveryPending, Detail: "waits for the gate"}
	}
	params, err := wh.ParamsFrom(payload)
	if err == nil {
		err = j.CheckParams(params)
	}
	if err != nil {
		return HookResult{Code: 422, Status: store.DeliveryRejected, Detail: err.Error()}
	}
	var src, title, key string
	if len(j.Params) > 0 {
		src, err = renderItemID(j.ItemID, j.Vars, params)
		if err != nil {
			return HookResult{Code: 422, Status: store.DeliveryRejected, Detail: err.Error()}
		}
		title, key = src, j.KeyFor(params)
	} else {
		// Without params, every delivery is new work. The sender's delivery ID names it,
		// so a retry finds the same item.
		id := req.Delivery
		if id == "" {
			b := make([]byte, 4)
			rand.Read(b)
			id = fmt.Sprintf("%d-%s", time.Now().Unix(), hex.EncodeToString(b))
		}
		src, key = "webhook:"+id, j.KeyFor(nil)
		title = strings.TrimSpace("webhook " + req.Event)
	}
	if it, err := d.Store.ItemBySource(j.Name, src); err == nil {
		return HookResult{Code: 200, Status: store.DeliveryKnown, Detail: "item is already " + it.Status, Item: it.ID, Source: src}
	}
	if ready >= j.Limit.MaxQueue {
		return HookResult{Code: 429, Status: store.DeliveryQueueFull, Detail: fmt.Sprintf("%d ready items; limit.max_queue is %d", ready, j.Limit.MaxQueue)}
	}
	data, _ := json.Marshal(map[string]any{"params": params,
		"webhook": map[string]any{"event": req.Event, "delivery": req.Delivery, "payload": json.RawMessage(req.Data)}})
	cur, v := d.Store.Cursor(j.Name)
	c, err := d.Store.CommitGateQueueRevisions(j.Name, v, cur, []store.GateItem{{ID: src, Title: title, Key: key, Data: data}}, nil, key, j.Limit.MaxQueue, j.Limit.Revisions())
	if err != nil {
		return HookResult{Code: 503, Status: store.DeliveryFailed, Detail: err.Error()}
	}
	if c.Deferred > 0 {
		return HookResult{Code: 429, Status: store.DeliveryQueueFull, Detail: fmt.Sprintf("limit.max_queue is %d", j.Limit.MaxQueue)}
	}
	it, _ := d.Store.ItemBySource(j.Name, src)
	return HookResult{Code: 202, Status: store.DeliveryAccepted, Detail: "new item", Item: it.ID, Source: src}
}
