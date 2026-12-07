package daemon

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

const describeProgress = `{"version":2,"kit":5,"hooks":["check","ended","progress"],"hash":"h1",
 "types":{"vars":{"type":"object","properties":{},"additionalProperties":false},
          "cursor":{"type":"null"},
          "data":{"type":"object","properties":{"url":{"type":"string"}},"required":["url"],"additionalProperties":false}}}`

// progressDaemon is a daemon with one job whose command gate has the ended and progress
// hooks. progress appends each request to progress.log as one line, and prints
// progress-reply.json when it exists. fail-progress makes it fail, and sleep-progress
// makes it sleep for 5 seconds. describe.json sets the hooks that --describe lists.
func progressDaemon(t *testing.T, describe string) (*Daemon, *job.Job, string) {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "describe.json"), []byte(describe), 0o644)
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"version":2,"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}]}`), 0o644)
	script := filepath.Join(dir, "gate")
	os.WriteFile(script, []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then cat "$D/describe.json"; exit 0; fi
req=$(cat)
case "$req" in *'"hook":"progress"'*) hook=progress;; *'"hook":"ended"'*) hook=ended;; *) hook=check;; esac
if [ -f "$D/fail-$hook" ]; then echo "HTTP 403" >&2; exit 1; fi
case $hook in
  progress) if [ -f "$D/sleep-progress" ]; then sleep 5; fi
            printf '%s\n' "$req" >> "$D/progress.log"
            if [ -f "$D/progress-reply.json" ]; then cat "$D/progress-reply.json"; else echo '{"version":2,"types":"h1"}'; fi;;
  ended) echo ended >> "$D/ended.log"; echo '{"version":2,"types":"h1"}';;
  check) cat "$D/reply.json";;
esac
`), 0o755)
	j := &job.Job{Name: "pg", Cwd: dir, Trigger: job.Trigger{Every: job.Duration(time.Minute)},
		Gate:  &job.Gate{Command: []string{script}, Protocol: 2, Timeout: job.Duration(10 * time.Second), HookTimeout: job.Duration(10 * time.Second)},
		Limit: job.Limit{MaxRuns: 1, MaxItems: 20, MaxQueue: 50, Priority: "normal", MaxAttempts: 2, MaxRequeues: 5}}
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatal(res.Error)
	}
	return d, j, dir
}

// startRun claims the job's item for run r1 and reports it started.
func startRun(t *testing.T, d *Daemon, j *job.Job) store.Item {
	t.Helper()
	it, err := d.Store.ItemBySource(j.Name, "a")
	if err != nil {
		t.Fatal(err)
	}
	err = d.Store.Tx(func(tx *sql.Tx) error {
		if err := store.InsertRun(tx, store.Run{ID: "r1", Job: j.Name, Key: it.Key, Kind: store.KindRun}); err != nil {
			return err
		}
		if _, err := store.ClaimItems(tx, j.Name, it.Key, "r1", 1); err != nil {
			return err
		}
		return store.ReportItem(tx, "r1", it.ID, "started", "", limits(j))
	})
	if err != nil {
		t.Fatal(err)
	}
	it, _ = d.Store.Item(it.ID)
	return it
}

func progressReport(t *testing.T, d *Daemon, it store.Item, text string, step bool) {
	t.Helper()
	if err := d.Store.Tx(func(tx *sql.Tx) error { return store.AddProgress(tx, "r1", it.ID, text, step) }); err != nil {
		t.Fatal(err)
	}
}

// progressStep runs the item's due progress hook, as the worker would.
func progressStep(t *testing.T, d *Daemon, j *job.Job) {
	t.Helper()
	it, rows, ok := d.Store.NextProgress(j.Name)
	if !ok {
		t.Fatal("no progress hook is due")
	}
	d.runProgress(j, it, rows)
}

// progressCalls reads the requests that the gate's progress hook got.
func progressCalls(t *testing.T, dir string) []map[string]any {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "progress.log"))
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("request %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func lastProgressCheck(t *testing.T, d *Daemon, item string) []store.GateCheck {
	t.Helper()
	cs, _ := d.Store.ItemChecks(item, 50)
	var out []store.GateCheck
	for _, c := range cs {
		if c.Hook == "progress" {
			out = append(out, c)
		}
	}
	return out
}

func TestAStartedItemGetsAProgressCall(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	if it.Hooks&store.HookProgress == 0 {
		t.Fatalf("hooks = %d", it.Hooks)
	}
	if jobs, _ := d.Store.PendingHookJobs(); len(jobs) != 1 || jobs[0] != j.Name {
		t.Fatalf("pending hook jobs = %v", jobs)
	}
	progressStep(t, d, j)
	calls := progressCalls(t, dir)
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	c := calls[0]
	item := c["item"].(map[string]any)
	if c["run"] != "r1" || c["max_attempts"] != 2.0 || item["status"] != "started" || item["pr_link"] != "" || c["progress"] == nil {
		t.Fatalf("request = %v", c)
	}
	if cs := lastProgressCheck(t, d, it.ID); len(cs) != 1 || cs[0].Result != "sent" {
		t.Fatalf("gate log = %+v", cs)
	}
}

func TestProgressWaitsAMinuteForABodyButNotForAStatus(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	os.WriteFile(filepath.Join(dir, "progress-reply.json"), []byte(`{"version":2,"types":"h1","link":"https://github.com/acme/cue/pull/142"}`), 0o644)
	it := startRun(t, d, j)
	progressStep(t, d, j)
	if got, _ := d.Store.Item(it.ID); got.PRLink != "https://github.com/acme/cue/pull/142" || got.PRAt == 0 {
		t.Fatalf("pr_link %q pr_at %d", got.PRLink, got.PRAt)
	}
	progressReport(t, d, it, "Round 1 of 2", false)
	if _, _, ok := d.Store.NextProgress(j.Name); ok {
		t.Fatal("a body is due within 60 seconds")
	}
	// A question goes at once, with the body that waited.
	d.Store.Tx(func(tx *sql.Tx) error {
		return store.ReportItem(tx, "r1", it.ID, "needs-input", "Ubuntu first?", limits(j))
	})
	progressStep(t, d, j)
	calls := progressCalls(t, dir)
	p := calls[1]["progress"].(map[string]any)
	if len(calls) != 2 || p["question"] != "Ubuntu first?" || p["text"] != "Round 1 of 2" || calls[1]["item"].(map[string]any)["pr_link"] != "https://github.com/acme/cue/pull/142" {
		t.Fatalf("second call = %v", calls[1])
	}
}

func TestEndedGoesBeforeProgressAndNoProgressFollows(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	progressReport(t, d, it, "Round 1 of 2", false)
	d.Store.Tx(func(tx *sql.Tx) error { return store.ReportItem(tx, "r1", it.ID, "done", "", limits(j)) })
	// ended waits until no run of the generation is running.
	r, _ := d.Store.Run("r1")
	if err := d.endRun(r, harness.Outcome{Status: store.RunDone}, store.EndDone); err != nil {
		t.Fatal(err)
	}
	d.runHooks()
	for i := 0; i < 100; i++ {
		if got, _ := d.Store.Item(it.ID); got.EndedGen == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got, _ := d.Store.Item(it.ID); got.EndedGen != 1 {
		t.Fatal("ended did not run")
	}
	progressReport(t, d, it, "late", false)
	d.runHooks()
	time.Sleep(200 * time.Millisecond)
	if calls := progressCalls(t, dir); len(calls) != 0 {
		t.Fatalf("progress ran around ended: %v", calls)
	}
}

func TestAFailedProgressBacksOffAndLeavesTheItem(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	os.WriteFile(filepath.Join(dir, "fail-progress"), nil, 0o644)
	it := startRun(t, d, j)
	progressStep(t, d, j)
	got, _ := d.Store.Item(it.ID)
	if got.Status != store.Started || got.Attempts != 0 || got.Hook != "" || got.ProgressFails != 1 || got.ProgressNextAt <= time.Now().Unix() {
		t.Fatalf("after a failure: %+v", got)
	}
	if _, _, ok := d.Store.NextProgress(j.Name); ok {
		t.Fatal("progress is due during the backoff")
	}
	cs := lastProgressCheck(t, d, it.ID)
	if len(cs) != 1 || cs[0].Result != "failed" || !strings.Contains(cs[0].Error, "HTTP 403") {
		t.Fatalf("gate log = %+v", cs)
	}
	for _, r := range d.Inbox() {
		if r.Ref == "item:"+it.ID {
			t.Fatalf("an inbox row: %+v", r)
		}
	}
	// The run's detail block shows the failure and the next try.
	r, _ := d.Store.Run("r1")
	if r.UpdateFailed == "" || r.NextUpdate == 0 {
		t.Fatalf("run = failed %q next %d", r.UpdateFailed, r.NextUpdate)
	}
}

func TestProgressSendsTheNewestBodyAndAtMost12Steps(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	progressReport(t, d, it, "old body", false)
	for i := 0; i < 13; i++ {
		progressReport(t, d, it, "step", true)
	}
	progressReport(t, d, it, "new body", false)
	progressStep(t, d, j)
	calls := progressCalls(t, dir)
	p := calls[0]["progress"].(map[string]any)
	if len(calls) != 1 || p["text"] != "new body" || len(p["steps"].([]any)) != 12 {
		t.Fatalf("call = %v", calls)
	}
	results := map[string]bool{}
	for _, c := range lastProgressCheck(t, d, it.ID) {
		results[c.Result] = true
		if c.Result == "limited" && c.Summary != "over 12 step comments" {
			t.Fatalf("limited row = %+v", c)
		}
	}
	if !results["sent"] || !results["combined"] || !results["limited"] {
		t.Fatalf("results = %v", results)
	}
	if n := d.Store.SentSteps(it.ID); n != 12 {
		t.Fatalf("%d steps sent", n)
	}
	// A later step is over the cap at once; the body still goes.
	d.Store.DB.Exec(`UPDATE items SET progress_next_at=0 WHERE id=?`, it.ID)
	progressReport(t, d, it, "step", true)
	progressReport(t, d, it, "newer body", false)
	progressStep(t, d, j)
	calls = progressCalls(t, dir)
	p = calls[1]["progress"].(map[string]any)
	if p["text"] != "newer body" || len(p["steps"].([]any)) != 0 {
		t.Fatalf("second call = %v", p)
	}
}

func TestProgressAfterARestartSendsTheRowsOnce(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	progressReport(t, d, it, "one", false)
	// A daemon that stopped during the hook finds the same rows again.
	_, first, _ := d.Store.NextProgress(j.Name)
	_, again, ok := d.Store.NextProgress(j.Name)
	if !ok || len(again) != len(first) {
		t.Fatalf("rows after a restart = %v, then %v", first, again)
	}
	progressStep(t, d, j)
	if _, _, ok := d.Store.NextProgress(j.Name); ok {
		t.Fatal("the rows are still due after the hook")
	}
	if calls := progressCalls(t, dir); len(calls) != 1 || calls[0]["progress"].(map[string]any)["text"] != "one" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestProgressHasItsOwnTimeout(t *testing.T) {
	if progressTimeout != 60*time.Second {
		t.Fatalf("progressTimeout = %s", progressTimeout)
	}
	old := progressTimeout
	progressTimeout = 300 * time.Millisecond
	t.Cleanup(func() { progressTimeout = old })
	d, j, dir := progressDaemon(t, describeProgress)
	os.WriteFile(filepath.Join(dir, "sleep-progress"), nil, 0o644)
	it := startRun(t, d, j)
	progressStep(t, d, j)
	cs := lastProgressCheck(t, d, it.ID)
	if len(cs) != 1 || cs[0].Result != "failed" || !strings.Contains(cs[0].Error, "timed out after 300ms") {
		t.Fatalf("gate log = %+v", cs)
	}
}

func TestAGoneProgressReplyReachesTheRun(t *testing.T) {
	d, j, dir := progressDaemon(t, describeProgress)
	os.WriteFile(filepath.Join(dir, "progress-reply.json"), []byte(`{"version":2,"types":"h1","gone":["a"]}`), 0o644)
	it := startRun(t, d, j)
	os.MkdirAll(paths.RunDir("r1"), 0o700)
	progressStep(t, d, j)
	if got, _ := d.Store.Item(it.ID); !got.Gone {
		t.Fatal("the item is not gone")
	}
	var in protocol.Input
	if err := protocol.ReadJSON(protocol.InputFile(paths.RunDir("r1")), &in); err != nil || len(in.Items) != 1 || !in.Items[0].Gone {
		t.Fatalf("run input = %+v, %v", in, err)
	}
	// A reply that names another item is refused, and marks nothing gone.
	d2, j2, dir2 := progressDaemon(t, describeProgress)
	os.WriteFile(filepath.Join(dir2, "progress-reply.json"), []byte(`{"version":2,"types":"h1","gone":["b"]}`), 0o644)
	it2 := startRun(t, d2, j2)
	progressStep(t, d2, j2)
	if got, _ := d2.Store.Item(it2.ID); got.Gone {
		t.Fatal("a reply marked its item gone by another name")
	}
	if cs := lastProgressCheck(t, d2, it2.ID); len(cs) != 1 || cs[0].Result != "failed" {
		t.Fatalf("gate log = %+v", cs)
	}
}

func TestAGateWithoutTheProgressHookGetsNoCall(t *testing.T) {
	d, j, dir := progressDaemon(t, strings.Replace(describeProgress, `,"progress"]`, `]`, 1))
	it := startRun(t, d, j)
	progressReport(t, d, it, "Round 1 of 2", false)
	if _, _, ok := d.Store.NextProgress(j.Name); ok {
		t.Fatal("progress is due for a gate without the hook")
	}
	if p, ok := d.Store.LatestProgress(it.ID); !ok || p.Text != "Round 1 of 2" {
		t.Fatalf("latest = %+v %v", p, ok)
	}
	d.runHooks()
	time.Sleep(200 * time.Millisecond)
	if calls := progressCalls(t, dir); len(calls) != 0 {
		t.Fatalf("calls = %v", calls)
	}
}

// A second summary report in a run replaces the first, and the store keeps the whole text.
func TestApplyKeepsTheLastSummaryWhole(t *testing.T) {
	d, j, _ := progressDaemon(t, describeProgress)
	startRun(t, d, j)
	r, _ := d.Store.Run("r1")
	first := "First try"
	second := "Wrote the spec\nresult: https://example.com/pull/9\nnot done: no screenshots\nwaits: refuse an empty outcome?"
	for i, text := range []string{first, second} {
		if err := d.apply(r, protocol.Entry{Seq: int64(i + 1), Type: protocol.EReport, Verb: "summary", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := d.Store.Run("r1")
	if got.Summary != second {
		t.Fatalf("summary = %q, want %q", got.Summary, second)
	}
}

func TestApplyStoresProgressAndLogsTheCap(t *testing.T) {
	d, j, _ := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	r, _ := d.Store.Run("r1")
	if err := d.apply(r, protocol.Entry{Seq: 1, Type: protocol.EReport, Verb: "progress", Item: it.ID, Text: "hello", Step: true}); err != nil {
		t.Fatal(err)
	}
	if p, ok := d.Store.LatestProgress(it.ID); !ok || p.Text != "hello" || !p.Step {
		t.Fatalf("latest = %+v %v", p, ok)
	}
	if got, _ := d.Store.Item(it.ID); got.Status != store.Started {
		t.Fatalf("status = %s", got.Status)
	}
	if err := d.apply(r, protocol.Entry{Seq: 2, Type: protocol.EReport, Verb: "progress", Item: it.ID}); err != nil {
		t.Fatal(err)
	}
	cs := lastProgressCheck(t, d, it.ID)
	if len(cs) != 1 || cs[0].Result != "dropped" || cs[0].Summary != "over 500 progress reports in this run" {
		t.Fatalf("gate log = %+v", cs)
	}
}
