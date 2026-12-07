package daemon

import (
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// A flag or a word with no kind is not a ref. Dismissing it would store a row that
// dismisses nothing, so the daemon refuses it.
func TestDismissRefusesWhatIsNotARef(t *testing.T) {
	d := testDaemon(t, config.Config{})
	for _, ref := range []string{"--help", "-h", "iiczx", ":x"} {
		if err := d.Dismiss(ref); err == nil {
			t.Errorf("Dismiss(%q) = nil, want an error", ref)
		}
		if d.Store.Dismissed(ref) {
			t.Errorf("Dismiss(%q) stored a row", ref)
		}
	}
	if err := d.Dismiss("harness:claude|down"); err != nil {
		t.Errorf("Dismiss of a harness ref: %v", err)
	}
}
