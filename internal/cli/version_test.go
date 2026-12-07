package cli

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/version"
)

func TestDaemonVersion(t *testing.T) {
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v0.2.0"

	if ok, what, detail := daemonVersion(map[string]any{"version": "v0.2.0"}); !ok || what != "version" || detail != "v0.2.0" {
		t.Fatalf("same version: %v %q %q", ok, what, detail)
	}
	ok, _, detail := daemonVersion(map[string]any{"version": "v0.1.0"})
	if ok || !strings.Contains(detail, "the daemon runs v0.1.0 and this binary is v0.2.0") {
		t.Fatalf("older daemon: %v %q", ok, detail)
	}
	// A daemon from before versions sends no version field.
	ok, _, detail = daemonVersion(map[string]any{"pid": 1.0})
	if ok || !strings.Contains(detail, "runs unknown") {
		t.Fatalf("no version: %v %q", ok, detail)
	}
}
