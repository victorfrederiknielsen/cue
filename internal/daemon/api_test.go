package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// authRequest calls the auth handler. conn is the connection that the server sets in the
// request context, or nil for none. The handler behind auth answers 200.
func authRequest(t *testing.T, d *Daemon, conn net.Conn, token string) *httptest.ResponseRecorder {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	r := httptest.NewRequest("GET", "/status", nil)
	if conn != nil {
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, conn))
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	d.auth(next).ServeHTTP(w, r)
	return w
}

func authDaemon(t *testing.T) *Daemon {
	d := testDaemon(t, config.Config{})
	d.token = "tok"
	return d
}

func fakeConn(t *testing.T) net.Conn {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	return a
}

// GET /lifecycles sits behind auth: a caller that is in a run, or that auth cannot identify,
// gets 403. A caller outside a run gets the list.
func TestLifecyclesRouteBehindAuth(t *testing.T) {
	d := authDaemon(t)
	oldPeer, oldGet := peerPIDFn, procGetFn
	t.Cleanup(func() { peerPIDFn, procGetFn = oldPeer, oldGet })
	mux := http.NewServeMux()
	d.routes(mux)
	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/lifecycles", nil)
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, fakeConn(t)))
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		d.auth(mux).ServeHTTP(w, r)
		return w
	}
	peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
	procGetFn = func(int) (proc.Info, error) { return proc.Info{}, errors.New("no such process") }
	if w := call(); w.Code != http.StatusForbidden {
		t.Fatalf("a caller that is not identified: code %d, want 403", w.Code)
	}
	procGetFn = oldGet
	if w := call(); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("a caller outside a run: code %d body %q", w.Code, w.Body.String())
	}
}

// GET /why answers the JSON of a Why, 404 for an unknown ref, and needs the control token.
func TestWhyRoute(t *testing.T) {
	d := authDaemon(t)
	j := testJob("a", 1, 50, "normal")
	d.jobs["a"] = j
	d.Store.EnsureJob("a")
	d.Store.SetPaused("a", false)
	oldPeer, oldGet := peerPIDFn, procGetFn
	t.Cleanup(func() { peerPIDFn, procGetFn = oldPeer, oldGet })
	peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
	mux := http.NewServeMux()
	d.routes(mux)
	call := func(ref, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/why?ref="+ref, nil)
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, fakeConn(t)))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		d.auth(mux).ServeHTTP(w, r)
		return w
	}
	w := call("job:a", "tok")
	var got Why
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Ref != "job:a" || got.Cause != CauseUnlisted {
		t.Fatalf("job:a: code %d body %q", w.Code, w.Body.String())
	}
	if w := call("item:nope", "tok"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no item nope") {
		t.Fatalf("item:nope: code %d body %q", w.Code, w.Body.String())
	}
	if w := call("job:a", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: code %d, want 401", w.Code)
	}
}

// GET /jobs/{job}/checks shows the waiting list of a check, and GET /why uses the last list.
func TestChecksAndWhyShowTheWaitingList(t *testing.T) {
	d := authDaemon(t)
	d.jobs["a"] = testJob("a", 1, 50, "normal")
	d.Store.EnsureJob("a")
	d.Store.SetPaused("a", false)
	d.Store.LogCheck(store.GateCheck{Job: "a", Result: "quiet", Trigger: "interval", StartedAt: 100, WaitingSet: true,
		Waiting: []store.WaitingEntry{{ID: "CUE-2:build", Reason: "CUE-1 is not Done", On: "CUE-1"}}})
	oldPeer := peerPIDFn
	t.Cleanup(func() { peerPIDFn = oldPeer })
	peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
	mux := http.NewServeMux()
	d.routes(mux)
	call := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, fakeConn(t)))
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		d.auth(mux).ServeHTTP(w, r)
		return w
	}
	w := call("/jobs/a/checks")
	var cs []store.GateCheck
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &cs) != nil || len(cs) != 1 || len(cs[0].Waiting) != 1 || cs[0].Waiting[0].On != "CUE-1" {
		t.Fatalf("checks: code %d body %q", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"waiting":[{"id":"CUE-2:build","reason":"CUE-1 is not Done","on":"CUE-1"}]`) {
		t.Fatalf("checks body: %q", w.Body.String())
	}
	w = call("/why?ref=job:a")
	var got Why
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Cause != CauseDependency || got.Text != "1 tasks wait" {
		t.Fatalf("why: code %d body %q", w.Code, w.Body.String())
	}
}

// Attack input 7: the routes that pause, resume, and reload sit behind auth, so a caller
// inside a run gets 403 and nothing changes.
func TestLifecycleActionRoutesRefuseACallerInRun(t *testing.T) {
	d := authDaemon(t)
	oldPeer, oldGet := peerPIDFn, procGetFn
	t.Cleanup(func() { peerPIDFn, procGetFn = oldPeer, oldGet })
	peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
	procGetFn = func(int) (proc.Info, error) { return proc.Info{}, errors.New("no such process") }
	mux := http.NewServeMux()
	d.routes(mux)
	for _, path := range []string{"/lifecycles/dev-cue/pause", "/lifecycles/dev-cue/resume", "/lifecycles/dev-cue/resume?over_budget=1", "/reload"} {
		r := httptest.NewRequest("POST", path, nil)
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, fakeConn(t)))
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		d.auth(mux).ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("POST %s: code %d, want 403", path, w.Code)
		}
	}
}

// cue update and cue install start with GET /lifecycles. A caller inside a run gets 403, so no
// run can start either command.
func TestLifecyclesRouteRefusesACallerInRun(t *testing.T) {
	d := authDaemon(t)
	oldPeer, oldGet := peerPIDFn, procGetFn
	t.Cleanup(func() { peerPIDFn, procGetFn = oldPeer, oldGet })
	peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
	procGetFn = func(int) (proc.Info, error) { return proc.Info{}, errors.New("no such process") }
	mux := http.NewServeMux()
	d.routes(mux)
	r := httptest.NewRequest("GET", "/lifecycles", nil)
	r = r.WithContext(context.WithValue(r.Context(), connKey{}, fakeConn(t)))
	r.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	d.auth(mux).ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("GET /lifecycles: code %d, want 403", w.Code)
	}
}

// The control socket fails closed: a caller that auth cannot identify is refused, even
// with the right token.
func TestAuthFailsClosed(t *testing.T) {
	d := authDaemon(t)
	oldPeer, oldGet := peerPIDFn, procGetFn
	t.Cleanup(func() { peerPIDFn, procGetFn = oldPeer, oldGet })

	t.Run("no connection", func(t *testing.T) {
		if w := authRequest(t, d, nil, "tok"); w.Code != http.StatusForbidden {
			t.Fatalf("code %d, want 403", w.Code)
		}
	})
	t.Run("peer pid fails", func(t *testing.T) {
		peerPIDFn = func(net.Conn) (int, error) { return 0, errors.New("no peer") }
		w := authRequest(t, d, fakeConn(t), "tok")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "cannot identify the caller") {
			t.Fatalf("code %d body %q", w.Code, w.Body.String())
		}
	})
	t.Run("process lookup fails", func(t *testing.T) {
		peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
		procGetFn = func(int) (proc.Info, error) { return proc.Info{}, errors.New("no such process") }
		if w := authRequest(t, d, fakeConn(t), "tok"); w.Code != http.StatusForbidden {
			t.Fatalf("code %d, want 403", w.Code)
		}
	})
	t.Run("token holder that is not in a run", func(t *testing.T) {
		peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
		procGetFn = oldGet
		if w := authRequest(t, d, fakeConn(t), "tok"); w.Code != http.StatusOK {
			t.Fatalf("code %d, want 200", w.Code)
		}
	})
	t.Run("a wrong token is still refused", func(t *testing.T) {
		peerPIDFn = func(net.Conn) (int, error) { return os.Getpid(), nil }
		procGetFn = oldGet
		if w := authRequest(t, d, fakeConn(t), "wrong"); w.Code != http.StatusUnauthorized {
			t.Fatalf("code %d, want 401", w.Code)
		}
	})
}
