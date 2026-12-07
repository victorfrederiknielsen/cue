package daemon

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/store"
	"github.com/victorfrederiknielsen/cue/internal/usage"
)

// GET /runs/{id} carries the usage of a run, or null for a run with no usage record.
func TestRunDetailHasUsage(t *testing.T) {
	d := testDaemon(t, config.Config{})
	for _, id := range []string{"rwith", "rwithout"} {
		err := d.Store.Tx(func(tx *sql.Tx) error {
			return store.InsertRun(tx, store.Run{ID: id, Job: "j", Key: "k" + id, Kind: store.KindRun})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Store.SetUsage("rwith", usage.Usage{Source: "events", Startup: 7120, StartupCost: 0.0431, Cost: 0.153}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	d.routes(mux)
	get := func(id string) map[string]json.RawMessage {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/runs/"+id, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET /runs/%s: code %d", id, w.Code)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	var u usage.Usage
	m := get("rwith")
	if err := json.Unmarshal(m["usage"], &u); err != nil || u.Startup != 7120 {
		t.Fatalf("usage = %s, %+v, %v", m["usage"], u, err)
	}
	m = get("rwithout")
	raw, ok := m["usage"]
	if !ok || string(raw) != "null" {
		t.Fatalf("a run without usage: usage = %q, present %v; want null", raw, ok)
	}
}
