package cli

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// cleanDaemon serves GET /clean and POST /clean on the control socket of a temporary CUE_HOME.
type cleanDaemon struct {
	mu      sync.Mutex
	entries []daemon.CleanEntry
	older   []string // the older query of each GET
	posts   []daemon.CleanRequest
	skip    []daemon.CleanSkip
}

func startCleanDaemon(t *testing.T, f *cleanDaemon) *client.Client {
	t.Helper()
	if os.Getenv("CUE_TEST_SANDBOX") != "" {
		t.Skip("CUE_TEST_SANDBOX is set: the sandbox of a run refuses to bind a Unix socket")
	}
	home, err := os.MkdirTemp("", "cue")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("CUE_HOME", home)
	t.Setenv("CUE_CONFIG", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "client.token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /clean", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.older = append(f.older, r.URL.Query().Get("older"))
		var total int64
		for _, e := range f.entries {
			if e.Hint == "" {
				total += e.Size
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"older": "720h0m0s", "entries": f.entries, "total": total})
	})
	mux.HandleFunc("POST /clean", func(w http.ResponseWriter, r *http.Request) {
		var req daemon.CleanRequest
		json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.posts = append(f.posts, req)
		res := daemon.CleanResult{Deleted: []daemon.CleanEntry{}, Skipped: f.skip}
		for _, ref := range req.Entries {
			for _, e := range f.entries {
				if e.Kind == ref.Kind && e.ID == ref.ID {
					res.Deleted = append(res.Deleted, e)
					res.Freed += e.Size
				}
			}
		}
		json.NewEncoder(w).Encode(res)
	})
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

// answerOnStdin makes stdin a pipe that holds text, and the terminal check answer tty.
func answerOnStdin(t *testing.T, text string, tty bool) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(text)
	w.Close()
	old, oldTTY := os.Stdin, stdinIsTerminal
	os.Stdin, stdinIsTerminal = r, func() bool { return tty }
	t.Cleanup(func() { os.Stdin, stdinIsTerminal = old, oldTTY; r.Close() })
}

func sampleEntries() []daemon.CleanEntry {
	return []daemon.CleanEntry{
		{Kind: "item", ID: "gate/i_x-1", Reason: "ended hook pending", Size: 2048, Hint: "run cue item clean item:i_x"},
		{Kind: "orphan", ID: "rdddd", Reason: "no run row", Size: 1024},
		{Kind: "run", ID: "raaaa", Reason: "after keep_runs", Size: 3 * 1024 * 1024},
	}
}

func TestCleanAnswerNoDeletesNothing(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries()}
	c := startCleanDaemon(t, f)
	answerOnStdin(t, "n\n", true)
	var err error
	got := captureStdout(t, func() { err = cmdClean(c, &out{}, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 0 {
		t.Errorf("posts = %+v", f.posts)
	}
	if !strings.Contains(got, "Delete 2 folders (3.0 MB)? [y/N] ") {
		t.Errorf("no question:\n%s", got)
	}
}

func TestCleanYesPostsTheEntriesWithoutAHint(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries(), skip: []daemon.CleanSkip{{Kind: "run", ID: "rbbbb", Reason: "the run is running"}}}
	c := startCleanDaemon(t, f)
	var err error
	got := captureStdout(t, func() { err = cmdClean(c, &out{}, []string{"--yes"}) })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 1 || len(f.posts[0].Entries) != 2 {
		t.Fatalf("posts = %+v", f.posts)
	}
	for _, e := range f.posts[0].Entries {
		if e.ID == "gate/i_x-1" {
			t.Errorf("the entry with a hint was posted")
		}
	}
	for _, want := range []string{"2 folders, 3.0 MB", "run cue item clean item:i_x", "Deleted 2 folders (3.0 MB).", "skipped run rbbbb: the run is running"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestCleanAnswerYesDeletes(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries()}
	c := startCleanDaemon(t, f)
	answerOnStdin(t, "y\n", true)
	if err := cmdClean(c, &out{}, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 1 {
		t.Errorf("posts = %+v", f.posts)
	}
}

func TestCleanJSON(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries()}
	c := startCleanDaemon(t, f)
	var err error
	got := captureStdout(t, func() { err = cmdClean(c, &out{json: true}, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 0 {
		t.Errorf("--json posted: %+v", f.posts)
	}
	var list struct {
		Entries []daemon.CleanEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(got), &list); err != nil || len(list.Entries) != 3 {
		t.Errorf("output: %v\n%s", err, got)
	}

	got = captureStdout(t, func() { err = cmdClean(c, &out{json: true}, []string{"--yes"}) })
	if err != nil || len(f.posts) != 1 {
		t.Fatalf("--json --yes: %v, posts %+v", err, f.posts)
	}
	var res daemon.CleanResult
	if err := json.Unmarshal([]byte(got), &res); err != nil || len(res.Deleted) != 2 {
		t.Errorf("result: %v\n%s", err, got)
	}
}

func TestCleanWithoutATerminalRefuses(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries()}
	c := startCleanDaemon(t, f)
	answerOnStdin(t, "y\n", false)
	var err error
	captureStdout(t, func() { err = cmdClean(c, &out{}, nil) })
	if err == nil || err.Error() != "not deleted: run it in a terminal to confirm, or pass --yes" {
		t.Errorf("err = %v", err)
	}
	if len(f.posts) != 0 {
		t.Errorf("posts = %+v", f.posts)
	}
}

func TestCleanOlderThanReachesTheDaemon(t *testing.T) {
	f := &cleanDaemon{entries: sampleEntries()}
	c := startCleanDaemon(t, f)
	captureStdout(t, func() {
		if err := cmdClean(c, &out{}, []string{"--older-than", "7d", "--yes"}); err != nil {
			t.Error(err)
		}
	})
	if len(f.older) != 1 || f.older[0] != "7d" || len(f.posts) != 1 || f.posts[0].Older != "7d" {
		t.Errorf("older = %v, posts = %+v", f.older, f.posts)
	}
}

func TestCleanNothingAndBadFlag(t *testing.T) {
	f := &cleanDaemon{}
	c := startCleanDaemon(t, f)
	got := captureStdout(t, func() {
		if err := cmdClean(c, &out{}, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(got, "Nothing to clean.") || len(f.posts) != 0 {
		t.Errorf("output %q, posts %+v", got, f.posts)
	}
	if err := cmdClean(c, &out{}, []string{"--force"}); err == nil {
		t.Error("an unknown flag is accepted")
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB", 3 << 20: "3.0 MB", 5 << 30: "5.0 GB"} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}
