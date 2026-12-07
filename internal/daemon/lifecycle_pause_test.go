package daemon

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// flowFixture is the lcFixture with a good lifecycle "flow" of the jobs a and b, loaded, and with
// a, b, and c unpaused.
func flowFixture(t *testing.T) *lcFixture {
	t.Helper()
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	for _, n := range []string{"a", "b", "c"} {
		if err := f.d.Store.SetPaused(n, false); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *lcFixture) state(name string) store.JobState {
	f.t.Helper()
	js, err := f.d.Store.Job(name)
	if err != nil {
		f.t.Fatal(err)
	}
	return js
}

// results maps each job of a result to its JobResult.
func results(t *testing.T, res LifecycleResult) map[string]JobResult {
	t.Helper()
	m := map[string]JobResult{}
	for _, r := range res.Jobs {
		m[r.Job] = r
	}
	return m
}

func (f *lcFixture) post(path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	f.d.routes(mux)
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestLifecyclePauseMarksEachJob(t *testing.T) {
	f := flowFixture(t)
	c := f.state("c")
	res, err := f.d.pauseLifecycle("flow")
	if err != nil {
		t.Fatal(err)
	}
	if res.Lifecycle != "flow" || res.Verb != "pause" || len(res.Jobs) != 2 {
		t.Fatalf("result = %+v", res)
	}
	for _, n := range []string{"a", "b"} {
		js := f.state(n)
		if r := results(t, res)[n]; r.Result != ResultPaused || !js.Paused || js.PausedBy != "lifecycle:flow" {
			t.Errorf("job %s: result %+v, state %+v", n, r, js)
		}
	}
	// A second call changes nothing, and the marker stays.
	res, _ = f.d.pauseLifecycle("flow")
	for _, n := range []string{"a", "b"} {
		if r := results(t, res)[n]; r.Result != ResultAlreadyPaused || f.state(n).PausedBy != "lifecycle:flow" {
			t.Errorf("second pause of %s: %+v, marker %q", n, r, f.state(n).PausedBy)
		}
	}
	// A job outside the lifecycle is never changed.
	if got := f.state("c"); got.Paused != c.Paused || got.PausedBy != c.PausedBy {
		t.Errorf("c changed: %+v", got)
	}
}

func TestLifecyclePauseKeepsAPauseByHand(t *testing.T) {
	f := flowFixture(t)
	f.d.Store.SetPaused("a", true)
	res, _ := f.d.pauseLifecycle("flow")
	if r := results(t, res)["a"]; r.Result != ResultAlreadyPaused || f.state("a").PausedBy != "" {
		t.Errorf("a: %+v, marker %q", r, f.state("a").PausedBy)
	}
	if r := results(t, res)["b"]; r.Result != ResultPaused || f.state("b").PausedBy != "lifecycle:flow" {
		t.Errorf("b: %+v", r)
	}
}

func TestLifecyclePauseLeavesARunAlone(t *testing.T) {
	f := flowFixture(t)
	err := f.d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "rrun1", Job: "a", Key: "k", Kind: store.KindAttach})
	})
	if err != nil {
		t.Fatal(err)
	}
	res, _ := f.d.pauseLifecycle("flow")
	r := results(t, res)["a"]
	if len(r.Running) != 1 || r.Running[0] != "rrun1" {
		t.Errorf("running = %v", r.Running)
	}
	if run, err := f.d.Store.Run("rrun1"); err != nil || run.Status != store.RunRunning {
		t.Errorf("the run changed: %+v, %v", run, err)
	}
	if got := results(t, res)["b"].Running; len(got) != 0 {
		t.Errorf("b running = %v", got)
	}
}

func TestLifecycleResumeOnlyTheMarkedJobs(t *testing.T) {
	f := flowFixture(t)
	f.d.Store.SetPaused("a", true) // by hand
	f.d.pauseLifecycle("flow")
	f.d.Store.PauseFor("c", "lifecycle:other")
	f.d.Store.SetPaused("a", true)

	res, err := f.d.resumeLifecycle("flow", false)
	if err != nil {
		t.Fatal(err)
	}
	m := results(t, res)
	if m["a"].Result != ResultStaysPaused || m["a"].PausedBy != "hand" || !f.state("a").Paused {
		t.Errorf("a: %+v", m["a"])
	}
	if m["b"].Result != ResultResumed || f.state("b").Paused || f.state("b").PausedBy != "" {
		t.Errorf("b: %+v, state %+v", m["b"], f.state("b"))
	}
	if !f.state("c").Paused || f.state("c").PausedBy != "lifecycle:other" {
		t.Errorf("c changed: %+v", f.state("c"))
	}

	// A job with another lifecycle's marker stays, and the line names the marker.
	f.d.Store.PauseFor("b", "lifecycle:old")
	res, _ = f.d.resumeLifecycle("flow", false)
	if r := results(t, res)["b"]; r.Result != ResultStaysPaused || r.PausedBy != "lifecycle:old" {
		t.Errorf("b with another marker: %+v", r)
	}

	// A job that is not paused gives not_paused.
	f.d.Store.SetPaused("a", false)
	res, _ = f.d.resumeLifecycle("flow", false)
	if r := results(t, res)["a"]; r.Result != ResultNotPaused {
		t.Errorf("a not paused: %+v", r)
	}
}

func TestLifecycleResumeResetsTheNextCheck(t *testing.T) {
	f := flowFixture(t)
	f.d.pauseLifecycle("flow")
	f.d.Store.SetNextCheck("a", 1, 5)
	f.d.resumeLifecycle("flow", false)
	if js := f.state("a"); js.NextCheck <= 1 || js.LastCheck != 5 {
		t.Errorf("after the lifecycle resume: %+v", js)
	}
	// The single resume goes through the same helper.
	f.d.Store.SetPaused("b", true)
	f.d.Store.SetNextCheck("b", 1, 7)
	if w := f.post("/jobs/b/resume", ""); w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body)
	}
	if js := f.state("b"); js.Paused || js.NextCheck <= 1 || js.LastCheck != 7 {
		t.Errorf("after the single resume: %+v", js)
	}
}

func TestSingleResumeClearsTheMarker(t *testing.T) {
	f := flowFixture(t)
	f.d.pauseLifecycle("flow")
	if w := f.post("/jobs/a/resume", ""); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	if js := f.state("a"); js.Paused || js.PausedBy != "" {
		t.Errorf("a = %+v", js)
	}
	// A pause by hand takes over a lifecycle pause.
	f.d.Store.PauseFor("b", "lifecycle:flow")
	if w := f.post("/jobs/b/pause", ""); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	if js := f.state("b"); !js.Paused || js.PausedBy != "" {
		t.Errorf("b = %+v", js)
	}
	res, _ := f.d.resumeLifecycle("flow", false)
	if r := results(t, res)["b"]; r.Result != ResultStaysPaused || r.PausedBy != "hand" {
		t.Errorf("b = %+v", r)
	}
}

func TestLifecycleResumeHolds(t *testing.T) {
	f := flowFixture(t)
	f.d.pauseLifecycle("flow")
	f.d.Store.SetHold("a", "budget", "over the daily limit")
	f.d.Store.SetHold("b", "failures", "three runs failed")

	res, _ := f.d.resumeLifecycle("flow", false)
	m := results(t, res)
	if m["a"].Result != ResultHeld || len(m["a"].Holds) != 1 || m["a"].Holds[0] != "budget" {
		t.Errorf("a: %+v", m["a"])
	}
	// The lifecycle pause is cleared, and the hold still stops the job.
	if js := f.state("a"); js.Paused || js.Runnable() {
		t.Errorf("a = %+v", js)
	}

	// --over-budget clears the budget hold and not a failure hold.
	f.d.pauseLifecycle("flow")
	res, _ = f.d.resumeLifecycle("flow", true)
	m = results(t, res)
	if m["a"].Result != ResultResumed || len(f.state("a").Holds) != 0 || !f.state("a").Runnable() {
		t.Errorf("a with over_budget: %+v, state %+v", m["a"], f.state("a"))
	}
	if m["b"].Result != ResultHeld || f.state("b").Holds["failures"] == "" {
		t.Errorf("b with over_budget: %+v", m["b"])
	}
}

// Attack input 8: a job paused by hand keeps its budget hold, whatever the flag says.
func TestLifecycleResumeOverBudgetSparesAPauseByHand(t *testing.T) {
	f := flowFixture(t)
	f.d.Store.SetPaused("a", true)
	f.d.Store.SetHold("a", "budget", "over")
	res, _ := f.d.resumeLifecycle("flow", true)
	if r := results(t, res)["a"]; r.Result != ResultStaysPaused {
		t.Errorf("a: %+v", r)
	}
	if js := f.state("a"); !js.Paused || js.Holds["budget"] == "" {
		t.Errorf("a = %+v", js)
	}
}

func TestLifecycleResumeJobNotLoaded(t *testing.T) {
	f := newLCFixture(t)
	f.put("b.yaml", "version: 1\nbogus: [\n")
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	f.d.Store.SetPaused("a", false)
	f.d.pauseLifecycle("flow")
	res, _ := f.d.resumeLifecycle("flow", false)
	m := results(t, res)
	if m["a"].Result != ResultResumed {
		t.Errorf("a: %+v", m["a"])
	}
	if m["b"].Result != ResultFailed || !strings.Contains(m["b"].Error, "job b is not loaded") {
		t.Errorf("b: %+v", m["b"])
	}
}

func TestLifecyclePauseCreatesAMissingRow(t *testing.T) {
	f := flowFixture(t)
	if _, err := f.d.Store.DB.Exec(`DELETE FROM jobs WHERE name='a'`); err != nil {
		t.Fatal(err)
	}
	res, _ := f.d.pauseLifecycle("flow")
	// A new row starts paused, so the job counts as already paused, and the row exists again.
	r := results(t, res)["a"]
	if r.Result != ResultAlreadyPaused {
		t.Errorf("a: %+v", r)
	}
	if js, err := f.d.Store.Job("a"); err != nil || !js.Paused {
		t.Errorf("row a = %+v, err %v", js, err)
	}
}

func TestLifecycleResultsFollowTheStageOrder(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", "version: 1\nname: flow\nstages:\n  - {job: b, approve: merge}\n  - {job: a, approve: merge}\n")
	f.d.reloadJobs()
	res, _ := f.d.pauseLifecycle("flow")
	if len(res.Jobs) != 2 || res.Jobs[0].Job != "b" || res.Jobs[1].Job != "a" {
		t.Errorf("order = %+v", res.Jobs)
	}
}

func TestBrokenLifecyclePausesAndResumes(t *testing.T) {
	f := flowFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "policy: {commands: [rm]}\n"))
	f.d.reloadJobs()
	res, err := f.d.pauseLifecycle("flow")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b"} {
		if r := results(t, res)[n]; r.Result != ResultPaused {
			t.Errorf("pause %s: %+v", n, r)
		}
	}
	res, _ = f.d.resumeLifecycle("flow", false)
	for _, n := range []string{"a", "b"} {
		if r := results(t, res)[n]; r.Result != ResultResumed {
			t.Errorf("resume %s: %+v", n, r)
		}
	}
}

func TestLifecycleMarkerSurvivesARestart(t *testing.T) {
	f := flowFixture(t)
	f.d.pauseLifecycle("flow")
	// A new daemon on the same store knows only what the store kept.
	d2 := restarted(f.d)
	d2.reloadJobs()
	res, err := d2.resumeLifecycle("flow", false)
	if err != nil {
		t.Fatal(err)
	}
	if r := results(t, res)["a"]; r.Result != ResultResumed {
		t.Errorf("a after the restart: %+v", r)
	}
}

func TestLifecycleRoutesUnknownName(t *testing.T) {
	f := newLCFixture(t)
	for _, verb := range []string{"pause", "resume"} {
		w := f.post("/lifecycles/dev/"+verb, "")
		if w.Code != 404 || !strings.Contains(w.Body.String(), `no lifecycle \"dev\". Known: none`) {
			t.Errorf("%s: code %d body %s", verb, w.Code, w.Body)
		}
	}
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	w := f.post("/lifecycles/dev/pause", "")
	if w.Code != 404 || !strings.Contains(w.Body.String(), `Known: flow`) {
		t.Errorf("code %d body %s", w.Code, w.Body)
	}
	// Attack input 6: a path that climbs out is an unknown name, and nothing changes.
	if w := f.post("/lifecycles/..%2Fjobs%2Fa/pause", ""); w.Code == 200 {
		t.Errorf("a name with a slash answered 200")
	}
	if f.state("a").Paused && f.state("a").PausedBy != "" {
		t.Error("a changed")
	}
}

func TestReloadRoute(t *testing.T) {
	f := flowFixture(t)
	f.put("d.yaml", strings.Replace(lcJobBody, "args: \"{repo}\"\n", "", 1))
	if w := f.post("/reload", ""); w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body)
	}
	if _, ok := f.d.Job("d"); !ok {
		t.Fatal("the reload did not load d")
	}
	// A new job starts paused with no marker. With mark, the lifecycle takes it over, and no
	// other job changes.
	f.d.Store.SetPaused("a", true)
	f.d.Store.SetPaused("c", true)
	if w := f.post("/reload", `{"lifecycle":"flow","mark":["a","b"]}`); w.Code != 200 {
		t.Fatalf("code %d: %s", w.Code, w.Body)
	}
	if js := f.state("a"); !js.Paused || js.PausedBy != "lifecycle:flow" {
		t.Errorf("a = %+v", js)
	}
	// b is not paused, so the mark leaves it alone. c is not in the list.
	if js := f.state("b"); js.Paused || js.PausedBy != "" {
		t.Errorf("b = %+v", js)
	}
	if js := f.state("c"); !js.Paused || js.PausedBy != "" {
		t.Errorf("c = %+v", js)
	}
	// A job that a person paused with another marker keeps it.
	f.d.Store.PauseFor("b", "lifecycle:old")
	f.post("/reload", `{"lifecycle":"flow","mark":["b"]}`)
	if js := f.state("b"); js.PausedBy != "lifecycle:old" {
		t.Errorf("b = %+v", js)
	}
}
