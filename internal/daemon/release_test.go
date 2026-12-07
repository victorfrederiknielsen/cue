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
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// spend adds cost to a job for today.
func spend(t *testing.T, d *Daemon, name string, cost float64) {
	t.Helper()
	if _, err := d.Store.DB.Exec(`INSERT INTO costs(job,day,cost) VALUES(?,?,?) ON CONFLICT(job,day) DO UPDATE SET cost=excluded.cost`, name, store.Today(), cost); err != nil {
		t.Fatal(err)
	}
}

func limitJob(name string, daily float64) *job.Job {
	j := testJob(name, 1, 50, "normal")
	j.Limit.DailyCost = daily
	return j
}

func (d *Daemon) setLimit(name string, daily float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := *d.jobs[name]
	c.Limit.DailyCost = daily
	d.jobs[name] = &c
}

// The release clears the hold when the limit is above today's spend, and not before. It never
// changes the pause of the job.
func TestReleaseBudgetHold(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 10))
	d.Store.SetPaused("a", true)
	d.Store.SetHold("a", "budget", "daily_cost $10.00 reached")
	spend(t, d, "a", 4)
	res, err := d.ReleaseBudgetHold("a")
	if err != nil || !res.Released || res.Limit != 10 || res.Spent != 4 {
		t.Fatalf("release = %+v, %v", res, err)
	}
	js, _ := d.Store.Job("a")
	if _, held := js.Holds["budget"]; held {
		t.Error("the hold stays")
	}
	if !js.Paused {
		t.Error("the release unpaused a job that the user paused")
	}
}

func TestReleaseBudgetHoldKeepsItWhenTheSpendIsAtTheLimit(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 5))
	d.Store.SetHold("a", "budget", "daily_cost $5.00 reached")
	for _, spent := range []float64{5, 5.02} {
		spend(t, d, "a", spent)
		res, err := d.ReleaseBudgetHold("a")
		if err != nil || res.Released || res.Limit != 5 || res.Spent != spent {
			t.Fatalf("spent %v: release = %+v, %v", spent, res, err)
		}
		js, _ := d.Store.Job("a")
		if _, held := js.Holds["budget"]; !held {
			t.Errorf("spent %v: the hold is gone", spent)
		}
	}
}

// A job with no limit has no budget to be over: the hold goes.
func TestReleaseBudgetHoldWithNoLimit(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 0))
	d.Store.SetHold("a", "budget", "daily_cost $5.00 reached")
	spend(t, d, "a", 99)
	res, err := d.ReleaseBudgetHold("a")
	if err != nil || !res.Released {
		t.Fatalf("release = %+v, %v", res, err)
	}
}

// A job that is not loaded, and a job with no budget hold, release nothing.
func TestReleaseBudgetHoldWithNothingToRelease(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 10))
	if res, err := d.ReleaseBudgetHold("a"); err != nil || res.Released {
		t.Errorf("no hold: %+v, %v", res, err)
	}
	if res, err := d.ReleaseBudgetHold("nope"); err != nil || res.Released {
		t.Errorf("no job: %+v, %v", res, err)
	}
	// Another hold stays.
	d.Store.SetHold("a", "failures", "3 failed checks")
	d.ReleaseBudgetHold("a")
	if js, _ := d.Store.Job("a"); js.Holds["failures"] == "" {
		t.Error("the release cleared another hold")
	}
}

// The route answers with the limit and the spend, and does not unpause a paused job.
func TestReleaseBudgetHoldRoute(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 10))
	mux := http.NewServeMux()
	d.routes(mux)
	d.Store.SetPaused("a", true)
	d.Store.SetHold("a", "budget", "daily_cost $10.00 reached")
	spend(t, d, "a", 4.98)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/jobs/a/holds/budget/release", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got struct {
		Released bool    `json:"released"`
		Limit    float64 `json:"limit"`
		Spent    float64 `json:"spent"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Released || got.Limit != 10 || got.Spent != 4.98 {
		t.Errorf("answer = %+v", got)
	}
	if js, _ := d.Store.Job("a"); !js.Paused || js.Holds["budget"] != "" {
		t.Errorf("state = %+v", js)
	}
	// Spend at the limit: the hold stays.
	d.Store.SetHold("a", "budget", "daily_cost $10.00 reached")
	spend(t, d, "a", 10)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/jobs/a/holds/budget/release", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Released {
		t.Errorf("answer = %+v, %v", got, err)
	}
	if js, _ := d.Store.Job("a"); js.Holds["budget"] == "" {
		t.Error("the hold is gone")
	}
}

// A raise, an undo, and a dispatch: the undo puts the old limit back, and the next dispatch sets
// the hold again when the spend is at the old limit or above.
func TestBudgetHoldComesBackAfterAnUndo(t *testing.T) {
	d := testDaemon(t, config.Config{}, limitJob("a", 5))
	spend(t, d, "a", 5.02)
	d.dispatch()
	if js, _ := d.Store.Job("a"); js.Holds["budget"] == "" {
		t.Fatal("the dispatch did not set the hold")
	}
	// A raise of the limit, and the release.
	d.setLimit("a", 10)
	if res, err := d.ReleaseBudgetHold("a"); err != nil || !res.Released {
		t.Fatalf("release = %+v, %v", res, err)
	}
	d.dispatch()
	if js, _ := d.Store.Job("a"); js.Holds["budget"] != "" {
		t.Error("the dispatch set the hold under the new limit")
	}
	// The undo puts the old limit back. No extra call: the dispatch sets the hold.
	d.setLimit("a", 5)
	d.dispatch()
	if js, _ := d.Store.Job("a"); js.Holds["budget"] == "" {
		t.Error("the hold did not come back at the old limit")
	}
}

// The setting line of a policy change shows each entry that came or went, with its list.
func TestSettingLineOfAPolicyChange(t *testing.T) {
	f := newConfigFixture(t, "")
	dir := filepath.Dir(f.file)
	jf := filepath.Join(dir, "jobs", "x.yaml")
	var tick int64
	write := func(body string) string {
		t.Helper()
		if err := os.WriteFile(jf, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		tick++
		mt := time.Unix(1_700_000_000+tick, 0)
		os.Chtimes(jf, mt, mt)
		return lifecycleinstall.HashHex([]byte(body))
	}
	lines := func() []string {
		checks, err := f.d.Store.Checks("x", 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range checks {
			if c.Hook == "setting" {
				out = append(out, c.Summary)
			}
		}
		return out
	}
	has := func(want string) {
		t.Helper()
		for _, l := range lines() {
			if l == want {
				return
			}
		}
		t.Errorf("no line %q in %q", want, lines())
	}
	const head = "version: 1\nskill: s\ntrigger: {every: 5m}\n"
	write(head + "policy: {commands: [ls]}\n")
	f.d.reloadJobs()
	if n := len(lines()); n != 0 {
		t.Fatalf("the first load logged %d lines", n)
	}
	// A hand edit: +cat, with (file).
	write(head + "policy: {commands: [ls, cat]}\n")
	f.d.reloadJobs()
	has("setting policy.commands +cat in x.yaml (file)")
	// A swap of two entries shows as a removal and an addition. The TUI announced it.
	hash := write(head + "policy: {commands: [ls, wc]}\n")
	f.d.announce(map[string]string{"x.yaml": hash})
	f.d.reloadJobs()
	has("setting policy.commands +wc in x.yaml (tui)")
	has("setting policy.commands −cat in x.yaml (tui)")
	// The permission and the cwd show old → new. The cwd is a folder, so the daemon can read it.
	cwd := t.TempDir()
	write(head + "permission: ask\ncwd: " + cwd + "\npolicy: {commands: [ls, wc]}\n")
	f.d.reloadJobs()
	has("setting permission auto → ask in x.yaml (file)")
	has("setting cwd none → " + cwd + " in x.yaml (file)")
	// A server shows by name and command, and its arguments show as a fingerprint only.
	write(head + "permission: ask\ncwd: " + cwd + "\npolicy: {commands: [ls, wc]}\nmcp_servers:\n  b:\n    command: node\n    args: [token-123]\n    env: {K: secret-value}\n")
	f.d.reloadJobs()
	var server string
	for _, l := range lines() {
		if strings.HasPrefix(l, "setting mcp_servers +b node args:") {
			server = l
		}
	}
	if server == "" || strings.Contains(server, "token-123") || strings.Contains(server, "secret-value") {
		t.Errorf("server line = %q in %q", server, lines())
	}
	// Other rows keep old → new, and a widening row logs no count.
	write(head + "permission: ask\ncwd: " + cwd + "\npolicy: {commands: [ls, wc]}\nlimit:\n  daily_cost: 7\nmcp_servers:\n  b:\n    command: node\n    args: [token-123]\n")
	f.d.reloadJobs()
	has("setting limit.daily_cost none → $7 in x.yaml (file)")
	for _, l := range lines() {
		if strings.Contains(l, "entries") || strings.Contains(l, "servers →") {
			t.Errorf("a count in the log: %q", l)
		}
	}
}
