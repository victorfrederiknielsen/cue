package job

import (
	"strings"
	"testing"
)

// On Linux policy.system_tls has no effect, and no note names the macOS trust service.
func TestPolicyNotesOnLinux(t *testing.T) {
	pol := Policy{Commands: []string{"gh pr view", "kubectl get"}}
	if n := PolicyNotes(pol); len(n) != 0 {
		t.Fatalf("notes without system_tls = %q", n)
	}
	pol.SystemTLS = true
	n := PolicyNotes(pol)
	if len(n) != 1 || !strings.Contains(n[0], "policy.system_tls has no effect on Linux") || strings.Contains(n[0], "trust service,") {
		t.Fatalf("notes = %q", n)
	}
}
