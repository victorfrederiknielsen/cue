package cli

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// muxClient serves mux on the control socket of a temporary CUE_HOME and returns a client.
func muxClient(t *testing.T, mux *http.ServeMux) *client.Client {
	t.Helper()
	if os.Getenv("CUE_TEST_SANDBOX") != "" {
		t.Skip("CUE_TEST_SANDBOX is set: the sandbox of a run refuses to bind a Unix socket")
	}
	// A socket path must stay short, so the folder is not t.TempDir().
	home, err := os.MkdirTemp("", "cue")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("CUE_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "client.token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(home, "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	c, err := client.New()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestParseRef(t *testing.T) {
	good := []struct {
		in       string
		kinds    []string
		kind, id string
	}{
		{"job:t", []string{"job"}, "job", "t"},
		{"t", []string{"job"}, "job", "t"},
		{"lifecycle:dev", []string{"job", "lifecycle"}, "lifecycle", "dev"},
		{"r123", []string{"run"}, "run", "r123"},
	}
	for _, c := range good {
		kind, id, err := parseRef(c.in, c.kinds...)
		if err != nil || kind != c.kind || id != c.id {
			t.Errorf("parseRef(%q) = %q %q %v", c.in, kind, id, err)
		}
	}
	bad := []struct {
		in    string
		kinds []string
		want  string
	}{
		{"job:", []string{"job"}, `"job:" is not a ref, such as job:<name>`},
		{"foo:bar", []string{"job"}, `"foo:bar" is not a ref, such as job:<name>`},
		{"job:t", []string{"run"}, `"job:t" is not a ref, such as run:<id>`},
		{"run:", []string{"run", "item"}, `"run:" is not a ref, such as run:<id> or item:<id>`},
		{"x:y", []string{"job", "run", "item"}, `"x:y" is not a ref, such as job:<name>, run:<id>, or item:<id>`},
	}
	for _, c := range bad {
		if _, _, err := parseRef(c.in, c.kinds...); err == nil || err.Error() != c.want {
			t.Errorf("parseRef(%q, %v) = %v, want %q", c.in, c.kinds, err, c.want)
		}
	}
}

func TestShowRefRefusesWhatItDoesNotUse(t *testing.T) {
	for in, want := range map[string]string{
		"job:t":         "job t",
		"lifecycle:dev": "lifecycle dev",
		"r1 --full":     "run r1",
		"i1":            "item i1",
		"build":         "job build",
	} {
		kind, id, err := showRef(strings.Fields(in))
		if err != nil || kind+" "+id != want {
			t.Errorf("showRef(%q) = %q %q %v, want %q", in, kind, id, err, want)
		}
	}
	for in, want := range map[string]string{
		"job:t extra":  `unknown argument "extra"`,
		"job:t --wide": "unknown flag --wide",
		"job:":         `"job:" is not a ref`,
		"foo:bar":      `"foo:bar" is not a ref, such as job:<name>, run:<id>, item:<id>, or lifecycle:<name>`,
		"harness:x":    `"harness:x" is not a ref`,
		"":             "give a ref",
	} {
		if _, _, err := showRef(strings.Fields(in)); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("showRef(%q) = %v, want %q", in, err, want)
		}
	}
}

// The commands refuse a bad ref or an extra argument before they call the daemon, so a nil
// client is enough.
func TestCommandsRefuseBadArguments(t *testing.T) {
	o := &out{}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"cancel run:", cmdCancel(nil, o, []string{"run:"}), `"run:" is not a ref`},
		{"cancel two refs", cmdCancel(nil, o, []string{"run:a", "run:b"}), "give one ref, not 2"},
		{"inbox --count extra", cmdInbox(nil, o, []string{"--count", "extra"}), `unknown argument "extra"`},
		{"harness bogus", cmdHarness(nil, o, []string{"bogus"}), "usage: cue harness"},
		{"harness status extra", cmdHarness(nil, o, []string{"status", "x"}), "usage: cue harness"},
		{"harness probe job:x", cmdHarness(nil, o, []string{"probe", "job:x"}), `"job:x" is not a ref, such as harness:<name>`},
		{"logs lifecycle:x", cmdLogs(nil, o, []string{"lifecycle:x"}), `"lifecycle:x" is not a ref, such as run:<id>, item:<id>, or job:<name>`},
		{"logs foo:bar", cmdLogs(nil, o, []string{"foo:bar"}), `"foo:bar" is not a ref`},
		{"cursor reset job:", cmdCursor(nil, o, []string{"reset", "job:"}), `"job:" is not a ref`},
		{"check job:", cmdCheck(nil, o, []string{"job:"}), `"job:" is not a ref`},
		{"check extra", cmdCheck(nil, o, []string{"job:a", "job:b"}), "give one ref, not 2"},
		{"retry foo:bar", cmdRetry(nil, o, []string{"foo:bar"}), `"foo:bar" is not a ref, such as item:<id> or run:<id>`},
		{"retry extra", cmdRetry(nil, o, []string{"item:a", "x"}), `unknown argument "x"`},
		{"item clean run:x", cmdItem(nil, o, []string{"clean", "run:x"}), `"run:x" is not a ref, such as item:<id>`},
		{"pause foo:bar", cmdPause(nil, o, "pause", []string{"foo:bar"}), `"foo:bar" is not a ref`},
		{"rm job:", cmdRemove(nil, o, []string{"job:", "--yes"}), `"job:" is not a ref`},
	}
	for _, c := range cases {
		if c.err == nil || !strings.HasPrefix(c.err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, c.err, c.want)
		}
	}
}

func TestHelpOfAnUnknownCommandFails(t *testing.T) {
	if code := Main([]string{"help", "bogus"}); code != 2 {
		t.Errorf("cue help bogus: exit %d, want 2", code)
	}
	captureStdout(t, func() {
		if code := Main([]string{"help", "show"}); code != 0 {
			t.Errorf("cue help show: exit %d", code)
		}
	})
	// Every command that cue help knows is in the usage text, except the alias ls.
	for _, c := range commands {
		if c != "ls" && !strings.Contains(usage, "cue "+c) && !strings.Contains(usage, "|"+c) {
			t.Errorf("command %s is not in the usage text", c)
		}
	}
}

func TestValidateHelpPrintsTheUsage(t *testing.T) {
	t.Setenv("CUE_CONFIG", t.TempDir())
	got := captureStdout(t, func() {
		if code := cmdValidate([]string{"--help"}, false); code != 0 {
			t.Errorf("exit %d", code)
		}
	})
	if !strings.HasPrefix(got, "usage: cue validate") {
		t.Fatalf("got %q", got)
	}
	if code := cmdValidate([]string{"--bogus"}, false); code != 2 {
		t.Fatalf("unknown flag: exit %d, want 2", code)
	}
}

func TestCountsTextAndEndedLine(t *testing.T) {
	if got := countsText(map[string]int{"done": 1, "ready": 2, "odd": 1, "stuck": 0}); got != "2 ready · 1 done · 1 odd" {
		t.Errorf("countsText = %q", got)
	}
	if got := countsText(nil); got != "none" {
		t.Errorf("countsText(nil) = %q", got)
	}
	cases := []struct {
		run  store.Run
		want string
	}{
		{store.Run{Status: store.RunDone, Failure: "item"}, ""},
		{store.Run{Status: store.RunRunning}, ""},
		{store.Run{Status: store.RunDone, Reason: "handled"}, "ended    handled"},
		{store.Run{Status: store.RunFailed, Failure: "item", Reason: "claude exited"}, "ended    item: claude exited"},
		{store.Run{Status: store.RunCanceled, Failure: "lost"}, "ended    lost"},
	}
	for _, c := range cases {
		if got := endedLine(c.run); got != c.want {
			t.Errorf("endedLine(%+v) = %q, want %q", c.run, got, c.want)
		}
	}
}

// cue check exits 1 when the gate fails, and 0 when it reports.
func TestCheckFailsWhenTheGateFails(t *testing.T) {
	answer := daemon.CheckResult{Error: "gate exited: exit status 1", Stderr: "boom"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /jobs/{job}/check", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(answer)
	})
	c := muxClient(t, mux)
	var err error
	got := captureStdout(t, func() { err = cmdCheck(c, &out{}, []string{"job:a"}) })
	if err != errReported || !strings.Contains(got, "error   gate exited: exit status 1") {
		t.Fatalf("a failed gate: err %v, output %q", err, got)
	}
	captureStdout(t, func() { err = cmdCheck(c, &out{json: true}, []string{"job:a"}) })
	if err != errReported {
		t.Fatalf("a failed gate with --json: err %v", err)
	}
	answer = daemon.CheckResult{}
	captureStdout(t, func() { err = cmdCheck(c, &out{}, []string{"job:a"}) })
	if err != nil {
		t.Fatalf("a gate that reports: %v", err)
	}
}

// cue logs run:<id> asks the daemon for the run first, so an unknown run is an error.
func TestLogsOfAnUnknownRun(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "r1" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"no run ` + r.PathValue("id") + `"}`))
			return
		}
		w.Write([]byte(`{}`))
	})
	c := muxClient(t, mux)
	if err := cmdLogs(c, &out{}, []string{"run:nope"}); err == nil || err.Error() != "no run nope" {
		t.Fatalf("err = %v", err)
	}
	got := captureStdout(t, func() {
		if err := cmdLogs(c, &out{}, []string{"run:r1"}); err != nil {
			t.Error(err)
		}
	})
	if !strings.HasPrefix(got, "no output for run:r1") {
		t.Fatalf("got %q", got)
	}
}

// cue logs job:<name> prints the job's gate log, oldest first, and no job card.
func TestLogsOfAJobPrintsItsGateLog(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /jobs/{job}/checks", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("job") != "t" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"no job ` + r.PathValue("job") + `"}`))
			return
		}
		json.NewEncoder(w).Encode([]store.GateCheck{
			{At: 200, Result: "ok", Summary: "setting limit.daily_cost $5 → $10 in t.yaml (tui)"},
			{At: 100, Result: "failed", Error: "gate exited: exit status 1", Hook: "prepare"},
		})
	})
	c := muxClient(t, mux)
	if err := cmdLogs(c, &out{}, []string{"job:nope"}); err == nil || err.Error() != "no job nope" {
		t.Fatalf("err = %v", err)
	}
	got := captureStdout(t, func() {
		if err := cmdLogs(c, &out{}, []string{"job:t"}); err != nil {
			t.Error(err)
		}
	})
	first := strings.Index(got, "gate exited")
	second := strings.Index(got, "setting limit.daily_cost")
	if first < 0 || second < first || !strings.Contains(got, " prepare failed\n") || strings.Contains(got, "trigger") {
		t.Fatalf("got:\n%s", got)
	}
	var b strings.Builder
	printJobChecks(&b, "t", nil)
	if b.String() != "no gate log for job:t\n" {
		t.Fatalf("empty log: %q", b.String())
	}
}
