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
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

const describeHooks = `{"version":2,"kit":4,"hooks":["check","prepare","ended"],"hash":"h1",
 "types":{"vars":{"type":"object","properties":{},"additionalProperties":false},
          "cursor":{"type":"null"},
          "data":{"type":"object","properties":{"url":{"type":"string"}},"required":["url"],"additionalProperties":false},
          "prepared":{"type":"object","properties":{"diff":{"type":"string","format":"file"}},"required":["diff"],"additionalProperties":false}}}`

// hookJob is a job whose command gate has prepare and ended hooks. prepare writes
// diff.patch (or what prepare.sh writes), ended writes its request to ended.req and
// appends the folder to ended.log, and a
// file fail-<hook> makes that hook fail. A fail-<hook> file with text gives that text as
// the hook's stderr.
func hookJob(t *testing.T) (*job.Job, string) {
	t.Helper()
	// Never the installed daemon's state, jobs, or notifications.
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "describe.json"), []byte(describeHooks), 0o644)
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"version":2,"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}]}`), 0o644)
	script := filepath.Join(dir, "gate")
	os.WriteFile(script, []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then cat "$D/describe.json"; exit 0; fi
req=$(cat)
case "$req" in *'"hook":"prepare"'*) hook=prepare;; *'"hook":"ended"'*) hook=ended;; *) hook=check;; esac
dir=$(printf '%s' "$req" | sed -n 's/.*"dir":"\([^"]*\)".*/\1/p')
if [ -s "$D/fail-$hook" ]; then cat "$D/fail-$hook" >&2; exit 1; fi
if [ -f "$D/fail-$hook" ]; then echo "boom $hook" >&2; exit 1; fi
case $hook in
  prepare) if [ -f "$D/prepare.sh" ]; then . "$D/prepare.sh"; else echo diff > "$dir/diff.patch"; fi
           echo '{"version":2,"types":"h1","prepared":{"diff":"diff.patch"}}';;
  ended) printf '%s' "$req" > "$D/ended.req"
         printf '%s %s\n' "$dir" "$(printf '%s' "$req" | sed -n 's/.*"reason":"\([a-z]*\)".*/\1/p')" >> "$D/ended.log"; echo '{"version":2,"types":"h1"}';;
  check) cat "$D/reply.json";;
esac
`), 0o755)
	j := &job.Job{Name: "hk", Cwd: dir, Trigger: job.Trigger{Every: job.Duration(time.Minute)},
		Gate:  &job.Gate{Command: []string{script}, Protocol: 2, Timeout: job.Duration(10 * time.Second), HookTimeout: job.Duration(10 * time.Second)},
		Limit: job.Limit{MaxRuns: 1, MaxItems: 20, MaxQueue: 50, Priority: "normal", MaxAttempts: 2, MaxRequeues: 5}}
	return j, dir
}

func hookDaemon(t *testing.T) (*Daemon, *job.Job, string) {
	j, dir := hookJob(t)
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 20}, j)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	return d, j, dir
}

// step runs the next due hook of the job, as the worker would.
func step(t *testing.T, d *Daemon, j *job.Job) store.Item {
	t.Helper()
	it, ok := d.Store.NextHook(j.Name, true)
	if !ok {
		t.Fatal("no hook is due")
	}
	d.runHook(j, it)
	got, _ := d.Store.Item(it.ID)
	return got
}

func TestPrepareAndEndedRunThroughTheWorker(t *testing.T) {
	d, j, dir := hookDaemon(t)
	if res := d.runCheck(j.Name, "interval", false, false, store.ManualNone); res.Error != "" {
		t.Fatal(res.Error)
	}
	it, _ := d.Store.ItemBySource(j.Name, "a")
	if it.Status != store.Preparing || it.Hooks != store.HookPrepare|store.HookEnded {
		t.Fatalf("after the check: %+v", it)
	}
	if q, _ := d.Store.ReadyQueue(j.Name); len(q) != 0 {
		t.Fatal("a preparing item is in the queue")
	}
	it = step(t, d, j)
	folder := paths.ItemDir(j.Name, it.ID, 1)
	if it.Status != store.Ready || string(it.Prepared) != `{"diff":"diff.patch"}` {
		t.Fatalf("after prepare: %+v", it)
	}
	if _, err := os.Stat(filepath.Join(folder, "out")); err != nil {
		t.Fatal("no out folder")
	}
	if dirs := runItemDirs(j, []store.Item{it}); len(dirs) != 1 || dirs[0] != folder {
		t.Fatalf("run item dirs = %v", dirs)
	}
	checks, _ := d.Store.Checks(j.Name, 5)
	if checks[0].Hook != "prepare" || checks[0].Result != "prepared" || checks[0].Item != it.ID {
		t.Fatalf("gate log = %+v", checks[0])
	}
	d.Store.DismissItem(it.ID)
	it = step(t, d, j)
	if it.Hook != "" || it.EndedGen != 1 {
		t.Fatalf("after ended: %+v", it)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "ended.log")); strings.TrimSpace(string(b)) != folder+" dismissed" {
		t.Fatalf("ended.log = %q", b)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("the folder stayed after ended")
	}
}

func TestFailedPreparesEndInStuckAndRemoveTheFolder(t *testing.T) {
	d, j, dir := hookDaemon(t)
	os.WriteFile(filepath.Join(dir, "fail-prepare"), nil, 0o644)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	if it.Status != store.Preparing || it.Attempts != 1 || !strings.Contains(it.HookError, "boom prepare") {
		t.Fatalf("after one failure: %+v", it)
	}
	d.Store.RetryItem(it.ID, false) // run it now
	it = step(t, d, j)
	if it.Status != store.Stuck || it.Hook != "ended" || it.HookReason != "stuck" {
		t.Fatalf("after two failures: %+v", it)
	}
	it = step(t, d, j)
	if it.EndedGen != 1 {
		t.Fatalf("ended(stuck) did not run: %+v", it)
	}
	if _, err := os.Stat(paths.ItemDir(j.Name, it.ID, 1)); !os.IsNotExist(err) {
		t.Fatal("the folder stayed")
	}
}

func TestAPrepareResultMustStayInTheItemFolder(t *testing.T) {
	for name, script := range map[string]string{
		"missing file":  `:`,
		"file is link":  `ln -s /etc/hosts "$dir/diff.patch"`,
		"hard link":     `echo x > "$dir/x"; ln "$dir/x" "$dir/diff.patch"`,
		"worktree link": `echo diff > "$dir/diff.patch"; mkdir -p "$dir/wt"; echo "gitdir: /tmp/clone/.git/worktrees/wt" > "$dir/wt/.git"`,
	} {
		t.Run(name, func(t *testing.T) {
			d, j, dir := hookDaemon(t)
			os.WriteFile(filepath.Join(dir, "prepare.sh"), []byte(script+"\n"), 0o644)
			d.runCheck(j.Name, "interval", false, false, store.ManualNone)
			it := step(t, d, j)
			if it.Status != store.Preparing || it.Attempts != 1 || it.HookError == "" {
				t.Fatalf("%s was accepted: %+v", name, it)
			}
		})
	}
	// A clone with its git metadata inside the folder is fine.
	d, j, dir := hookDaemon(t)
	os.WriteFile(filepath.Join(dir, "prepare.sh"), []byte(`echo diff > "$dir/diff.patch"; mkdir -p "$dir/wt/.git"; mkdir -p "$dir/sub"; echo "gitdir: ../wt/.git" > "$dir/sub/.git"`+"\n"), 0o644)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	if it := step(t, d, j); it.Status != store.Ready {
		t.Fatalf("a clone inside the folder was refused: %s", it.HookError)
	}
}

func TestEndedFailuresGoToTheInboxAndCleanGivesUp(t *testing.T) {
	d, j, dir := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	os.WriteFile(filepath.Join(dir, "fail-ended"), nil, 0o644)
	d.Store.DismissItem(it.ID)
	for i := 0; i < store.MaxEndedTries; i++ {
		d.Store.DB.Exec(`UPDATE items SET hook_next_at=0 WHERE id=?`, it.ID)
		step(t, d, j)
	}
	if _, ok := d.Store.NextHook(j.Name, true); ok {
		t.Fatal("ended is due after 5 failures")
	}
	found := false
	for _, r := range d.Inbox() {
		if r.Kind == "ended_failed" && r.Ref == "item:"+it.ID {
			found = strings.Contains(r.Detail, "boom ended") && strings.Contains(r.Detail, "cue item clean")
		}
	}
	if !found {
		t.Fatalf("no inbox row: %+v", d.Inbox())
	}
	if err := d.CleanItem(it.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Store.Item(it.ID); got.Hook != "" || got.EndedGen != 1 {
		t.Fatalf("after clean: %+v", got)
	}
	if _, err := os.Stat(paths.ItemDir(j.Name, it.ID, 1)); !os.IsNotExist(err) {
		t.Fatal("clean left the folder")
	}
}

func TestAFailedHookStoresTheLastLineAsTheReason(t *testing.T) {
	d, j, dir := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	const reason = "Error: refused: contrib/x/.cue/gate.ts is not a regular file"
	stack := "Error: refused: contrib/x/.cue/gate.ts is not a regular file\n" +
		"    at listFiles (file:///g/build.gate.ts:64:18)\n" +
		"    at async file:///g/.cue/run.ts:10:1\n" + reason + "\n\n  \n"
	os.WriteFile(filepath.Join(dir, "fail-ended"), []byte(stack), 0o644)
	d.Store.DismissItem(it.ID)
	d.Store.DB.Exec(`UPDATE items SET hook_next_at=0 WHERE id=?`, it.ID)
	got := step(t, d, j)
	msg := "gate ended exited: exit status 1: " + reason
	if got.HookError != "ended failed: "+msg {
		t.Fatalf("hook_error = %q", got.HookError)
	}
	cs, _ := d.Store.ItemChecks(it.ID, 50)
	if len(cs) == 0 || cs[0].Hook != "ended" || cs[0].Result != "failed" ||
		!strings.HasPrefix(cs[0].Error, msg+"\n") || !strings.Contains(cs[0].Error, "at listFiles") || !strings.Contains(cs[0].Error, "run.ts:10:1") {
		t.Fatalf("gate log = %+v", cs)
	}
	for i := 1; i < store.MaxEndedTries; i++ {
		d.Store.DB.Exec(`UPDATE items SET hook_next_at=0 WHERE id=?`, it.ID)
		step(t, d, j)
	}
	found := false
	for _, r := range d.Inbox() {
		if r.Kind == "ended_failed" && r.Ref == "item:"+it.ID {
			found = strings.Contains(r.Detail, reason) && strings.HasSuffix(r.Detail, "cue logs item:"+it.ID+" shows the output")
		}
	}
	if !found {
		t.Fatalf("no inbox row with the reason: %+v", d.Inbox())
	}
}

func TestLastLineSkipsBlankLinesAndCutsLongLines(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"\n\n", ""},
		{"a\nb\n\n  \n", "b"},
		{"  only  ", "only"},
		{strings.Repeat("x", 299) + "é", strings.Repeat("x", 299)},
		{strings.Repeat("y", 400), strings.Repeat("y", 300)},
	} {
		if got := lastLine(c.in); got != c.want {
			t.Errorf("lastLine(%.20q) = %.20q (%d bytes), want %d bytes", c.in, got, len(got), len(c.want))
		}
	}
}

func TestTheSweepRemovesFoldersThatNoItemKeeps(t *testing.T) {
	d, j, _ := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	kept := paths.ItemDir(j.Name, it.ID, 1)
	stray := []string{paths.ItemDir(j.Name, it.ID, 0), paths.ItemDir(j.Name, "i_gone", 1), paths.ItemDir("oldjob", "i_x", 3)}
	for _, s := range stray {
		os.MkdirAll(s, 0o700)
	}
	d.sweepItemFolders()
	if _, err := os.Stat(kept); err != nil {
		t.Fatal("the sweep removed a folder that an item keeps")
	}
	for _, s := range stray {
		if _, err := os.Stat(s); !os.IsNotExist(err) {
			t.Errorf("%s stayed", s)
		}
	}
	// The job file goes away: its hooks give up, and the folder goes.
	d.Store.DismissItem(it.ID)
	d.mu.Lock()
	delete(d.jobs, j.Name)
	d.mu.Unlock()
	d.sweepItemFolders()
	if got, _ := d.Store.Item(it.ID); got.Hook != "" || got.EndedGen != 1 {
		t.Fatalf("after the job went: %+v", got)
	}
	if _, err := os.Stat(kept); !os.IsNotExist(err) {
		t.Fatal("the folder of a removed job stayed")
	}
}

func TestAPausedJobStillCleansUp(t *testing.T) {
	d, j, _ := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	d.Store.SetPaused(j.Name, true)
	d.runHooks()
	time.Sleep(200 * time.Millisecond)
	it, _ := d.Store.ItemBySource(j.Name, "a")
	if it.Status != store.Preparing {
		t.Fatal("a paused job ran prepare")
	}
	d.Store.DismissItem(it.ID)
	d.runHooks()
	for i := 0; i < 50; i++ {
		if got, _ := d.Store.Item(it.ID); got.EndedGen == 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("a paused job did not run ended")
}

func TestTheRunInputHasTheFolderAndTheFiles(t *testing.T) {
	d, j, _ := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	in := inputItem(it, d.itemTypes(j.Name))
	dir := paths.ItemDir(j.Name, it.ID, 1)
	if in.Dir != dir || in.Files["diff"] != filepath.Join(dir, "diff.patch") || string(in.Prepared) != `{"diff":"diff.patch"}` || in.Types != "h1" {
		t.Fatalf("input item = %+v", in)
	}
	if b, err := os.ReadFile(in.Files["diff"]); err != nil || strings.TrimSpace(string(b)) != "diff" {
		t.Fatalf("the file: %q %v", b, err)
	}
	// A protocol 1 item has none of these.
	if in := inputItem(store.Item{ID: "x", Data: []byte(`{}`)}, nil); in.Dir != "" || in.Files != nil || in.Prepared != nil {
		t.Fatalf("protocol 1 input = %+v", in)
	}
}

func TestTheRunInputNamesOnlyTheContextFields(t *testing.T) {
	parse := func(s string) *gate.Types {
		sc, err := gate.ParseSchema([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return &gate.Types{Prepared: sc}
	}
	it := store.Item{ID: "x", Job: "j", Hooks: 1, Gen: 1, Data: []byte(`{}`), Prepared: []byte(`{"task":"task.md","diff":"diff.md","spec":"spec.md"}`)}
	with := parse(`{"type":"object","properties":{"task":{"type":"string","format":"file","context":true},
		"diff":{"type":"string","format":"file"},"spec":{"type":"string","format":"file","context":true}}}`)
	if got := inputItem(it, with).Context; strings.Join(got, ",") != "task,spec" {
		t.Fatalf("context = %v", got)
	}
	// A gate without the keyword gives today's input.json, byte for byte.
	without := parse(`{"type":"object","properties":{"task":{"type":"string","format":"file"},
		"diff":{"type":"string","format":"file"},"spec":{"type":"string","format":"file"}}}`)
	in := inputItem(it, without)
	if in.Context != nil {
		t.Fatalf("context = %v", in.Context)
	}
	b, _ := json.Marshal(in)
	if strings.Contains(string(b), "context") {
		t.Fatalf("input item has a context key: %s", b)
	}
}

func TestEndedWaitsForTheRunAndGetsItsIDAndCost(t *testing.T) {
	d, j, dir := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	if it.Status != store.Ready {
		t.Fatalf("after prepare: %+v", it)
	}
	// The run claims the item, and the skill reports done while the run still runs.
	err := d.Store.Tx(func(tx *sql.Tx) error {
		if err := store.InsertRun(tx, store.Run{ID: "r1", Job: j.Name, Key: it.Key, Kind: store.KindRun}); err != nil {
			return err
		}
		if _, err := store.ClaimItems(tx, j.Name, it.Key, "r1", 5); err != nil {
			return err
		}
		if err := store.SetRunField(tx, "r1", "summary", "Did the work\nresult: https://example.com/pull/1"); err != nil {
			return err
		}
		return store.ReportItem(tx, "r1", it.ID, "done", "", store.Limits{MaxAttempts: 2, MaxRequeues: 5})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Store.Item(it.ID); got.Status != store.Done || got.Hook != "ended" {
		t.Fatalf("after done: %+v", got)
	}
	if _, ok := d.Store.NextHook(j.Name, true); ok {
		t.Fatal("ended is due while the run runs")
	}
	r, _ := d.Store.Run("r1")
	if err := d.endRun(r, harness.Outcome{Status: store.RunDone, Cost: 1.87}, store.EndDone); err != nil {
		t.Fatal(err)
	}
	// endRun wrote the usage record and the daily cost with the run's end.
	var source string
	if err := d.Store.DB.QueryRow(`SELECT source FROM run_usage WHERE run='r1'`).Scan(&source); err != nil || source != "none" {
		t.Fatalf("usage source %q, %v", source, err)
	}
	if c := d.Store.CostToday(j.Name); c != 1.87 {
		t.Fatalf("daily cost = %v", c)
	}
	step(t, d, j)
	b, err := os.ReadFile(filepath.Join(dir, "ended.req"))
	if err != nil {
		t.Fatal(err)
	}
	var req gate.Request
	if err := json.Unmarshal(b, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Runs) != 1 || req.Runs[0].ID != "r1" || req.Runs[0].Status != store.RunDone || req.Runs[0].Cost == nil || *req.Runs[0].Cost != 1.87 {
		t.Fatalf("runs = %s", b)
	}
	if want := "Did the work\nresult: https://example.com/pull/1"; req.Runs[0].Outcome != want {
		t.Fatalf("outcome = %q, want %q", req.Runs[0].Outcome, want)
	}
	cs, _ := d.Store.ItemChecks(it.ID, 5)
	if len(cs) == 0 || cs[0].Hook != "ended" || cs[0].Summary != "done · run:r1 · $1.87" {
		t.Fatalf("gate log = %+v", cs)
	}
}

func TestEndedOfAnItemWithNoRunGetsAnEmptyList(t *testing.T) {
	d, j, dir := hookDaemon(t)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	d.Store.DismissItem(it.ID)
	step(t, d, j)
	b, err := os.ReadFile(filepath.Join(dir, "ended.req"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"runs":[]`) {
		t.Fatalf("request = %s", b)
	}
	cs, _ := d.Store.ItemChecks(it.ID, 5)
	if len(cs) == 0 || cs[0].Summary != "dismissed" {
		t.Fatalf("gate log = %+v", cs)
	}
}

func TestRemovingAJobDismissesItsPreparingItems(t *testing.T) {
	d, j, _ := hookDaemon(t)
	os.MkdirAll(paths.JobsDir(), 0o700)
	os.WriteFile(filepath.Join(paths.JobsDir(), j.Name+".yaml"), []byte("version: 1\n"), 0o600)
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it, _ := d.Store.ItemBySource(j.Name, "a")
	if it.Status != store.Preparing {
		t.Fatalf("status = %s", it.Status)
	}
	if res, err := d.RemoveJob(j.Name); err != nil || res.Dismissed != 1 {
		t.Fatalf("remove = %+v, %v", res, err)
	}
	if it, _ = d.Store.Item(it.ID); it.Status != store.Dismissed || it.Hook != "ended" {
		t.Fatalf("after remove: status %s hook %q", it.Status, it.Hook)
	}
}
