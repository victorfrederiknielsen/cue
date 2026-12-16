package daemon

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func budgetHeld(t *testing.T, d *Daemon, name string) bool {
	t.Helper()
	js, err := d.Store.Job(name)
	if err != nil {
		t.Fatal(err)
	}
	_, held := js.Holds["budget"]
	return held
}

// A job at its daily limit gets the budget hold. A clear by hand lasts for the rest of the
// day: the next dispatch and the end of a run do not set it again. The next day sets it
// again when the job is at its limit then.
func TestBudgetClearByHandLastsTheDay(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	t.Setenv("CUE_HOME", t.TempDir())
	defer func(f func() time.Time) { store.Now = f }(store.Now)
	day := time.Date(2026, 3, 4, 12, 0, 0, 0, time.Local)
	store.Now = func() time.Time { return day }

	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 100}, limitJob("a", 5), limitJob("b", 5))
	spend(t, d, "a", 5.01)
	spend(t, d, "b", 5.01)
	d.dispatch()
	if !budgetHeld(t, d, "a") || !budgetHeld(t, d, "b") {
		t.Fatal("dispatch did not set the budget holds")
	}

	if err := d.ClearHold("a", "budget"); err != nil {
		t.Fatal(err)
	}
	d.dispatch()
	if budgetHeld(t, d, "a") {
		t.Fatal("the next dispatch set the hold again after a clear by hand")
	}
	// A run that ends and spends more does not set it again on that day.
	err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "r1", Job: "a", Key: "k", Kind: store.KindRun})
	})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := d.Store.Run("r1")
	if err := d.endRun(r, harness.Outcome{Status: store.RunDone, Class: "item", Cost: 1}, store.EndDone); err != nil {
		t.Fatal(err)
	}
	if budgetHeld(t, d, "a") {
		t.Fatal("the end of a run set the hold again after a clear by hand")
	}
	// The other job keeps its hold.
	if !budgetHeld(t, d, "b") {
		t.Fatal("the clear of a cleared the hold of b")
	}

	// The next day: the job is at its limit again, and the hold comes back.
	store.Now = func() time.Time { return day.AddDate(0, 0, 1) }
	spend(t, d, "a", 6)
	d.dispatch()
	if !budgetHeld(t, d, "a") {
		t.Fatal("the next day did not set the hold")
	}
}

// cue resume --over-budget and a lifecycle resume with over_budget clear the hold for the
// rest of the day, as cue hold clear does.
func TestResumeOverBudgetLastsTheDay(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 100}, limitJob("a", 5))
	spend(t, d, "a", 7)
	d.dispatch()
	if !budgetHeld(t, d, "a") {
		t.Fatal("no hold")
	}
	mux := http.NewServeMux()
	d.routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/jobs/a/resume?over_budget=1", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	d.dispatch()
	if budgetHeld(t, d, "a") {
		t.Fatal("dispatch set the hold again after resume --over-budget")
	}

	// A resume without the flag keeps the hold of another job.
	d2 := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 100}, limitJob("c", 5))
	spend(t, d2, "c", 7)
	d2.dispatch()
	mux2 := http.NewServeMux()
	d2.routes(mux2)
	mux2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/jobs/c/resume", nil))
	d2.dispatch()
	if !budgetHeld(t, d2, "c") {
		t.Fatal("a resume without --over-budget cleared the hold")
	}
}

func TestLifecycleResumeOverBudgetLastsTheDay(t *testing.T) {
	f := flowFixture(t)
	f.d.setLimit("a", 5)
	spend(t, f.d, "a", 9)
	f.d.dispatch()
	if !budgetHeld(t, f.d, "a") {
		t.Fatal("no hold")
	}
	f.d.pauseLifecycle("flow")
	if _, err := f.d.resumeLifecycle("flow", true); err != nil {
		t.Fatal(err)
	}
	f.d.dispatch()
	if budgetHeld(t, f.d, "a") {
		t.Fatal("dispatch set the hold again after a lifecycle resume with over_budget")
	}
}

// cue why names the command that clears a budget hold, and the command works.
func TestWhyBudgetActionWorks(t *testing.T) {
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2, DailyCost: 100}, limitJob("a", 5))
	spend(t, d, "a", 5)
	d.dispatch()
	w, err := d.Why("job:a")
	if err != nil {
		t.Fatal(err)
	}
	if w.Action != "cue hold clear job:a budget" {
		t.Fatalf("action = %q", w.Action)
	}
	if err := d.ClearHold("a", "budget"); err != nil {
		t.Fatal(err)
	}
	d.dispatch()
	if w, _ := d.Why("job:a"); strings.Contains(w.Text, "hold") {
		t.Errorf("why after the clear = %+v", w)
	}
}
