package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	a1  = `{"type":"assistant","timestamp":"2026-11-04T10:00:01Z","message":{"id":"m1","model":"claude-sonnet-5-5","usage":{"input_tokens":2,"cache_creation_input_tokens":30000,"cache_read_input_tokens":0,"output_tokens":10,"cache_creation":{"ephemeral_1h_input_tokens":30000}},"content":[{"type":"tool_use"}]}}`
	a1b = `{"type":"assistant","timestamp":"2026-11-04T10:00:01Z","message":{"id":"m1","model":"claude-sonnet-5-5","usage":{"input_tokens":2,"cache_creation_input_tokens":30000,"cache_read_input_tokens":0,"output_tokens":10,"cache_creation":{"ephemeral_1h_input_tokens":30000}},"content":[{"type":"tool_use"}]}}`
	a2  = `{"type":"assistant","timestamp":"2026-11-04T10:05:00Z","message":{"id":"m2","model":"claude-sonnet-5-5","usage":{"input_tokens":2,"cache_creation_input_tokens":1000,"cache_read_input_tokens":30000,"output_tokens":500,"cache_creation":{"ephemeral_1h_input_tokens":1000}},"content":[{"type":"text"}]}}`
)

func TestFromEvents(t *testing.T) {
	res := `{"type":"result","total_cost_usd":0.5,"num_turns":4,"usage":{"input_tokens":4,"cache_creation_input_tokens":31000,"cache_read_input_tokens":30000,"output_tokens":510,"cache_creation":{"ephemeral_1h_input_tokens":31000}}}`
	p := write(t, a1, a1b, a2, res)
	u, err := FromEvents(p, false)
	if err != nil {
		t.Fatal(err)
	}
	if u.Cost != 0.5 || u.Turns != 4 || u.Tools != 2 || u.Startup != 30000 || u.Output != 510 || u.Model != "claude-sonnet-5-5" {
		t.Errorf("usage = %+v", u)
	}
	// A resumed run is priced from its own tokens: 4 input + 31000 written for 1 hour at
	// $2 a million, doubled; 30000 read at $0.10; 510 out at $10.
	u, _ = FromEvents(p, true)
	want := (4*2 + 31000*4 + 30000*0.1 + 510*10) / 1e6
	if diff := u.Cost - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("resumed cost = %v, want %v", u.Cost, want)
	}
}

func TestFromTranscript(t *testing.T) {
	p := write(t, `{"type":"user","timestamp":"2026-11-04T10:00:00Z"}`, a1, a1b, a2)
	all, _ := FromTranscript(p, time.Time{}, time.Time{})
	if all.Turns != 2 || all.Startup != 30000 || all.CacheWrite != 31000 {
		t.Errorf("whole transcript = %+v", all)
	}
	// An attach that started at 10:02 owns only the second message.
	from, _ := time.Parse(time.RFC3339, "2026-11-04T10:02:00Z")
	u, _ := FromTranscript(p, from, time.Time{})
	if u.Turns != 1 || u.Startup != 1000 || u.Output != 500 || u.Cost <= 0 {
		t.Errorf("attach part = %+v", u)
	}
}

func TestTranscriptPath(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-Users-me-code-board")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "s1.jsonl"), nil, 0o600)
	if got := TranscriptPath(home, "s1"); got != filepath.Join(dir, "s1.jsonl") {
		t.Errorf("path = %q", got)
	}
	if TranscriptPath(home, "") != "" || TranscriptPath(home, "nope") != "" {
		t.Errorf("found a transcript that does not exist")
	}
}
