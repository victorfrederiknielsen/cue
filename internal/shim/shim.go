// Package shim supervises one run, from start to exit record.
package shim

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// SecretSource returns the secret values for a run: every secret its job names, or only
// the secret name when name is set.
type SecretSource func(runID, name string) (map[string]string, error)

type shim struct {
	dir  string
	spec protocol.Spec
	log  *log.Logger

	mu      sync.Mutex
	journal *os.File
	seq     int64
	gctx    *guard.Context
	grants  map[string]grantState
	items   map[string]string // ref, ID, or source ID to item ID
	tracked map[int]protocol.Proc
	probe   bool
	// startedAt is when the harness started; firstGuard is set at the first guarded call,
	// whose delay the shim logs (the probe timeout must stay well above it).
	startedAt  time.Time
	firstGuard bool
	// progressN counts the progress entries in the journal.
	progressN int
	reason    string // why the shim stopped the harness: canceled, timeout, probe
	// ended is set when the harness has exited. A stop after that changes nothing.
	ended   bool
	harness *exec.Cmd
	pgid    int
	// secrets holds every value of a secret that the run got, for the secret scan. The
	// current value is under the secret's name; earlier ones under "<name> (earlier N)".
	secrets map[string]string
	earlier int
	source  SecretSource
	// selfExe is the executable file of the shim, the cue binary, at the start of the run.
	selfExe os.FileInfo
	// caller checks the process on the other end of a socket; tests replace it.
	caller func(pid int, ok func(args []string) bool) error
}

type grantState struct {
	g     guard.Grant
	words []string
	at    time.Time
	used  bool
}

// Run supervises the run in dir and returns the shim's exit code.
func Run(dir string, secrets SecretSource) int {
	lf, _ := os.OpenFile(protocol.ShimLog(dir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	s := &shim{dir: dir, log: log.New(lf, "", log.LstdFlags), grants: map[string]grantState{},
		items: map[string]string{}, tracked: map[int]protocol.Proc{}}
	if err := protocol.ReadJSON(protocol.SpecFile(dir), &s.spec); err != nil {
		s.log.Printf("read spec: %v", err)
		return 2
	}
	// The shim handles a stop signal until it has written the exit record, so a cancel
	// during the start or the cleanup does not kill it before the record.
	stopSigs := s.handleSignals()
	defer stopSigs()
	s.selfExe, _ = proc.ExeFile(os.Getpid())
	if err := s.openJournal(); err != nil {
		s.log.Printf("journal: %v", err)
		return 2
	}
	defer s.journal.Close()
	s.source = secrets
	if secrets != nil && len(s.spec.Policy.Env) > 0 {
		m, err := secrets(s.spec.RunID, "")
		if err != nil {
			s.exit(-1, "", "secrets: "+err.Error(), false)
			return 1
		}
		s.secrets = m
	}
	for _, it := range s.spec.Items {
		s.items[it.ID] = it.ID
		s.items[it.Ref] = it.ID
		s.items[protocol.ItemRef(it.Ref)] = it.ID
		s.items[it.Source] = it.ID
	}
	s.gctx = &guard.Context{
		Policy: s.spec.Policy, Cwd: s.spec.Dir, RunDir: dir, CueBin: s.spec.CueBin,
		CueHome: s.spec.CueHome, CueConfig: s.spec.CueConfig, ItemDirs: s.spec.ItemDirs, GateFiles: s.spec.GateFiles,
		Secrets: s.secrets, Items: len(s.spec.Items), EgressByItem: map[string]int{},
		NewGrantID: newGrantID,
	}

	rl, err := listen(protocol.ReportSock(dir))
	if err != nil {
		s.exit(-1, "", "report socket: "+err.Error(), false)
		return 1
	}
	defer os.Remove(protocol.ReportSock(dir))
	go s.serve(rl, s.handleReport)
	if s.spec.Guard {
		gl, err := listen(protocol.GuardSock(dir))
		if err != nil {
			s.exit(-1, "", "guard socket: "+err.Error(), false)
			return 1
		}
		defer os.Remove(protocol.GuardSock(dir))
		go s.serve(gl, s.handleGuard)
	}

	status, sig, stderrTail, startErr := s.runHarness()
	if startErr != nil {
		var se *startError
		if errors.As(startErr, &se) {
			s.mu.Lock()
			if s.reason == "" {
				s.reason = se.reason
			}
			s.mu.Unlock()
		}
		s.exit(-1, "", "start: "+startErr.Error(), false)
		return 1
	}
	leaked := s.reap()
	s.exit(status, sig, stderrTail, leaked)
	return 0
}

func listen(path string) (net.Listener, error) {
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	return l, nil
}

func (s *shim) openJournal() error {
	prev, _ := protocol.ReadJournal(s.dir, 0)
	for _, e := range prev {
		if e.Seq > s.seq {
			s.seq = e.Seq
		}
		if e.Type == protocol.EReport && e.Verb == "progress" {
			s.progressN++
		}
	}
	f, err := os.OpenFile(protocol.JournalFile(s.dir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	s.journal = f
	return nil
}

// write appends an entry and syncs it to disk before it returns.
func (s *shim) write(e protocol.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeLocked(e)
}

func (s *shim) writeLocked(e protocol.Entry) error {
	s.seq++
	e.Seq = s.seq
	e.At = time.Now().Unix()
	b, _ := json.Marshal(e)
	if _, err := s.journal.Write(append(b, '\n')); err != nil {
		return err
	}
	return s.journal.Sync()
}

func (s *shim) serve(l net.Listener, h func(protocol.Request, int) protocol.Response) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			c.SetDeadline(time.Now().Add(10 * time.Second))
			pid, _ := proc.PeerPID(c)
			line, err := bufio.NewReader(c).ReadBytes('\n')
			if err != nil && len(line) == 0 {
				return
			}
			var req protocol.Request
			resp := protocol.Response{}
			if err := json.Unmarshal(line, &req); err != nil {
				resp.Error = "bad request"
			} else {
				resp = h(req, pid)
			}
			b, _ := json.Marshal(resp)
			c.Write(append(b, '\n'))
		}(c)
	}
}

func (s *shim) handleReport(req protocol.Request, pid int) protocol.Response {
	switch req.Op {
	case "grant":
		return s.handleGrant(req, pid)
	case "report":
	default:
		return protocol.Response{Error: "unknown op " + req.Op}
	}
	switch req.Verb {
	case "probe":
		return protocol.Response{OK: true}
	case "summary":
		text, err := checkOutcome(req.Text)
		if err != nil {
			return protocol.Response{Error: err.Error()}
		}
		if err := s.write(protocol.Entry{Type: protocol.EReport, Verb: "summary", Text: text}); err != nil {
			return protocol.Response{Error: err.Error()}
		}
		return protocol.Response{OK: true, Gone: s.goneItems()}
	case "started", "done", "failed", "needs-input", "progress":
	default:
		return protocol.Response{Error: "unknown report " + req.Verb}
	}
	id, ok := s.items[protocol.ItemRef(req.Item)]
	if !ok {
		return protocol.Response{Error: "item " + req.Item + " is not in this run"}
	}
	if req.Verb == "progress" {
		return s.progress(id, req)
	}
	if req.Verb == "needs-input" && strings.TrimSpace(req.Text) == "" {
		return protocol.Response{Error: "needs-input needs a question"}
	}
	if err := s.write(protocol.Entry{Type: protocol.EReport, Verb: req.Verb, Item: id, Text: clip(req.Text, 4000)}); err != nil {
		return protocol.Response{Error: err.Error()}
	}
	if req.Verb == "started" {
		s.mu.Lock()
		s.gctx.CurrentItem = id
		s.mu.Unlock()
	}
	return protocol.Response{OK: true, Gone: s.goneItems()}
}

// progress writes one progress report as a single line of at most
// protocol.MaxProgressText characters. The protocol.MaxProgress-th entry has an empty
// text, which the daemon logs as dropped; after it, the shim answers ok and writes nothing.
func (s *shim) progress(id string, req protocol.Request) protocol.Response {
	text := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return ' '
		}
		return r
	}, store.Clean(req.Text))
	text = head(strings.TrimSpace(text), protocol.MaxProgressText)
	if text == "" {
		return protocol.Response{Error: "progress needs a text"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.progressN >= protocol.MaxProgress {
		return protocol.Response{OK: true, Gone: s.goneItems()}
	}
	s.progressN++
	if s.progressN == protocol.MaxProgress {
		text = ""
	}
	if err := s.writeLocked(protocol.Entry{Type: protocol.EReport, Verb: "progress", Item: id, Text: text, Step: req.Step}); err != nil {
		return protocol.Response{Error: err.Error()}
	}
	return protocol.Response{OK: true, Gone: s.goneItems()}
}

// head keeps the first n characters of s, and adds "…" when it cuts. It never splits a rune.
func head(s string, n int) string {
	i := 0
	for at := range s {
		if i == n {
			return s[:at] + "…"
		}
		i++
	}
	return s
}

func (s *shim) goneItems() []string {
	var in protocol.Input
	if protocol.ReadJSON(protocol.InputFile(s.dir), &in) != nil {
		return nil
	}
	var out []string
	for _, it := range in.Items {
		if it.Gone {
			out = append(out, it.Ref)
		}
	}
	return out
}

func (s *shim) handleGuard(req protocol.Request, pid int) protocol.Response {
	if req.Op != "guard" || req.Call == nil {
		return protocol.Response{Error: "bad guard request"}
	}
	if err := s.checkCaller(pid, isHookArgs); err != nil {
		s.log.Printf("guard request refused: %v", err)
		return protocol.Response{Error: "only the guard hook may ask the guard"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.firstGuard && !s.startedAt.IsZero() {
		s.firstGuard = true
		s.log.Printf("first guarded call %s after the harness started", time.Since(s.startedAt).Round(time.Millisecond))
	}
	d := guard.Decide(*req.Call, s.gctx)
	in, _ := json.Marshal(req.Call.Input)
	dec := "deny"
	if d.Allow {
		dec = "allow"
	}
	e := protocol.Entry{Type: protocol.EGuard, Tool: req.Call.Tool, Input: clip(redact(string(in), s.secrets), 4000), Agent: req.Call.AgentType,
		Decision: dec, Rule: d.Rule, Reason: d.Reason, Item: s.gctx.CurrentItem}
	if d.Egress {
		e.Verb = "egress"
	}
	if err := s.writeLocked(e); err != nil {
		return protocol.Response{OK: true, Decision: &guard.Decision{Allow: false, Rule: "journal", Reason: "the journal cannot be written"}}
	}
	if d.Probe && !s.probe {
		s.probe = true
		s.writeLocked(protocol.Entry{Type: protocol.EProbe})
	}
	if d.Grant != nil {
		segs, _ := guard.SplitCommand(d.Grant.Command)
		var words []string
		if len(segs) == 1 {
			words = segs[0].Words
		}
		s.grants[d.Grant.ID] = grantState{g: *d.Grant, words: words, at: time.Now()}
	}
	return protocol.Response{OK: true, Decision: &d}
}

// handleGrant gives the secret of a grant to the cue exec process that the guard's rewrite
// started. The first request spends the grant, also when a check refuses it.
func (s *shim) handleGrant(req protocol.Request, pid int) protocol.Response {
	s.mu.Lock()
	g, ok := s.grants[req.Grant]
	switch {
	case !ok:
		s.mu.Unlock()
		return protocol.Response{Error: "unknown grant"}
	case g.used:
		s.mu.Unlock()
		return protocol.Response{Error: "grant already used"}
	case time.Since(g.at) > 30*time.Second:
		s.mu.Unlock()
		return protocol.Response{Error: "grant expired"}
	}
	g.used = true
	s.grants[req.Grant] = g
	name := g.g.Secret
	s.mu.Unlock()

	var argv []string
	if json.Unmarshal([]byte(req.Command), &argv) != nil || !slices.Equal(argv, g.words) {
		s.log.Printf("grant %s refused: the command does not match", req.Grant)
		return protocol.Response{Error: "the command does not match the grant"}
	}
	if err := s.checkCaller(pid, func(args []string) bool { return isExecArgs(args, req.Grant, g.words) }); err != nil {
		s.log.Printf("grant %s refused: %v", req.Grant, err)
		return protocol.Response{Error: "only the cue exec of the grant may use it"}
	}

	// The value comes fresh from the daemon at each grant, so a refreshed token reaches
	// the call. A command source can take seconds; the lock is not held meanwhile.
	v, err := s.freshSecret(name)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		return protocol.Response{Error: "secret " + name + " is not available: " + err.Error()}
	}
	if s.secrets == nil {
		s.secrets = map[string]string{}
		if s.gctx != nil {
			s.gctx.Secrets = s.secrets
		}
	}
	if old, ok := s.secrets[name]; ok && old != v {
		s.earlier++
		s.secrets[fmt.Sprintf("%s (earlier %d)", name, s.earlier)] = old
	}
	s.secrets[name] = v
	s.writeLocked(protocol.Entry{Type: protocol.EGrant, Text: name, Rule: req.Grant})
	return protocol.Response{OK: true, Secret: v, Name: name}
}

// newGrantID returns a grant ID with 128 random bits.
func newGrantID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "g" + hex.EncodeToString(b)
}

// redact replaces each secret value in text, as the secret scan finds it, with the
// secret's name.
func redact(text string, secrets map[string]string) string {
	names := make([]string, 0, len(secrets))
	for n, v := range secrets {
		if len(v) >= 6 {
			names = append(names, n)
		}
	}
	// A longer value goes first, so a value that holds another one is replaced whole.
	sort.Slice(names, func(i, j int) bool { return len(secrets[names[i]]) > len(secrets[names[j]]) })
	for _, n := range names {
		text = strings.ReplaceAll(text, secrets[n], "[secret "+n+"]")
	}
	return text
}

// checkCaller checks that the process pid runs the cue binary with arguments that ok
// accepts.
func (s *shim) checkCaller(pid int, ok func(args []string) bool) error {
	if s.caller != nil {
		return s.caller(pid, ok)
	}
	if pid <= 0 {
		return errors.New("the caller is not known")
	}
	exe, err := proc.ExeFile(pid)
	if err != nil {
		return fmt.Errorf("process %d: %v", pid, err)
	}
	if !s.isCue(exe) {
		return fmt.Errorf("process %d does not run cue", pid)
	}
	args, err := proc.Args(pid)
	if err != nil {
		return fmt.Errorf("process %d: %v", pid, err)
	}
	if !ok(args) {
		return fmt.Errorf("process %d runs cue with other arguments", pid)
	}
	return nil
}

// isCue reports whether exe is the cue binary: the file that the shim runs, or the file
// at the spec's cue path, which an update can have replaced.
func (s *shim) isCue(exe os.FileInfo) bool {
	if s.selfExe != nil && os.SameFile(exe, s.selfExe) {
		return true
	}
	if s.spec.CueBin == "" {
		return false
	}
	fi, err := os.Stat(s.spec.CueBin)
	return err == nil && os.SameFile(exe, fi)
}

// isHookArgs accepts the arguments of cue hook.
func isHookArgs(args []string) bool { return len(args) == 2 && args[1] == "hook" }

// isExecArgs accepts the arguments of the guard's rewrite: cue exec --grant <id> -- <words>.
func isExecArgs(args []string, id string, words []string) bool {
	return len(args) > 5 && slices.Equal(args[1:5], []string{"exec", "--grant", id, "--"}) && slices.Equal(args[5:], words)
}

// freshSecret gets the current value of a secret from the source, or the value from the
// start of the run when the shim has no source.
func (s *shim) freshSecret(name string) (string, error) {
	if s.source == nil {
		s.mu.Lock()
		v, ok := s.secrets[name]
		s.mu.Unlock()
		if !ok {
			return "", errors.New("not in the run")
		}
		return v, nil
	}
	m, err := s.source(s.spec.RunID, name)
	if err != nil {
		return "", err
	}
	v := m[name]
	if v == "" {
		return "", errors.New("the daemon returned no value")
	}
	return v, nil
}

// runHarness starts the harness and waits for it.
func (s *shim) runHarness() (status int, sig string, stderrTail string, err error) {
	sp := s.spec
	if len(sp.Argv) == 0 {
		return 0, "", "", errors.New("empty command")
	}
	if err := checkCwd(sp.Dir); err != nil {
		return 0, "", "", err
	}
	cmd := exec.Command(sp.Argv[0], sp.Argv[1:]...)
	cmd.Dir = sp.Dir
	cmd.Env = sp.Env
	if sp.Interactive {
		cmd.Env = withTerminal(sp.Env, os.Environ())
	}
	var stderrBuf *tailBuffer
	var stdoutDone chan struct{}
	if sp.Interactive {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		ef, err := os.OpenFile(protocol.EventsFile(s.dir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, "", "", err
		}
		defer ef.Close()
		sf, err := os.OpenFile(protocol.StderrFile(s.dir), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, "", "", err
		}
		defer sf.Close()
		stderrBuf = &tailBuffer{max: 4000}
		cmd.Stderr = io.MultiWriter(sf, stderrBuf)
		if sp.ContextStdin {
			if cf := s.prepareContext(); cf != nil {
				defer cf.Close()
				cmd.Stdin = cf
			}
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			return 0, "", "", err
		}
		stdoutDone = make(chan struct{})
		go func() {
			defer close(stdoutDone)
			s.pumpEvents(out, ef)
		}()
	}
	// A stop that came before the start is checked under the same lock as the start, so
	// either the harness never starts or stop sees it.
	s.mu.Lock()
	if s.reason != "" {
		s.mu.Unlock()
		s.log.Printf("not started: %s", s.reason)
		return -1, "", "", nil
	}
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return 0, "", "", commandError(sp.Argv[0], err)
	}
	s.harness = cmd
	s.startedAt = time.Now()
	if !sp.Interactive {
		s.pgid = cmd.Process.Pid
	}
	hp := protocol.Proc{PID: cmd.Process.Pid, Start: proc.StartTime(cmd.Process.Pid), Cmd: sp.Argv[0]}
	s.tracked[hp.PID] = hp
	s.mu.Unlock()
	s.write(protocol.Entry{Type: protocol.EStart, PID: hp.PID, Procs: []protocol.Proc{hp}})

	done := make(chan struct{})
	if sp.TimeoutSec > 0 {
		t := time.AfterFunc(time.Duration(sp.TimeoutSec)*time.Second, func() { s.stop("timeout") })
		defer t.Stop()
	}
	if sp.ProbeRequired {
		pt := sp.ProbeTimeoutSec
		if pt == 0 {
			pt = 30
		}
		t := time.AfterFunc(time.Duration(pt)*time.Second, func() {
			s.mu.Lock()
			seen := s.probe
			s.mu.Unlock()
			if !seen {
				s.stop("probe")
			}
		})
		defer t.Stop()
	}
	go s.pollTree(done)

	werr := cmd.Wait()
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	close(done)
	if stdoutDone != nil {
		select {
		case <-stdoutDone:
		case <-time.After(5 * time.Second):
		}
	}
	status = 0
	if werr != nil {
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			status = ee.ExitCode()
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				sig = ws.Signal().String()
			}
		} else {
			status = -1
		}
	}
	if stderrBuf != nil {
		stderrTail = stderrBuf.String()
	}
	return status, sig, stderrTail, nil
}

// pumpEvents copies the harness's event stream to events.jsonl and journals the
// session ID and the final result.
func (s *shim) pumpEvents(r io.Reader, w io.Writer) {
	br := bufio.NewReaderSize(r, 1024*1024)
	sessionSeen := false
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			w.Write(line)
			var ev struct {
				Type      string  `json:"type"`
				Subtype   string  `json:"subtype"`
				SessionID string  `json:"session_id"`
				Cost      float64 `json:"total_cost_usd"`
				IsError   bool    `json:"is_error"`
				Result    string  `json:"result"`
			}
			if json.Unmarshal(line, &ev) == nil {
				if ev.SessionID != "" && !sessionSeen {
					sessionSeen = true
					s.write(protocol.Entry{Type: protocol.ESession, Session: ev.SessionID})
				}
				if ev.Type == "result" {
					s.write(protocol.Entry{Type: protocol.EResult, Session: ev.SessionID, Cost: ev.Cost, IsError: ev.IsError,
						Subtype: ev.Subtype, Result: clip(ev.Result, 4000)})
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *shim) pollTree(done chan struct{}) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			s.refreshTree()
		}
	}
}

// refreshTree adds every live descendant to the tracked set and journals new ones.
func (s *shim) refreshTree() {
	s.mu.Lock()
	root, pgid := 0, s.pgid
	if s.harness != nil && s.harness.Process != nil {
		root = s.harness.Process.Pid
	}
	s.mu.Unlock()
	if root == 0 {
		return
	}
	var fresh []protocol.Proc
	for _, p := range proc.Descendants(root, pgid) {
		s.mu.Lock()
		if _, ok := s.tracked[p.PID]; !ok || s.tracked[p.PID].Start != p.Start {
			pp := protocol.Proc{PID: p.PID, Start: p.Start, Cmd: p.Comm}
			s.tracked[p.PID] = pp
			fresh = append(fresh, pp)
		}
		s.mu.Unlock()
	}
	if len(fresh) > 0 {
		s.write(protocol.Entry{Type: protocol.EProcs, Procs: fresh})
	}
}

// handleSignals makes SIGTERM, SIGHUP, and SIGINT stop the run, and returns the function
// that ends the handling. In an attach, SIGINT belongs to the harness and the shim
// ignores it.
func (s *shim) handleSignals() func() {
	sigs := make(chan os.Signal, 4)
	if s.spec.Interactive {
		signal.Ignore(syscall.SIGINT)
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
	} else {
		signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigs:
				s.log.Printf("signal %v", sig)
				s.stop("canceled")
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(sigs)
		close(done)
	}
}

// stop ends the harness and records why. Only the first stop counts, and a stop after the
// harness exited changes nothing: the run ends by how the harness exited. A stop before
// the harness started keeps it from starting.
func (s *shim) stop(reason string) {
	s.mu.Lock()
	if s.reason != "" || s.ended {
		s.mu.Unlock()
		s.log.Printf("stop (%s) ignored: the run is already ending", reason)
		return
	}
	s.reason = reason
	cmd, pgid := s.harness, s.pgid
	s.mu.Unlock()
	s.log.Printf("stopping: %s", reason)
	if cmd == nil || cmd.Process == nil {
		return
	}
	if pgid > 0 {
		syscall.Kill(-pgid, syscall.SIGTERM)
	} else {
		cmd.Process.Signal(syscall.SIGTERM)
	}
	time.AfterFunc(10*time.Second, func() {
		if pgid > 0 {
			syscall.Kill(-pgid, syscall.SIGKILL)
		}
		cmd.Process.Kill()
	})
}

// reap kills what is left of the tree and waits until it is empty. It returns
// true when a process survived and was watched until the leak limit.
func (s *shim) reap() bool {
	s.refreshTree()
	live := func() []protocol.Proc {
		s.mu.Lock()
		defer s.mu.Unlock()
		var out []protocol.Proc
		for _, p := range s.tracked {
			if proc.Alive(p.PID, p.Start) {
				out = append(out, p)
			}
		}
		return out
	}
	for _, p := range live() {
		proc.Kill(p.PID, p.Start, syscall.SIGTERM)
	}
	if s.pgid > 0 {
		syscall.Kill(-s.pgid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(reapGrace)
	for time.Now().Before(deadline) && len(live()) > 0 {
		time.Sleep(200 * time.Millisecond)
	}
	for _, p := range live() {
		proc.Kill(p.PID, p.Start, syscall.SIGKILL)
	}
	time.Sleep(time.Second)
	left := live()
	if len(left) == 0 {
		return false
	}
	s.write(protocol.Entry{Type: protocol.ELeaked, Procs: left})
	limit := time.Now().Add(leakHold)
	for time.Now().Before(limit) && len(live()) > 0 {
		time.Sleep(2 * time.Second)
	}
	return len(live()) > 0
}

// leakHold is how long a leaked run keeps its key.
var leakHold = 10 * time.Minute

// reapGrace is how long the end-of-run sweep waits after SIGTERM before SIGKILL.
var reapGrace = 10 * time.Second

func (s *shim) exit(status int, sig, stderrTail string, leaked bool) {
	s.mu.Lock()
	reason := s.reason
	s.mu.Unlock()
	if status == -1 && reason == "" {
		reason = "start"
	}
	s.write(protocol.Entry{Type: protocol.EExit, Status: status, Signal: sig, Reason: reason, Stderr: clip(stderrTail, 4000), Leaked: leaked})
}

// Limits of an outcome, in characters: the first line, and each of the other fields.
const (
	maxOutcomeLine  = 120
	maxOutcomeField = 300
)

// checkOutcome checks the text of a summary report and returns it in the fixed shape of
// store.Outcome. The first line is not empty and has at most maxOutcomeLine characters.
// Each other field has at most maxOutcomeField characters.
func checkOutcome(text string) (string, error) {
	o := store.ParseOutcome(store.Clean(text))
	if o.Line == "" {
		return "", errors.New("the outcome line is empty; say what the run did")
	}
	if n := utf8.RuneCountInString(o.Line); n > maxOutcomeLine {
		return "", fmt.Errorf("the outcome line has %d characters; at most %d", n, maxOutcomeLine)
	}
	for _, f := range []struct{ name, text string }{{"result", o.Result}, {"not done", o.NotDone}, {"waits", o.Waits}} {
		if n := utf8.RuneCountInString(f.text); n > maxOutcomeField {
			return "", fmt.Errorf("the %s field has %d characters; at most %d", f.name, n, maxOutcomeField)
		}
	}
	return o.String(), nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

type tailBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

// terminalVars describe the terminal that an attach runs in. The daemon runs under
// launchd, which has no terminal, so an attached harness takes them from the shim,
// which runs in your terminal.
var terminalVars = []string{"TERM", "COLORTERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "LANG", "LC_ALL", "LC_CTYPE", "COLUMNS", "LINES"}

func withTerminal(env, own []string) []string {
	set := map[string]string{}
	for _, kv := range own {
		if k, v, ok := strings.Cut(kv, "="); ok {
			for _, t := range terminalVars {
				if k == t {
					set[k] = v
				}
			}
		}
	}
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := set[k]; !ok {
			out = append(out, kv)
		}
	}
	for _, t := range terminalVars {
		if v, ok := set[t]; ok {
			out = append(out, t+"="+v)
		}
	}
	return out
}
