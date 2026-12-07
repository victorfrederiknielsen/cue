package cli

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
	usagepkg "github.com/victorfrederiknielsen/cue/internal/usage"
)

// reportWith runs cmdReport with a fake shim, and returns its exit code, its output, and
// the requests that reached the shim.
func reportWith(t *testing.T, answer func(protocol.Request) (protocol.Response, error), args ...string) (int, string, string, []protocol.Request) {
	t.Helper()
	t.Setenv("CUE_REPORT_SOCKET", "/nonexistent/report.sock")
	var reqs []protocol.Request
	old := reportCall
	reportCall = func(_ string, req protocol.Request, _ time.Duration) (protocol.Response, error) {
		reqs = append(reqs, req)
		return answer(req)
	}
	t.Cleanup(func() { reportCall = old })
	stdout, stderr := capture(t, &os.Stdout), capture(t, &os.Stderr)
	code := cmdReport(args)
	return code, stdout(), stderr(), reqs
}

// capture sends a stream to a pipe until the returned function reads it.
func capture(t *testing.T, f **os.File) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := *f
	*f = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	restored := false
	restore := func() {
		if !restored {
			restored = true
			*f = old
			w.Close()
		}
	}
	t.Cleanup(restore)
	return func() string { restore(); return <-done }
}

func okShim(protocol.Request) (protocol.Response, error) {
	return protocol.Response{OK: true, Gone: []string{"item:i2"}}, nil
}

func TestReportProgressTakesStepBeforeOrAfterTheItem(t *testing.T) {
	for _, args := range [][]string{
		{"progress", "--step", "item:i1", "Round", "1", "done"},
		{"progress", "item:i1", "--step", "Round", "1", "done"},
	} {
		code, out, _, reqs := reportWith(t, okShim, args...)
		if code != 0 || len(reqs) != 1 {
			t.Fatalf("%v: exit %d, %d requests", args, code, len(reqs))
		}
		r := reqs[0]
		if r.Verb != "progress" || r.Item != "item:i1" || r.Text != "Round 1 done" || !r.Step {
			t.Fatalf("%v: request = %+v", args, r)
		}
		if out != "ok\ngone: item:i2 (the work no longer exists; stop it)\n" {
			t.Fatalf("%v: output %q", args, out)
		}
	}
	_, _, _, reqs := reportWith(t, okShim, "progress", "i1", "no", "step")
	if reqs[0].Step || reqs[0].Text != "no step" {
		t.Fatalf("request = %+v", reqs[0])
	}
}

func TestReportProgressNeedsAnItemAndAText(t *testing.T) {
	for _, args := range [][]string{{"progress"}, {"progress", "i1"}, {"progress", "--step", "i1"}, {"progress", "i1", " "}} {
		code, _, errOut, reqs := reportWith(t, okShim, args...)
		if code != 1 || len(reqs) != 0 || errOut != "cue report progress needs an item and a text\n" {
			t.Fatalf("%v: exit %d, %d requests, %q", args, code, len(reqs), errOut)
		}
	}
}

func TestReportProgressGoesOnWhenTheDaemonIsNotReachable(t *testing.T) {
	down := func(protocol.Request) (protocol.Response, error) {
		return protocol.Response{}, errors.New("connect: no such file or directory")
	}
	code, _, errOut, _ := reportWith(t, down, "progress", "i1", "x")
	if code != 0 || errOut != "cue report progress: not sent (connect: no such file or directory). Go on with the work.\n" {
		t.Fatalf("exit %d, %q", code, errOut)
	}
	// The other verbs still stop.
	code, _, errOut, _ = reportWith(t, down, "done", "i1")
	if code != 1 || !strings.Contains(errOut, "Stop working on this item") {
		t.Fatalf("done: exit %d, %q", code, errOut)
	}
}

func TestReportProgressFailsOnAShimRefusal(t *testing.T) {
	refuse := func(protocol.Request) (protocol.Response, error) {
		return protocol.Response{Error: "item i9 is not in this run"}, errors.New("item i9 is not in this run")
	}
	code, _, errOut, _ := reportWith(t, refuse, "progress", "i9", "x")
	if code != 1 || errOut != "cue report progress: item i9 is not in this run\n" {
		t.Fatalf("exit %d, %q", code, errOut)
	}
}

// A run cannot change a counter: cue report has no verb for it. The guard lets the line
// through, and the CLI refuses the verb before it sends anything to the shim.
func TestReportHasNoVerbThatChangesACounter(t *testing.T) {
	for _, args := range [][]string{
		{"counter", "item:i1", "fixes", "0"},
		{"counter", "set"},
		{"counters", "item:i1", "0"},
		{"reset", "item:i1"},
		{"raise", "item:i1", "fixes"},
	} {
		code, _, errOut, reqs := reportWith(t, okShim, args...)
		if code != 1 || len(reqs) != 0 || errOut != "unknown report \""+args[0]+"\"\n" {
			t.Errorf("%v: exit %d, %d requests, %q", args, code, len(reqs), errOut)
		}
	}
}

func TestReportSummaryFlagsBuildTheText(t *testing.T) {
	code, out, _, reqs := reportWith(t, okShim, "summary", "Wrote the spec", "for CUE-25", "--result", "https://example.com/pull/9",
		"--not-done", "no screenshots\nsecond line", "--waits", "refuse an empty outcome?")
	if code != 0 || len(reqs) != 1 || !strings.HasPrefix(out, "ok\n") {
		t.Fatalf("exit %d, %d requests, %q", code, len(reqs), out)
	}
	want := "Wrote the spec for CUE-25\nresult: https://example.com/pull/9\nnot done: no screenshots\nwaits: refuse an empty outcome?"
	if reqs[0].Verb != "summary" || reqs[0].Text != want {
		t.Fatalf("request = %+v, want text %q", reqs[0], want)
	}
}

func TestReportSummaryOldFormStillWorks(t *testing.T) {
	code, _, _, reqs := reportWith(t, okShim, "summary", "Reviewed", "the", "pull", "requests")
	if code != 0 || len(reqs) != 1 || reqs[0].Text != "Reviewed the pull requests" {
		t.Fatalf("exit %d, requests %+v", code, reqs)
	}
	// One quoted argument gives the same text, and a flag may come in any order.
	_, _, _, reqs = reportWith(t, okShim, "summary", "Did it", "--waits", "w", "--result", "r")
	if reqs[0].Text != "Did it\nresult: r\nwaits: w" {
		t.Fatalf("text = %q", reqs[0].Text)
	}
}

func TestReportSummaryRefusesBadFlagsAndSendsNothing(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"summary", "x", "--bogus", "y"}, "cue report summary: unknown flag --bogus"},
		{[]string{"summary", "x", "--result"}, "cue report summary: --result needs a value"},
		{[]string{"summary", "x", "--result", "u", "late"}, "cue report summary: the first line comes before the flags"},
	} {
		code, _, errOut, reqs := reportWith(t, okShim, c.args...)
		if code != 1 || len(reqs) != 0 || !strings.HasPrefix(errOut, c.want) {
			t.Errorf("%v: exit %d, %d requests, %q", c.args, code, len(reqs), errOut)
		}
	}
}

func TestReportSummaryShimRefusalExitsOneWithoutTheStopLine(t *testing.T) {
	refuse := func(protocol.Request) (protocol.Response, error) {
		return protocol.Response{Error: "the outcome line has 130 characters; at most 120"}, errors.New("the outcome line has 130 characters; at most 120")
	}
	code, _, errOut, _ := reportWith(t, refuse, "summary", "x")
	if code != 1 || errOut != "cue report summary: the outcome line has 130 characters; at most 120\n" {
		t.Fatalf("exit %d, %q", code, errOut)
	}
}

func TestReportUsageListsOneVerbPerLine(t *testing.T) {
	code, _, errOut, _ := reportWith(t, okShim)
	lines := strings.Split(strings.TrimSpace(errOut), "\n")
	if code != 1 || lines[0] != "usage: cue report <verb> ..." || !slices.Contains(lines, "  progress <item> [--step] <text>") || !slices.Contains(lines, "  summary <first line> [--result <link>] [--not-done <text>] [--waits <text>]") || len(lines) != 8 {
		t.Fatalf("exit %d, usage:\n%s", code, errOut)
	}
}

func TestShowPrintsOnlyTheFirstLineOfTheOutcome(t *testing.T) {
	stdout := capture(t, &os.Stdout)
	printRun(runDetail{Run: store.Run{ID: "r1", Job: "j", Key: "k", Kind: store.KindRun, Status: store.RunDone,
		Summary: "Wrote the spec for CUE-25\nresult: https://example.com/pull/9\nnot done: x\nwaits: y"}})
	got := stdout()
	if !strings.Contains(got, "summary  Wrote the spec for CUE-25\n") || strings.Contains(got, "result:") || strings.Contains(got, "waits:") {
		t.Fatalf("output:\n%s", got)
	}
}

func TestPrintRunStartupLine(t *testing.T) {
	show := func(u *usagepkg.Usage) string {
		out := capture(t, &os.Stdout)
		printRun(runDetail{Run: store.Run{ID: "r1", Job: "j"}, Usage: u})
		return out()
	}
	const want = "startup  7,120 tokens · $0.0431 of $0.1530 (28%)\n"
	if got := show(&usagepkg.Usage{Startup: 7120, StartupCost: 0.0431, Cost: 0.153}); !strings.Contains(got, want) {
		t.Fatalf("with usage:\n%s\nwant the line %q", got, want)
	}
	if got := show(nil); strings.Contains(got, "startup") {
		t.Fatalf("no usage:\n%s", got)
	}
	if got := show(&usagepkg.Usage{Cost: 1}); strings.Contains(got, "startup") {
		t.Fatalf("startup 0:\n%s", got)
	}
	for n, want := range map[int64]string{7: "7", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := groupDigits(n); got != want {
			t.Errorf("groupDigits(%d) = %q, want %q", n, got, want)
		}
	}
}

// `cue show item:<id>` prints one counter line for each counter of the item's scope, after the
// progress lines: "scope name n/limit", or "scope name n" when the job sets no limit.
func TestShowPrintsTheCounterLines(t *testing.T) {
	f := &fakeDaemon{items: map[string]store.Item{
		"i1": {ID: "i1", Job: "build", Status: store.Ready, SourceID: "CUE-1:fix@aaaa", Title: "CUE-1 fix CI, round 2", Key: "CUE-1", Data: []byte(`{}`), Scope: "CUE-1#5",
			Counters: []store.ItemCounter{{Name: "fixes", Value: 2, Limit: 3}, {Name: "merges", Value: 1}}},
		"i2": {ID: "i2", Job: "build", Status: store.Ready, SourceID: "plain", Title: "plain", Key: "plain", Data: []byte(`{}`)},
	}}
	c, _ := startFakeDaemon(t, f)
	var err error
	got := captureStdout(t, func() { err = cmdShow(c, &out{}, []string{"item:i1"}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"counter   CUE-1#5 fixes 2/3\n", "counter   CUE-1#5 merges 1\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "CUE-1#5 fixes") > strings.Index(got, "data      ") {
		t.Errorf("the counter lines come after the data line:\n%s", got)
	}
	got = captureStdout(t, func() { err = cmdShow(c, &out{}, []string{"item:i2"}) })
	if err != nil || strings.Contains(got, "counter") {
		t.Errorf("an item with no scope: %v\n%s", err, got)
	}
}

func TestShowPrintsTheProgressAndPRLines(t *testing.T) {
	at := time.Now().Add(-3 * time.Minute).Unix()
	it := store.Item{Status: store.Started, PRLink: "https://github.com/acme/cue/pull/142", PRAt: at,
		Progress: &store.Progress{Text: "Round 2 of 2: 1 of 4 reviews written", At: at}}
	want := []string{
		"progress  Round 2 of 2: 1 of 4 reviews written (3m ago)",
		"pr        https://github.com/acme/cue/pull/142 (draft, updated 3m ago)",
	}
	if got := progressLines(it); !slices.Equal(got, want) {
		t.Fatalf("lines = %q", got)
	}
	// A done item's PR is ready for review.
	it.Status = store.Done
	if got := progressLines(it); got[1] != "pr        https://github.com/acme/cue/pull/142 (updated 3m ago)" {
		t.Fatalf("done = %q", got[1])
	}
	if got := progressLines(store.Item{Status: store.Started}); len(got) != 0 {
		t.Fatalf("an item with no progress = %q", got)
	}
}
