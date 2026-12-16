package gate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// Protocol 2 limits. A breach fails the hook.
const (
	MaxReply      = 4 << 20
	MaxItemBytes  = 16 << 10
	MaxCursor     = 64 << 10
	MaxItems      = 500
	MaxIDLen      = 256
	MaxTitle      = 200
	MaxWaiting    = 100
	MaxReason     = 200
	DescribeLimit = 10 * time.Second
)

// MinNode is the oldest Node that runs the kit: 22.18 strips TypeScript types by default.
var MinNode = [3]int{22, 18, 0}

// Types is what a protocol 2 gate declares with --describe.
type Types struct {
	Version int                        `json:"version"`
	Kit     int                        `json:"kit"`
	Hooks   []string                   `json:"hooks"`
	Migrate bool                       `json:"migrate"`
	Raw     map[string]json.RawMessage `json:"types"`
	Hash    string                     `json:"hash"`
	// Card is the gate's declaration of its item kinds and refusals. Nil for a gate that
	// declares none.
	Card     *CardDecl `json:"card,omitempty"`
	Vars     *Schema   `json:"-"`
	Cursor   *Schema   `json:"-"`
	Data     *Schema   `json:"-"`
	Prepared *Schema   `json:"-"`
}

// Has reports whether the gate has a hook.
func (t *Types) Has(hook string) bool { return slices.Contains(t.Hooks, hook) }

// Request is one hook request on a protocol 2 gate's stdin.
type Request struct {
	Version int            `json:"version"`
	Hook    string         `json:"hook"`
	Job     string         `json:"job"`
	Vars    map[string]any `json:"vars"`
	// Env lists the names of the secrets in the hook's environment (gate.env).
	Env []string `json:"env"`
	// check
	Cursor  json.RawMessage `json:"cursor,omitempty"`
	Trigger *Trigger        `json:"trigger,omitempty"`
	Open    []OpenItem      `json:"open,omitempty"`
	// Dry is true for a dry check (cue check): cue stores nothing from it, so the gate
	// must change nothing outside cue either, such as a comment or a merge.
	Dry bool `json:"dry,omitempty"`
	// Features lists what this cue offers a check beyond the base protocol. "requests"
	// means that a check can report a request for a revision (requests.go).
	Features []string `json:"features,omitempty"`
	// Notices lists the refused requests that no check has reported yet.
	Notices []store.Notice `json:"notices,omitempty"`
	// Counters holds every counter of the job: {<scope>: {<name>: n}}. Only a check sends
	// it, and the field is missing when the job has no counter. Limits is limit.counters
	// of the job file.
	Counters map[string]map[string]int `json:"counters,omitempty"`
	Limits   map[string]int            `json:"limits,omitempty"`
	// prepare, ended, and progress
	Item    *OpenItem `json:"item,omitempty"`
	Dir     string    `json:"dir,omitempty"`
	Attempt int       `json:"attempt,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	// ended and progress: the item's attempts limit, and its run
	MaxAttempts int    `json:"max_attempts,omitempty"`
	Run         string `json:"run,omitempty"`
	// progress
	Progress *ProgressInfo `json:"progress,omitempty"`
	// ended: the item's runs in the current generation, oldest first. Other hooks leave
	// it nil; ended always sends a list, so an item with no runs gets "runs": [].
	Runs []RunInfo `json:"runs"`
}

// RunInfo is one run of an item, as the ended hook sees it. Cost is the run's cost in
// USD; nil (JSON null) means cue does not know it. Outcome is the text that the run gave
// with cue report summary, "" when it gave none.
type RunInfo struct {
	ID      string   `json:"id"`
	Status  string   `json:"status"`
	Cost    *float64 `json:"cost"`
	Outcome string   `json:"outcome"`
}

// ProgressInfo is what a progress hook reports: the newest body text, the steps that
// cue did not send yet, and the item's newest status change.
type ProgressInfo struct {
	Text  string         `json:"text"`
	At    string         `json:"at"`
	Steps []ProgressStep `json:"steps"`
	// Question is set for waiting, Reason for a failed attempt or stuck, and NextAt for
	// ready after a failed attempt.
	Question string `json:"question"`
	Reason   string `json:"reason"`
	NextAt   string `json:"next_at"`
}

// ProgressStep is one step report of a run.
type ProgressStep struct {
	Seq  int64  `json:"seq"`
	Text string `json:"text"`
	At   string `json:"at"`
}

// OpenItem is an item as a protocol 2 gate sees it.
type OpenItem struct {
	ID       string          `json:"id"`
	UID      string          `json:"uid"`
	Gen      int             `json:"gen"`
	Key      string          `json:"key"`
	Status   string          `json:"status,omitempty"`
	Types    string          `json:"types"`
	Data     json.RawMessage `json:"data"`
	Prepared json.RawMessage `json:"prepared"`
	// PRLink is the PR that an earlier progress reply gave; ended and progress only.
	PRLink *string `json:"pr_link,omitempty"`
	// Revision is set for a generation that a request started; prepare, ended, and
	// progress only.
	Revision *RevisionInfo `json:"revision,omitempty"`
}

// RevisionInfo says which request started a generation: the revision number, the job's
// limit, and the request. It holds IDs and a validated login, and no text.
type RevisionInfo struct {
	N       int    `json:"n"`
	Max     int    `json:"max"`
	Request string `json:"request"`
	From    string `json:"from"`
	By      string `json:"by"`
}

// ItemOf turns a stored item into what a gate sees.
func ItemOf(it store.Item) OpenItem {
	p := it.Prepared
	if len(p) == 0 {
		p = json.RawMessage("null")
	}
	return OpenItem{ID: it.SourceID, UID: it.ID, Gen: it.Gen, Key: it.Key, Status: it.Status, Types: it.Types, Data: it.Data, Prepared: p}
}

// ItemWithPR is ItemOf with the item's PR link, for the ended and progress hooks.
func ItemWithPR(it store.Item) OpenItem {
	o := ItemOf(it)
	link := it.PRLink
	o.PRLink = &link
	return o
}

// Reply is a protocol 2 gate's answer.
type Reply struct {
	Version int              `json:"version"`
	Types   string           `json:"types"`
	Items   []store.GateItem `json:"items"`
	Gone    []string         `json:"gone"`
	// Cursor is nil when the reply has no cursor: the stored one stays.
	Cursor   json.RawMessage `json:"cursor"`
	Summary  string          `json:"summary"`
	Cost     float64         `json:"cost"`
	Prepared json.RawMessage `json:"prepared"`
	// Link is the PR's URL; progress only.
	Link string `json:"link"`
	// Refused is the reason that a prepare hook refuses the request of the item's
	// generation; prepare only. It is one of store.PrepareRefusals.
	Refused string `json:"refused,omitempty"`
	// Noticed lists the request IDs of the notices that a check reported; check only.
	Noticed []string `json:"noticed,omitempty"`
	// Waiting is work that the gate saw and did not list; check only. WaitingSet is true when
	// the reply had the field, even as []: absent keeps the stored list, [] clears it.
	Waiting    []store.WaitingEntry `json:"waiting"`
	WaitingSet bool                 `json:"-"`
}

// ErrTypesChanged means the gate's reply was written with types that cue did not read:
// the gate files changed while cue held the old types.
var ErrTypesChanged = errors.New("the gate's types changed")

// ---------------------------------------------------------------- node

type nodeInfo struct {
	path    string
	mtime   time.Time
	version string
}

var nodeCache sync.Map // path -> nodeInfo

// FindNode finds node in the PATH of env and checks its version.
func FindNode(env []string) (path, version string, err error) {
	pathVar := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathVar = v
		}
	}
	for _, dir := range filepath.SplitList(pathVar) {
		p := filepath.Join(dir, "node")
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			continue
		}
		path = p
		if c, ok := nodeCache.Load(p); ok && c.(nodeInfo).mtime.Equal(st.ModTime()) {
			version = c.(nodeInfo).version
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			out, err := exec.CommandContext(ctx, p, "--version").Output()
			cancel()
			if err != nil {
				return p, "", fmt.Errorf("gate: node at %s does not run: %v", p, err)
			}
			version = strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
			nodeCache.Store(p, nodeInfo{p, st.ModTime(), version})
		}
		break
	}
	if path == "" {
		return "", "", fmt.Errorf("gate: node is not in PATH=%s; set path in config.yaml", pathVar)
	}
	if !versionAtLeast(version, MinNode) {
		return path, version, fmt.Errorf("gate: node %s at %s; need %d.%d or later", version, path, MinNode[0], MinNode[1])
	}
	return path, version, nil
}

func versionAtLeast(v string, min [3]int) bool {
	parts := strings.SplitN(v, ".", 3)
	for i := 0; i < 3; i++ {
		n := 0
		if i < len(parts) {
			n, _ = strconv.Atoi(strings.TrimFunc(parts[i], func(r rune) bool { return r < '0' || r > '9' }))
		}
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}

// ---------------------------------------------------------------- files and argv

// GateFile returns the absolute path of a kit gate.
func GateFile(j *job.Job) string {
	f := j.Gate.File
	if strings.HasPrefix(f, "~/") {
		home, _ := os.UserHomeDir()
		f = filepath.Join(home, f[2:])
	}
	if !filepath.IsAbs(f) {
		f = filepath.Join(j.Cwd, f)
	}
	return filepath.Clean(f)
}

// argv returns the command of a protocol 2 gate, and the key of its describe cache.
func argv(j *job.Job, env []string) ([]string, string, error) {
	if j.Gate.File != "" {
		node, version, err := FindNode(env)
		if err != nil {
			return nil, "", err
		}
		file := GateFile(j)
		dir := filepath.Dir(file)
		runner := filepath.Join(dir, ".cue", "run.ts")
		if _, err := os.Stat(runner); err != nil {
			return nil, "", fmt.Errorf("gate: %s has no kit; run cue gate init %s", dir, file)
		}
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00", node, version)
		for _, f := range tsFiles(dir) {
			b, _ := os.ReadFile(f)
			fmt.Fprintf(h, "%s\x00%d\x00", f, len(b))
			h.Write(b)
		}
		// A job file that cue job render wrote lists its job source and their imports.
		// Their hashes join the key, so that a changed source gives fresh types.
		if j.File != "" {
			fmt.Fprintf(h, "source\x00%s\x00", job.SourceKey(j.File))
		}
		return []string{node, "--disable-warning=ExperimentalWarning", runner, file}, hex.EncodeToString(h.Sum(nil)), nil
	}
	a := make([]string, len(j.Gate.Command))
	for i, c := range j.Gate.Command {
		r, err := job.Render(c, j.Vars, nil)
		if err != nil {
			return nil, "", err
		}
		a[i] = r
	}
	if strings.HasPrefix(a[0], "~/") {
		home, _ := os.UserHomeDir()
		a[0] = home + a[0][1:]
	}
	key := strings.Join(a, "\x00")
	if st, err := os.Stat(a[0]); err == nil {
		key += fmt.Sprintf("\x00%d\x00%d", st.Size(), st.ModTime().UnixNano())
	}
	return a, key, nil
}

// tsFiles lists the .ts files in a gate's folder and its .cue folder, sorted.
func tsFiles(dir string) []string {
	var out []string
	for _, d := range []string{dir, filepath.Join(dir, ".cue")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".ts") {
				out = append(out, filepath.Join(d, e.Name()))
			}
		}
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- describe

type describeEntry struct {
	key   string
	types *Types
}

var describeCache sync.Map // job name -> describeEntry

// Describe returns a protocol 2 gate's types. It runs --describe when the gate's files
// (or the node it runs on) changed since the last time.
func Describe(ctx context.Context, j *job.Job, env []string) (*Types, error) {
	a, key, err := argv(j, env)
	if err != nil {
		return nil, err
	}
	if e, ok := describeCache.Load(j.Name); ok && e.(describeEntry).key == key {
		return e.(describeEntry).types, nil
	}
	ctx, cancel := context.WithTimeout(ctx, DescribeLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, a[0], append(a[1:], "--describe")...)
	cmd.Dir = j.Cwd
	cmd.Env = append(harness.CleanEnv(env), "CUE_JOB="+j.Name)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &limited{w: &out, n: MaxReply}, &limited{w: &errb, n: 64 << 10}
	if err := runGroup(cmd); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("gate --describe timed out after %s", DescribeLimit)
		}
		return nil, fmt.Errorf("gate --describe failed: %v%s%s", err, tailNote(tail(errb.String(), 10)), kitHint(errb.String()))
	}
	t, err := ParseTypes(out.Bytes())
	if err != nil {
		return nil, err
	}
	describeCache.Store(j.Name, describeEntry{key, t})
	return t, nil
}

// kitHint returns "; run cue gate init" when a gate's stderr says that node cannot find a
// module in a .cue/ folder, or that a kit file in it lacks an export: the gate imports a kit
// file or a name that an older .cue/ folder lacks.
func kitHint(stderr string) string {
	if !strings.Contains(stderr, "/.cue/") {
		return ""
	}
	if strings.Contains(stderr, "Cannot find module") || strings.Contains(stderr, "does not provide an export named") {
		return "; run cue gate init"
	}
	return ""
}

// CheckVars checks a job's vars against the gate's vars type.
func CheckVars(j *job.Job, t *Types) error {
	b, err := json.Marshal(j.GateVars())
	if err != nil {
		return err
	}
	return t.Vars.Validate(b, "vars")
}

// ForgetTypes drops a job's cached types, so the next Describe runs the gate again.
func ForgetTypes(name string) { describeCache.Delete(name) }

func tailNote(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return ": " + s
}

// hooksReady lists the hooks that this cue runs.
var hooksReady = []string{"check", "prepare", "ended", "progress"}

// knownHooks lists every hook of protocol 2, also those that this cue does not run.
var knownHooks = []string{"check", "prepare", "ended", "progress"}

// ParseTypes reads and checks --describe output.
func ParseTypes(b []byte) (*Types, error) {
	var t Types
	if err := json.Unmarshal(bytes.TrimSpace(b), &t); err != nil {
		return nil, fmt.Errorf("gate --describe printed no JSON: %v", err)
	}
	if t.Version != 2 {
		return nil, fmt.Errorf("gate --describe says protocol %d; cue needs 2", t.Version)
	}
	if t.Kit != 0 && t.Kit < kit.MinVersion {
		return nil, fmt.Errorf("gate: kit %d is too old; run cue gate init", t.Kit)
	}
	if t.Hash == "" {
		return nil, errors.New("gate --describe gave no hash")
	}
	if !slices.Contains(t.Hooks, "check") {
		return nil, errors.New("gate --describe lists no check hook")
	}
	for _, h := range t.Hooks {
		switch {
		case !slices.Contains(knownHooks, h):
			return nil, fmt.Errorf("gate --describe lists an unknown hook %q", h)
		case !slices.Contains(hooksReady, h):
			return nil, fmt.Errorf("gate: this version of cue does not run the %s hook", h)
		}
	}
	for _, part := range []struct {
		name string
		dst  **Schema
		need bool
	}{{"vars", &t.Vars, true}, {"cursor", &t.Cursor, true}, {"data", &t.Data, true}, {"prepared", &t.Prepared, t.Has("prepare")}} {
		raw, ok := t.Raw[part.name]
		if !ok {
			if part.need {
				return nil, fmt.Errorf("gate --describe gave no %s type", part.name)
			}
			continue
		}
		s, err := ParseSchema(raw)
		if err != nil {
			return nil, fmt.Errorf("gate types: %s: %v", part.name, err)
		}
		*part.dst = s
	}
	for _, part := range []struct {
		name string
		s    *Schema
	}{{"vars", t.Vars}, {"cursor", t.Cursor}, {"data", t.Data}} {
		if part.s.HasFile() {
			return nil, fmt.Errorf("gate types: a file field belongs in prepared, not in %s", part.name)
		}
	}
	if err := t.Card.Check(); err != nil {
		return nil, err
	}
	return &t, nil
}

// CardDecl is what a gate declares for the job card: the kinds of item that check reports,
// and the reasons that ended refuses a result.
type CardDecl struct {
	Kinds   []CardKind   `json:"kinds"`
	Refuses []CardRefuse `json:"refuses"`
}

// CardKind is one kind of item. Match is a regular expression that the item's source ID matches.
type CardKind struct {
	Name   string `json:"name"`
	Match  string `json:"match"`
	Starts string `json:"starts"`
}

// CardRefuse is one reason that ended refuses a result. Prefix starts the error message.
type CardRefuse struct {
	ID     string `json:"id"`
	Prefix string `json:"prefix"`
	Text   string `json:"text"`
}

// Check reports the first problem of a declaration, naming the field. A nil declaration is
// fine: the gate declares no card.
func (c *CardDecl) Check() error {
	if c == nil {
		return nil
	}
	names := map[string]bool{}
	for i, k := range c.Kinds {
		at := fmt.Sprintf("gate card: kinds[%d]", i)
		switch {
		case strings.TrimSpace(k.Name) == "":
			return fmt.Errorf("%s.name is empty", at)
		case names[k.Name]:
			return fmt.Errorf("%s.name %q appears twice", at, k.Name)
		case strings.TrimSpace(k.Match) == "":
			return fmt.Errorf("%s.match is empty", at)
		case strings.TrimSpace(k.Starts) == "":
			return fmt.Errorf("%s.starts is empty", at)
		}
		if _, err := regexp.Compile(k.Match); err != nil {
			return fmt.Errorf("%s.match does not compile: %v", at, err)
		}
		names[k.Name] = true
	}
	ids := map[string]bool{}
	for i, r := range c.Refuses {
		at := fmt.Sprintf("gate card: refuses[%d]", i)
		switch {
		case strings.TrimSpace(r.ID) == "":
			return fmt.Errorf("%s.id is empty", at)
		case ids[r.ID]:
			return fmt.Errorf("%s.id %q appears twice", at, r.ID)
		case r.Prefix == "":
			return fmt.Errorf("%s.prefix is empty", at)
		case strings.TrimSpace(r.Text) == "":
			return fmt.Errorf("%s.text is empty", at)
		}
		ids[r.ID] = true
	}
	return nil
}

// ---------------------------------------------------------------- running a hook

// Hook runs one hook request on a protocol 2 gate. secrets are the gate.env values: they
// go in the environment, and Hook removes them from the stderr tail and errors.
func Hook(ctx context.Context, j *job.Job, req Request, env []string, secrets map[string]string, timeout time.Duration) (Reply, string, error) {
	a, _, err := argv(j, env)
	if err != nil {
		return Reply{}, "", err
	}
	req.Version = 2
	req.Job = j.Name
	req.Vars = j.GateVars()
	req.Env = append([]string{}, j.Gate.Env...)
	body, err := json.Marshal(req)
	if err != nil {
		return Reply{}, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, a[0], a[1:]...)
	cmd.Dir = j.Cwd
	cmd.Env = append(harness.WithEntrypoint(harness.CleanEnv(env), env), "CUE_JOB="+j.Name)
	for _, n := range j.Gate.Env {
		cmd.Env = append(cmd.Env, n+"="+secrets[n])
	}
	cmd.Stdin = bytes.NewReader(body)
	var out, errb bytes.Buffer
	lim := &limited{w: &out, n: MaxReply}
	errLim := &limited{w: &errb, n: MaxStderr}
	cmd.Stdout, cmd.Stderr = lim, errLim
	runErr := runGroup(cmd)
	stderr := hookTail(errb.String(), errLim.over, secrets)
	switch {
	case ctx.Err() != nil:
		return Reply{}, stderr, fmt.Errorf("gate %s timed out after %s", req.Hook, timeout)
	case lim.over:
		return Reply{}, stderr, fmt.Errorf("gate %s: the reply is larger than %d MiB", req.Hook, MaxReply>>20)
	case runErr != nil:
		return Reply{}, stderr, errors.New(redact(fmt.Sprintf("gate %s exited: %v", req.Hook, runErr), secrets))
	}
	if n := secretIn(out.Bytes(), secrets); n != "" {
		return Reply{}, stderr, fmt.Errorf("gate %s: the reply holds the value of secret %s", req.Hook, n)
	}
	var r Reply
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(out.Bytes())))
	if err := dec.Decode(&r); err != nil {
		return Reply{}, stderr, fmt.Errorf("gate %s: the reply is not JSON: %v", req.Hook, err)
	}
	if dec.InputOffset() < int64(len(bytes.TrimSpace(out.Bytes()))) {
		return Reply{}, stderr, fmt.Errorf("gate %s: the reply has text after the JSON object", req.Hook)
	}
	if r.Version != 2 {
		return r, stderr, fmt.Errorf("gate %s: the reply needs \"version\": 2", req.Hook)
	}
	return r, stderr, nil
}

// CheckReply validates a check reply against the gate's types and the limits, and cleans
// the strings that cue stores and shows.
func CheckReply(r *Reply, t *Types) error {
	if r.Types != t.Hash {
		return ErrTypesChanged
	}
	if len(r.Items) > MaxItems {
		return fmt.Errorf("check: %d items; the limit is %d", len(r.Items), MaxItems)
	}
	seen, ids := map[string]bool{}, map[string]bool{}
	for i := range r.Items {
		it := &r.Items[i]
		// An item can appear once for each request that it carries, and once with none.
		key := it.ID
		if it.Request != nil {
			key += "\x00" + it.Request.ID
		}
		if strings.TrimSpace(it.ID) == "" {
			return fmt.Errorf("check: items[%d].id: required", i)
		}
		if err := CheckID(it.ID); err != nil {
			return fmt.Errorf("check: items[%d].id: %v", i, err)
		}
		if err := CheckID(it.Key); err != nil {
			return fmt.Errorf("check: items[%d].key: %v", i, err)
		}
		switch {
		case seen[key]:
			return fmt.Errorf("check: items[%d].id: %s appears twice", i, it.ID)
		case strings.TrimSpace(it.Title) == "":
			return fmt.Errorf("check: items[%d].title: required", i)
		case len(it.Data) > MaxItemBytes:
			return fmt.Errorf("check: items[%d].data: larger than 16 KiB", i)
		}
		seen[key], ids[it.ID] = true, true
		if err := it.CheckCount(); err != nil {
			return fmt.Errorf("check: items[%d].%v", i, err)
		}
		if err := t.Data.Validate(it.Data, fmt.Sprintf("check: items[%d].data", i)); err != nil {
			return err
		}
		if it.Request != nil {
			if err := CheckRequest(it.Request, t); err != nil {
				return fmt.Errorf("check: items[%d].request: %v", i, err)
			}
		}
		it.Title = cutRunes(store.Line(it.Title), MaxTitle)
	}
	for i, g := range r.Gone {
		if g == "" {
			return fmt.Errorf("check: gone[%d]: required", i)
		}
		if err := CheckID(g); err != nil {
			return fmt.Errorf("check: gone[%d]: %v", i, err)
		}
		if ids[g] {
			return fmt.Errorf("check: gone[%d]: %s is in items and in gone", i, g)
		}
	}
	if r.Cursor != nil && string(r.Cursor) != "null" {
		if len(r.Cursor) > MaxCursor {
			return errors.New("check: cursor: larger than 64 KiB")
		}
		if err := t.Cursor.Validate(r.Cursor, "check: cursor"); err != nil {
			return err
		}
	}
	if err := CheckNoticed(r.Noticed); err != nil {
		return err
	}
	if len(r.Waiting) > MaxWaiting {
		return fmt.Errorf("check: %d waiting entries; the limit is %d", len(r.Waiting), MaxWaiting)
	}
	seenWaiting := map[string]bool{}
	for i := range r.Waiting {
		w := &r.Waiting[i]
		if strings.TrimSpace(w.ID) == "" {
			return fmt.Errorf("check: waiting[%d].id: required", i)
		}
		if err := CheckID(w.ID); err != nil {
			return fmt.Errorf("check: waiting[%d].id: %v", i, err)
		}
		switch {
		case seenWaiting[w.ID]:
			return fmt.Errorf("check: waiting[%d].id: %s appears twice", i, w.ID)
		case strings.TrimSpace(w.Reason) == "":
			return fmt.Errorf("check: waiting[%d].reason: required", i)
		case len(w.On) > MaxIDLen:
			return fmt.Errorf("check: waiting[%d].on: longer than %d characters", i, MaxIDLen)
		}
		seenWaiting[w.ID] = true
		w.Reason = cutRunes(store.Clean(w.Reason), MaxReason)
		w.On = store.Clean(w.On)
	}
	r.Summary = cutRunes(store.Line(r.Summary), MaxTitle)
	return nil
}

// cutRunes cuts s to at most n bytes and never splits a rune.
func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// MaxLink is the longest PR link, in bytes, that a progress reply can give.
const MaxLink = 300

// CheckProgressReply validates the reply of a progress hook. The reply can name only its
// own item gone, by the source ID that the request gave, and gives no items or cursor. Its
// link is empty or an https URL of at most MaxLink bytes with no control characters.
func CheckProgressReply(r *Reply, sourceID string) error {
	switch {
	case r.Items != nil:
		return errors.New("progress: the reply cannot give items")
	case r.Cursor != nil:
		return errors.New("progress: the reply cannot give a cursor")
	case r.WaitingSet:
		return errors.New("progress: the reply cannot give waiting")
	case len(r.Gone) > 1 || len(r.Gone) == 1 && r.Gone[0] != sourceID:
		return fmt.Errorf("progress: gone can name only the item %s", sourceID)
	}
	l := r.Link
	switch {
	case l == "":
	case !strings.HasPrefix(l, "https://"):
		return errors.New("progress: link: expected an https:// URL")
	case len(l) > MaxLink:
		return fmt.Errorf("progress: link: longer than %d bytes", MaxLink)
	case store.Clean(l) != l || strings.ContainsAny(l, " \t\r\n"):
		return errors.New("progress: link: holds a space or a control character")
	}
	return nil
}

// UnmarshalJSON keeps an absent cursor apart from a null one.
func (r *Reply) UnmarshalJSON(b []byte) error {
	type plain Reply
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	json.Unmarshal(b, &fields)
	if c, ok := fields["cursor"]; ok {
		p.Cursor = c
	} else {
		p.Cursor = nil
	}
	_, p.WaitingSet = fields["waiting"]
	*r = Reply(p)
	return nil
}

// The limits of a hook's stderr: cue reads MaxStderr bytes, and keeps the last
// TailLines lines and at most TailBytes bytes of them.
const (
	MaxStderr = 64 << 10
	TailLines = 200
	TailBytes = 16 << 10
)

// hookTail returns the part of a hook's stderr that cue stores. It redacts the secrets
// in the whole text before it cuts the text, so that a cut cannot split a secret. When
// the reader stopped at MaxStderr (over), the last line can hold the start of a secret,
// so hookTail drops it.
func hookTail(s string, over bool, secrets map[string]string) string {
	s = redact(s, secrets)
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if over && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > TailLines {
		lines = lines[len(lines)-TailLines:]
	}
	const mark = "[… cut]"
	size := len(lines) - 1
	for _, l := range lines {
		size += len(l)
	}
	if size > TailBytes {
		// Drop whole lines from the start until the text and the mark line fit.
		budget := TailBytes - len(mark) - 1
		last := lines[len(lines)-1]
		for len(lines) > 0 && size > budget {
			size -= len(lines[0]) + 1
			lines = lines[1:]
		}
		if len(lines) == 0 {
			// One line is longer than the limit: keep its end, which holds the reason.
			i := len(last) - budget
			for i < len(last) && !utf8.RuneStart(last[i]) {
				i++
			}
			lines = []string{last[i:]}
		}
		lines = append([]string{mark}, lines...)
	}
	return store.Clean(strings.Join(lines, "\n"))
}

// ---------------------------------------------------------------- secrets

// redact replaces the value of each secret of 4 or more characters with [secret]. It
// replaces the longer values first, so that a secret that starts with another secret
// does not leave its end.
func redact(s string, secrets map[string]string) string {
	vals := make([]string, 0, len(secrets))
	for _, v := range secrets {
		if len(v) >= 4 {
			vals = append(vals, v)
		}
	}
	sort.Slice(vals, func(a, b int) bool { return len(vals[a]) > len(vals[b]) })
	for _, v := range vals {
		s = strings.ReplaceAll(s, v, "[secret]")
	}
	return s
}

func secretIn(b []byte, secrets map[string]string) string {
	names := make([]string, 0, len(secrets))
	for n := range secrets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if v := secrets[n]; len(v) >= 4 && bytes.Contains(b, []byte(v)) {
			return n
		}
	}
	return ""
}

// limited writes up to n bytes and records whether more came.
type limited struct {
	w    io.Writer
	n    int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if len(p) > l.n {
		l.over = true
		l.w.Write(p[:l.n])
		l.n = 0
		return len(p), nil
	}
	l.n -= len(p)
	return l.w.Write(p)
}
