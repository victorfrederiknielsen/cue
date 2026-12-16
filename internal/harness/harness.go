// Package harness turns a job and a run into a command for the shim, and classifies
// how a run ended.
package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// Mode is what a launch does.
type Mode string

const (
	ModeRun    Mode = "run"
	ModeReply  Mode = "reply"
	ModeAttach Mode = "attach"
)

// Request describes one launch.
type Request struct {
	Job     *job.Job
	RunID   string
	RunDir  string
	Mode    Mode
	Prompt  string
	Session string            // the session to resume, for reply and attach
	Answers map[string]string // item ref to answer, for reply
	Message string
	CueBin  string
	BaseEnv []string
	Binary  string // the harness binary
	MaxCost float64
	// ItemDirs are the folders of the run's items (protocol 2 gates): the run reads them
	// and writes their out folders.
	ItemDirs []string
	// ItemFields is the field table of a protocol 2 gate's types, for the system prompt.
	ItemFields string
	// Context is true when an item of the run has a context field. A run (not a reply or an
	// attach) then gets its context files on stdin.
	Context bool
	// Plugins are the plugins that the run loads (see job.Job.ResolvePlugins).
	Plugins []job.Plugin
	// GateFiles are the gate files of the loaded jobs and what they load
	// (gate.ProtectedFiles): the run never writes them.
	GateFiles []string
}

// Launch is what the shim runs.
type Launch struct {
	Argv          []string
	Env           []string
	Dir           string
	ProbeRequired bool
	Guard         bool
	// ContextStdin tells the shim to build the context file and give it to the harness on stdin.
	ContextStdin bool
}

// Outcome is how a run ended, for the item transition table.
type Outcome struct {
	Status  string // done, failed, canceled
	Class   string // item, job, harness, budget, canceled, timeout, lost
	Reason  string
	Session string
	Cost    float64
}

// Harness is one agent CLI.
type Harness interface {
	Name() string
	Version(binary string) string
	Health(ctx context.Context, binary string) error
	Build(r Request) (Launch, error)
	Classify(exit protocol.Entry, result *protocol.Entry) Outcome
}

// Get returns a harness by name.
func Get(name string) (Harness, error) {
	switch name {
	case "claude-code":
		return ClaudeCode{}, nil
	case "exec":
		return Exec{}, nil
	}
	return nil, fmt.Errorf("harness %q is not supported", name)
}

// CleanEnv keeps only the variables a harness needs from the daemon's environment.
func CleanEnv(base []string) []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "LC_ALL": true,
		"LC_CTYPE": true, "TERM": true, "TMPDIR": true, "SHELL": true, "COLORTERM": true}
	var out []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if keep[k] || strings.HasPrefix(k, "CLAUDE_CODE_") || strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "CLAUDE_CONFIG") {
			out = append(out, kv)
		}
	}
	return out
}

// SecretEnv is the environment of a secret command: CleanEnv, plus the variables that a
// desktop keyring tool needs to find the session bus.
func SecretEnv(base []string) []string {
	out := CleanEnv(base)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if k == "DBUS_SESSION_BUS_ADDRESS" || k == "XDG_RUNTIME_DIR" {
			out = append(out, kv)
		}
	}
	return out
}

// EntrypointVar is the daemon variable that sets CLAUDE_CODE_ENTRYPOINT for the processes
// that can start Claude Code. Unset means DefaultEntrypoint. Empty means cue does not set
// the variable.
const EntrypointVar = "CUE_CLAUDE_ENTRYPOINT"

// DefaultEntrypoint is the CLAUDE_CODE_ENTRYPOINT value when EntrypointVar is unset.
const DefaultEntrypoint = "cue"

// WithEntrypoint sets CLAUDE_CODE_ENTRYPOINT in env from EntrypointVar in base, and
// replaces a value that env has from base.
func WithEntrypoint(env, base []string) []string {
	label, set := DefaultEntrypoint, false
	for _, kv := range base {
		if v, ok := strings.CutPrefix(kv, EntrypointVar+"="); ok {
			label, set = v, true
		}
	}
	if set && label == "" {
		return env
	}
	return setEnv(env, "CLAUDE_CODE_ENTRYPOINT", label)
}

// RunEnv is the environment of a run: the clean base plus the CUE_* variables and
// CLAUDE_CODE_ENTRYPOINT, with the cue binary's directory first on PATH.
func RunEnv(r Request) []string {
	env := WithEntrypoint(CleanEnv(r.BaseEnv), r.BaseEnv)
	cueDir := ""
	if r.CueBin != "" {
		cueDir = dirOf(r.CueBin)
	}
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") && cueDir != "" {
			env[i] = "PATH=" + cueDir + ":" + strings.TrimPrefix(kv, "PATH=")
		}
	}
	env = append(env,
		"CUE_RUN_ID="+r.RunID,
		"CUE_JOB="+r.Job.Name,
		"CUE_INPUT="+protocol.InputFile(r.RunDir),
		"CUE_REPORT_SOCKET="+protocol.ReportSock(r.RunDir),
		"CUE_GUARD_SOCKET="+protocol.GuardSock(r.RunDir),
	)
	if t := runTemp(r.RunDir); t != "" {
		// The sandbox takes its temp folder from CLAUDE_CODE_TMPDIR and ignores TMPDIR.
		env = setEnv(env, "TMPDIR", t)
		env = setEnv(env, "CLAUDE_CODE_TMPDIR", t)
	}
	return env
}

// RunTemp returns the private temp folder of a run, or "" when the platform has none.
func RunTemp(runDir string) string { return runTemp(runDir) }

// setEnv sets one variable in an environment list, replacing an earlier value.
func setEnv(env []string, k, v string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, k+"=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, k+"="+v)
}

// GoCache is the build cache of a job whose policy allows go build or go vet: one folder
// per job in cue's state folder, next to runs/. The sandbox lets the job's runs write it;
// your own cache in ~/Library/Caches stays out of their reach. One cache per job, not per
// run, because a cache of cue is about 200 MB and cue keeps run folders for keep_runs.
func GoCache(runDir, jobName string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(runDir)), "gocache", jobName)
}

// GoEnv is the Go environment of such a run: the job's cache, no cgo (which can run
// pkg-config and a C compiler), and no downloads. GOTOOLCHAIN=auto lets go use the
// toolchain that go.mod names when the module cache already has it; with GOPROXY=off it
// never downloads one.
// GOTMPDIR is inside the cache, because the sandbox may not let the run write TMPDIR.
func GoEnv(runDir, jobName string) []string { return GoEnvAt(GoCache(runDir, jobName)) }

// ItemGoCache is the build cache of a run that executes code that the model wrote (a spike
// or a test): a folder in the out folder of its item. The run cannot write the shared
// cache, so one task cannot change what the next task compiles. The daemon deletes the
// item folder after the run.
func ItemGoCache(itemDir string) string { return filepath.Join(itemDir, "out", "gocache") }

// jobGoCache returns the Go cache of a run, or "" when the policy does not use Go. A policy
// that runs code gets the cache of its first item, or none without an item; any other
// policy gets the shared cache of the job.
func jobGoCache(pol job.Policy, runDir, jobName string, itemDirs []string) string {
	switch {
	case !job.UsesGo(pol):
		return ""
	case !job.RunsCode(pol):
		return GoCache(runDir, jobName)
	case len(itemDirs) > 0:
		return ItemGoCache(itemDirs[0])
	}
	return ""
}

// GoEnvAt is GoEnv for the cache folder c.
func GoEnvAt(c string) []string {
	return []string{"GOCACHE=" + c, "GOTMPDIR=" + filepath.Join(c, "tmp"), "CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOPROXY=off", "GOTOOLCHAIN=auto"}
}

func dirOf(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return "."
}

// Exec runs the job's command. It has no guard; use it for trusted scripts and tests.
type Exec struct{}

func (Exec) Name() string                         { return "exec" }
func (Exec) Version(string) string                { return "exec" }
func (Exec) Health(context.Context, string) error { return nil }

func (Exec) Build(r Request) (Launch, error) {
	if len(r.Job.Command) == 0 {
		return Launch{}, fmt.Errorf("job %s has no command", r.Job.Name)
	}
	env := RunEnv(r)
	env = append(env, "CUE_PROMPT="+r.Prompt, "CUE_MODE="+string(r.Mode), "CUE_SESSION="+r.Session, "CUE_MESSAGE="+r.Message)
	dir := r.Job.Cwd
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	return Launch{Argv: append([]string{}, r.Job.Command...), Env: env, Dir: dir}, nil
}

func (Exec) Classify(exit protocol.Entry, result *protocol.Entry) Outcome {
	if exit.Reason == protocol.ExitCommand {
		// The program is the job's own command, not a harness binary.
		return jobStart(exit)
	}
	o := common(exit)
	if o.Status != "" {
		return o
	}
	if result != nil {
		o.Session, o.Cost = result.Session, result.Cost
	}
	if exit.Status == 0 {
		return Outcome{Status: "done", Class: "item", Session: o.Session, Cost: o.Cost}
	}
	return Outcome{Status: "failed", Class: "item", Reason: fmt.Sprintf("exit %d: %s", exit.Status, lastLine(exit.Stderr)), Session: o.Session, Cost: o.Cost}
}

// common handles the reasons that the shim itself set.
func common(exit protocol.Entry) Outcome {
	switch exit.Reason {
	case "canceled":
		return Outcome{Status: "canceled", Class: "canceled", Reason: "canceled"}
	case "timeout":
		return Outcome{Status: "canceled", Class: "timeout", Reason: "timeout"}
	case "probe":
		return Outcome{Status: "canceled", Class: "harness", Reason: "probe missing: the guard never saw the first call, so the settings did not load"}
	case protocol.ExitCwd:
		return jobStart(exit)
	case protocol.ExitStart, protocol.ExitCommand:
		return Outcome{Status: "canceled", Class: "harness", Reason: "the harness did not start: " + startCause(exit)}
	}
	if strings.HasPrefix(exit.Stderr, "secrets: ") {
		return Outcome{Status: "canceled", Class: "harness", Reason: exit.Stderr}
	}
	return Outcome{}
}

// jobStart is the outcome of a run whose job cannot start: its cwd or its own command. The
// class job holds only that job.
func jobStart(exit protocol.Entry) Outcome {
	return Outcome{Status: "canceled", Class: "job", Reason: "the job did not start: " + startCause(exit)}
}

// startCause is the cause of a start failure, without the shim's "start: " prefix.
func startCause(exit protocol.Entry) string {
	return strings.TrimPrefix(lastLine(exit.Stderr), "start: ")
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
