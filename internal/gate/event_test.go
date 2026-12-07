package gate

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Event holds repo when a forward entry took the delivery, and leaves it out otherwise.
func TestEventRepoField(t *testing.T) {
	at := time.Unix(1_800_000_000, 0).UTC()
	with, err := json.Marshal(Event{Delivery: "d1", Event: "push", Repo: "kit/a", At: at, Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(with), `"repo":"kit/a"`) {
		t.Errorf("with repo: %s", with)
	}
	without, err := json.Marshal(Event{Delivery: "d2", Event: "push", At: at, Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(without), `"repo"`) {
		t.Errorf("without repo: %s", without)
	}
}
