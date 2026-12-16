// Package protocol defines the files and messages shared by the daemon, the shim, and
// the commands that run inside a run.
package protocol

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// Spec is written by the daemon to <run dir>/spec.json before it starts the shim.
type Spec struct {
	Version         int        `json:"version"`
	RunID           string     `json:"run_id"`
	Job             string     `json:"job"`
	Kind            string     `json:"kind"`
	Harness         string     `json:"harness"`
	Argv            []string   `json:"argv"`
	Env             []string   `json:"env"`
	Dir             string     `json:"dir"`
	TimeoutSec      int        `json:"timeout_sec"`
	ProbeRequired   bool       `json:"probe_required"`
	ProbeTimeoutSec int        `json:"probe_timeout_sec"`
	Guard           bool       `json:"guard"`
	Policy          job.Policy `json:"policy"`
	CueBin          string     `json:"cue_bin"`
	// CueHome and ItemDirs go to the guard: a run reads its item folders and writes only
	// to their out folders, and reads nothing else in cue's state folder.
	CueHome string `json:"cue_home,omitempty"`
	// CueConfig is cue's config folder: a run never writes there and never reads daemon.env.
	CueConfig string   `json:"cue_config,omitempty"`
	ItemDirs  []string `json:"item_dirs,omitempty"`
	// GateFiles go to the guard: the gate files of the loaded jobs and what they load. A
	// run never writes them.
	GateFiles   []string    `json:"gate_files,omitempty"`
	Items       []InputItem `json:"items"`
	Interactive bool        `json:"interactive"`
	// ContextStdin tells the shim to build <run dir>/context.md from the context fields of
	// the items and give it to the harness on stdin.
	ContextStdin bool `json:"context_stdin,omitempty"`
	// MaxAttempts, MaxRequeues, and Unreported are the retry limits of the job when the run
	// started. The daemon reads them when the run ends, so an edit of the job or its
	// lifecycle does not change the limits of a run in flight.
	MaxAttempts int    `json:"max_attempts,omitempty"`
	MaxRequeues int    `json:"max_requeues,omitempty"`
	Unreported  string `json:"unreported,omitempty"`
}

// Input is <run dir>/input.json, the file that CUE_INPUT names.
type Input struct {
	Version int         `json:"version"`
	Run     string      `json:"run"`
	Job     string      `json:"job"`
	Items   []InputItem `json:"items"`
	Message string      `json:"message,omitempty"`
}

// InputItem is one item as a skill sees it.
type InputItem struct {
	Ref         string          `json:"ref"`
	ID          string          `json:"id"`
	Source      string          `json:"source"`
	Title       string          `json:"title"`
	Data        json.RawMessage `json:"data"`
	Attempt     int             `json:"attempt"`
	PriorStatus string          `json:"prior_status,omitempty"`
	Answer      string          `json:"answer,omitempty"`
	Gone        bool            `json:"gone"`
	// A protocol 2 gate: the hash of the types that Data has, the prepare result, the
	// item folder, and each file field of Prepared as an absolute path.
	Types    string            `json:"types,omitempty"`
	Prepared json.RawMessage   `json:"prepared,omitempty"`
	Dir      string            `json:"dir,omitempty"`
	Files    map[string]string `json:"files,omitempty"`
	// Context names the fields of Prepared that the gate marked as context, in the declared
	// order. The run gets their text in its first message.
	Context []string `json:"context,omitempty"`
}

// Journal entry types.
const (
	EReport  = "report"
	EProbe   = "probe"
	EGuard   = "guard"
	EProcs   = "procs"
	ESession = "session"
	EResult  = "result"
	ELeaked  = "leaked"
	EGrant   = "grant"
	EStart   = "start"
	EExit    = "exit"
	// EContext records one context file of the first message: the item, the field, the byte
	// count, the sha256, and the status. It never holds file text.
	EContext = "context"
)

// Reasons of an exit record when the harness process did not start. The other reasons are
// canceled, timeout, and probe.
const (
	// ExitStart: the shim could not start the process, for a cause of its own.
	ExitStart = "start"
	// ExitCwd: the working folder of the run does not exist or is not a folder.
	ExitCwd = "cwd"
	// ExitCommand: the program in Argv[0] is not found or cannot run.
	ExitCommand = "command"
)

// The limits of `cue report progress`: the length of one text in characters, and the
// number of progress entries in one run's journal. The shim writes the MaxProgress-th
// entry with no text, and the daemon logs it as dropped.
const (
	MaxProgressText = 200
	MaxProgress     = 500
)

// Proc is one tracked process.
type Proc struct {
	PID   int    `json:"pid"`
	Start int64  `json:"start"`
	Cmd   string `json:"cmd"`
}

// Entry is one line of <run dir>/journal.jsonl.
type Entry struct {
	Seq  int64  `json:"seq"`
	At   int64  `json:"at"`
	Type string `json:"type"`

	Verb string `json:"verb,omitempty"`
	Item string `json:"item,omitempty"`
	Text string `json:"text,omitempty"`
	// Step marks a progress report that the PR keeps as a step, such as a comment.
	Step bool `json:"step,omitempty"`

	Tool     string `json:"tool,omitempty"`
	Input    string `json:"input,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Decision string `json:"decision,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`

	Procs []Proc `json:"procs,omitempty"`

	Session string  `json:"session,omitempty"`
	Cost    float64 `json:"cost,omitempty"`
	IsError bool    `json:"is_error,omitempty"`
	Subtype string  `json:"subtype,omitempty"`
	Result  string  `json:"result,omitempty"`

	PID    int    `json:"pid,omitempty"`
	Status int    `json:"status,omitempty"`
	Signal string `json:"signal,omitempty"`
	Stderr string `json:"stderr,omitempty"`
	Leaked bool   `json:"leaked,omitempty"`

	// A context entry: the field (Item holds the item), the byte count, the sha256, and the
	// status (included, too-large, over-total, missing, refused, unreadable, secret).
	Field  string `json:"field,omitempty"`
	Bytes  int    `json:"bytes,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	State  string `json:"state,omitempty"`
}

// Request is one message to the shim's report socket or guard socket.
type Request struct {
	Op      string      `json:"op"` // report, guard, grant
	Verb    string      `json:"verb,omitempty"`
	Item    string      `json:"item,omitempty"`
	Text    string      `json:"text,omitempty"`
	Step    bool        `json:"step,omitempty"` // progress: a step, not only the body
	Call    *guard.Call `json:"call,omitempty"`
	Grant   string      `json:"grant,omitempty"`
	Command string      `json:"command,omitempty"`
}

// Response is the shim's answer.
type Response struct {
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Decision *guard.Decision `json:"decision,omitempty"`
	Secret   string          `json:"secret,omitempty"`
	Name     string          `json:"name,omitempty"`
	Gone     []string        `json:"gone,omitempty"`
}

// Files in a run directory.
func SpecFile(dir string) string    { return filepath.Join(dir, "spec.json") }
func InputFile(dir string) string   { return filepath.Join(dir, "input.json") }
func ContextFile(dir string) string { return filepath.Join(dir, "context.md") }
func JournalFile(dir string) string { return filepath.Join(dir, "journal.jsonl") }
func EventsFile(dir string) string  { return filepath.Join(dir, "events.jsonl") }
func StderrFile(dir string) string  { return filepath.Join(dir, "stderr.log") }
func ReportSock(dir string) string  { return filepath.Join(dir, "report.sock") }
func Settings(dir string) string    { return filepath.Join(dir, "settings.json") }
func MCPConfig(dir string) string   { return filepath.Join(dir, "mcp.json") }
func ShimLog(dir string) string     { return filepath.Join(dir, "shim.log") }

// GuardSock is the guard socket of a run: <run dir>.guard.sock, next to the run directory
// and not in it. The sandbox lets a run read its own directory and hides the rest of the
// state folder, so no command of the run can reach the guard socket.
func GuardSock(dir string) string { return filepath.Clean(dir) + ".guard.sock" }

// WriteJSON writes v to path atomically.
func WriteJSON(path string, v any, mode os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Call sends one request to a socket and reads one response.
func Call(sock string, req Request, timeout time.Duration) (Response, error) {
	var resp Response
	c, err := net.DialTimeout("unix", sock, timeout)
	if err != nil {
		return resp, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	b, _ := json.Marshal(req)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return resp, err
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return resp, err
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return resp, err
	}
	if !resp.OK && resp.Error != "" && req.Op != "guard" {
		return resp, fmt.Errorf("%s", resp.Error)
	}
	return resp, nil
}

// ReadJournal reads entries with a sequence number above after. A line that does not
// parse is skipped when the next entry has the next sequence number, because then the
// line held no entry. Otherwise the line was a torn entry, and reading stops there.
func ReadJournal(dir string, after int64) ([]Entry, error) {
	f, err := os.Open(JournalFile(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Entry
	var last int64 // the sequence number of the last entry read
	bad := false   // the line before this entry did not parse
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			bad = true
			continue
		}
		if bad && e.Seq != last+1 {
			// The bad line was an entry, so the daemon must not read past it: the run
			// then ends as after a crash of the shim.
			break
		}
		bad, last = false, e.Seq
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// ItemRef strips the item: prefix.
func ItemRef(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "item:") }
