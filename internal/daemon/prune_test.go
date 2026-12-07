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
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
	"github.com/victorfrederiknielsen/cue/internal/usage"
)

const day = 24 * time.Hour

// pruneFixture is a daemon with a state folder and a log buffer, and keep_runs of 30 days.
func pruneFixture(t *testing.T) (*Daemon, *bytes.Buffer) {
	t.Helper()
	t.Setenv("CUE_HOME", t.TempDir())
	d := testDaemon(t, config.Config{KeepRuns: job.Duration(30 * day)})
	var buf bytes.Buffer
	d.Log = log.New(&buf, "", 0)
	if err := os.MkdirAll(paths.RunsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	return d, &buf
}

// addRun stores a run and its folder. ended is how long ago the run ended; a zero ended
// leaves the run running. The folder holds one file of 10 bytes.
func addRun(t *testing.T, d *Daemon, id string, ended time.Duration) {
	t.Helper()
	err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: id, Job: "j", Key: "k" + id, Kind: store.KindRun})
	})
	if err != nil {
		t.Fatal(err)
	}
	if ended > 0 {
		at := time.Now().Add(-ended).Unix()
		if _, err := d.Store.DB.Exec(`UPDATE runs SET status=?, ended=?, started=? WHERE id=?`, store.RunDone, at, at-60, id); err != nil {
			t.Fatal(err)
		}
	}
	addDir(t, id, 0)
}

// addDir makes a run folder with one file. age sets the modification time of the folder.
func addDir(t *testing.T, id string, age time.Duration) {
	t.Helper()
	dir := paths.RunDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if age > 0 {
		old := time.Now().Add(-age)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestPruneRunDirs(t *testing.T) {
	d, buf := pruneFixture(t)
	addRun(t, d, "rendd", 40*day)
	addRun(t, d, "rrunn", 0)
	addDir(t, "rnorw", 40*day)
	for _, id := range []string{"rendd", "rrunn", "rnorw"} {
		old := time.Now().Add(-40 * day)
		os.Chtimes(paths.RunDir(id), old, old)
	}
	d.pruneRunDirs()
	d.pruneRunDirs()
	if exists(paths.RunDir("rendd")) {
		t.Error("the folder of the ended run stays")
	}
	for _, id := range []string{"rrunn", "rnorw"} {
		if !exists(paths.RunDir(id)) {
			t.Errorf("folder %s is gone", id)
		}
	}
	out := buf.String()
	if !strings.Contains(out, "run rendd: folder removed after keep_runs (10 bytes)") {
		t.Errorf("no line for the delete:\n%s", out)
	}
	if n := strings.Count(out, "run folder rnorw has no run row: kept"); n != 1 {
		t.Errorf("the orphan is logged %d times, want 1:\n%s", n, out)
	}
}

func TestPruneRunDirsDeletesEgress(t *testing.T) {
	d, _ := pruneFixture(t)
	addRun(t, d, "rolds", 40*day)
	addRun(t, d, "ryoun", 1*day)
	addRun(t, d, "rrunn", 0)
	for _, id := range []string{"rolds", "ryoun", "rrunn"} {
		id := id
		err := d.Store.Tx(func(tx *sql.Tx) error {
			return store.LogEgress(tx, store.Egress{Run: id, Tool: "Bash", Input: `{"command":"curl x"}`, Decision: "deny"})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	d.pruneRunDirs()
	count := func(id string) int {
		var n int
		d.Store.DB.QueryRow(`SELECT COUNT(*) FROM egress_log WHERE run = ?`, id).Scan(&n)
		return n
	}
	if n := count("rolds"); n != 0 {
		t.Errorf("the old run keeps %d egress rows", n)
	}
	for _, id := range []string{"ryoun", "rrunn"} {
		if n := count(id); n != 1 {
			t.Errorf("run %s has %d egress rows, want 1", id, n)
		}
	}
}

func TestPruneRunDirsAgeFromEnded(t *testing.T) {
	d, _ := pruneFixture(t)
	addRun(t, d, "rrcnt", 1*day) // ended a day ago, folder looks old
	addRun(t, d, "rldrn", 40*day)
	old := time.Now().Add(-90 * day)
	os.Chtimes(paths.RunDir("rrcnt"), old, old)
	now := time.Now()
	os.Chtimes(paths.RunDir("rldrn"), now, now)
	d.pruneRunDirs()
	if !exists(paths.RunDir("rrcnt")) {
		t.Error("a run that ended a day ago lost its folder")
	}
	if exists(paths.RunDir("rldrn")) {
		t.Error("a run that ended 40 days ago kept its folder")
	}
}

func TestPruneRunDirsSkipsSymlink(t *testing.T) {
	d, _ := pruneFixture(t)
	addRun(t, d, "rlnkd", 40*day) // a run row exists for the name of the link
	target := t.TempDir()
	os.WriteFile(filepath.Join(target, "keep"), []byte("x"), 0o600)
	os.RemoveAll(paths.RunDir("rlnkd"))
	if err := os.Symlink(target, paths.RunDir("rlnkd")); err != nil {
		t.Fatal(err)
	}
	d.pruneRunDirs()
	if !exists(paths.RunDir("rlnkd")) {
		t.Error("the link is removed")
	}
	if !exists(filepath.Join(target, "keep")) {
		t.Error("the prune followed the link")
	}
}

func TestPruneRunDirsSkipsOtherNames(t *testing.T) {
	d, _ := pruneFixture(t)
	for _, n := range []string{"notarun", "R1234", "r12"} {
		os.MkdirAll(paths.RunDir(n), 0o755)
	}
	if got := d.runDirsToPrune(time.Now().Add(400*day), day); len(got) != 0 {
		t.Errorf("entries with other names are listed: %+v", got)
	}
}

func TestBackfillBeforePrune(t *testing.T) {
	d, _ := pruneFixture(t)
	addRun(t, d, "rcrsh", 40*day) // has events.jsonl
	addRun(t, d, "rnevt", 40*day)
	os.Remove(filepath.Join(paths.RunDir("rnevt"), "events.jsonl"))
	d.backfillUsage()
	d.pruneRunDirs()
	want := map[string]string{"rcrsh": "events", "rnevt": "none"}
	for id, src := range want {
		var got string
		if err := d.Store.DB.QueryRow(`SELECT source FROM run_usage WHERE run=?`, id).Scan(&got); err != nil || got != src {
			t.Errorf("usage of %s: source %q, err %v; want %q", id, got, err, src)
		}
	}
	if exists(paths.RunDir("rcrsh")) {
		t.Error("the folder of rcrsh stays")
	}
}

func TestPruneKeepsShow(t *testing.T) {
	d, _ := pruneFixture(t)
	addRun(t, d, "rshwn", 40*day)
	if err := d.Store.SetUsage("rshwn", usage.Usage{Source: "events", Output: 321, Cost: 0.5, Model: "m"}); err != nil {
		t.Fatal(err)
	}
	before, err := d.Store.Run("rshwn")
	if err != nil {
		t.Fatal(err)
	}
	d.pruneRunDirs()
	if exists(paths.RunDir("rshwn")) {
		t.Fatal("the folder stays")
	}
	mux := http.NewServeMux()
	d.routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/runs/rshwn", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /runs/rshwn: code %d", w.Code)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"run", "audit", "chain", "processes", "usage"} {
		if _, ok := m[k]; !ok {
			t.Errorf("GET /runs/rshwn has no %q; keys %v", k, keys(m))
		}
	}
	var r store.Run
	if err := json.Unmarshal(m["run"], &r); err != nil || r.ID != "rshwn" || r.Ended != before.Ended {
		t.Errorf("run = %s, %v", m["run"], err)
	}
	var u usage.Usage
	if err := json.Unmarshal(m["usage"], &u); err != nil || u.Output != 321 {
		t.Errorf("usage = %s, %v", m["usage"], err)
	}
	rep, err := stats.Build(d.Store, stats.Filter{}, time.Now())
	if err != nil || len(rep.Runs) != 1 || rep.Runs[0].Output != 321 || rep.Runs[0].Cost != 0.5 {
		t.Errorf("stats.Build: %+v, %v", rep.Runs, err)
	}
}

func keys(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestRunDirsToPruneChangesNothing(t *testing.T) {
	d, buf := pruneFixture(t)
	addRun(t, d, "rolda", 40*day)
	addRun(t, d, "roldb", 50*day)
	got := d.runDirsToPrune(time.Now(), 30*day)
	if len(got) != 2 {
		t.Fatalf("listed %d folders, want 2: %+v", len(got), got)
	}
	for _, p := range got {
		if p.Size != 10 || p.Reason == "" || !exists(p.Dir) {
			t.Errorf("entry %+v", p)
		}
	}
	if strings.Contains(buf.String(), "removed") {
		t.Errorf("the dry run logs a delete:\n%s", buf.String())
	}
}
