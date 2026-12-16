package cli

import (
	"net/http"
	"strings"
	"testing"
)

// cue hold clear says that a budget clear lasts for the rest of today.
func TestHoldClearSaysWhatItDoes(t *testing.T) {
	mux := http.NewServeMux()
	var got []string
	mux.HandleFunc("POST /jobs/{job}/holds/{hold}/clear", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.PathValue("job")+" "+r.PathValue("hold"))
		w.Write([]byte(`{"ok":true}`))
	})
	c := muxClient(t, mux)
	text := captureStdout(t, func() {
		if err := cmdHold(c, &out{}, []string{"clear", "job:a", "budget"}); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(text, "cleared the budget hold of job:a for the rest of today") || !strings.Contains(text, "limit.daily_cost") {
		t.Errorf("budget: %q", text)
	}
	text = captureStdout(t, func() {
		if err := cmdHold(c, &out{}, []string{"clear", "job:a", "failures"}); err != nil {
			t.Error(err)
		}
	})
	if strings.TrimSpace(text) != "cleared the failures hold of job:a" {
		t.Errorf("failures: %q", text)
	}
	if strings.Join(got, ",") != "a budget,a failures" {
		t.Errorf("calls %q", got)
	}
}
