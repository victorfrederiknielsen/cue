package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// boardAt returns the time that is d plus 20 seconds before now, so that the age text stays
// the same if the test runs a little late.
func boardAt(d time.Duration) int64 { return time.Now().Add(-d - 20*time.Second).Unix() }

func sampleBoard() daemon.Board {
	return daemon.Board{Lifecycles: []daemon.BoardLifecycle{{
		Name: "dev-cue", KeyLabel: "TASK", Keyed: true, Items: 9, Jobs: 5,
		Waits: []daemon.BoardWait{
			{Kind: "stuck", Glyph: "!", Task: "CUE-33", Job: "spec-draft", Stage: "spec-draft", What: "gate failed 3 times",
				At: boardAt(3 * time.Hour), Ref: "item:p3x9a", Action: "retry", Key: "R", Command: "cue retry item:p3x9a"},
			{Kind: "merge", Glyph: "◊", Task: "CUE-37", Job: "council-prd", Stage: "council-prd", What: "PR #212 ready",
				At: boardAt(2 * time.Hour), Ref: "item:k2j9x", Action: "open PR", Key: "o", Command: "https://github.com/o/cue/pull/212",
				PRLink: "https://github.com/o/cue/pull/212", PRSeenAt: boardAt(4 * time.Minute)},
			{Kind: "needs_you", Glyph: "?", Task: "CUE-41", Job: "council-ux", Stage: "council-ux", What: "Which tab owns the board?",
				At: boardAt(12 * time.Minute), Ref: "run:rk2m1", Action: "reply", Key: "r", Command: "cue reply run:rk2m1"},
		},
		Rows: []daemon.BoardRow{
			{Task: "CUE-39", Title: "A board of tasks and what waits for you", Stage: "council-ux", Status: "running", Run: "rfbr7",
				PRLink: "https://github.com/o/cue/pull/231", At: boardAt(12 * time.Minute),
				Stages: []daemon.BoardStage{{Job: "council-prd", Status: "done"}, {Job: "council-ux", Status: "running"}, {Job: "council-engineering", Status: "running"}}},
			{Task: "CUE-40", Title: "Retry a gate from the inbox", Stage: "triage", Status: "ready", At: boardAt(3 * time.Minute),
				Stages: []daemon.BoardStage{{Job: "triage", Status: "ready"}}},
			{Task: "CUE-30", Title: "Settings for one job", Stage: "build", Status: "done", PRLink: "https://github.com/o/cue/pull/201",
				At: boardAt(5 * time.Hour), DoneAt: boardAt(4 * time.Hour), Stages: []daemon.BoardStage{{Job: "build", Status: "done"}}},
		},
	}}}
}

func boardText1(b daemon.Board, wide, all bool) string {
	var sb strings.Builder
	writeBoard(&sb, b, wide, all)
	return sb.String()
}

func TestBoardSample(t *testing.T) {
	golden(t, "board-sample", boardText1(sampleBoard(), false, false))
}

func TestBoardEmptyAndNone(t *testing.T) {
	golden(t, "board-none", boardText1(daemon.Board{Lifecycles: []daemon.BoardLifecycle{}}, false, false))
	empty := daemon.Board{Lifecycles: []daemon.BoardLifecycle{{Name: "dev-cue", KeyLabel: "TASK", Keyed: true, Waits: []daemon.BoardWait{}, Rows: []daemon.BoardRow{}}}}
	golden(t, "board-empty", boardText1(empty, false, false))
}

func TestBoardKeyless(t *testing.T) {
	b := daemon.Board{Lifecycles: []daemon.BoardLifecycle{{Name: "dev-cue", KeyLabel: "TASK", Items: 14, Jobs: 6, Rows: []daemon.BoardRow{},
		Waits: []daemon.BoardWait{{Kind: "needs_you", Glyph: "?", Stage: "council-ux", Job: "council-ux", What: "Which tab owns the board?",
			At: boardAt(12 * time.Minute), Ref: "run:rk2m1", Command: "cue reply run:rk2m1"}}}}}
	golden(t, "board-keyless", boardText1(b, false, false))
}

func TestBoardWideAndCut(t *testing.T) {
	long := strings.Repeat("long title ", 6)
	b := daemon.Board{Lifecycles: []daemon.BoardLifecycle{{Name: "x", Keyed: true, Waits: []daemon.BoardWait{},
		Rows: []daemon.BoardRow{{Task: "T-1", Title: long, Stage: "a", Status: "ready", At: boardAt(time.Minute)}}}}}
	if got := boardText1(b, false, false); strings.Contains(got, long) || !strings.Contains(got, "…") {
		t.Errorf("title is not cut:\n%s", got)
	}
	if got := boardText1(b, true, false); !strings.Contains(got, long) {
		t.Errorf("--wide cuts the title:\n%s", got)
	}
}

func TestBoardControlCharacters(t *testing.T) {
	b := sampleBoard()
	b.Lifecycles[0].Waits[1].PRLink = "https://github.com/o/cue/pull/7\x1b[31m"
	b.Lifecycles[0].Waits[1].Command = "https://x/\x1b]0;evil\x07link"
	b.Lifecycles[0].Rows[0].PRLink = "https://github.com/o/cue/pull/7\x1b[31m"
	b.Lifecycles[0].Rows[0].Title = "title\x1b[2J"
	if got := boardText1(b, false, false); strings.ContainsAny(got, "\x1b\x07") {
		t.Errorf("a control character reaches the terminal: %q", got)
	}
}

func TestBoardLine(t *testing.T) {
	b := sampleBoard()
	if got, want := boardLine(b, "dev-cue"), "board  6 tasks · 3 wait for you · cue board dev-cue"; got != want {
		t.Errorf("line = %q, want %q", got, want)
	}
	b.Lifecycles[0].Keyed = false
	if got := boardLine(b, "dev-cue"); got != "board  none: the items have no key" {
		t.Errorf("keyless line = %q", got)
	}
	if got := boardLine(b, "other"); got != "" {
		t.Errorf("unknown line = %q", got)
	}
}

func boardHandler(b daemon.Board) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if n := r.URL.Query().Get("lifecycle"); n != "" && n != "dev-cue" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"no lifecycle \"` + n + `\". Known: dev-cue"}`))
			return
		}
		json.NewEncoder(w).Encode(b)
	}
}

func TestBoardCommand(t *testing.T) {
	f := &fakeDaemon{board: boardHandler(sampleBoard())}
	startFakeDaemon(t, f)
	var code int
	got := captureStdout(t, func() { code = Main([]string{"board"}) })
	if code != 0 || !strings.Contains(got, "dev-cue · 6 tasks · 3 wait for you · 2 in flight · 1 done today") {
		t.Errorf("code %d:\n%s", code, got)
	}
	got = captureStdout(t, func() { code = Main([]string{"board", "lifecycle:dev-cue", "--json"}) })
	var b daemon.Board
	if err := json.Unmarshal([]byte(got), &b); err != nil || code != 0 || len(b.Lifecycles) != 1 || len(b.Lifecycles[0].Waits) != 3 {
		t.Fatalf("json: %v, code %d\n%s", err, code, got)
	}
	for _, field := range []string{`"key_label"`, `"keyed"`, `"pr_seen_at"`, `"done_at"`, `"stages"`, `"command"`} {
		if !strings.Contains(got, field) {
			t.Errorf("json has no %s", field)
		}
	}
	msg := captureStderr(t, func() { code = Main([]string{"board", "lifecycle:dev"}) })
	if code != 1 || !strings.Contains(msg, `cue: no lifecycle "dev". Known: dev-cue`) {
		t.Errorf("unknown: code %d, stderr %q", code, msg)
	}
}

func TestBoardEmptyJSONHasArrays(t *testing.T) {
	empty := daemon.Board{Lifecycles: []daemon.BoardLifecycle{{Name: "dev-cue", Waits: []daemon.BoardWait{}, Rows: []daemon.BoardRow{}}}}
	startFakeDaemon(t, &fakeDaemon{board: boardHandler(empty)})
	got := captureStdout(t, func() { Main([]string{"board", "--json"}) })
	if !strings.Contains(got, `"waits": []`) || !strings.Contains(got, `"rows": []`) {
		t.Errorf("json:\n%s", got)
	}
}

func TestBoardOldDaemon(t *testing.T) {
	startFakeDaemon(t, &fakeDaemon{})
	var code int
	msg := captureStderr(t, func() { code = Main([]string{"board"}) })
	if code != 1 || !strings.Contains(msg, "cue: this daemon is older than this cue and has no board. Restart it: cue daemon install") {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestBoardDaemonDown(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	var code int
	msg := captureStderr(t, func() { code = Main([]string{"board"}) })
	if code != 1 || !strings.Contains(msg, "the cue daemon is not running") {
		t.Errorf("code %d, stderr %q", code, msg)
	}
}

func TestBoardArgs(t *testing.T) {
	if _, _, _, err := boardArgs([]string{"--bogus"}); err == nil {
		t.Error("an unknown flag is accepted")
	}
	if _, _, _, err := boardArgs([]string{"job:x"}); err == nil {
		t.Error("a job ref is accepted")
	}
	l, all, wide, err := boardArgs([]string{"lifecycle:dev-cue", "--all", "--wide"})
	if err != nil || l != "dev-cue" || !all || !wide {
		t.Errorf("args = %q %v %v %v", l, all, wide, err)
	}
}

func TestShowLifecycleBoardLine(t *testing.T) {
	lc := daemon.LifecycleView{Name: "dev-cue", File: "/x/dev-cue.lifecycle.yaml", Jobs: []string{"a"}, Stages: []daemon.StageView{{Job: "a", Stage: 1}}}
	jobs := map[string]daemon.JobView{"a": {Name: "a", Loaded: true}}

	f := &fakeDaemon{lcs: []daemon.LifecycleView{lc}, jobs: jobs, board: boardHandler(sampleBoard())}
	startFakeDaemon(t, f)
	got := captureStdout(t, func() { Main([]string{"show", "lifecycle:dev-cue"}) })
	if !strings.HasSuffix(got, "board  6 tasks · 3 wait for you · cue board dev-cue\n") {
		t.Errorf("no board line:\n%s", got)
	}
	got = captureStdout(t, func() { Main([]string{"show", "lifecycle:dev-cue", "--json"}) })
	if strings.Contains(got, "board  ") {
		t.Errorf("--json has the board line:\n%s", got)
	}

	startFakeDaemon(t, &fakeDaemon{lcs: []daemon.LifecycleView{lc}, jobs: jobs})
	got = captureStdout(t, func() { Main([]string{"show", "lifecycle:dev-cue"}) })
	if strings.Contains(got, "board  ") || got == "" {
		t.Errorf("a 404 prints a board line or nothing:\n%s", got)
	}
}
