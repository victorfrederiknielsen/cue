//go:build darwin

package job

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicyNotesForGoTLSTools(t *testing.T) {
	pol := Policy{
		Commands: []string{"gh pr view", "gh pr diff", "git log", "kubectl get"},
		Egress:   []EgressRule{{Command: "gh api", Secret: "GH_TOKEN"}, {MCP: "slack.send_message"}},
	}
	notes := PolicyNotes(pol)
	if len(notes) != 2 || !strings.HasPrefix(notes[0], "gh verifies TLS") || !strings.HasPrefix(notes[1], "kubectl verifies TLS") {
		t.Fatalf("notes = %q", notes)
	}
	if !strings.Contains(notes[0], "policy.system_tls") {
		t.Fatalf("the note does not name the fix: %q", notes[0])
	}
	pol.SystemTLS = true
	if n := PolicyNotes(pol); len(n) != 0 {
		t.Fatalf("notes with system_tls = %q", n)
	}
	if n := PolicyNotes(Policy{Commands: []string{"git log", "ghost"}}); len(n) != 0 {
		t.Fatalf("notes without Go tools = %q", n)
	}
}

func TestSystemTLSIsReadFromTheJobFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.yaml")
	os.WriteFile(path, []byte("version: 1\nskill: x\ntrigger: {every: 1h}\npolicy: {commands: [ls], system_tls: true}\n"), 0o600)
	j, err := LoadFile(path)
	if err != nil || !j.Policy.SystemTLS {
		t.Fatalf("job %+v, err %v", j, err)
	}
}
