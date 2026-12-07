package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

const lcJobBody = "version: 1\nskill: x\nargs: \"{repo}\"\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\ngate: {file: g.ts}\n"

// lcFixture is a daemon with a jobs folder of three jobs: a and b in the lifecycle flow, and c
// outside it.
type lcFixture struct {
	t    *testing.T
	d    *Daemon
	dir  string
	cwd  string
	tick int64
}

func newLCFixture(t *testing.T) *lcFixture {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("CUE_CONFIG", cfg)
	dir := filepath.Join(cfg, "jobs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &lcFixture{t: t, d: testDaemon(t, config.Config{}), dir: dir, cwd: t.TempDir()}
	for _, n := range []string{"a", "b"} {
		f.put(n+".yaml", lcJobBody)
	}
	f.put("c.yaml", strings.Replace(lcJobBody, "args: \"{repo}\"\n", "", 1))
	return f
}

// put writes a file and gives it a new modification time, so the daemon sees each change.
func (f *lcFixture) put(name, body string) {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.tick++
	mt := time.Unix(1_700_000_000+f.tick, 0)
	if err := os.Chtimes(p, mt, mt); err != nil {
		f.t.Fatal(err)
	}
}

func (f *lcFixture) lifecycle(repo, extra string) string {
	return "version: 1\nname: flow\nvars: {repo: " + repo + "}\ncwd: " + f.cwd + "\nstages:\n" +
		"  - {job: a, approve: merge, then: [b]}\n  - {job: b, approve: merge}\n" + extra
}

func (f *lcFixture) held(name string) bool {
	js, err := f.d.Store.Job(name)
	if err != nil {
		f.t.Fatal(err)
	}
	return js.Conditions["lifecycle"] != ""
}

func (f *lcFixture) runnable(name string) bool {
	f.d.Store.SetPaused(name, false)
	js, _ := f.d.Store.Job(name)
	return js.Runnable()
}

func lifecycleRows(d *Daemon) (lifecycle, perJob int) {
	for _, r := range d.Inbox() {
		switch {
		case r.Kind == "lifecycle" && strings.HasPrefix(r.Ref, "lifecycle:"):
			lifecycle++
		case r.Kind == "lifecycle":
			perJob++
		}
	}
	return
}

func TestLifecycleHoldAndRelease(t *testing.T) {
	f := newLCFixture(t)
	d := f.d
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	d.reloadJobs()

	// A good lifecycle gives the shared values to its jobs and nothing to the others.
	for _, n := range []string{"a", "b"} {
		j, ok := d.Job(n)
		if !ok || j.Vars["repo"] != "acme/x" || j.Cwd != f.cwd || j.Lifecycle != "flow" {
			t.Fatalf("job %s = %+v", n, j)
		}
		if f.held(n) || !f.runnable(n) {
			t.Errorf("job %s is held by a good lifecycle", n)
		}
	}
	if _, ok := d.Job("flow.lifecycle"); ok || len(d.jobs) != 3 {
		t.Errorf("the lifecycle file loads as a job: %v", d.jobs)
	}
	if got := d.Store.GetMeta("lifecycle:flow"); got != "a,b" {
		t.Errorf("meta list = %q", got)
	}
	if !f.runnable("c") {
		t.Error("c does not run")
	}

	// A change in a lifecycle file reloads its jobs, though their files did not change.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/y", ""))
	d.reloadJobs()
	if j, _ := d.Job("a"); j.Vars["repo"] != "acme/y" {
		t.Errorf("a was not reloaded: repo = %q", j.Vars["repo"])
	}

	// A broken file holds its jobs, and only them.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/y", "policy: {commands: [rm]}\n"))
	d.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if !f.held(n) || f.runnable(n) {
			t.Errorf("job %s is not held", n)
		}
	}
	if f.held("c") || !f.runnable("c") {
		t.Error("a job outside the lifecycle is held")
	}
	// The held job keeps its last good version.
	if j, ok := d.Job("a"); !ok || j.Vars["repo"] != "acme/y" || len(j.Policy.Commands) != 1 || j.Policy.Commands[0] != "ls" {
		t.Errorf("a = %+v", j)
	}
	// One inbox row for the lifecycle, and none for each held job.
	if l, p := lifecycleRows(d); l != 1 || p != 0 {
		t.Errorf("inbox rows: %d for the lifecycle, %d for jobs", l, p)
	}
	for _, r := range d.Inbox() {
		if r.Kind == "lifecycle" && !strings.Contains(r.Detail, "policy") {
			t.Errorf("the row does not name the key: %q", r.Detail)
		}
	}

	// A fixed file frees the jobs on the next tick.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/z", ""))
	d.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if f.held(n) || !f.runnable(n) {
			t.Errorf("job %s stays held after the fix", n)
		}
	}
	if l, _ := lifecycleRows(d); l != 0 {
		t.Errorf("the inbox keeps %d lifecycle rows", l)
	}
	if j, _ := d.Job("b"); j.Vars["repo"] != "acme/z" {
		t.Errorf("b repo = %q", j.Vars["repo"])
	}
}

// Attack input 9: a daemon that starts with a broken file, and nothing in memory, keeps the
// jobs of the last good parse held. No job starts.
func TestLifecycleBrokenFileSurvivesRestart(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	if got := f.d.Store.GetMeta("lifecycle:flow"); got != "a,b" {
		t.Fatalf("meta list = %q", got)
	}

	// The file is now unreadable as YAML, so its stages name no job. The conditions of the
	// old daemon are gone, as after a database that lost them.
	f.put("flow.lifecycle.yaml", "stages: [\n")
	for _, n := range []string{"a", "b"} {
		f.d.Store.SetCondition(n, "lifecycle", "")
	}
	d2 := restarted(f.d)
	d2.jobs = map[string]*job.Job{}
	d2.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if !f.held(n) || f.runnable(n) {
			t.Errorf("job %s is not held after the restart", n)
		}
		if _, ok := d2.Job(n); ok {
			t.Errorf("job %s loaded from a broken lifecycle", n)
		}
	}
	// The held jobs stay known, so the daemon shows them.
	names := strings.Join(d2.jobNames(), ",")
	if !strings.Contains(names, "a") || !strings.Contains(names, "b") {
		t.Errorf("job names = %q", names)
	}
	if f.held("c") {
		t.Error("c is held")
	}
	if l, p := lifecycleRows(d2); l != 1 || p != 0 {
		t.Errorf("inbox rows: %d, %d", l, p)
	}
}

// A lifecycle file that goes away frees its jobs.
func TestLifecycleRemovedFileFreesJobs(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "bogus: 1\n"))
	f.d.reloadJobs()
	if !f.held("a") {
		t.Fatal("a is not held")
	}
	if err := os.Remove(filepath.Join(f.dir, "flow.lifecycle.yaml")); err != nil {
		t.Fatal(err)
	}
	f.d.reloadJobs()
	// Without the shared repo var, a does not validate: it is invalid, but no longer held.
	if f.held("a") {
		t.Error("a is held without a lifecycle file")
	}
	if got := f.d.Store.GetMeta("lifecycle:flow"); got != "" {
		t.Errorf("meta list = %q", got)
	}
}

// A handover problem does not hold a job: the flow is wrong, and the jobs are fine.
func TestLifecycleHandoverProblemKeepsJobsRunning(t *testing.T) {
	f := newLCFixture(t)
	body := "version: 1\nname: flow\nvars: {repo: x}\nstages:\n  - {job: a, approve: merge, then: [zzzzzz]}\n  - {job: b, approve: merge}\n"
	f.put("flow.lifecycle.yaml", body)
	f.d.reloadJobs()
	if p := f.d.LifecycleProblems("flow"); len(p) != 1 || !strings.Contains(p[0], "no such job") {
		t.Fatalf("problems = %v", p)
	}
	for _, n := range []string{"a", "b"} {
		if f.held(n) || !f.runnable(n) {
			t.Errorf("job %s is held by a handover problem", n)
		}
	}
	if l, _ := lifecycleRows(f.d); l != 0 {
		t.Errorf("a handover problem raises %d inbox rows", l)
	}
	f.put("flow.lifecycle.yaml", strings.Replace(body, "zzzzzz", "b", 1))
	f.d.reloadJobs()
	if p := f.d.LifecycleProblems("flow"); len(p) != 0 {
		t.Errorf("problems after the fix = %v", p)
	}
}

const lcOther = "version: 1\nname: other\nstages:\n  - {job: c, approve: merge}\n"

// getAPI calls a GET route of the daemon without the auth wrapper and decodes the answer.
func getAPI(t *testing.T, d *Daemon, path string, out any) {
	t.Helper()
	mux := http.NewServeMux()
	d.routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: code %d: %s", path, w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatalf("GET %s: %v: %s", path, err, w.Body.String())
	}
}

func TestLifecycleOf(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	for name, want := range map[string]int{"a": 1, "b": 2} {
		if lc, st := f.d.lifecycleOf(name); lc != "flow" || st != want {
			t.Errorf("lifecycleOf(%s) = %q, %d; want flow, %d", name, lc, st, want)
		}
	}
	if lc, st := f.d.lifecycleOf("c"); lc != "" || st != 0 {
		t.Errorf("lifecycleOf(c) = %q, %d", lc, st)
	}
	if l, ok := f.d.Lifecycle("flow"); !ok || len(l.Stages) != 2 {
		t.Errorf("Lifecycle(flow) = %v, %v", l, ok)
	}

	// A broken lifecycle lists its jobs and gives no stage.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "bogus: 1\n"))
	f.d.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if lc, st := f.d.lifecycleOf(n); lc != "flow" || st != 0 {
			t.Errorf("lifecycleOf(%s) of a broken lifecycle = %q, %d", n, lc, st)
		}
	}
	if lc, st := f.d.lifecycleOf("c"); lc != "" || st != 0 {
		t.Errorf("lifecycleOf(c) = %q, %d", lc, st)
	}
}

func TestLifecyclesRoute(t *testing.T) {
	f := newLCFixture(t)
	f.put("other.lifecycle.yaml", lcOther)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "bogus: 1\n"))
	f.d.reloadJobs()

	names := func() string {
		var lcs []LifecycleView
		getAPI(t, f.d, "/lifecycles", &lcs)
		var out []string
		for _, l := range lcs {
			out = append(out, l.Name)
		}
		return strings.Join(out, ",")
	}
	// The good lifecycles come first, then the broken ones.
	if got := names(); got != "other,flow" {
		t.Fatalf("lifecycles = %q, want other,flow", got)
	}
	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	broken := lcs[1]
	if broken.Error == "" || strings.Join(broken.Jobs, ",") != "a,b" || len(broken.Stages) != 0 || len(broken.Vars) != 0 || broken.File != filepath.Join(f.dir, "flow.lifecycle.yaml") {
		t.Errorf("broken lifecycle = %+v", broken)
	}

	// A fixed file moves the lifecycle to the good part of the list.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	if got := names(); got != "flow,other" {
		t.Fatalf("lifecycles after the fix = %q, want flow,other", got)
	}
	getAPI(t, f.d, "/lifecycles", &lcs)
	good := lcs[0]
	if good.Error != "" || len(good.Problems) != 0 || good.Vars["repo"] != "acme/x" || good.Cwd != f.cwd ||
		len(good.Stages) != 2 || good.Stages[0].Approve != "merge" || strings.Join(good.Stages[0].Then, ",") != "b" || good.Stages[1].Stage != 2 {
		t.Errorf("good lifecycle = %+v", good)
	}

	// A handover failure sets Problems and leaves the flow out.
	f.put("flow.lifecycle.yaml", strings.Replace(f.lifecycle("acme/x", ""), "then: [b]", "then: [zzzzzz]", 1))
	f.d.reloadJobs()
	// Decode into a new slice: JSON leaves out the empty fields, so an old value would stay.
	lcs = nil
	getAPI(t, f.d, "/lifecycles", &lcs)
	bad := lcs[0]
	if len(bad.Problems) != 1 || !strings.Contains(bad.Problems[0], "no such job") || len(bad.Stages) != 2 {
		t.Fatalf("lifecycle with a handover failure = %+v", bad)
	}
	for _, s := range bad.Stages {
		if s.Approve != "" || len(s.Then) != 0 {
			t.Errorf("stage %+v keeps a flow that is wrong", s)
		}
	}
}

func TestLifecycleJobViews(t *testing.T) {
	f := newLCFixture(t)
	f.put("b.yaml", lcJobBody+"vars: {repo: own}\n")
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()

	// GET /jobs has lifecycle and stage, never sources. A job outside has none of them.
	var list []map[string]any
	getAPI(t, f.d, "/jobs", &list)
	if len(list) != 3 {
		t.Fatalf("jobs = %v", list)
	}
	for _, m := range list {
		if _, ok := m["sources"]; ok {
			t.Errorf("GET /jobs has sources: %v", m)
		}
		switch m["name"] {
		case "a":
			if m["lifecycle"] != "flow" || m["stage"] != float64(1) {
				t.Errorf("a = %v", m)
			}
		case "b":
			if m["lifecycle"] != "flow" || m["stage"] != float64(2) {
				t.Errorf("b = %v", m)
			}
		case "c":
			if _, ok := m["lifecycle"]; ok {
				t.Errorf("c has lifecycle: %v", m)
			}
			if _, ok := m["stage"]; ok {
				t.Errorf("c has stage: %v", m)
			}
		}
	}

	// GET /jobs/{job} has the sources, as Job.Origin says.
	var v JobView
	getAPI(t, f.d, "/jobs/b", &v)
	if v.Sources == nil || len(v.Sources.Vars) != 1 {
		t.Fatalf("b sources = %+v", v.Sources)
	}
	if got := v.Sources.Vars[0]; got != (Source{Name: "repo", Value: "own", From: "job", Hides: "acme/x"}) {
		t.Errorf("var = %+v", got)
	}
	if c := v.Sources.Cwd; c == nil || *c != (Source{Name: "cwd", Value: f.cwd, From: "lifecycle"}) {
		t.Errorf("cwd = %+v", c)
	}
	// Decode into a new value: JSON leaves out the empty fields, so an old value would stay.
	v = JobView{}
	getAPI(t, f.d, "/jobs/a", &v)
	if v.Sources == nil || len(v.Sources.Vars) != 1 || v.Sources.Vars[0] != (Source{Name: "repo", Value: "acme/x", From: "lifecycle"}) {
		t.Errorf("a sources = %+v", v.Sources)
	}
	v = JobView{}
	getAPI(t, f.d, "/jobs/c", &v)
	if v.Sources != nil || v.Lifecycle != "" || v.Stage != 0 {
		t.Errorf("c = %+v", v)
	}
}

// A secret shows by name only: no API answer holds its value.
func TestLifecycleSecretsShowNamesOnly(t *testing.T) {
	f := newLCFixture(t)
	t.Setenv("CUE_TEST_HOOK", "hunter2")
	f.d.mutateCfg(func(c *config.Config) {
		c.Secrets = map[string]config.SecretSource{"HOOK_S": {Ref: "env:CUE_TEST_HOOK"}}
	})
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "secrets: [HOOK_S]\n"))
	f.d.reloadJobs()

	mux := http.NewServeMux()
	f.d.routes(mux)
	for _, path := range []string{"/jobs/a", "/jobs", "/lifecycles"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "hunter2") {
			t.Errorf("GET %s: code %d, body has the secret value: %s", path, w.Code, w.Body.String())
		}
	}
	var v JobView
	getAPI(t, f.d, "/jobs/a", &v)
	if v.Sources == nil || len(v.Sources.Secrets) != 1 || v.Sources.Secrets[0] != (Source{Name: "HOOK_S", From: "lifecycle"}) {
		t.Errorf("secrets = %+v", v.Sources)
	}
	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || len(lcs[0].Secrets) != 1 || lcs[0].Secrets[0] != "HOOK_S" {
		t.Errorf("lifecycle secrets = %+v", lcs)
	}
}

// A daemon that restarts with a broken file lists the lifecycle with the jobs of the meta list.
func TestLifecyclesRouteAfterRestart(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	f.put("flow.lifecycle.yaml", "stages: [\n")
	d2 := restarted(f.d)
	d2.jobs = map[string]*job.Job{}
	d2.reloadJobs()
	var lcs []LifecycleView
	getAPI(t, d2, "/lifecycles", &lcs)
	if len(lcs) != 1 || lcs[0].Name != "flow" || lcs[0].Error == "" || strings.Join(lcs[0].Jobs, ",") != "a,b" {
		t.Fatalf("lifecycles = %+v", lcs)
	}
}
