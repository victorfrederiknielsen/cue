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
		return runCommand(ctx, j, in, baseEnv)
	}
	return runModel(ctx, j, in, baseEnv, claudeBin)
}

func runCommand(ctx context.Context, j *job.Job, in Input, baseEnv []string) (Output, string, error) {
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
	err := cmd.Run()
	stderr := tail(errb.String(), 20)
	if ctx.Err() != nil {
		return Output{}, stderr, fmt.Errorf("gate timed out after %s", j.Gate.Timeout.D())
	}
	if err != nil {
		return Output{}, stderr, fmt.Errorf("gate exited: %v", err)
	}
	o, perr := Parse(out.Bytes())
	return o, stderr, perr
}

func runModel(ctx context.Context, j *job.Job, in Input, baseEnv []string, claudeBin string) (Output, string, error) {
	if claudeBin == "" {
		claudeBin = "claude"
	}
	b, _ := json.Marshal(in)
	prompt, err := job.Render(j.Gate.Prompt, j.Vars, nil)
	if err != nil {
		return Output{}, "", err
	}
	full := prompt + "\n\nGate input:\n" + string(b) + `

Reply with one JSON object and nothing else, in this shape:
{"version": 1, "items": [{"id": "<stable id>", "title": "<short title>", "key": "<optional key>", "data": {}}], "gone": ["<id>"], "cursor": {}, "summary": "<one line>"}
Use stable item IDs. Do not report an item in "open" again unless it changed.`
	turns := j.Gate.MaxTurns
	if turns == 0 {
		turns = 4
	}
	model := j.Gate.Model
	args := []string{"-p", full, "--model", model, "--permission-mode", "dontAsk", "--no-session-persistence",
		"--max-turns", fmt.Sprint(turns), "--output-format", "json"}
	if len(j.Gate.Tools) > 0 {
		args = append(args, "--allowedTools", strings.Join(j.Gate.Tools, ","))
	}
	cmd := exec.CommandContext(ctx, claudeBin, args...)
	cmd.Dir = j.Cwd
	cmd.Env = append(harness.WithEntrypoint(harness.CleanEnv(baseEnv), baseEnv), "DISABLE_AUTOUPDATER=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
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
		return Output{Cost: res.Cost}, stderr, fmt.Errorf("model gate: %s", res.Result)
	}
	text := res.Result
	if i, k := strings.Index(text, "{"), strings.LastIndex(text, "}"); i >= 0 && k > i {
		text = text[i : k+1]
	}
	o, err := Parse([]byte(text))
	o.Cost += res.Cost
	return o, stderr, err
}

// Parse validates a gate's output.
func Parse(b []byte) (Output, error) {
	var o Output
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(b)))
	if err := dec.Decode(&o); err != nil {
		return o, fmt.Errorf("gate output is not valid JSON: %v", err)
	}
	if o.Version != 1 {
		return o, errors.New("gate output needs \"version\": 1")
	}
	seen := map[string]bool{}
	for i, it := range o.Items {
		if strings.TrimSpace(it.ID) == "" {
			return o, fmt.Errorf("item %d has no id", i)
		}
		if seen[it.ID] {
			return o, fmt.Errorf("item id %s appears twice", it.ID)
		}
		seen[it.ID] = true
		o.Items[i].Title = store.Clean(it.Title)
	}
	o.Summary = store.Clean(o.Summary)
	return o, nil
}

func tail(s string, lines int) string {
	parts := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return store.Clean(strings.Join(parts, "\n"))
}
