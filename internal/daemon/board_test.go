package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

var boardNow = time.Unix(1_800_000_000, 0)

// secs returns the Unix time that is n seconds before boardNow.
func secs(n int64) int64 { return boardNow.Unix() - n }

type seedItem struct {
	job, src, key, status string
	updated, ended        int64
	run, link, title      string
	prAt                  int64
	data                  string
	question              string
}

func (f *lcFixture) seed(s seedItem) store.Item {
	f.t.Helper()
	st := f.d.Store
	st.EnsureJob(s.job)
	_, v := st.Cursor(s.job)
	gi := store.GateItem{ID: s.src, Title: s.title, Key: s.key, Data: json.RawMessage(s.data)}
	if _, err := st.CommitGate(s.job, v, nil, []store.GateItem{gi}, nil, s.job); err != nil {
		f.t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE items SET status=?, updated=?, ended=?, run_id=?, pr_link=?, pr_at=?, question=? WHERE job=? AND source_id=?`,
		s.status, s.updated, s.ended, s.run, s.link, s.prAt, s.question, s.job, s.src); err != nil {
		f.t.Fatal(err)
	}
	it, err := st.ItemBySource(s.job, s.src)
	if err != nil {
		f.t.Fatal(err)
	}
	return it
}

func (f *lcFixture) board(all bool) BoardLifecycle {
	f.t.Helper()
	b, err := f.d.Board("flow", all, boardNow)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(b.Lifecycles) != 1 {
		f.t.Fatalf("lifecycles = %+v", b.Lifecycles)
	}
	return b.Lifecycles[0]
}

func newBoardFixture(t *testing.T, lifecycle string) *lcFixture {
	f := newLCFixture(t)
	if lifecycle == "" {
		lifecycle = f.lifecycle("acme/x", "")
	}
	f.put("flow.lifecycle.yaml", lifecycle)
	f.d.reloadJobs()
	return f
}

func TestBoardOneTask(t *testing.T) {
	f := newBoardFixture(t, "")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(3 * 3600), ended: secs(3 * 3600),
		link: "https://github.com/o/r/pull/5", prAt: secs(3 * 3600), title: "T-1 First task", data: `{"title":"First task"}`})
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.InFlight, updated: secs(600), run: "rX",
		link: "https://github.com/o/r/pull/9", prAt: secs(300), title: "T-1 First task"})
	l := f.board(false)
	if l.KeyLabel != "TASK" || !l.Keyed || l.Items != 2 || l.Jobs != 2 || len(l.Waits) != 0 || len(l.Rows) != 1 {
		t.Fatalf("board = %+v", l)
	}
	r := l.Rows[0]
	if r.Task != "T-1" || r.Stage != "b" || r.Status != "running" || r.Run != "rX" || r.PRLink != "https://github.com/o/r/pull/9" ||
		r.PRSeenAt != secs(300) || r.At != secs(600) || r.Title != "First task" {
		t.Errorf("row = %+v", r)
	}
	if len(r.Stages) != 2 || r.Stages[0] != (BoardStage{"a", "done"}) || r.Stages[1] != (BoardStage{"b", "running"}) {
		t.Errorf("stages = %+v", r.Stages)
	}
	if tasks, waits, flight, done := l.Counts(); tasks != 1 || waits != 0 || flight != 1 || done != 0 {
		t.Errorf("counts = %d %d %d %d", tasks, waits, flight, done)
	}
}

func TestBoardNewestItemDecides(t *testing.T) {
	f := newBoardFixture(t, "")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(9000), ended: secs(9000), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.Done, updated: secs(7200), ended: secs(7200), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s2-rev", key: "T-1", status: store.Ready, updated: secs(60), title: "T-1 x"})
	l := f.board(false)
	if len(l.Rows) != 1 || l.Rows[0].Status != "ready" || l.Rows[0].Stage != "b" || len(l.Rows[0].Stages) != 2 {
		t.Fatalf("rows = %+v", l.Rows)
	}
}

func TestBoardGoneItem(t *testing.T) {
	f := newBoardFixture(t, "")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(9000), ended: secs(9000), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.Done, updated: secs(7200), ended: secs(7200), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s3", key: "T-1", status: store.Gone, updated: secs(60), title: "T-1 x"})
	f.seed(seedItem{job: "a", src: "s9", key: "T-9", status: store.Gone, updated: secs(60), title: "T-9 y"})
	l := f.board(false)
	// The gone newest item removes stage b, so the PR of stage a waits again.
	if len(l.Rows) != 0 || len(l.Waits) != 1 || l.Waits[0].Kind != "merge" || l.Waits[0].Task != "T-1" {
		t.Fatalf("board = %+v", l)
	}
	for _, w := range l.Waits {
		if w.Task == "T-9" {
			t.Errorf("a task with only gone items has a wait: %+v", w)
		}
	}
}

func TestBoardParallelStages(t *testing.T) {
	f := newBoardFixture(t, "version: 1\nname: flow\nvars: {repo: acme/x}\ncwd: /tmp\nstages:\n  - {job: a, approve: review}\n  - {job: b, approve: review}\n")
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.Ready, updated: secs(100), title: "T-1 x"})
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Started, updated: secs(200), run: "rA", title: "T-1 x"})
	l := f.board(false)
	if len(l.Rows) != 1 {
		t.Fatalf("board = %+v", l)
	}
	r := l.Rows[0]
	if r.Stage != "a" || r.Status != "running" || r.Run != "rA" || len(r.Stages) != 2 {
		t.Errorf("row = %+v", r)
	}
}

func TestBoardDoneWindow(t *testing.T) {
	f := newBoardFixture(t, "version: 1\nname: flow\nvars: {repo: acme/x}\ncwd: /tmp\nstages:\n  - {job: a, approve: review, then: [b]}\n  - {job: b, approve: review}\n")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(30 * 3600), ended: secs(30 * 3600), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.Done, updated: secs(23 * 3600), ended: secs(23 * 3600), title: "T-1 x"})
	f.seed(seedItem{job: "a", src: "s3", key: "T-2", status: store.Ready, updated: secs(10), title: "T-2 y"})
	l := f.board(false)
	if len(l.Rows) != 2 || l.Rows[0].Task != "T-2" || l.Rows[1].Task != "T-1" || l.Rows[1].Status != "done" || l.Rows[1].DoneAt != secs(23*3600) {
		t.Fatalf("rows at 23h = %+v", l.Rows)
	}
	if _, _, flight, done := l.Counts(); flight != 1 || done != 1 {
		t.Errorf("flight %d, done %d", flight, done)
	}
	// The same rows come from the stored time, so a new daemon over the same store gives the
	// same board.
	d2 := testDaemon(t, config.Config{})
	d2.Store = f.d.Store
	d2.reloadJobs()
	b2, err := d2.Board("flow", false, boardNow)
	if err != nil || len(b2.Lifecycles) != 1 || len(b2.Lifecycles[0].Rows) != 2 ||
		b2.Lifecycles[0].Rows[0].Task != "T-2" || b2.Lifecycles[0].Rows[1].DoneAt != secs(23*3600) {
		t.Errorf("new daemon = %+v, %v", b2, err)
	}

	f.d.Store.DB.Exec(`UPDATE items SET ended=?, updated=? WHERE source_id='s2'`, secs(25*3600), secs(25*3600))
	if l := f.board(false); len(l.Rows) != 1 || l.Rows[0].Task != "T-2" {
		t.Errorf("rows at 25h = %+v", l.Rows)
	}
	if l := f.board(true); len(l.Rows) != 2 {
		t.Errorf("rows with all = %+v", l.Rows)
	}
}

func TestBoardMergeEntry(t *testing.T) {
	f := newBoardFixture(t, "")
	a := f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(7200), ended: secs(7200),
		link: "https://github.com/o/r/pull/5/", prAt: secs(240), title: "T-1 x"})
	l := f.board(false)
	if len(l.Waits) != 1 || len(l.Rows) != 0 {
		t.Fatalf("board = %+v", l)
	}
	w := l.Waits[0]
	if w.Kind != "merge" || w.Glyph != "◊" || w.Task != "T-1" || w.Job != "a" || w.What != "PR #5 ready" || w.At != secs(7200) ||
		w.Action != "open PR" || w.Key != "o" || w.Command != "https://github.com/o/r/pull/5/" || w.PRSeenAt != secs(240) || w.Ref != "item:"+a.ID {
		t.Errorf("wait = %+v", w)
	}

	// An item of the next stage ends the wait.
	f.seed(seedItem{job: "b", src: "s2", key: "T-1", status: store.Ready, updated: secs(60), title: "T-1 x"})
	l = f.board(false)
	if len(l.Waits) != 0 || len(l.Rows) != 1 {
		t.Errorf("after the next stage: %+v", l)
	}
}

func TestBoardMergeEntryWithoutLinkAndReview(t *testing.T) {
	f := newBoardFixture(t, "")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(7200), ended: secs(7200), title: "T-1 x"})
	l := f.board(false)
	if len(l.Waits) != 1 {
		t.Fatalf("waits = %+v", l.Waits)
	}
	if w := l.Waits[0]; w.What != "no PR link" || w.Command != "" || w.Key != "" || w.Action != "" {
		t.Errorf("wait = %+v", w)
	}

	f = newBoardFixture(t, "version: 1\nname: flow\nvars: {repo: acme/x}\ncwd: /tmp\nstages:\n  - {job: a, approve: review, then: [b]}\n  - {job: b, approve: merge}\n")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(7200), ended: secs(7200),
		link: "https://github.com/o/r/pull/5", title: "T-1 x"})
	if l := f.board(false); len(l.Waits) != 0 {
		t.Errorf("a review stage gives a merge entry: %+v", l.Waits)
	}
}

func TestBoardDoneNeedsLastStage(t *testing.T) {
	f := newBoardFixture(t, "version: 1\nname: flow\nvars: {repo: acme/x}\ncwd: /tmp\nstages:\n  - {job: a, approve: review, then: [b]}\n  - {job: b, approve: review}\n")
	f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Done, updated: secs(600), ended: secs(600), title: "T-1 x"})
	l := f.board(false)
	if len(l.Rows) != 1 || l.Rows[0].Status == "done" || l.Rows[0].DoneAt != 0 {
		t.Fatalf("rows = %+v", l.Rows)
	}
	if _, _, flight, done := l.Counts(); flight != 1 || done != 0 {
		t.Errorf("flight %d, done %d", flight, done)
	}
}

func TestBoardMergeEntryLastStage(t *testing.T) {
	f := newBoardFixture(t, "version: 1\nname: flow\nvars: {repo: acme/x}\ncwd: /tmp\nstages:\n  - {job: b, approve: merge}\n")
	f.seed(seedItem{job: "b", src: "s1", key: "T-1", status: store.Done, updated: secs(600), ended: secs(600),
		link: "https://github.com/o/r/pull/7", title: "T-1 x"})
	l := f.board(false)
	if len(l.Waits) != 1 || l.Waits[0].Kind != "merge" || l.Waits[0].What != "PR #7 ready" || len(l.Rows) != 0 {
		t.Fatalf("board = %+v", l)
	}
}

func TestBoardWaits(t *testing.T) {
	f := newBoardFixture(t, "")
	s1 := f.seed(seedItem{job: "a", src: "s1", key: "T-1", status: store.Stuck, updated: secs(86400), title: "T-1 x"})
	f.seed(seedItem{job: "b", src: "s2", key: "T-2", status: store.Waiting, updated: secs(600), run: "rQ", question: "Which?", title: "T-2 y"})
	u1 := f.seed(seedItem{job: "a", src: "s3", key: "T-3", status: store.Unsure, updated: secs(100), title: "T-3 z"})
	c1 := f.seed(seedItem{job: "c", src: "s4", key: "T-1", status: store.Stuck, updated: secs(50), title: "T-1 x"})
	f.d.Store.EnsureJob("a")
	f.d.Store.EnsureJob("c")
	f.d.Store.SetHold("a", "budget", "budget $5 of $5")
	f.d.Store.SetHold("c", "budget", "elsewhere")

	l := f.board(false)
	var got []string
	for _, w := range l.Waits {
		got = append(got, w.Kind+"/"+w.Ref)
	}
	want := []string{"stuck/item:" + s1.ID, "stuck/item:" + c1.ID, "hold/job:a", "needs_you/run:rQ", "unsure/item:" + u1.ID}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("waits = %v, want %v", got, want)
	}
	check := func(i int, glyph, task, action, key, command string) {
		t.Helper()
		w := l.Waits[i]
		if w.Glyph != glyph || w.Task != task || w.Action != action || w.Key != key || w.Command != command {
			t.Errorf("wait %d = %+v", i, w)
		}
	}
	check(0, "!", "T-1", "retry", "R", "cue retry item:"+s1.ID)
	check(1, "!", "T-1", "retry", "R", "cue retry item:"+c1.ID)
	check(2, "▲", "", "clear hold", "h", "cue hold clear job:a budget")
	check(3, "?", "T-2", "reply", "r", "cue reply run:rQ")
	check(4, "~", "T-3", "retry", "R", "cue retry item:"+u1.ID)
	if l.Waits[2].At != 0 || l.Waits[3].What != "Which?" {
		t.Errorf("hold at %d, question what %q", l.Waits[2].At, l.Waits[3].What)
	}
	if len(l.Rows) != 0 {
		t.Errorf("a task with a wait has a row: %+v", l.Rows)
	}
}

func TestBoardKeyless(t *testing.T) {
	f := newBoardFixture(t, "")
	f.seed(seedItem{job: "a", src: "s1", status: store.Ready, updated: secs(60), title: "x"})
	f.seed(seedItem{job: "b", src: "s2", status: store.Stuck, updated: secs(60), title: "y"})
	l := f.board(false)
	if l.Keyed || len(l.Rows) != 0 || l.Items != 2 || l.Jobs != 2 || len(l.Waits) != 1 || l.Waits[0].Task != "" {
		t.Fatalf("board = %+v", l)
	}

	// A loaded job with limit.key has that key as its default: only another key is a task.
	j, _ := f.d.Job("a")
	j.Limit.Key = "{repo}"
	f.seed(seedItem{job: "a", src: "s3", key: "acme/x", status: store.Ready, updated: secs(60), title: "z"})
	if l := f.board(false); l.Keyed {
		t.Errorf("the default key of limit.key makes a task: %+v", l)
	}
	f.seed(seedItem{job: "a", src: "s4", key: "T-1", status: store.Ready, updated: secs(60), title: "T-1 z"})
	if l := f.board(false); !l.Keyed || len(l.Rows) != 1 {
		t.Errorf("board = %+v", l)
	}
}

func TestBoardBrokenAndUnknown(t *testing.T) {
	f := newBoardFixture(t, "")
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", "bogus: 1\n"))
	f.d.reloadJobs()
	b, err := f.d.Board("", false, boardNow)
	if err != nil || len(b.Lifecycles) != 1 || b.Lifecycles[0].Error == "" || len(b.Lifecycles[0].Rows) != 0 ||
		b.Lifecycles[0].Rows == nil || b.Lifecycles[0].Waits == nil {
		t.Errorf("board = %+v, %v", b, err)
	}
	if _, err := f.d.Board("dev", false, boardNow); err == nil || err.Error() != `no lifecycle "dev". Known: flow` {
		t.Errorf("err = %v", err)
	}
}

func TestBoardRoute(t *testing.T) {
	f := newBoardFixture(t, "")
	var b Board
	getAPI(t, f.d, "/board?lifecycle=flow", &b)
	if len(b.Lifecycles) != 1 || b.Lifecycles[0].Name != "flow" {
		t.Errorf("board = %+v", b)
	}
	mux := http.NewServeMux()
	f.d.routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/board?lifecycle=none", nil))
	if w.Code != 404 || !strings.Contains(w.Body.String(), `no lifecycle \"none\"`) {
		t.Errorf("unknown: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/board?lifecycle=flow&all=1", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"waits":[]`) || !strings.Contains(w.Body.String(), `"rows":[]`) ||
		!strings.Contains(w.Body.String(), `"key_label":"TASK"`) {
		t.Errorf("empty: %d %s", w.Code, w.Body.String())
	}
}

func TestPRNumber(t *testing.T) {
	for link, want := range map[string]string{
		"https://github.com/o/r/pull/212":       "212",
		"https://github.com/o/r/pull/212/":      "212",
		"https://github.com/o/r/pull/212?x=1":   "212",
		"https://github.com/o/r/pull/212/files": "212",
		"https://github.com/o/r/issues/3":       "",
		"https://github.com/o/r/pull/":          "",
		"":                                      "",
	} {
		if got := PRNumber(link); got != want {
			t.Errorf("PRNumber(%q) = %q, want %q", link, got, want)
		}
	}
}
