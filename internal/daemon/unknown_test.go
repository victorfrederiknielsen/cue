package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// call sends one request to the routes of d, without auth, and returns the code and the
// error text of the answer ("" when it has none).
func call(t *testing.T, d *Daemon, method, path, body string) (int, string) {
	t.Helper()
	mux := http.NewServeMux()
	d.routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var e struct {
		Error string `json:"error"`
	}
	json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, e.Error
}

// An unknown job, run, or item is an error with the text "no <kind> <id>", and the
// route changes nothing.
func TestRoutesRefuseAnUnknownRef(t *testing.T) {
	d := testDaemon(t, config.Config{}, testJob("a", 1, 50, "normal"))
	cases := []struct{ method, path, body, want string }{
		{"GET", "/jobs/nope", "", "no job nope"},
		{"GET", "/jobs/nope/checks", "", "no job nope"},
		{"POST", "/jobs/nope/pause", "", "no job nope"},
		{"POST", "/jobs/nope/cursor/reset", "", "no job nope"},
		{"POST", "/jobs/nope/holds/budget/clear", "", "no job nope"},
		{"GET", "/items/nope", "", "no item nope"},
		{"GET", "/items/nope/checks", "", "no item nope"},
		{"GET", "/runs/nope", "", "no run nope"},
		{"POST", "/runs/nope/cancel", "", "no run nope"},
		{"POST", "/retry", `{"Ref":"item:nope"}`, "no item nope"},
		{"POST", "/retry", `{"Ref":"run:nope"}`, "no run nope"},
		{"POST", "/dismiss", `{"refs":["item:nope"]}`, "no item nope"},
		{"POST", "/dismiss", `{"refs":["run:nope"]}`, "no run nope"},
		{"POST", "/dismiss", `{"refs":["job:a"]}`, "job:a has no row in the inbox"},
		{"POST", "/dismiss", `{"refs":["foo:bar"]}`, "foo:bar has no row in the inbox"},
		{"POST", "/clean", `{"Ref":"item:nope"}`, "no item nope"},
		{"POST", "/harnesses/nope/probe", "", "no harness nope"},
		{"GET", "/items?status=bogus", "", `unknown item status "bogus"`},
		{"GET", "/runs?status=ready", "", `unknown run status "ready"`},
	}
	for _, c := range cases {
		code, msg := call(t, d, c.method, c.path, c.body)
		if code < 400 || !strings.HasPrefix(msg, c.want) {
			t.Errorf("%s %s %s: %d %q, want an error %q", c.method, c.path, c.body, code, msg, c.want)
		}
	}
	if _, err := d.Store.Job("nope"); err == nil {
		t.Error("pause of an unknown job made a store row")
	}
	if n, _ := d.Store.DB.Query(`SELECT ref FROM dismissed`); n != nil {
		defer n.Close()
		if n.Next() {
			t.Error("a refused dismiss stored a row")
		}
	}
	// A known job and a known status still answer.
	if code, msg := call(t, d, "GET", "/jobs/a", ""); code != 200 {
		t.Errorf("GET /jobs/a: %d %q", code, msg)
	}
	if code, msg := call(t, d, "GET", "/items?status=ready,done", ""); code != 200 {
		t.Errorf("GET /items with known statuses: %d %q", code, msg)
	}
	if code, msg := call(t, d, "POST", "/jobs/a/pause", ""); code != 200 {
		t.Errorf("pause of a known job: %d %q", code, msg)
	}
}

// A job with a file that does not load is known: cue pause and cue show reach it.
func TestRoutesKnowAJobThatDoesNotLoad(t *testing.T) {
	d := testDaemon(t, config.Config{})
	d.jobErrs["broken"] = "bad yaml"
	if code, msg := call(t, d, "POST", "/jobs/broken/pause", ""); code != 200 {
		t.Fatalf("pause: %d %q", code, msg)
	}
	if code, msg := call(t, d, "GET", "/jobs/broken", ""); code != 200 {
		t.Fatalf("show: %d %q", code, msg)
	}
}

// cue dismiss job:<name> dismisses each inbox row of the job, by the key the inbox reads.
func TestDismissOfAJobRefHidesItsInboxRows(t *testing.T) {
	d := testDaemon(t, config.Config{}, testJob("a", 1, 50, "normal"))
	d.Store.SetHold("a", "failures", "3 failed runs")
	has := func() bool {
		for _, r := range d.Inbox() {
			if r.Ref == "job:a" {
				return true
			}
		}
		return false
	}
	if !has() {
		t.Fatal("no inbox row for the hold")
	}
	if err := d.Dismiss("job:a"); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("the row stays after the dismiss")
	}
	if err := d.Dismiss("job:a"); err == nil {
		t.Fatal("a second dismiss found a row")
	}
}

// The text of a retry says what happened to the item.
func TestRetryTextSaysWhatHappened(t *testing.T) {
	failedEnded := store.Item{ID: "i1", Status: store.Done, Hook: "ended", HookAttempts: store.MaxEndedTries}
	cases := []struct {
		name          string
		before, after store.Item
		want          string
	}{
		{"unsure item", store.Item{ID: "i1", Status: store.Unsure}, store.Item{ID: "i1", Status: store.Ready}, "item:i1 is ready again"},
		{"preparing item", store.Item{ID: "i1", Status: store.Preparing, Hook: "prepare"}, store.Item{ID: "i1", Status: store.Preparing, Hook: "prepare"},
			"item:i1 is preparing: its prepare hook runs now"},
		{"failed ended hook", failedEnded, failedEnded, "the ended hook of item:i1 runs again; the item stays done"},
		{"reopen waits for ended", store.Item{ID: "i1", Status: store.Stuck}, store.Item{ID: "i1", Status: store.Stuck, Hook: "ended"},
			"the ended hook of item:i1 runs first; then the item starts again"},
	}
	for _, c := range cases {
		if got := retryText(c.before, c.after); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A retry of an item of a job that is not loaded says that no run starts.
func TestRetryOfAnItemOfAJobThatIsNotLoaded(t *testing.T) {
	d := testDaemon(t, config.Config{}, testJob("a", 1, 50, "normal"))
	if _, err := d.Store.CommitGate("a", 0, nil, []store.GateItem{{ID: "x", Key: "k"}}, nil, "a"); err != nil {
		t.Fatal(err)
	}
	its, _ := d.Store.Items("a", nil, 10)
	d.Store.DB.Exec(`UPDATE items SET status=? WHERE id=?`, store.Stuck, its[0].ID)
	delete(d.jobs, "a")
	msg, err := d.Retry("item:" + its[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	want := "item:" + its[0].ID + " is ready again; job:a is not loaded, so no run starts until it loads"
	if msg != want {
		t.Fatalf("%q, want %q", msg, want)
	}
}

// A run ends by the harness in its spec file, also when its job file is gone.
func TestRunHarnessComesFromTheSpec(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	j := testJob("a", 1, 50, "normal")
	j.Harness = "claude-code"
	d := testDaemon(t, config.Config{}, j)
	r := store.Run{ID: "r1", Job: "a"}
	if got := d.runHarness(r); got != "claude-code" {
		t.Fatalf("no spec, loaded job: %q", got)
	}
	dir := paths.RunDir("r1")
	os.MkdirAll(dir, 0o700)
	if err := protocol.WriteJSON(protocol.SpecFile(dir), protocol.Spec{Harness: "exec"}, 0o600); err != nil {
		t.Fatal(err)
	}
	delete(d.jobs, "a")
	if got := d.runHarness(r); got != "exec" {
		t.Fatalf("spec of an exec run of a deleted job: %q", got)
	}
	os.Remove(filepath.Join(dir, "spec.json"))
	if got := d.runHarness(r); got != "claude-code" {
		t.Fatalf("no spec, no job: %q", got)
	}
}
