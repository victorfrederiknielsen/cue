package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

// whyClient starts a daemon on a temporary CUE_HOME that answers GET /why, and returns a
// client for it.
func whyClient(t *testing.T, answers map[string]daemon.Why) *client.Client {
	t.Helper()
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
	mux := http.NewServeMux()
	mux.HandleFunc("GET /why", func(w http.ResponseWriter, r *http.Request) {
		v, ok := answers[r.URL.Query().Get("ref")]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"no item nope"}`)
			return
		}
		json.NewEncoder(w).Encode(v)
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

func TestWhyPrintsTheLinesJSONAndTheMissingArgument(t *testing.T) {
	item := daemon.Why{Ref: "item:i1", Cause: daemon.CausePerson, Text: "the item waits for your answer",
		Evidence: []string{"question: which branch?"}, Action: "cue reply run:r1"}
	job := daemon.Why{Ref: "job:build", Cause: daemon.CauseLimit, Text: "job:build is paused", Action: "cue resume job:build"}
	c := whyClient(t, map[string]daemon.Why{"item:i1": item, "job:build": job})

	got := captureStdout(t, func() {
		if err := cmdWhy(c, &out{}, []string{"item:i1"}); err != nil {
			t.Error(err)
		}
	})
	want := "cause   person\ntext    the item waits for your answer\n        question: which branch?\naction  cue reply run:r1\n"
	if got != want {
		t.Fatalf("item:\n%s\nwant:\n%s", got, want)
	}

	got = captureStdout(t, func() {
		if err := cmdWhy(c, &out{}, []string{"job:build"}); err != nil {
			t.Error(err)
		}
	})
	if !strings.HasPrefix(got, "cause   limit\ntext    job:build is paused\n") {
		t.Fatalf("job:\n%s", got)
	}

	// A bare ID is a guess, as in cue show: i... is an item, other names are jobs.
	got = captureStdout(t, func() {
		if err := cmdWhy(c, &out{}, []string{"i1"}); err != nil {
			t.Error(err)
		}
	})
	if !strings.HasPrefix(got, "cause   person\n") {
		t.Fatalf("bare ID:\n%s", got)
	}
	got = captureStdout(t, func() {
		if err := cmdWhy(c, &out{}, []string{"build"}); err != nil {
			t.Error(err)
		}
	})
	if !strings.HasPrefix(got, "cause   limit\n") {
		t.Fatalf("bare name:\n%s", got)
	}

	got = captureStdout(t, func() {
		if err := cmdWhy(c, &out{json: true}, []string{"item:i1"}); err != nil {
			t.Error(err)
		}
	})
	var back daemon.Why
	if err := json.Unmarshal([]byte(got), &back); err != nil || back.Ref != "item:i1" || back.Cause != daemon.CausePerson || back.Action != "cue reply run:r1" {
		t.Fatalf("json: %q, %v", got, err)
	}

	if err := cmdWhy(c, &out{}, nil); err == nil || err.Error() != "give a ref, such as item:<id>" {
		t.Fatalf("missing argument: %v", err)
	}
	if err := cmdWhy(c, &out{}, []string{"run:r1"}); err == nil {
		t.Fatal("a run ref gave no error")
	}
	if err := cmdWhy(c, &out{}, []string{"item:nope"}); err == nil || !strings.Contains(err.Error(), "no item nope") {
		t.Fatalf("unknown ref: %v", err)
	}
}
