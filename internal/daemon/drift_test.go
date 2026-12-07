package daemon

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

const driftJobBody = "version: 1\nskill: s1\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\n"

// driftEditedBody is driftJobBody with another trigger.
const driftEditedBody = "version: 1\nskill: s1\ntrigger: {every: 6m}\npolicy: {commands: [ls]}\n"

// installDriftFixture writes a source folder for the lifecycle flow, installs it into the jobs
// folder of the fixture with a record and a source file, and reloads the daemon.
func installDriftFixture(t *testing.T, f *lcFixture) (src string, dest lifecycleinstall.Dest) {
	t.Helper()
	src = t.TempDir()
	for name, body := range map[string]string{
		"flow.lifecycle.yaml": "version: 1\nname: flow\ncwd: " + f.cwd + "\nstages:\n  - {job: a, approve: none}\n",
		"a.yaml":              driftJobBody,
		"skills/s1/SKILL.md":  "skill\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dest = lifecycleinstall.Dest{JobsDir: f.dir, Home: "/nohome", InstallsDir: paths.InstallsDir(),
		Commit: "4f2a9c1e0b7d5a6c8e9f00112233445566778899"}
	p, err := lifecycleinstall.PlanFor(src, "flow", dest)
	if err != nil {
		t.Fatal(err)
	}
	if err := lifecycleinstall.Apply(p); err != nil {
		t.Fatal(err)
	}
	f.d.reloadJobs()
	return src, dest
}

// The /lifecycles view carries the Drift that lifecycleinstall.Drift returns for the same
// fixture, which is what cue doctor prints.
func TestLifecycleViewCarriesTheDrift(t *testing.T) {
	f := newLCFixture(t)
	_, dest := installDriftFixture(t, f)

	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || lcs[0].Drift != nil {
		t.Fatalf("before the first check: %+v", lcs)
	}

	f.d.computeDrift()
	lcs = nil
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || lcs[0].Drift == nil {
		t.Fatalf("lifecycles = %+v", lcs)
	}
	dest.InstallsDir = ""
	want := lifecycleinstall.Drift(paths.InstallsDir(), "flow", dest)
	got := lcs[0].Drift
	if got.State != want.State || got.Commit != want.Commit || !reflect.DeepEqual(got.Lines(), want.Lines()) {
		t.Errorf("view drift = %+v\ndoctor drift = %+v", got, want)
	}
	if got.Commit != "4f2a9c1e0b7d5a6c8e9f00112233445566778899" || got.State != lifecycleinstall.StateSame {
		t.Errorf("drift = %+v", got)
	}
}

// A lifecycle with no record has no drift in the view.
func TestLifecycleWithoutARecordHasNoDrift(t *testing.T) {
	f := newLCFixture(t)
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	f.d.computeDrift()
	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || lcs[0].Drift != nil {
		t.Errorf("lifecycles = %+v", lcs)
	}
}

// The cache refreshes on the timer and after a reload. lifecycleViews only reads it: a change
// in the source folder shows after the next check, not before.
func TestDriftCacheRefresh(t *testing.T) {
	f := newLCFixture(t)
	src, _ := installDriftFixture(t, f)
	now := time.Now()
	f.d.refreshDrift(now) // the first check is due: none ran yet
	if r := f.d.driftReport("flow"); r == nil || r.State != lifecycleinstall.StateSame {
		t.Fatalf("report = %+v", r)
	}

	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte(driftEditedBody), 0o644); err != nil {
		t.Fatal(err)
	}
	// The view reads the cache and computes nothing.
	if v := f.d.lifecycleViews(); len(v) != 1 || v[0].Drift == nil || v[0].Drift.State != lifecycleinstall.StateSame {
		t.Fatalf("view = %+v", v)
	}
	f.d.refreshDrift(now.Add(driftEvery - time.Second)) // not due
	if r := f.d.driftReport("flow"); r.State != lifecycleinstall.StateSame {
		t.Errorf("the check ran before the timer: %+v", r)
	}
	f.d.refreshDrift(now.Add(driftEvery + time.Second)) // due
	r := f.d.driftReport("flow")
	if r.State != lifecycleinstall.StateDrift || len(r.Changed) != 1 || r.Changed[0].Label != "a" {
		t.Fatalf("after the timer: %+v", r)
	}

	// A reload asks for a check before the timer.
	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte(driftJobBody), 0o644); err != nil {
		t.Fatal(err)
	}
	f.d.refreshDrift(now.Add(driftEvery + 2*time.Second))
	if r := f.d.driftReport("flow"); r.State != lifecycleinstall.StateDrift {
		t.Fatalf("a check ran inside the timer: %+v", r)
	}
	f.put("c.yaml", strings.Replace(lcJobBody, "args: \"{repo}\"\n", "", 1)+"# changed\n")
	f.d.reloadJobs()
	f.d.refreshDrift(now.Add(driftEvery + 3*time.Second))
	if r := f.d.driftReport("flow"); r.State != lifecycleinstall.StateSame {
		t.Errorf("after the reload: %+v", r)
	}
}

// The check calls Drift outside Daemon.mu, and lifecycleViews calls it never.
func TestDriftRunsOutsideTheDaemonLock(t *testing.T) {
	f := newLCFixture(t)
	installDriftFixture(t, f)
	calls, held := 0, 0
	old := driftFn
	driftFn = func(installsDir, name string, dest lifecycleinstall.Dest) lifecycleinstall.Report {
		calls++
		if !f.d.mu.TryLock() {
			held++
		} else {
			f.d.mu.Unlock()
		}
		return old(installsDir, name, dest)
	}
	t.Cleanup(func() { driftFn = old })
	f.d.computeDrift()
	if calls != 1 || held != 0 {
		t.Fatalf("Drift ran %d times, %d of them under Daemon.mu", calls, held)
	}
	f.d.lifecycleViews()
	if calls != 1 {
		t.Errorf("lifecycleViews computed drift: %d calls", calls)
	}
}

// The reload log line names the recorded commit.
func TestRecordedCommit(t *testing.T) {
	f := newLCFixture(t)
	installDriftFixture(t, f)
	if got := recordedCommit("flow"); got != "4f2a9c1e0b7d" {
		t.Errorf("recordedCommit = %q", got)
	}
	if got := recordedCommit("other"); got != "" {
		t.Errorf("recordedCommit of a lifecycle with no source file = %q", got)
	}
}
