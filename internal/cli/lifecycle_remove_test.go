package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// fakeDaemon serves the routes that `cue remove lifecycle:<name>` calls, on the control socket
// of a temporary CUE_HOME. It counts the calls to POST /reload.
type fakeDaemon struct {
	reloads atomic.Int32
	// jobLists counts the calls to GET /jobs.
	jobLists atomic.Int32
	lcs      []daemon.LifecycleView
	jobs     map[string]daemon.JobView
	// verb is the answer of POST /lifecycles/{name}/pause and /resume.
	verb daemon.LifecycleResult
	// jobVerbs counts the calls to POST /jobs/{name}/pause and /resume, by "name/verb".
	jobVerbs sync.Map
	// board answers GET /board. With nil, the daemon has no such route and answers 404.
	board http.HandlerFunc
	// items answers GET /items/{id}, by item ID.
	items map[string]store.Item
}

// startFakeDaemon points CUE_HOME and CUE_CONFIG at temporary folders, starts the fake daemon,
// and returns it with a client and the jobs folder.
func startFakeDaemon(t *testing.T, f *fakeDaemon) (*client.Client, string) {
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
	cfg := t.TempDir()
	t.Setenv("CUE_HOME", home)
	t.Setenv("CUE_CONFIG", cfg)
	jobsDir := filepath.Join(cfg, "jobs")
	if err := os.MkdirAll(jobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "client.token"), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lifecycles", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(f.lcs)
	})
	if f.board != nil {
		mux.HandleFunc("GET /board", f.board)
	}
	mux.HandleFunc("GET /jobs", func(w http.ResponseWriter, r *http.Request) {
		f.jobLists.Add(1)
		list := []daemon.JobView{}
		for _, v := range f.jobs {
			list = append(list, v)
		}
		json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("GET /jobs/{name}", func(w http.ResponseWriter, r *http.Request) {
		v, ok := f.jobs[r.PathValue("name")]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"no such job"}`)
			return
		}
		json.NewEncoder(w).Encode(v)
	})
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		it, ok := f.items[r.PathValue("id")]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"no such item"}`)
			return
		}
		json.NewEncoder(w).Encode(it)
	})
	mux.HandleFunc("POST /lifecycles/{name}/{verb}", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(f.verb)
	})
	mux.HandleFunc("POST /jobs/{name}/{verb}", func(w http.ResponseWriter, r *http.Request) {
		f.jobVerbs.Store(r.PathValue("name")+"/"+r.PathValue("verb"), true)
		io.WriteString(w, "{}")
	})
	mux.HandleFunc("POST /reload", func(w http.ResponseWriter, r *http.Request) {
		f.reloads.Add(1)
		io.WriteString(w, "{}")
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
	return c, jobsDir
}

// captureStdout runs fn and returns what it wrote to stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	os.Stdout = old
	w.Close()
	return <-done
}

func TestRemoveLifecycleDeletesTheFileAndKeepsTheJobs(t *testing.T) {
	f := &fakeDaemon{jobs: map[string]daemon.JobView{
		"a": {Name: "a", Loaded: true},
		"b": {Name: "b", Loaded: false, Error: "the cwd\nis missing"},
	}}
	c, jobsDir := startFakeDaemon(t, f)
	file := filepath.Join(jobsDir, "flow.lifecycle.yaml")
	if err := os.WriteFile(file, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	jobFile := filepath.Join(jobsDir, "a.yaml")
	if err := os.WriteFile(jobFile, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.lcs = []daemon.LifecycleView{{Name: "flow", File: file, Jobs: []string{"a", "b"}}}

	var err error
	got := captureStdout(t, func() { err = cmdRemoveLifecycle(c, &out{}, "flow", true) })
	if err != nil {
		t.Fatal(err)
	}
	want := "Removed lifecycle:flow: file deleted, 2 jobs stay.\n" +
		"job:b does not load: the cwd is missing\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the lifecycle file stays: %v", err)
	}
	if _, err := os.Stat(jobFile); err != nil {
		t.Errorf("the job file is gone: %v", err)
	}
	if f.reloads.Load() != 1 {
		t.Errorf("reloads = %d, want 1", f.reloads.Load())
	}
}

func TestRemoveLifecycleRefusesWithoutATerminal(t *testing.T) {
	f := &fakeDaemon{jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}}}
	c, jobsDir := startFakeDaemon(t, f)
	file := filepath.Join(jobsDir, "flow.lifecycle.yaml")
	if err := os.WriteFile(file, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.lcs = []daemon.LifecycleView{{Name: "flow", File: file, Jobs: []string{"a"}}}

	// A pipe is not a terminal.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()

	var cmdErr error
	got := captureStdout(t, func() { cmdErr = cmdRemoveLifecycle(c, &out{}, "flow", false) })
	if cmdErr == nil || cmdErr.Error() != "not removed: run it in a terminal to confirm, or pass --yes" {
		t.Errorf("err = %v", cmdErr)
	}
	if !strings.HasPrefix(got, "Remove lifecycle:flow?\n") || !strings.Contains(got, "job:a  loses nothing") {
		t.Errorf("the plan:\n%s", got)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
	if f.reloads.Load() != 0 {
		t.Errorf("reloads = %d, want 0", f.reloads.Load())
	}
}

func TestRemoveLifecycleRefusesAFileOutsideTheJobsFolder(t *testing.T) {
	f := &fakeDaemon{jobs: map[string]daemon.JobView{}}
	c, _ := startFakeDaemon(t, f)
	outside := filepath.Join(t.TempDir(), "flow.lifecycle.yaml")
	if err := os.WriteFile(outside, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.lcs = []daemon.LifecycleView{{Name: "flow", File: outside}}

	err := cmdRemoveLifecycle(c, &out{}, "flow", true)
	if err == nil || !strings.HasPrefix(err.Error(), "not removed: "+outside+" is not in ") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
	if f.reloads.Load() != 0 {
		t.Errorf("reloads = %d, want 0", f.reloads.Load())
	}
}

func TestRemoveLifecycleUnknownName(t *testing.T) {
	f := &fakeDaemon{lcs: []daemon.LifecycleView{{Name: "dev-cue"}}}
	c, _ := startFakeDaemon(t, f)
	err := cmdRemoveLifecycle(c, &out{}, "dev", true)
	if err == nil || err.Error() != `no lifecycle "dev". Known: dev-cue` {
		t.Errorf("err = %v", err)
	}
}
