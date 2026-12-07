package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// GET /jobs/{job} returns the card of the job. GET /jobs does not.
func TestJobRouteReturnsTheCard(t *testing.T) {
	j := testJob("x", 2, 5, "")
	j.Description = "Does X."
	j.Skill = "build"
	d := testDaemon(t, config.Config{}, j)
	mux := http.NewServeMux()
	d.routes(mux)
	get := func(path string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: code %d: %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	var v JobView
	if err := json.Unmarshal([]byte(get("/jobs/x")), &v); err != nil {
		t.Fatal(err)
	}
	if v.Card == nil || v.Card.Name != "x" || v.Card.Skill != "build" || v.Card.Description != "Does X." {
		t.Fatalf("GET /jobs/x card = %+v", v.Card)
	}
	// The gate has no protocol 2 declaration, so the card says that the kinds are not declared.
	if v.Card.KindsDeclared || v.Card.Limits.MaxRuns != 2 {
		t.Errorf("card = %+v", v.Card)
	}
	if lines := v.Card.Lines(80, false); !strings.Contains(strings.Join(lines, "\n"), "the gate does not declare its kinds") {
		t.Errorf("card lines = %q", lines)
	}

	list := get("/jobs")
	if strings.Contains(list, `"card"`) {
		t.Errorf("GET /jobs holds a card: %s", list)
	}
}
