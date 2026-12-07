package daemon

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// mutateCfg changes the config snapshot of a test daemon.
func (d *Daemon) mutateCfg(fn func(*config.Config)) {
	c := d.cfg()
	fn(&c)
	d.setCfg(c)
}

// configFixture is a daemon on an empty config folder.
type configFixture struct {
	t    *testing.T
	d    *Daemon
	file string
	log  *bytes.Buffer
	tick int64
}

func newConfigFixture(t *testing.T, initial string) *configFixture {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	if err := os.MkdirAll(filepath.Join(dir, "jobs"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := &configFixture{t: t, file: filepath.Join(dir, "config.yaml"), log: &bytes.Buffer{}}
	f.write(initial)
	f.d = testDaemon(t, config.Config{})
	f.d.Log = log.New(&syncWriter{w: f.log}, "", 0)
	f.d.loadStartConfig()
	return f
}

// syncWriter makes a buffer safe for the daemon's goroutines.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// write replaces config.yaml and gives it a new modification time.
func (f *configFixture) write(body string) {
	f.t.Helper()
	if err := os.WriteFile(f.file, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.tick++
	mt := time.Unix(1_700_000_000+f.tick, 0)
	if err := os.Chtimes(f.file, mt, mt); err != nil {
		f.t.Fatal(err)
	}
}

func (f *configFixture) logText() string {
	return f.log.String()
}

func TestConfigReloadGivesTheNewValueToTheNextTick(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	if got := f.d.snapshot(time.Now()).maxRuns; got != 4 {
		t.Fatalf("maxRuns = %d, want 4", got)
	}
	f.write("max_runs: 6\ndaily_cost: 30\n")
	f.d.reloadJobs()
	in := f.d.snapshot(time.Now())
	if in.maxRuns != 6 {
		t.Errorf("maxRuns = %d, want 6", in.maxRuns)
	}
	if got := f.d.cfg().DailyCost; got != 30 {
		t.Errorf("DailyCost = %v, want 30", got)
	}
	if !strings.Contains(f.logText(), "setting max_runs 4 → 6 in config.yaml (file)") {
		t.Errorf("log = %q", f.logText())
	}
}

// A config.yaml that cannot be read keeps the last good values; it does not reset them to
// the defaults.
func TestConfigReloadKeepsTheValuesWhenTheFileCannotBeRead(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 6\n")
	f.write("max_runs: 8\n")
	if err := os.Chmod(paths.ConfigFile(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(paths.ConfigFile(), 0o600) })
	if _, err := os.ReadFile(paths.ConfigFile()); err == nil {
		t.Skip("the file is readable at mode 0 (running as root)")
	}
	f.d.reloadJobs()
	if got := f.d.cfg().MaxRuns; got != 6 {
		t.Errorf("MaxRuns = %d after an unreadable file, want 6", got)
	}
	if f.d.configError() == "" {
		t.Error("config_error is empty after an unreadable file")
	}
}

func TestConfigReloadKeepsTheLastGoodValues(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 6\n")
	f.write("max_runs: [not a number\n")
	f.d.reloadJobs()
	if got := f.d.cfg().MaxRuns; got != 6 {
		t.Errorf("MaxRuns = %d after a broken file, want 6", got)
	}
	if f.d.configError() == "" {
		t.Error("config_error is empty after a broken file")
	}
	f.write("max_runs: 8\n")
	f.d.reloadJobs()
	if got := f.d.cfg().MaxRuns; got != 8 {
		t.Errorf("MaxRuns = %d after a good file, want 8", got)
	}
	if e := f.d.configError(); e != "" {
		t.Errorf("config_error = %q after a good file", e)
	}
}

func TestConfigReloadLeavesTheKeysThatAreReadAtStart(t *testing.T) {
	f := newConfigFixture(t, "path: /bin\n")
	f.write("path: /other\nwebhooks: {listen: 127.0.0.1:1}\nmax_runs: 2\n")
	f.d.reloadJobs()
	c := f.d.cfg()
	if c.Path != "/bin" || c.Webhooks.Listen != "" {
		t.Errorf("path = %q, listen = %q: a start-only key changed", c.Path, c.Webhooks.Listen)
	}
	if c.MaxRuns != 2 {
		t.Errorf("MaxRuns = %d, want 2", c.MaxRuns)
	}
}

func TestSettingLineSaysWhoMadeTheChange(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	body := "max_runs: 5\n"
	f.d.announce(map[string]string{"config.yaml": lifecycleinstall.HashHex([]byte(body))})
	f.write(body)
	f.d.reloadJobs()
	if !strings.Contains(f.logText(), "setting max_runs 4 → 5 in config.yaml (tui)") {
		t.Errorf("log = %q", f.logText())
	}
	f.write("max_runs: 7\n")
	f.d.reloadJobs()
	if !strings.Contains(f.logText(), "setting max_runs 5 → 7 in config.yaml (file)") {
		t.Errorf("log = %q", f.logText())
	}
	if n := strings.Count(f.logText(), "setting max_runs"); n != 2 {
		t.Errorf("%d setting lines, want 2: %q", n, f.logText())
	}
}

func TestSettingLineOfAJobGoesToTheJobLog(t *testing.T) {
	f := newConfigFixture(t, "")
	dir := filepath.Dir(f.file)
	jf := filepath.Join(dir, "jobs", "x.yaml")
	write := func(body string, tick int64) {
		if err := os.WriteFile(jf, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := time.Unix(1_700_000_000+tick, 0)
		os.Chtimes(jf, mt, mt)
	}
	const base = "version: 1\nskill: s\ntrigger: {every: 5m}\npolicy: {commands: [ls]}\n"
	write(base+"limit:\n  daily_cost: 5\n", 1)
	f.d.reloadJobs()
	write(base+"limit:\n  daily_cost: 10\n", 2)
	f.d.reloadJobs()
	checks, err := f.d.Store.Checks("x", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range checks {
		if c.Hook == "setting" && strings.Contains(c.Summary, "setting limit.daily_cost $5 → $10 in x.yaml (file)") {
			found = true
		}
	}
	if !found {
		t.Errorf("no setting line in the job log: %+v", checks)
	}
}

func TestReloadWithNoBodyStillWorks(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	mux := http.NewServeMux()
	f.d.routes(mux)
	f.write("max_runs: 9\n")
	req := httptest.NewRequest("POST", "/reload", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := f.d.cfg().MaxRuns; got != 9 {
		t.Errorf("MaxRuns = %d, want 9", got)
	}
}

func TestReloadAnnounceBodyMarksTheChangeAsTUI(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	mux := http.NewServeMux()
	f.d.routes(mux)
	body := "max_runs: 3\n"
	f.write(body)
	req := httptest.NewRequest("POST", "/reload", strings.NewReader(`{"announce": {"config.yaml": "`+lifecycleinstall.HashHex([]byte(body))+`"}}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(f.logText(), "(tui)") {
		t.Errorf("log = %q", f.logText())
	}
}

func TestStatusShowsTheConfigError(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	mux := http.NewServeMux()
	f.d.routes(mux)
	f.write("max_runs: [x\n")
	f.d.reloadJobs()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/status", nil))
	var st struct {
		ConfigError string `json:"config_error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(st.ConfigError, "config.yaml") {
		t.Errorf("config_error = %q", st.ConfigError)
	}
}

// A running run keeps the limits that it got at its start. The test starts a run, changes
// the job and config.yaml, and reads the spec that the run got.
func TestRunningRunKeepsItsStartLimits(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	f := newConfigFixture(t, "max_runs: 4\n")
	j := &job.Job{Name: "x", Harness: "exec", Command: []string{"true"}, Cwd: t.TempDir(),
		Trigger: job.Trigger{Every: job.Duration(time.Minute)},
		Limit:   job.Limit{MaxRuns: 1, MaxItems: 5, MaxQueue: 10, Timeout: job.Duration(90 * time.Second), MaxCost: 2}}
	f.d.CueBin = "/usr/bin/true"
	f.d.jobs["x"] = j
	f.d.Store.EnsureJob("x")
	if _, err := f.d.Store.CommitGate("x", 0, nil, []store.GateItem{{ID: "a", Key: "k"}}, nil, "k"); err != nil {
		t.Fatal(err)
	}
	id, err := f.d.launch(j, "k", harness.ModeRun, nil, "")
	if err != nil || id == "" {
		t.Fatalf("launch = %q, %v", id, err)
	}
	specPath := protocol.SpecFile(paths.RunDir(id))
	var before protocol.Spec
	if err := protocol.ReadJSON(specPath, &before); err != nil {
		t.Fatal(err)
	}
	if before.TimeoutSec != 90 {
		t.Fatalf("TimeoutSec = %d at the start, want 90", before.TimeoutSec)
	}

	// The job file and config.yaml change while the run is going.
	changed := *j
	changed.Limit.Timeout = job.Duration(10 * time.Second)
	changed.Limit.MaxCost = 9
	f.d.mu.Lock()
	f.d.jobs["x"] = &changed
	f.d.mu.Unlock()
	f.write("max_runs: 9\n")
	f.d.reloadJobs()

	var after protocol.Spec
	if err := protocol.ReadJSON(specPath, &after); err != nil {
		t.Fatal(err)
	}
	if after.TimeoutSec != 90 {
		t.Errorf("TimeoutSec = %d after the change, want 90", after.TimeoutSec)
	}
	if j.Limit.Timeout.D() != 90*time.Second || j.Limit.MaxCost != 2 {
		t.Errorf("the job value of the run changed: %+v", j.Limit)
	}
	if got := f.d.cfg().MaxRuns; got != 9 {
		t.Errorf("the next snapshot has MaxRuns %d, want 9", got)
	}
}

// A run keeps the limits that it got at its start, even when the job file changes.
func TestConfigSnapshotIsStableDuringOneDispatch(t *testing.T) {
	f := newConfigFixture(t, "max_runs: 4\n")
	snap := f.d.cfg()
	f.write("max_runs: 9\n")
	f.d.reloadJobs()
	if snap.MaxRuns != 4 {
		t.Errorf("a snapshot changed: %d", snap.MaxRuns)
	}
	if f.d.cfg().MaxRuns != 9 {
		t.Errorf("the next snapshot has %d, want 9", f.d.cfg().MaxRuns)
	}
}
