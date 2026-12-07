package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

const describe2 = `{"version":2,"kit":4,"hooks":["check"],"hash":"HASH",
 "types":{"vars":{"type":"object","properties":{},"additionalProperties":false},
          "cursor":{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"],"additionalProperties":false},
          "data":{"type":"object","properties":{"url":{"type":"string"}},"required":["url"],"additionalProperties":false}}}`

// gate2Job is a job with a protocol 2 command gate: it saves each request as req-<n>.json
// and prints reply-<n>.json, or reply.json.
func gate2Job(t *testing.T) (*job.Job, string) {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "describe.json"), []byte(strings.Replace(describe2, "HASH", "h1", 1)), 0o644)
	script := filepath.Join(dir, "gate")
	os.WriteFile(script, []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then cat "$D/describe.json"; exit 0; fi
n=$(( $(cat "$D/n" 2>/dev/null || echo 0) + 1 )); echo $n > "$D/n"
cat > "$D/req-$n.json"
[ -n "$GATE_TOKEN" ] || { echo "no token" >&2; exit 1; }
if [ -f "$D/reply-$n.json" ]; then cat "$D/reply-$n.json"; else cat "$D/reply.json"; fi
`), 0o755)
	j := &job.Job{Name: "g2-" + filepath.Base(dir), Cwd: dir, Trigger: job.Trigger{Every: job.Duration(time.Minute)},
		Gate:  &job.Gate{Command: []string{script}, Protocol: 2, Env: []string{"GATE_TOKEN"}, Timeout: job.Duration(10 * time.Second)},
		Limit: job.Limit{MaxRuns: 1, MaxItems: 20, MaxQueue: 50, Priority: "normal"}}
	return j, dir
}

func reqOf(t *testing.T, dir string, n int) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "req-"+string(rune('0'+n))+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	return m
}

func TestProtocol2Check(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	write := func(n, s string) { os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644) }

	write("reply-1.json", `{"version":2,"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}],"gone":[],"cursor":{"n":1},"summary":"1 new"}`)
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check 1: %s %s", res.Error, res.Stderr)
	}
	if c := reqOf(t, dir, 1)["cursor"]; string(c) != "null" {
		t.Fatalf("the first check got cursor %s", c)
	}
	it, err := d.Store.ItemBySource(j.Name, "a")
	if err != nil || it.Types != "h1" || it.Status != store.Ready {
		t.Fatalf("item = %+v, %v", it, err)
	}

	// A reply without a cursor keeps the stored one. The open item comes with its data.
	write("reply-2.json", `{"version":2,"types":"h1","items":[],"gone":[]}`)
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check 2: %s", res.Error)
	}
	r2 := reqOf(t, dir, 2)
	if string(r2["cursor"]) != `{"n":1}` || !strings.Contains(string(r2["open"]), `"data":{"url":"u"}`) || !strings.Contains(string(r2["open"]), `"types":"h1"`) {
		t.Fatalf("check 2 request = %s / %s", r2["cursor"], r2["open"])
	}
	if c, _, _, ty := d.Store.CursorState(j.Name); string(c) != `{"n":1}` || ty != "h1" {
		t.Fatalf("cursor = %s (%s)", c, ty)
	}

	// The gate changed between describe and reply: cue reads the types again and runs
	// the check once more, and the failure does not count.
	write("describe.json", strings.Replace(describe2, "HASH", "h2", 1))
	write("reply-3.json", `{"version":2,"types":"h2","items":[],"cursor":{"n":9}}`)
	write("reply-4.json", `{"version":2,"types":"h2","items":[],"cursor":{"n":3}}`)
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check 3: %s", res.Error)
	}
	if c, _, _, ty := d.Store.CursorState(j.Name); string(c) != `{"n":3}` || ty != "h2" {
		t.Fatalf("after the types changed: cursor %s (%s)", c, ty)
	}
	// The open item passes the new types, so it got the new hash before the request.
	if !strings.Contains(string(reqOf(t, dir, 4)["open"]), `"types":"h2"`) {
		t.Fatalf("check 4 open = %s", reqOf(t, dir, 4)["open"])
	}

	// A reply that breaks the types commits nothing, and the error names the path.
	write("reply.json", `{"version":2,"types":"h2","items":[{"id":"b","title":"B","data":{"url":7}}]}`)
	res := d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	if !strings.Contains(res.Error, "check: items[0].data.url: expected a string, got 7") {
		t.Fatalf("bad reply: %q", res.Error)
	}
	if _, err := d.Store.ItemBySource(j.Name, "b"); err == nil {
		t.Fatal("a bad reply stored an item")
	}
}

// A check that returns waiting stores it. A later check with no field keeps it, one with [] clears
// it, and a failed check keeps it. A second store on the same database still reads it.
func TestProtocol2CheckStoresTheWaitingList(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	reply := func(s string) {
		os.WriteFile(filepath.Join(dir, "reply.json"), []byte(s), 0o644)
	}
	check := func() CheckResult {
		return d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	}
	list := func() string {
		ws, _, ok := d.Store.LastWaiting(j.Name)
		if !ok {
			return "none"
		}
		b, _ := json.Marshal(ws)
		return string(b)
	}
	const head = `{"version":2,"types":"h1","items":[],"gone":[]`

	reply(head + `}`)
	if res := check(); res.Error != "" || list() != "none" {
		t.Fatalf("no field: %q, list %s", res.Error, list())
	}
	reply(head + `,"waiting":[{"id":"CUE-2:build","reason":"CUE-1 is not Done","on":"CUE-1"}]}`)
	if res := check(); res.Error != "" {
		t.Fatalf("with waiting: %s", res.Error)
	}
	want := `[{"id":"CUE-2:build","reason":"CUE-1 is not Done","on":"CUE-1"}]`
	if list() != want {
		t.Fatalf("stored: %s", list())
	}
	reply(head + `}`)
	if res := check(); res.Error != "" || list() != want {
		t.Fatalf("a reply with no field: %q, list %s", res.Error, list())
	}
	// A failed check, a dry check, and a reply that the types check refuses keep it.
	reply(head + `,"waiting":[{"id":"","reason":"r"}]}`)
	if res := check(); res.Error == "" || list() != want {
		t.Fatalf("a refused reply: %q, list %s", res.Error, list())
	}
	reply(head + `,"waiting":[{"id":"y","reason":"r"}]}`)
	if res := d.runCheck(j.Name, "manual", true, false, store.ManualNone); res.Error != "" || list() != want {
		t.Fatalf("a dry check: %q, list %s", res.Error, list())
	}
	// A second store on the same file, as after a restart, reads the list.
	var seq int
	var name, file string
	if err := d.Store.DB.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		t.Fatal(err)
	}
	again, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if ws, _, ok := again.LastWaiting(j.Name); !ok || len(ws) != 1 || ws[0].On != "CUE-1" {
		t.Fatalf("after a restart: %v, %v", ws, ok)
	}
	again.Close()
	reply(head + `,"waiting":[]}`)
	if res := check(); res.Error != "" || list() != "[]" {
		t.Fatalf("a reply with []: %q, list %s", res.Error, list())
	}
}

// A gate whose check fails with a jev() error is a failed check, never a quiet one. The
// 5th failure in a row sets the failing condition, and each failed check keeps the cause.
func TestAJevFailureCountsAsAFailedCheck(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	os.WriteFile(filepath.Join(dir, "gate"), []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then cat "$D/describe.json"; exit 0; fi
cat > /dev/null
echo "jev: TypeSafe answered HTTP 500" >&2
exit 1
`), 0o755)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	for i := 1; i <= 5; i++ {
		res := d.runCheck(j.Name, "interval", false, false, store.ManualNone)
		if res.Error == "" || !strings.Contains(res.Stderr, "jev: TypeSafe answered HTTP 500") {
			t.Fatalf("check %d: error %q, stderr %q", i, res.Error, res.Stderr)
		}
		js, _ := d.Store.Job(j.Name)
		if js.FailedChecks != i {
			t.Fatalf("after check %d: %d failed checks", i, js.FailedChecks)
		}
		if _, failing := js.Conditions["failing"]; failing != (i == 5) {
			t.Fatalf("after check %d: conditions %v", i, js.Conditions)
		}
	}
	js, _ := d.Store.Job(j.Name)
	if !strings.Contains(js.Conditions["failing"], "5 failed gate checks in a row") {
		t.Fatalf("failing = %q", js.Conditions["failing"])
	}
	cs, err := d.Store.Checks(j.Name, 10)
	if err != nil || len(cs) != 5 {
		t.Fatalf("checks = %+v, %v", cs, err)
	}
	for _, c := range cs {
		if c.Result != "failed" || !strings.Contains(c.Error, "jev: TypeSafe answered HTTP 500") {
			t.Errorf("check row = %+v", c)
		}
	}
	if items, _ := d.Store.OpenItems(j.Name); len(items) != 0 {
		t.Fatalf("a failed check made items: %+v", items)
	}
}

// Any gate that fails 5 checks in a row sets the failing condition on the 5th, and a good check
// clears the count (docs/specs/cue-14.md: the auto-merge job relies on this to show a broken gate).
func TestTheFifthFailedGateCheckSetsFailing(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	os.WriteFile(filepath.Join(dir, "gate"), []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then cat "$D/describe.json"; exit 0; fi
cat > /dev/null
echo "check: GitHub answered HTTP 502" >&2
exit 1
`), 0o755)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	for i := 1; i <= 5; i++ {
		if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error == "" {
			t.Fatalf("check %d did not fail", i)
		}
		js, _ := d.Store.Job(j.Name)
		if _, failing := js.Conditions["failing"]; failing != (i == 5) {
			t.Fatalf("after check %d: conditions %v", i, js.Conditions)
		}
	}
	js, _ := d.Store.Job(j.Name)
	if js.FailedChecks != 5 || !strings.Contains(js.Conditions["failing"], "5 failed gate checks in a row") {
		t.Fatalf("failed checks = %d, failing = %q", js.FailedChecks, js.Conditions["failing"])
	}
}

// A paused job runs no gate check, and a webhook delivery for it waits (docs/specs/cue-14.md):
// the auto-merge job merges in its check, so pause is its switch.
func TestAPausedGateJobRunsNoCheckAfterADelivery(t *testing.T) {
	j, _ := gate2Job(t)
	j.Trigger.Webhook = &job.Webhook{Secret: "hook", Signature: job.SignatureGitHub, Events: []string{"pull_request"}}
	d := testDaemon(t, hookConfig(t), j)
	d.Store.SetPaused(j.Name, true)
	now := time.Now().Add(2 * time.Minute)
	if due, _ := d.dueGate(j.Name, now); due {
		t.Fatal("a paused job has a check due on its schedule")
	}
	res := d.Deliver(j.Name, HookRequest{Event: "pull_request", Delivery: "d1", Data: []byte(`{"action":"opened"}`), Source: "fire"})
	if res.Code != 202 || res.Status != store.DeliveryPending {
		t.Fatalf("delivery to a paused job: %+v", res)
	}
	if due, _ := d.dueGate(j.Name, now); due {
		t.Fatal("a paused job has a check due after a delivery")
	}
	if n := d.Store.PendingDeliveries(j.Name); n != 1 {
		t.Fatalf("pending deliveries = %d, want 1: the delivery waits", n)
	}
	// Resume: the waiting delivery makes a check due.
	d.Store.SetPaused(j.Name, false)
	if due, _ := d.dueGate(j.Name, now); !due {
		t.Fatal("a resumed job has no check due for the waiting delivery")
	}
}

func TestProtocol2CheckNeedsItsSecrets(t *testing.T) {
	j, _ := gate2Job(t)
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	res := d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	if !strings.Contains(res.Error, "gate.env GATE_TOKEN") {
		t.Fatalf("error = %q", res.Error)
	}
}

func TestProtocol2CheckRefusesVarsThatDoNotFit(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, _ := gate2Job(t)
	j.RawVars = map[string]any{"channel": "C1"}
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	res := d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	if !strings.Contains(res.Error, "the job's vars do not fit the gate's types: vars.channel: not declared") {
		t.Fatalf("error = %q", res.Error)
	}
}

func TestAKitGateIsNamedKitInTheJobView(t *testing.T) {
	j, _ := gate2Job(t)
	j.Gate = &job.Gate{File: "g.gate.ts", Runtime: "node"}
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	if v := d.jobView(j.Name, QueueView{}); v.Gate != "kit" {
		t.Fatalf("gate = %q", v.Gate)
	}
}

func TestTheJobViewHasTheDescription(t *testing.T) {
	j, _ := gate2Job(t)
	j.Description = "Says hello."
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	if v := d.jobView(j.Name, QueueView{}); v.Description != "Says hello." {
		t.Fatalf("description = %q", v.Description)
	}
	if v := d.jobView("nope", QueueView{}); v.Description != "" {
		t.Fatalf("a job that does not load has description %q", v.Description)
	}
}

// A check request carries every counter of the job and limit.counters of the job file. A dry
// check sends them and raises nothing. A check commit raises a counter once: a repeated report
// of the item raises nothing, and a counter past its limit makes a new item stuck.
func TestACheckSendsCountersAndRaisesThemOnce(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	j.Limit.Counters = map[string]int{"fixes": 1}
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	write := func(n, s string) { os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644) }
	item := func(id string) string {
		return `{"id":"` + id + `","title":"` + id + `","data":{"url":"u"},"count":[{"scope":"CUE-1#5","name":"fixes"}]}`
	}
	write("reply.json", `{"version":2,"types":"h1","items":[`+item("a")+`],"cursor":{"n":1}}`)

	// Dry: the request has the fields, and nothing is stored.
	if res := d.check(j.Name, "check", true, store.ManualNone); res.Error != "" || !res.Dry {
		t.Fatalf("dry check: %+v", res)
	}
	if got := string(reqOf(t, dir, 1)["limits"]); got != `{"fixes":1}` {
		t.Fatalf("limits = %s", got)
	}
	if all, _ := d.Store.Counters(j.Name); len(all) != 0 {
		t.Fatalf("a dry check raised %v", all)
	}

	// A check commit raises the counter once.
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check: %s", res.Error)
	}
	if _, ok := reqOf(t, dir, 2)["counters"]; ok {
		t.Fatalf("the job has no counters yet, but the request has %s", reqOf(t, dir, 2)["counters"])
	}
	if all, _ := d.Store.Counters(j.Name); all["CUE-1#5"]["fixes"] != 1 {
		t.Fatalf("counters = %v", all)
	}
	it, _ := d.Store.ItemBySource(j.Name, "a")
	if it.Scope != "CUE-1#5" || it.Status != store.Ready {
		t.Fatalf("item = %s, scope %q", it.Status, it.Scope)
	}

	// The same item again raises nothing, and the next request shows the counter.
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check: %s", res.Error)
	}
	if got := string(reqOf(t, dir, 3)["counters"]); got != `{"CUE-1#5":{"fixes":1}}` {
		t.Fatalf("counters in the request = %s", got)
	}
	if all, _ := d.Store.Counters(j.Name); all["CUE-1#5"]["fixes"] != 1 {
		t.Fatalf("a repeated check raised %v", all)
	}

	// A second item of the same scope passes the limit of 1: it is stuck.
	write("reply.json", `{"version":2,"types":"h1","items":[`+item("a")+`,`+item("b")+`],"cursor":{"n":2}}`)
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check: %s", res.Error)
	}
	b, _ := d.Store.ItemBySource(j.Name, "b")
	if b.Status != store.Stuck || b.Error != "counter fixes for CUE-1#5 reached 1" {
		t.Fatalf("b = %s %q", b.Status, b.Error)
	}
}

// A dry check (cue check) tells the gate that it is dry, so a gate that writes outside cue,
// such as auto-merge, writes nothing. A check that is not dry leaves the field out.
func TestADryCheckTellsTheGate(t *testing.T) {
	t.Setenv("CUE_TEST_GATE_TOKEN", "tok-5678")
	j, dir := gate2Job(t)
	cfg := config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20, Secrets: map[string]config.SecretSource{"GATE_TOKEN": {Ref: "env:CUE_TEST_GATE_TOKEN"}}}
	d := testDaemon(t, cfg, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"version":2,"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}],"cursor":{"n":1}}`), 0o644)
	if res := d.check(j.Name, "check", true, store.ManualNone); res.Error != "" || !res.Dry {
		t.Fatalf("dry check: %+v", res)
	}
	if got := string(reqOf(t, dir, 1)["dry"]); got != "true" {
		t.Fatalf("the dry check's request has dry %q, want true", got)
	}
	if _, err := d.Store.ItemBySource(j.Name, "a"); err == nil {
		t.Fatal("a dry check stored an item")
	}
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatalf("check: %s", res.Error)
	}
	if _, ok := reqOf(t, dir, 2)["dry"]; ok {
		t.Fatal("a check that is not dry sent dry")
	}
}
