// Package gate runs a job's gate and parses its output.
package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Input is what a gate reads.
type Input struct {
	Version int               `json:"version"`
	Job     string            `json:"job"`
	Vars    map[string]string `json:"vars"`
	Cursor  json.RawMessage   `json:"cursor"`
	Open    []string          `json:"open"`
	Trigger Trigger           `json:"trigger"`
}

type Trigger struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	// Events holds the webhook deliveries that arrived since the last check, oldest
	// first, when Kind is webhook.
	Events []Event `json:"events,omitempty"`
}

// Event is one webhook delivery that a gate reads.
type Event struct {
	Delivery string `json:"delivery,omitempty"`
	Event    string `json:"event,omitempty"`
	// Repo is the repository of the forward entry that took the delivery, as the config
	// writes it. It is empty for the job route and for cue fire.
	Repo    string          `json:"repo,omitempty"`
	At      time.Time       `json:"at"`
	Payload json.RawMessage `json:"payload"`
}

// Output is what a gate prints.
type Output struct {
	Version int              `json:"version"`
	Items   []store.GateItem `json:"items"`
	Gone    []string         `json:"gone"`
	Cursor  json.RawMessage  `json:"cursor"`
	Cost    float64          `json:"cost"`
	Summary string           `json:"summary"`
	// Noticed lists the request IDs of the notices that a protocol 2 check reported.
	Noticed []string `json:"noticed,omitempty"`
	// Waiting and WaitingSet carry the check reply's list of unlisted work.
	Waiting    []store.WaitingEntry `json:"-"`
	WaitingSet bool                 `json:"-"`
}

// Run runs the gate once.
func Run(ctx context.Context, j *job.Job, in Input, baseEnv []string, claudeBin string) (Output, string, error) {
	if j.Gate == nil {
		return Output{Version: 1, Items: []store.GateItem{{ID: "trigger:" + in.Trigger.At.UTC().Format(time.RFC3339), Title: "trigger at " + in.Trigger.At.Format("15:04")}}}, "", nil
	}
	timeout := j.Gate.Timeout.D()
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if len(j.Gate.Command) > 0 {
		return runCommand(ctx, j, in, baseEnv, timeout)
	}
	return runModel(ctx, j, in, baseEnv, claudeBin)
}

func runCommand(ctx context.Context, j *job.Job, in Input, baseEnv []string, timeout time.Duration) (Output, string, error) {
	argv := make([]string, len(j.Gate.Command))
	for i, a := range j.Gate.Command {
		r, err := job.Render(a, j.Vars, nil)
		if err != nil {
			return Output{}, "", err
		}
		argv[i] = r
	}
	if strings.HasPrefix(argv[0], "~/") {
		home, _ := os.UserHomeDir()
		argv[0] = home + argv[0][1:]
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = j.Cwd
	cmd.Env = append(harness.WithEntrypoint(harness.CleanEnv(baseEnv), baseEnv), "CUE_JOB="+j.Name)
	b, _ := json.Marshal(in)
	cmd.Stdin = bytes.NewReader(b)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := runGroup(cmd)
	stderr := tail(errb.String(), 20)
	if ctx.Err() != nil {
		return Output{}, stderr, fmt.Errorf("gate timed out after %s", timeout)
	}
	if err != nil {
		return Output{}, stderr, fmt.Errorf("gate exited: %v", err)
	}
	o, perr := Parse(out.Bytes())
	return o, stderr, perr
}

// emptyMCP is the --mcp-config of a model gate: no server.
const emptyMCP = `{"mcpServers":{}}`

// ModelCommand returns the arguments of a model gate's Claude Code process, and the
// message that the process reads on stdin. The message holds the job's prompt, the gate
// input, and the reply format, so that no input text is in the arguments. The process
// loads no settings file and no MCP server, and has only the tools of gate.tools, which
// job validation limits to job.GateTools.
func ModelCommand(j *job.Job, in Input) ([]string, []byte, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return nil, nil, err
	}
	prompt, err := job.Render(j.Gate.Prompt, j.Vars, nil)
	if err != nil {
		return nil, nil, err
	}
	msg := prompt + "\n\nGate input:\n" + string(b) + `

Reply with one JSON object and nothing else, in this shape:
{"version": 1, "items": [{"id": "<stable id>", "title": "<short title>", "key": "<optional key>", "data": {}}], "gone": ["<id>"], "cursor": {}, "summary": "<one line>"}
Use stable item IDs. Do not report an item in "open" again unless it changed.`
	turns := j.Gate.MaxTurns
	if turns == 0 {
		turns = 4
	}
	settings, err := json.Marshal(harness.GateSettings(j.Cwd, j.Gate.Tools))
	if err != nil {
		return nil, nil, err
	}
	args := []string{"--print", "--model", j.Gate.Model, "--permission-mode", "dontAsk", "--no-session-persistence",
		"--max-turns", fmt.Sprint(turns), "--output-format", "json",
		"--setting-sources", "", "--settings", string(settings),
		"--mcp-config", emptyMCP, "--strict-mcp-config",
		"--tools", strings.Join(j.Gate.Tools, ",")}
	return args, []byte(msg), nil
}

func runModel(ctx context.Context, j *job.Job, in Input, baseEnv []string, claudeBin string) (Output, string, error) {
	if claudeBin == "" {
		claudeBin = "claude"
	}
	args, msg, err := ModelCommand(j, in)
	if err != nil {
		return Output{}, "", err
	}
	cmd := exec.CommandContext(ctx, claudeBin, args...)
	cmd.Dir = j.Cwd
	cmd.Env = append(harness.WithEntrypoint(harness.CleanEnv(baseEnv), baseEnv), "DISABLE_AUTOUPDATER=1")
	cmd.Stdin = bytes.NewReader(msg)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = runGroup(cmd)
	stderr := tail(errb.String(), 20)
	if ctx.Err() != nil {
		return Output{}, stderr, fmt.Errorf("model gate timed out")
	}
	if err != nil {
		return Output{}, stderr, fmt.Errorf("model gate: %v", err)
	}
	var res struct {
		Result  string  `json:"result"`
		IsError bool    `json:"is_error"`
		Cost    float64 `json:"total_cost_usd"`
	}
	raw := out.Bytes()
	if i := bytes.IndexByte(raw, '{'); i >= 0 {
		raw = raw[i:]
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return Output{}, stderr, fmt.Errorf("model gate printed no JSON")
	}
	if res.IsError {
		return Output{Cost: res.Cost}, stderr, fmt.Errorf("model gate: %s", store.Line(res.Result))
	}
	text := res.Result
	if i, k := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && k > i {
		text = text[i : k+1]
	}
	o, err := Parse([]byte(text))
	o.Cost += res.Cost
	return o, stderr, err
}

// Parse validates a gate's output. It refuses an item ID, a key, or a gone ID that is
// empty, longer than MaxIDLen, or holds a control character; data and a cursor that are
// not JSON objects; an ID in both items and gone; and text after the JSON object.
func Parse(b []byte) (Output, error) {
	var o Output
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(b)))
	if err := dec.Decode(&o); err != nil {
		return o, fmt.Errorf("gate output is not valid JSON: %v", err)
	}
	if dec.InputOffset() < int64(len(bytes.TrimSpace(b))) {
		return o, errors.New("gate output has text after the JSON object")
	}
	if o.Version != 1 {
		return o, errors.New("gate output needs \"version\": 1")
	}
	if !objectOrNull(o.Cursor) {
		return o, errors.New("gate output: cursor: expected an object or null")
	}
	seen := map[string]bool{}
	for i, it := range o.Items {
		at := fmt.Sprintf("gate output: items[%d]", i)
		if strings.TrimSpace(it.ID) == "" {
			return o, fmt.Errorf("%s.id: empty", at)
		}
		if err := CheckID(it.ID); err != nil {
			return o, fmt.Errorf("%s.id: %v", at, err)
		}
		if it.Key != "" {
			if err := CheckID(it.Key); err != nil {
				return o, fmt.Errorf("%s.key: %v", at, err)
			}
		}
		if seen[it.ID] {
			return o, fmt.Errorf("%s.id: %s appears twice", at, it.ID)
		}
		if !objectOrNull(it.Data) {
			return o, fmt.Errorf("%s.data: expected an object or null", at)
		}
		seen[it.ID] = true
		o.Items[i].Title = store.Line(it.Title)
	}
	for i, g := range o.Gone {
		if g == "" {
			return o, fmt.Errorf("gate output: gone[%d]: empty", i)
		}
		if err := CheckID(g); err != nil {
			return o, fmt.Errorf("gate output: gone[%d]: %v", i, err)
		}
		if seen[g] {
			return o, fmt.Errorf("gate output: %s is in items and in gone", g)
		}
	}
	o.Summary = store.Line(o.Summary)
	return o, nil
}

// CheckID checks an item ID, a key, or a gone ID from a gate: at most MaxIDLen bytes, and
// no control character. cue shows IDs and keys as they are, and matches them byte for byte.
func CheckID(s string) error {
	if len(s) > MaxIDLen {
		return fmt.Errorf("longer than %d bytes", MaxIDLen)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("holds a control character (%U)", r)
		}
	}
	return nil
}

// objectOrNull reports whether raw is absent, null, or a JSON object.
func objectOrNull(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || string(t) == "null" || t[0] == '{'
}

func tail(s string, lines int) string {
	parts := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return store.Clean(strings.Join(parts, "\n"))
}
