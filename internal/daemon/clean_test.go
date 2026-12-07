package daemon

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// cleanFixture is a daemon with a gate that has hooks, a log buffer, and a prepared item
// "a" whose folder an item generation keeps.
func cleanFixture(t *testing.T) (*Daemon, string, store.Item, *bytes.Buffer) {
	t.Helper()
	d, j, _ := hookDaemon(t)
	var buf bytes.Buffer
	d.Log = log.New(&buf, "", 0)
	// The production default is 30 days; hookDaemon leaves KeepRuns at 0.
	c := d.cfg()
	c.KeepRuns = job.Duration(30 * day)
	d.setCfg(c)
	if err := os.MkdirAll(paths.RunsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	d.runCheck(j.Name, "interval", false, false, store.ManualNone)
	it := step(t, d, j)
	return d, j.Name, it, &buf
}

// strayItem makes an item folder that no generation keeps, with a file of 5 bytes.
func strayItem(t *testing.T, jobName, uid string, gen int) string {
	t.Helper()
	dir := paths.ItemDir(jobName, uid, gen)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("01234"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func findEntry(list []CleanEntry, kind, id string) (CleanEntry, bool) {
	for _, e := range list {
		if e.Kind == kind && e.ID == id {
			return e, true
		}
	}
	return CleanEntry{}, false
}

func TestCleanList(t *testing.T) {
	d, jobName, it, _ := cleanFixture(t)
	addRun(t, d, "raaaa", 40*day)
	addRun(t, d, "rbbbb", 2*day)
	addRun(t, d, "rcccc", 0) // running
	addDir(t, "rdddd", 0)    // no run row
	strayItem(t, jobName, "i_gone", 1)

	list := d.CleanList(30 * day)
	if e, ok := findEntry(list, "run", "raaaa"); !ok || e.Size != 10 {
		t.Errorf("old run: %+v %v", e, ok)
	}
	if e, ok := findEntry(list, "orphan", "rdddd"); !ok || e.Reason != "no run row" || e.Size != 10 {
		t.Errorf("orphan: %+v %v", e, ok)
	}
	if e, ok := findEntry(list, "item", jobName+"/i_gone-1"); !ok || e.Size != 5 || e.Hint != "" {
		t.Errorf("stray item folder: %+v %v", e, ok)
	}
	for _, id := range []string{"rbbbb", "rcccc"} {
		if _, ok := findEntry(list, "run", id); ok {
			t.Errorf("run %s is listed", id)
		}
	}
	kept := jobName + "/" + it.ID + "-1"
	if _, ok := findEntry(list, "item", kept); ok {
		t.Error("an item that is still open is listed")
	}
	if len(list) != 3 {
		t.Errorf("list has %d entries: %+v", len(list), list)
	}

	// An ended item with a pending hook is listed with a hint.
	d.Store.DismissItem(it.ID)
	e, ok := findEntry(d.CleanList(30*day), "item", kept)
	if !ok || e.Hint != "run cue item clean item:"+it.ID || e.Reason != "ended hook pending" {
		t.Errorf("pending hook: %+v %v", e, ok)
	}

	// A shorter age adds the recent run.
	if _, ok := findEntry(d.CleanList(day), "run", "rbbbb"); !ok {
		t.Error("the recent run is not listed at one day")
	}
	if _, ok := findEntry(d.CleanList(day), "run", "rcccc"); ok {
		t.Error("the running run is listed at one day")
	}
}

func TestCleanListSkipsStrayEntries(t *testing.T) {
	d, jobName, _, _ := cleanFixture(t)
	strayItem(t, jobName, "i_gone", 1)
	jobDir := filepath.Join(paths.ItemsDir(), jobName)
	if err := os.WriteFile(filepath.Join(jobDir, ".DS_Store"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "file-1"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(jobDir, "nodash"), 0o700); err != nil {
		t.Fatal(err)
	}

	list := d.CleanList(30 * day)
	if len(list) != 1 {
		t.Fatalf("list has %d entries: %+v", len(list), list)
	}
	// Every listed entry passes the check of a delete, so the request is not refused.
	var refs []CleanRef
	for _, e := range list {
		refs = append(refs, CleanRef{Kind: e.Kind, ID: e.ID})
	}
	res, err := d.CleanDelete(CleanRequest{Entries: refs})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Deleted) != 1 || len(res.Skipped) != 0 {
		t.Errorf("result: %+v", res)
	}
}

func TestCleanDelete(t *testing.T) {
	d, jobName, it, buf := cleanFixture(t)
	addRun(t, d, "raaaa", 40*day)
	addRun(t, d, "rbbbb", 40*day) // starts again after the list
	addRun(t, d, "rcccc", 40*day)
	addDir(t, "rdddd", 0) // orphan that gets a row after the list
	addDir(t, "reeee", 0) // orphan that stays an orphan
	stray := strayItem(t, jobName, "i_gone", 1)
	keptDir := paths.ItemDir(jobName, it.ID, 1)

	// The state changes after the list.
	if _, err := d.Store.DB.Exec(`UPDATE runs SET status=?, ended=0 WHERE id=?`, store.RunRunning, "rbbbb"); err != nil {
		t.Fatal(err)
	}
	err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "rdddd", Job: "j", Key: "kd", Kind: store.KindRun})
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := d.CleanDelete(CleanRequest{Entries: []CleanRef{
		{"run", "raaaa"}, {"run", "rbbbb"}, {"run", "rcccc"}, {"orphan", "rdddd"}, {"orphan", "reeee"},
		{"item", jobName + "/i_gone-1"}, {"item", jobName + "/" + it.ID + "-1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Deleted) != 4 || res.Freed != 10+10+10+5 {
		t.Errorf("deleted %d, freed %d: %+v", len(res.Deleted), res.Freed, res.Deleted)
	}
	for _, p := range []string{paths.RunDir("raaaa"), paths.RunDir("rcccc"), paths.RunDir("reeee"), stray} {
		if exists(p) {
			t.Errorf("%s stayed", p)
		}
	}
	for _, p := range []string{paths.RunDir("rbbbb"), paths.RunDir("rdddd"), keptDir} {
		if !exists(p) {
			t.Errorf("%s went", p)
		}
	}
	skipped := map[string]string{}
	for _, s := range res.Skipped {
		skipped[s.ID] = s.Reason
	}
	for _, id := range []string{"rbbbb", "rdddd", jobName + "/" + it.ID + "-1"} {
		if skipped[id] == "" {
			t.Errorf("%s is not skipped: %+v", id, res.Skipped)
		}
	}
	if n := strings.Count(buf.String(), "clean: "); n != 4 {
		t.Errorf("log has %d clean lines:\n%s", n, buf.String())
	}

	// An entry that the list gave a hint stays: the daemon never deletes a kept item folder.
	d.Store.DismissItem(it.ID)
	res, err = d.CleanDelete(CleanRequest{Entries: []CleanRef{{"item", jobName + "/" + it.ID + "-1"}}})
	if err != nil || len(res.Deleted) != 0 || len(res.Skipped) != 1 || !exists(keptDir) {
		t.Errorf("pending hook: %+v %v", res, err)
	}
}

func TestCleanDeleteOlderAtDeleteTime(t *testing.T) {
	d, _, _, _ := cleanFixture(t)
	addRun(t, d, "raaaa", 2*day)
	res, err := d.CleanDelete(CleanRequest{Entries: []CleanRef{{"run", "raaaa"}}})
	if err != nil || len(res.Deleted) != 0 || len(res.Skipped) != 1 {
		t.Errorf("default age: %+v %v", res, err)
	}
	res, err = d.CleanDelete(CleanRequest{Older: "1d", Entries: []CleanRef{{"run", "raaaa"}}})
	if err != nil || len(res.Deleted) != 1 {
		t.Errorf("one day: %+v %v", res, err)
	}
	if _, err := d.CleanDelete(CleanRequest{Older: "-1d", Entries: []CleanRef{{"run", "raaaa"}}}); err == nil {
		t.Error("a negative age is accepted")
	}
	if _, err := d.CleanDelete(CleanRequest{Older: "soon"}); err == nil {
		t.Error("a bad age is accepted")
	}
}

func TestCleanRefusesPaths(t *testing.T) {
	d, _, _, _ := cleanFixture(t)
	addRun(t, d, "raaaa", 40*day)
	addRun(t, d, "rrrrr", 0) // running
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	attacks := []CleanRef{
		{"run", "../../x"}, {"run", "/etc"}, {"run", "r7f3a/../.."}, {"item", "../x/y-1"},
		{"item", "j/../../x-1"}, {"item", "j/u-1/extra"}, {"item", "j/u-abc"}, {"other", "r7f3a"},
		{"run", "r7f3a\x00"}, {"item", "j\x00/u-1"}, {"item", "/etc/u-1"}, {"item", "j/u--1"},
		{"item", "j/u-01"}, {"item", "j/u-+1"}, {"item", `j/u\x-1`}, {"item", "j/..-1"},
		{"orphan", "..\\x"}, {"item", ""}, {"", ""},
	}
	for _, bad := range attacks {
		res, err := d.CleanDelete(CleanRequest{Entries: []CleanRef{{"run", "raaaa"}, bad}})
		if err == nil || len(res.Deleted) != 0 {
			t.Errorf("%+v: err %v, deleted %v", bad, err, res.Deleted)
		}
		if !exists(paths.RunDir("raaaa")) {
			t.Fatalf("%+v: a good entry was deleted", bad)
		}
	}

	// A link named like a run ID, and a running run, are skipped and stay.
	if err := os.Symlink(outside, paths.RunDir("rlink")); err != nil {
		t.Fatal(err)
	}
	res, err := d.CleanDelete(CleanRequest{Older: "0s", Entries: []CleanRef{{"run", "rlink"}, {"orphan", "rlink"}, {"run", "rrrrr"}}})
	if err != nil || len(res.Deleted) != 0 || len(res.Skipped) != 3 {
		t.Errorf("link and running run: %+v %v", res, err)
	}
	if !exists(filepath.Join(outside, "keep")) || !exists(paths.RunDir("rrrrr")) {
		t.Error("a folder went")
	}
}

func TestCleanListChangesNothing(t *testing.T) {
	d, jobName, it, _ := cleanFixture(t)
	addRun(t, d, "raaaa", 40*day)
	addDir(t, "rdddd", 0)
	stray := strayItem(t, jobName, "i_gone", 1)
	d.Store.DismissItem(it.ID)
	d.CleanList(0)
	for _, p := range []string{paths.RunDir("raaaa"), paths.RunDir("rdddd"), stray, paths.ItemDir(jobName, it.ID, 1)} {
		if !exists(p) {
			t.Errorf("%s went", p)
		}
	}
}

func TestSweepItemFoldersLogs(t *testing.T) {
	d, jobName, it, buf := cleanFixture(t)
	stray := strayItem(t, jobName, "i_gone", 1)
	d.sweepItemFolders()
	if exists(stray) {
		t.Error("the stray folder stayed")
	}
	if !exists(paths.ItemDir(jobName, it.ID, 1)) {
		t.Error("the sweep removed a kept folder")
	}
	if want := "item folder " + jobName + "/i_gone-1 removed: no generation keeps it"; !strings.Contains(buf.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, buf.String())
	}
}

func TestPostCleanDispatch(t *testing.T) {
	d, jobName, it, _ := cleanFixture(t)
	mux := http.NewServeMux()
	d.routes(mux)
	post := func(v any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(v)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/clean", bytes.NewReader(b)))
		return w
	}
	addRun(t, d, "raaaa", 40*day)
	entries := []CleanRef{{"run", "raaaa"}}

	if w := post(map[string]any{"Ref": "item:" + it.ID, "Entries": entries}); w.Code != 400 || !exists(paths.RunDir("raaaa")) {
		t.Errorf("both fields: %d %s", w.Code, w.Body)
	}
	if w := post(map[string]any{}); w.Code != 400 {
		t.Errorf("neither field: %d", w.Code)
	}
	if w := post(map[string]any{"Entries": []CleanRef{{"run", "../x"}}}); w.Code != 400 {
		t.Errorf("bad entry: %d", w.Code)
	}
	if w := post(map[string]any{"Entries": entries}); w.Code != 200 || exists(paths.RunDir("raaaa")) {
		t.Errorf("entries: %d %s", w.Code, w.Body)
	}
	d.Store.DismissItem(it.ID)
	if w := post(map[string]any{"Ref": "item:" + it.ID}); w.Code != 200 || exists(paths.ItemDir(jobName, it.ID, 1)) {
		t.Errorf("ref: %d %s", w.Code, w.Body)
	}

	// GET /clean lists, and a bad age is 400.
	addRun(t, d, "rbbbb", 40*day)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/clean?older=30d", nil))
	var got struct {
		Entries []CleanEntry `json:"entries"`
		Total   int64        `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.Total != 10 || len(got.Entries) != 1 {
		t.Errorf("list: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/clean?older=soon", nil))
	if w.Code != 400 {
		t.Errorf("bad age: %d", w.Code)
	}
}
