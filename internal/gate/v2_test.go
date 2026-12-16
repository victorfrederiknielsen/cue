package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

const describeJSON = `{"version":2,"kit":4,"hooks":["check"],"migrate":false,"hash":"h1",
 "types":{"vars":{"type":"object","properties":{"repos":{"type":"array","items":{"type":"string"}}},"additionalProperties":false},
          "cursor":{"type":"object","properties":{"since":{"type":"string"}},"required":["since"],"additionalProperties":false},
          "data":{"type":"object","properties":{"url":{"type":"string","description":"the PR"}},"required":["url"],"additionalProperties":false}}}`

// fakeGate is a protocol 2 command gate: it saves each request to req.json, prints
// reply.json, and prints describe.json for --describe, counting those calls.
func fakeGate(t *testing.T, reply string) (*job.Job, string) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "describe.json"), []byte(describeJSON), 0o644)
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(reply), 0o644)
	script := filepath.Join(dir, "gate")
	os.WriteFile(script, []byte(`#!/bin/sh
D=$(dirname "$0")
if [ "$1" = "--describe" ]; then echo x >> "$D/describes"; cat "$D/describe.json"; exit 0; fi
cat > "$D/req.json"
echo "token is $GATE_TOKEN" >&2
cat "$D/reply.json"
`), 0o755)
	j := &job.Job{Name: "j-" + filepath.Base(dir), Cwd: dir, RawVars: map[string]any{"repos": []any{"acme/web"}},
		Gate: &job.Gate{Command: []string{script}, Protocol: 2, Env: []string{"GATE_TOKEN"}, Timeout: job.Duration(10 * time.Second)}}
	return j, dir
}

// The ended request carries each run's outcome under "outcome", also when it is empty.
func TestRunInfoSendsTheOutcome(t *testing.T) {
	cost := 1.5
	b, err := json.Marshal([]RunInfo{{ID: "r1", Status: "done", Cost: &cost, Outcome: "Did it\nresult: u"}, {ID: "r2", Status: "failed"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"r1","status":"done","cost":1.5,"outcome":"Did it\nresult: u"},{"id":"r2","status":"failed","cost":null,"outcome":""}]`
	if string(b) != want {
		t.Fatalf("runs = %s\nwant %s", b, want)
	}
}

func env() []string { return []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME")} }

func TestDescribeCachesUntilTheGateChanges(t *testing.T) {
	j, dir := fakeGate(t, `{}`)
	for i := 0; i < 3; i++ {
		ty, err := Describe(context.Background(), j, env())
		if err != nil || ty.Hash != "h1" || ty.Data.Props[0].Name != "url" {
			t.Fatalf("describe = %+v, %v", ty, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "describes")); strings.Count(string(b), "x") != 1 {
		t.Fatalf("--describe ran %d times", strings.Count(string(b), "x"))
	}
	ForgetTypes(j.Name)
	Describe(context.Background(), j, env())
	if b, _ := os.ReadFile(filepath.Join(dir, "describes")); strings.Count(string(b), "x") != 2 {
		t.Fatal("ForgetTypes did not make Describe run again")
	}
}

// A kit 9 gate and a kit 10 gate both describe without error, and the kit number is kept.
// A kit 3 gate is refused.
func TestDescribeAcceptsKit9AndKit10Gates(t *testing.T) {
	for _, c := range []struct {
		kit     int
		refused bool
	}{{9, false}, {10, false}, {3, true}} {
		j, dir := fakeGate(t, `{}`)
		b := strings.Replace(describeJSON, `"kit":4`, fmt.Sprintf(`"kit":%d`, c.kit), 1)
		os.WriteFile(filepath.Join(dir, "describe.json"), []byte(b), 0o644)
		ty, err := Describe(context.Background(), j, env())
		if c.refused {
			if err == nil || !strings.Contains(err.Error(), "too old") {
				t.Errorf("kit %d: err = %v, want too old", c.kit, err)
			}
			continue
		}
		if err != nil || ty.Kit != c.kit || ty.Hash != "h1" {
			t.Errorf("kit %d: describe = %+v, %v", c.kit, ty, err)
		}
	}
}

// withCard adds a card to describeJSON.
func withCard(card string) []byte {
	return []byte(strings.Replace(describeJSON, `"hash":"h1",`, `"hash":"h1","card":`+card+`,`, 1))
}

func TestParseTypesCard(t *testing.T) {
	// A gate with no card still parses, and has a nil card.
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil || ty.Card != nil {
		t.Fatalf("no card: err %v, card %v", err, ty.Card)
	}
	ok := `{"kinds":[{"name":"a","match":"^a:[0-9]+$","starts":"a starts"},{"name":"b","match":"^b$","starts":"b starts"}],
	  "refuses":[{"id":"x","prefix":"refused: ","text":"a bad file"}]}`
	ty, err = ParseTypes(withCard(ok))
	if err != nil || ty.Card == nil || len(ty.Card.Kinds) != 2 || ty.Card.Refuses[0].Text != "a bad file" {
		t.Fatalf("a good card: err %v, card %+v", err, ty.Card)
	}
	for _, c := range []struct{ name, card, want string }{
		{"an empty starts", `{"kinds":[{"name":"a","match":"^a$","starts":""}],"refuses":[]}`, "kinds[0].starts is empty"},
		{"an empty name", `{"kinds":[{"name":"","match":"^a$","starts":"s"}],"refuses":[]}`, "kinds[0].name is empty"},
		{"an empty match", `{"kinds":[{"name":"a","match":"","starts":"s"}],"refuses":[]}`, "kinds[0].match is empty"},
		{"a duplicate kind", `{"kinds":[{"name":"a","match":"^a$","starts":"s"},{"name":"a","match":"^b$","starts":"s"}],"refuses":[]}`, `kinds[1].name "a" appears twice`},
		{"a match that does not compile", `{"kinds":[{"name":"a","match":"(","starts":"s"}],"refuses":[]}`, "kinds[0].match does not compile"},
		{"an empty refusal text", `{"kinds":[],"refuses":[{"id":"x","prefix":"p","text":""}]}`, "refuses[0].text is empty"},
		{"an empty refusal prefix", `{"kinds":[],"refuses":[{"id":"x","prefix":"","text":"t"}]}`, "refuses[0].prefix is empty"},
		{"a duplicate refusal id", `{"kinds":[],"refuses":[{"id":"x","prefix":"p","text":"t"},{"id":"x","prefix":"q","text":"u"}]}`, `refuses[1].id "x" appears twice`},
	} {
		if _, err := ParseTypes(withCard(c.card)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.name, err, c.want)
		}
	}
}

// A gate that imports a kit file that an old .cue/ folder lacks fails at --describe. The error
// then says to run cue gate init. Any other stderr gives the old error.
func TestDescribeHintsAtCueGateInitForAMissingKitFile(t *testing.T) {
	for _, c := range []struct {
		name, stderr string
		hint         bool
	}{
		{"missing kit file", "Error [ERR_MODULE_NOT_FOUND]: Cannot find module '/srv/gates/.cue/github.ts' imported from /srv/gates/a.gate.ts", true},
		{"missing export of a kit file", "SyntaxError: The requested module './.cue/github.ts' does not provide an export named 'openDraft'\n    at file:///srv/gates/.cue/x", true},
		{"missing export elsewhere", "SyntaxError: The requested module './other.ts' does not provide an export named 'x'", false},
		{"missing module elsewhere", "Error [ERR_MODULE_NOT_FOUND]: Cannot find module '/srv/gates/other.ts'", false},
		{"other failure", "TypeError: x is not a function", false},
	} {
		dir := t.TempDir()
		script := filepath.Join(dir, "gate")
		os.WriteFile(filepath.Join(dir, "err.txt"), []byte(c.stderr+"\n"), 0o644)
		os.WriteFile(script, []byte("#!/bin/sh\ncat \"$(dirname \"$0\")/err.txt\" >&2\nexit 1\n"), 0o755)
		j := &job.Job{Name: "j-" + filepath.Base(dir), Cwd: dir,
			Gate: &job.Gate{Command: []string{script}, Protocol: 2, Timeout: job.Duration(10 * time.Second)}}
		_, err := Describe(context.Background(), j, env())
		if err == nil || !strings.Contains(err.Error(), "gate --describe failed") {
			t.Fatalf("%s: err = %v", c.name, err)
		}
		if got := strings.HasSuffix(err.Error(), "; run cue gate init"); got != c.hint {
			t.Errorf("%s: hint = %v, want %v: %v", c.name, got, c.hint, err)
		}
	}
}

func TestParseTypesRefusals(t *testing.T) {
	for _, c := range []struct{ edit, want string }{
		{`"hooks":["check","prepare"]`, "gave no prepared type"},
		{`"hooks":["chek"]`, "no check hook"},
		{`"kit":3`, "kit 3 is too old; run cue gate init"},
		{`"version":1`, "protocol 1; cue needs 2"},
		{`"hash":""`, "no hash"},
		{`"data":{"type":"object","properties":{"f":{"type":"string","format":"file"}}}`, "a file field belongs in prepared, not in data"},
		{`"data":{"type":"string","pattern":"x"}`, "pattern is not in the schema subset"},
	} {
		b := describeJSON
		switch {
		case strings.HasPrefix(c.edit, `"hooks"`):
			b = strings.Replace(b, `"hooks":["check"]`, c.edit, 1)
		case strings.HasPrefix(c.edit, `"kit"`):
			b = strings.Replace(b, `"kit":4`, c.edit, 1)
		case strings.HasPrefix(c.edit, `"version"`):
			b = strings.Replace(b, `"version":2`, c.edit, 1)
		case strings.HasPrefix(c.edit, `"hash"`):
			b = strings.Replace(b, `"hash":"h1"`, c.edit, 1)
		default:
			i := strings.Index(b, `"data":`)
			b = b[:i] + c.edit + "}}"
		}
		if _, err := ParseTypes([]byte(b)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.edit, err, c.want)
		}
	}
}

func TestHookSendsTheEnvelopeAndRedactsSecrets(t *testing.T) {
	j, dir := fakeGate(t, `{"version":2,"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}],"gone":[],"summary":"1 new"}`)
	trig := &Trigger{Kind: "interval", At: time.Unix(0, 0)}
	r, stderr, err := Hook(context.Background(), j, Request{Hook: "check", Cursor: json.RawMessage("null"), Trigger: trig}, env(),
		map[string]string{"GATE_TOKEN": "tok-1234"}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr, "tok-1234") || !strings.Contains(stderr, "token is [secret]") {
		t.Fatalf("stderr = %q", stderr)
	}
	if r.Cursor != nil {
		t.Fatalf("an absent cursor reads as %s", r.Cursor)
	}
	var req map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "req.json"))
	json.Unmarshal(b, &req)
	if req["version"] != 2.0 || req["hook"] != "check" || req["cursor"] != nil || req["vars"].(map[string]any)["repos"].([]any)[0] != "acme/web" ||
		req["env"].([]any)[0] != "GATE_TOKEN" || !strings.Contains(string(b), `"cursor":null`) {
		t.Fatalf("request = %s", b)
	}
	if strings.Contains(string(b), "tok-1234") {
		t.Fatal("the secret value is in the request")
	}
}

// stderrGate is a gate that writes text to stderr and exits 1.
func stderrGate(t *testing.T, text string) *job.Job {
	t.Helper()
	j, dir := fakeGate(t, `{}`)
	os.WriteFile(filepath.Join(dir, "stderr.txt"), []byte(text), 0o644)
	os.WriteFile(filepath.Join(dir, "gate"), []byte("#!/bin/sh\ncat > /dev/null\ncat \"$(dirname \"$0\")/stderr.txt\" >&2\nexit 1\n"), 0o755)
	return j
}

// noPrefix fails when text holds a prefix of value with 4 or more characters.
func noPrefix(t *testing.T, name, text, value string) {
	t.Helper()
	for n := 4; n <= len(value); n++ {
		if strings.Contains(text, value[:n]) {
			t.Fatalf("%s: holds %q:\n%.300s", name, value[:n], text)
		}
	}
}

func TestHookTailRedactsBeforeItCuts(t *testing.T) {
	const sec = "Zq7Wv2Xk9Pm4"
	secrets := map[string]string{"GATE_TOKEN": sec}
	lines := func(n int, f func(i int) string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(f(i) + "\n")
		}
		return b.String()
	}
	byteCut := lines(180, func(i int) string { return strings.Repeat("y", 95) + fmt.Sprintf("%04d", i) })
	// The line at the 16 KiB cut point from the end holds the secret.
	at := len(byteCut) - TailBytes
	byteCut = byteCut[:at-4] + sec + byteCut[at-4+len(sec):]
	// cue reads only the first 3 bytes of this secret.
	big := strings.Repeat(strings.Repeat("x", 99)+"\n", MaxStderr/100+1)
	big = big[:MaxStderr-3] + sec + "\n" + strings.Repeat("after\n", 100)
	for _, c := range []struct {
		name, text string
		secrets    map[string]string
		last       string
	}{
		{"the secret on line 1 of 250", lines(250, func(i int) string {
			if i == 0 {
				return "token " + sec
			}
			return fmt.Sprintf("line %d", i)
		}), secrets, "line 249"},
		{"the secret on the last line", "Error: x\n    at y\nError: refused with " + sec + "\n", secrets, "Error: refused with [secret]"},
		{"the secret across the 16 KiB cut", byteCut, secrets, strings.Repeat("y", 95) + "0179"},
		{"the secret at the 64 KiB limit", big, secrets, strings.Repeat("x", 99)},
		{"the secret in a message with newlines", "Error: bad\n" + sec + "\nvalue\n    at z\nError: bad " + sec + " value\n", secrets, "Error: bad [secret] value"},
		{"one secret is a prefix of the other", "use abcdef and abcd\n", map[string]string{"A": "abcd", "B": "abcdef"}, "use [secret] and [secret]"},
	} {
		j := stderrGate(t, c.text)
		_, stderr, err := Hook(context.Background(), j, Request{Hook: "ended"}, env(), c.secrets, 5*time.Second)
		if err == nil {
			t.Fatalf("%s: no error", c.name)
		}
		for _, v := range c.secrets {
			noPrefix(t, c.name, stderr+err.Error(), v)
		}
		if strings.Contains(stderr, sec[:3]) {
			t.Fatalf("%s: holds the start of the secret", c.name)
		}
		ls := strings.Split(stderr, "\n")
		if ls[len(ls)-1] != c.last {
			t.Fatalf("%s: last line %q, want %q", c.name, ls[len(ls)-1], c.last)
		}
		if len(ls) > TailLines+1 || len(stderr) > TailBytes {
			t.Fatalf("%s: %d lines, %d bytes", c.name, len(ls), len(stderr))
		}
	}
}

func TestHookTailLimits(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	got := hookTail(b.String(), false, nil)
	ls := strings.Split(got, "\n")
	if len(ls) != TailLines || ls[0] != "line 100" || ls[len(ls)-1] != "line 299" {
		t.Fatalf("200 lines: %d lines, %q … %q", len(ls), ls[0], ls[len(ls)-1])
	}
	long := strings.Repeat(strings.Repeat("z", 199)+"\n", 150) + "the reason\n"
	got = hookTail(long, false, nil)
	ls = strings.Split(got, "\n")
	if len(got) > TailBytes || ls[0] != "[… cut]" || ls[1] != strings.Repeat("z", 199) || ls[len(ls)-1] != "the reason" {
		t.Fatalf("16 KiB: %d bytes, first %q, last %q", len(got), ls[0], ls[len(ls)-1])
	}
	got = hookTail(strings.Repeat("é", TailBytes)+" the reason", false, nil)
	if len(got) > TailBytes || !strings.HasPrefix(got, "[… cut]\n") || !strings.HasSuffix(got, "the reason") || !utf8.ValidString(got) {
		t.Fatalf("one long line: %d bytes, %.20q", len(got), got)
	}
	if got := hookTail("a\nb\npartial", true, nil); got != "a\nb" {
		t.Fatalf("over the read limit: %q", got)
	}
	if got := hookTail("", false, nil); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

func TestHookRefusals(t *testing.T) {
	sec := map[string]string{"GATE_TOKEN": "tok-1234"}
	for _, c := range []struct{ reply, want string }{
		{`{"version":2,"types":"h1","summary":"tok-1234"}`, "holds the value of secret GATE_TOKEN"},
		{`not json`, "the reply is not JSON"},
		{`{"version":1}`, `needs "version": 2`},
		{`{"version":2,"types":"h1"} more`, "text after the JSON object"},
		{`{"version":2,"types":"h1"}{"version":2}`, "text after the JSON object"},
		{`{"version":2,"types":"h1","summary":"` + strings.Repeat("x", MaxReply) + `"}`, "larger than 4 MiB"},
	} {
		j, _ := fakeGate(t, c.reply)
		_, _, err := Hook(context.Background(), j, Request{Hook: "check"}, env(), sec, 5*time.Second)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.40s: err %v, want %q", c.reply, err, c.want)
		}
	}
	j, dir := fakeGate(t, `{}`)
	os.WriteFile(filepath.Join(dir, "gate"), []byte("#!/bin/sh\nsleep 5\n"), 0o755)
	if _, _, err := Hook(context.Background(), j, Request{Hook: "check"}, env(), sec, 200*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("timeout: %v", err)
	}
}

func TestCheckReply(t *testing.T) {
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	parse := func(s string) Reply {
		var r Reply
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := parse(`{"version":2,"types":"other","items":[]}`)
	if err := CheckReply(&r, ty); !errors.Is(err, ErrTypesChanged) {
		t.Fatalf("hash mismatch: %v", err)
	}
	for _, c := range []struct{ reply, want string }{
		{`{"types":"h1","items":[{"id":"a","title":"A","data":{"url":1}}]}`, "check: items[0].data.url: expected a string, got 1"},
		{`{"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u","x":1}}]}`, "check: items[0].data.x: not declared"},
		{`{"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}},{"id":"a","title":"B","data":{"url":"u"}}]}`, "a appears twice"},
		{`{"types":"h1","items":[{"id":"a","title":" ","data":{"url":"u"}}]}`, "title: required"},
		{`{"types":"h1","items":[{"id":"` + strings.Repeat("x", 300) + `","title":"A","data":{"url":"u"}}]}`, "longer than 256"},
		{`{"types":"h1","cursor":{"since":5}}`, "check: cursor.since: expected a string, got 5"},
		{`{"types":"h1","items":[{"id":"esc\u001b[31mRED\u001b]0;pwned\u0007","title":"A","data":{"url":"u"}}]}`, "check: items[0].id: holds a control character"},
		{`{"types":"h1","items":[{"id":"a","key":"k\u001b[5m","title":"A","data":{"url":"u"}}]}`, "check: items[0].key: holds a control character"},
		{`{"types":"h1","items":[{"id":"a","key":"` + strings.Repeat("k", 300) + `","title":"A","data":{"url":"u"}}]}`, "check: items[0].key: longer than 256 bytes"},
		{`{"types":"h1","gone":["g\n"]}`, "check: gone[0]: holds a control character"},
		{`{"types":"h1","gone":[""]}`, "check: gone[0]: required"},
		{`{"types":"h1","gone":["` + strings.Repeat("g", 300) + `"]}`, "check: gone[0]: longer than 256 bytes"},
		{`{"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"}}],"gone":["a"]}`, "check: gone[0]: a is in items and in gone"},
		{`{"types":"h1","waiting":[{"id":"w\u0007","reason":"r"}]}`, "check: waiting[0].id: holds a control character"},
	} {
		r := parse(c.reply)
		if err := CheckReply(&r, ty); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.50s: err %v, want %q", c.reply, err, c.want)
		}
	}
	r = parse(`{"types":"h1","cursor":null,"items":[{"id":"a","title":"A\u001b[31m` + strings.Repeat("t", 300) + `","data":{"url":"u"}}]}`)
	if err := CheckReply(&r, ty); err != nil {
		t.Fatal(err)
	}
	if string(r.Cursor) != "null" || len(r.Items[0].Title) != MaxTitle || strings.Contains(r.Items[0].Title, "\x1b") {
		t.Fatalf("cursor %s, title %q", r.Cursor, r.Items[0].Title)
	}
	// A title and a summary keep one line, and a cut does not split a rune.
	r = parse(`{"types":"h1","summary":"a\nb` + strings.Repeat("é", 150) + `","items":[{"id":"a","title":"T\r\nx` + strings.Repeat("é", 150) + `","data":{"url":"u"}}]}`)
	if err := CheckReply(&r, ty); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{r.Items[0].Title, r.Summary} {
		if strings.ContainsAny(s, "\r\n") || !utf8.ValidString(s) || len(s) > MaxTitle {
			t.Errorf("%q", s)
		}
	}
}

func parseReply(t *testing.T, s string) Reply {
	t.Helper()
	var r Reply
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// A reply without waiting, with waiting as [], and with entries differ in WaitingSet.
func TestCheckReplyWaitingField(t *testing.T) {
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	// The shape of a kit 8 gate: no waiting field.
	old := parseReply(t, `{"version":2,"types":"h1","items":[],"gone":[],"summary":"s","cost":0}`)
	if err := CheckReply(&old, ty); err != nil || old.WaitingSet || old.Waiting != nil {
		t.Fatalf("old reply: err %v, set %v, waiting %v", err, old.WaitingSet, old.Waiting)
	}
	empty := parseReply(t, `{"version":2,"types":"h1","items":[],"waiting":[]}`)
	if err := CheckReply(&empty, ty); err != nil || !empty.WaitingSet || len(empty.Waiting) != 0 {
		t.Fatalf("empty list: err %v, set %v, waiting %v", err, empty.WaitingSet, empty.Waiting)
	}
	full := parseReply(t, `{"version":2,"types":"h1","items":[],"waiting":[{"id":"CUE-2:build","reason":"CUE-1 is not Done","on":"CUE-1"},{"id":"x","reason":"r"}]}`)
	if err := CheckReply(&full, ty); err != nil || !full.WaitingSet || len(full.Waiting) != 2 {
		t.Fatalf("list: err %v, set %v, waiting %v", err, full.WaitingSet, full.Waiting)
	}
	if w := full.Waiting[0]; w.ID != "CUE-2:build" || w.On != "CUE-1" || full.Waiting[1].On != "" {
		t.Fatalf("entries: %+v", full.Waiting)
	}
}

func TestCheckReplyWaitingRefusals(t *testing.T) {
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf(`{"id":"w%d","reason":"r"}`, i)
	}
	for _, c := range []struct{ waiting, want string }{
		{"[" + strings.Join(many, ",") + "]", "check: 101 waiting entries; the limit is 100"},
		{`[{"id":"a","reason":"r"},{"id":"a","reason":"s"}]`, "waiting[1].id: a appears twice"},
		{`[{"id":"","reason":"r"}]`, "waiting[0].id: required"},
		{`[{"id":"  ","reason":"r"}]`, "waiting[0].id: required"},
		{`[{"id":"a","reason":""}]`, "waiting[0].reason: required"},
		{`[{"id":"a","reason":"\u001b[2J"}]`, ""}, // cleaned, not refused
		{`[{"id":"` + strings.Repeat("x", 300) + `","reason":"r"}]`, "waiting[0].id: longer than 256"},
		{`[{"id":"a","reason":"r","on":"` + strings.Repeat("x", 300) + `"}]`, "waiting[0].on: longer than 256"},
	} {
		r := parseReply(t, `{"types":"h1","waiting":`+c.waiting+`}`)
		err := CheckReply(&r, ty)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%.40s: err %v", c.waiting, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%.40s: err %v, want %q", c.waiting, err, c.want)
		}
	}
}

// An item of a check reply can name counters. CheckReply refuses each bad form, and a reply
// has no field that sets or lowers a count.
func TestCheckReplyCount(t *testing.T) {
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	item := func(count string) string {
		return `{"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"},"count":` + count + `}]}`
	}
	entry := func(scope, name string) string { return `{"scope":"` + scope + `","name":"` + name + `"}` }
	check := func(s string) error {
		var r Reply
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			return err
		}
		return CheckReply(&r, ty)
	}
	for _, good := range []string{
		`[]`,
		`[` + entry("CUE-33#212", "fixes") + `]`,
		`[` + entry("s", "a") + `,` + entry("s", "b") + `,` + entry("s", "c") + `,` + entry("s", "d") + `]`,
		`[{"scope":"s","name":"n","value":-1}]`, // the unknown field is dropped: a reply cannot set a count
	} {
		if err := check(item(good)); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	five := `[` + strings.Join([]string{entry("s", "a"), entry("s", "b"), entry("s", "c"), entry("s", "d"), entry("s", "e")}, ",") + `]`
	for name, c := range map[string]struct{ count, want string }{
		"5 entries":      {five, "limit is 4"},
		"two scopes":     {`[` + entry("a", "n") + `,` + entry("b", "n") + `]`, "same scope"},
		"bad scope":      {`[` + entry("a b", "n") + `]`, "count[0].scope"},
		"control scope":  {`[{"scope":"a\u001bb","name":"n"}]`, "count[0].scope"},
		"empty scope":    {`[` + entry("", "n") + `]`, "count[0].scope"},
		"long scope":     {`[` + entry(strings.Repeat("x", 101), "n") + `]`, "count[0].scope"},
		"bad name":       {`[` + entry("s", "Fixes") + `]`, "count[0].name"},
		"name with dash": {`[` + entry("s", "a-b") + `]`, "count[0].name"},
		"no name":        {`[{"scope":"s"}]`, "count[0].name"},
	} {
		err := check(item(c.count))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "items[0]") {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
	// A value that is negative or not an integer is not a string, so the reply does not parse.
	for _, bad := range []string{`[{"scope":"s","name":-1}]`, `[{"scope":"s","name":1.5}]`, `[{"scope":5,"name":"n"}]`, `"x"`} {
		if err := check(item(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestCheckReplyWaitingCleansAndCutsTheReason(t *testing.T) {
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	reason := func(s string) string {
		b, _ := json.Marshal(s)
		r := parseReply(t, `{"types":"h1","waiting":[{"id":"a","reason":`+string(b)+`,"on":"CUE-1\u001b[0m"}]}`)
		if err := CheckReply(&r, ty); err != nil {
			t.Fatal(err)
		}
		if r.Waiting[0].On != "CUE-1[0m" {
			t.Errorf("on %q", r.Waiting[0].On)
		}
		return r.Waiting[0].Reason
	}
	// Control characters: ESC, NUL, and carriage return are gone.
	got := reason("a\x1b[2Jb\x00c\rd")
	for _, c := range got {
		if c < ' ' || c == 0x7f {
			t.Errorf("reason %q holds a control character", got)
		}
	}
	// 100 KB is cut to MaxReason bytes.
	if got := reason(strings.Repeat("x", 100<<10)); len(got) != MaxReason {
		t.Errorf("100 KB reason: %d bytes", len(got))
	}
	// 199 bytes and a 3-byte rune: the cut leaves the 199 bytes, not half a rune.
	got = reason(strings.Repeat("x", 199) + "€")
	if len(got) != 199 || !utf8.ValidString(got) {
		t.Errorf("rune cut: %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
	// A reason that looks like a command stays text.
	for _, s := range []string{"$(rm -rf ~)", "; cue why x"} {
		if got := reason(s); got != s {
			t.Errorf("reason %q became %q", s, got)
		}
	}
}

func TestCheckProgressReplyRefusesWaiting(t *testing.T) {
	r := parseReply(t, `{"version":2,"types":"h1","waiting":[]}`)
	if err := CheckProgressReply(&r, "x"); err == nil || !strings.Contains(err.Error(), "waiting") {
		t.Fatalf("a progress reply with waiting: %v", err)
	}
	ok := parseReply(t, `{"version":2,"types":"h1"}`)
	if err := CheckProgressReply(&ok, "x"); err != nil {
		t.Fatalf("a progress reply without waiting: %v", err)
	}
}

// A check request carries every counter of the job and the limits of the job file.
func TestCheckRequestCountersAndLimits(t *testing.T) {
	b, err := json.Marshal(Request{Hook: "check", Counters: map[string]map[string]int{"CUE-1#5": {"fixes": 2}}, Limits: map[string]int{"fixes": 3}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"counters":{"CUE-1#5":{"fixes":2}}`) || !strings.Contains(string(b), `"limits":{"fixes":3}`) {
		t.Fatalf("request = %s", b)
	}
	b, _ = json.Marshal(Request{Hook: "prepare"})
	if strings.Contains(string(b), "counters") || strings.Contains(string(b), "limits") {
		t.Fatalf("a prepare request has counters: %s", b)
	}
}

func TestFindNode(t *testing.T) {
	node := func(version string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\necho v"+version+"\n"), 0o755)
		return dir
	}
	if _, _, err := FindNode([]string{"PATH=" + node("22.16.0")}); err == nil || !strings.Contains(err.Error(), "node 22.16.0 at") || !strings.Contains(err.Error(), "need 22.18 or later") {
		t.Errorf("old node: %v", err)
	}
	if p, v, err := FindNode([]string{"PATH=/nowhere:" + node("24.11.1")}); err != nil || v != "24.11.1" || !strings.HasSuffix(p, "/node") {
		t.Errorf("new node: %s %s %v", p, v, err)
	}
	if _, _, err := FindNode([]string{"PATH=/nowhere"}); err == nil || !strings.Contains(err.Error(), "node is not in PATH=/nowhere") {
		t.Errorf("no node: %v", err)
	}
	for v, ok := range map[string]bool{"22.18.0": true, "22.17.9": false, "23.0.0": true, "22.18": true, "21.99.0": false, "100.0.0": true} {
		if versionAtLeast(v, MinNode) != ok {
			t.Errorf("versionAtLeast(%s) != %v", v, ok)
		}
	}
}
