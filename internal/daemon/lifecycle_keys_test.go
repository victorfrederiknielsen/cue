package daemon

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// lifecycleV2 is the lifecycle flow as version 2, with a model and a limit when they are given.
func (f *lcFixture) lifecycleV2(model, limit string) string {
	body := strings.Replace(f.lifecycle("acme/x", ""), "version: 1", "version: 2", 1)
	if model != "" {
		body += "model: " + model + "\n"
	}
	if limit != "" {
		body += "limit: " + limit + "\n"
	}
	return body
}

// settingLines returns the summaries of the setting lines in the log of a job.
func settingLines(t *testing.T, d *Daemon, name string) []string {
	t.Helper()
	checks, err := d.Store.Checks(name, 50)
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

func hasLine(lines []string, want string) bool {
	for _, l := range lines {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

// GET /lifecycles has model and limit, and GET /jobs/{job} says which values come from the
// lifecycle, and which a job value hides.
func TestLifecycleModelAndLimitInTheAPI(t *testing.T) {
	f := newLCFixture(t)
	f.put("b.yaml", lcJobBody+"model: sonnet\n")
	f.put("flow.lifecycle.yaml", f.lifecycleV2("opus", "{daily_cost: 5, timeout: 30m}"))
	f.d.reloadJobs()

	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || lcs[0].Error != "" {
		t.Fatalf("lifecycles = %+v", lcs)
	}
	if lcs[0].Model != "opus" || lcs[0].Limit["daily_cost"] != "$5" || lcs[0].Limit["timeout"] != "30m" || len(lcs[0].Limit) != 2 {
		t.Errorf("model %q, limit %v", lcs[0].Model, lcs[0].Limit)
	}

	var a JobView
	getAPI(t, f.d, "/jobs/a", &a)
	if a.Sources == nil || a.Sources.Model == nil || *a.Sources.Model != (Source{Name: "model", Value: "opus", From: "lifecycle"}) {
		t.Fatalf("a sources = %+v", a.Sources)
	}
	want := []Source{
		{Name: "limit.daily_cost", Value: "$5", From: "lifecycle"},
		{Name: "limit.timeout", Value: "30m", From: "lifecycle"},
	}
	if len(a.Sources.Limit) != 2 || a.Sources.Limit[0] != want[0] || a.Sources.Limit[1] != want[1] {
		t.Errorf("a limit sources = %+v", a.Sources.Limit)
	}
	var b JobView
	getAPI(t, f.d, "/jobs/b", &b)
	if b.Sources == nil || b.Sources.Model == nil || *b.Sources.Model != (Source{Name: "model", Value: "sonnet", From: "job", Hides: "opus"}) {
		t.Errorf("b sources = %+v", b.Sources)
	}

	// A lifecycle with neither key shows neither.
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	lcs = nil
	getAPI(t, f.d, "/lifecycles", &lcs)
	if lcs[0].Model != "" || len(lcs[0].Limit) != 0 {
		t.Errorf("model %q, limit %v", lcs[0].Model, lcs[0].Limit)
	}
	a = JobView{}
	getAPI(t, f.d, "/jobs/a", &a)
	if a.Sources != nil && (a.Sources.Model != nil || len(a.Sources.Limit) != 0) {
		t.Errorf("a sources = %+v", a.Sources)
	}
}

// A change of the lifecycle model reloads each job that gets it. The setting line of each job names
// the lifecycle file, and says tui after one announcement. A hand edit says file, and a change of
// the job's own file names the job file.
func TestLifecycleModelChangeReloadsEachJob(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycleV2("sonnet", ""))
	f.put("b.yaml", lcJobBody+"model: haiku\n")
	f.d.reloadJobs()
	for n, want := range map[string]string{"a": "sonnet", "b": "haiku"} {
		j, ok := f.d.Job(n)
		if !ok || j.Model != want {
			t.Fatalf("job %s = %+v, want model %s", n, j, want)
		}
	}

	body := f.lifecycleV2("opus", "")
	f.d.announce(map[string]string{"flow.lifecycle.yaml": lifecycleinstall.HashHex([]byte(body))})
	f.put("flow.lifecycle.yaml", body)
	f.d.reloadJobs()
	if j, _ := f.d.Job("a"); j.Model != "opus" || j.Origin["model"] != "lifecycle" {
		t.Errorf("a model %q, origin %v", j.Model, j.Origin)
	}
	// Job a gets the new model and logs it. Job b keeps its own, so it has no model line.
	if lines := settingLines(t, f.d, "a"); !hasLine(lines, "setting model sonnet → opus in flow.lifecycle.yaml (tui)") {
		t.Errorf("a lines = %q", lines)
	}
	if lines := settingLines(t, f.d, "b"); hasLine(lines, "setting model") {
		t.Errorf("b lines = %q: it keeps its own model", lines)
	}

	// Both jobs get the model of one announcement: the first job does not delete it.
	f.put("b.yaml", lcJobBody)
	f.d.reloadJobs()
	body = f.lifecycleV2("haiku", "")
	f.d.announce(map[string]string{"flow.lifecycle.yaml": lifecycleinstall.HashHex([]byte(body))})
	f.put("flow.lifecycle.yaml", body)
	f.d.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if lines := settingLines(t, f.d, n); !hasLine(lines, "setting model opus → haiku in flow.lifecycle.yaml (tui)") {
			t.Errorf("%s lines = %q", n, lines)
		}
	}

	// A hand edit of the lifecycle file says file.
	f.put("flow.lifecycle.yaml", f.lifecycleV2("sonnet", ""))
	f.d.reloadJobs()
	for _, n := range []string{"a", "b"} {
		if lines := settingLines(t, f.d, n); !hasLine(lines, "setting model haiku → sonnet in flow.lifecycle.yaml (file)") {
			t.Errorf("%s lines = %q", n, lines)
		}
	}

	// A value that the job's own file gives names the job file.
	f.put("b.yaml", lcJobBody+"model: opus\n")
	f.d.reloadJobs()
	if lines := settingLines(t, f.d, "b"); !hasLine(lines, "setting model sonnet → opus in b.yaml (file)") {
		t.Errorf("b lines = %q", lines)
	}
}
