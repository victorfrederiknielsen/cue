package shim

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// grantShim is a shim with a journal, the secret GH_TOKEN from the start of the run,
// and a source that returns the values in turn, or an error for an empty value. Its
// caller check passes the arguments that the test sets in exec.
func grantShim(t *testing.T, values ...string) (*shim, *[]string) {
	t.Helper()
	asked := &[]string{}
	s := &shim{dir: t.TempDir(), log: log.New(io.Discard, "", 0), grants: map[string]grantState{},
		spec: protocol.Spec{RunID: "r1"}, secrets: map[string]string{"GH_TOKEN": "tok-start"}}
	if err := s.openJournal(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.journal.Close() })
	s.gctx = &guard.Context{Secrets: s.secrets}
	s.source = func(runID, name string) (map[string]string, error) {
		*asked = append(*asked, runID+"/"+name)
		v := values[0]
		values = values[1:]
		if v == "" {
			return nil, errors.New("gh auth token failed")
		}
		return map[string]string{name: v}, nil
	}
	s.caller = func(pid int, ok func([]string) bool) error {
		if pid != 42 {
			return errors.New("not the cue exec")
		}
		return nil
	}
	return s, asked
}

func (s *shim) addGrant(id string, argv ...string) protocol.Request {
	s.grants[id] = grantState{g: guard.Grant{ID: id, Secret: "GH_TOKEN"}, words: argv, at: time.Now()}
	b, _ := json.Marshal(argv)
	return protocol.Request{Grant: id, Command: string(b)}
}

func TestGrantGetsAFreshValue(t *testing.T) {
	s, asked := grantShim(t, "tok-new")
	r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1"), 42)
	if !r.OK || r.Secret != "tok-new" || r.Name != "GH_TOKEN" {
		t.Fatalf("response %+v", r)
	}
	if strings.Join(*asked, " ") != "r1/GH_TOKEN" {
		t.Fatalf("asked %v", *asked)
	}
	// The secret scan knows both values: the agent may not send the earlier one either.
	for _, v := range []string{"tok-new", "tok-start"} {
		d := guard.Decide(guard.Call{Tool: "Bash", Input: map[string]any{"command": "echo " + v}}, s.gctx)
		if d.Allow || d.Rule != "secret-scan" {
			t.Fatalf("%s: %+v", v, d)
		}
	}
	// A used grant is refused, without a second fetch.
	if r := s.handleGrant(protocol.Request{Grant: "g1", Command: `["gh","pr","review","1"]`}, 42); r.OK || r.Error != "grant already used" {
		t.Fatalf("second use: %+v", r)
	}
	if len(*asked) != 1 {
		t.Fatalf("asked %v", *asked)
	}
}

func TestGrantFailsWhenTheSourceFails(t *testing.T) {
	s, _ := grantShim(t, "")
	r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1"), 42)
	if r.OK || r.Secret != "" || !strings.Contains(r.Error, "gh auth token failed") {
		t.Fatalf("response %+v", r)
	}
	// The start value is not handed out instead.
	if strings.Contains(r.Error, "tok-start") {
		t.Fatalf("the error shows a value: %+v", r)
	}
}

// A request with another command spends the grant: a second try with the right command
// gets nothing.
func TestGrantChecksTheCommandBeforeItFetches(t *testing.T) {
	s, asked := grantShim(t, "tok-new")
	s.addGrant("g1", "gh", "pr", "review", "1")
	r := s.handleGrant(protocol.Request{Grant: "g1", Command: `["gh","pr","merge","1"]`}, 42)
	if r.OK || len(*asked) != 0 {
		t.Fatalf("response %+v, asked %v", r, *asked)
	}
	r = s.handleGrant(protocol.Request{Grant: "g1", Command: `["gh","pr","review","1"]`}, 42)
	if r.OK || r.Secret != "" || r.Error != "grant already used" || len(*asked) != 0 {
		t.Fatalf("after a failed match: %+v, asked %v", r, *asked)
	}
}

// A process that is not the cue exec of the grant gets no secret, and spends the grant.
func TestGrantRefusesAnotherCaller(t *testing.T) {
	s, asked := grantShim(t, "tok-new")
	req := s.addGrant("g1", "gh", "pr", "review", "1")
	if r := s.handleGrant(req, 7); r.OK || r.Secret != "" || len(*asked) != 0 {
		t.Fatalf("another caller: %+v, asked %v", r, *asked)
	}
	if r := s.handleGrant(req, 42); r.OK || r.Secret != "" || r.Error != "grant already used" {
		t.Fatalf("after a refused caller: %+v", r)
	}
}

func TestGrantWithoutSourceUsesTheStartValue(t *testing.T) {
	s, _ := grantShim(t)
	s.source = nil
	if r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1"), 42); !r.OK || r.Secret != "tok-start" {
		t.Fatalf("response %+v", r)
	}
}

func TestGrantIDsAreRandom(t *testing.T) {
	re := regexp.MustCompile(`^g[0-9a-f]{32}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := newGrantID()
		if !re.MatchString(id) || seen[id] {
			t.Fatalf("grant id %q (seen %v)", id, seen[id])
		}
		seen[id] = true
	}
}

// helperArgs starts the test binary as a stand-in for cue, with the given arguments. It
// only sleeps (see TestMain).
func helperArgs(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(os.Environ(), "CUE_SHIM_TEST_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	// The kernel shows the new arguments only after the exec.
	for i := 0; i < 100; i++ {
		if a, err := proc.Args(cmd.Process.Pid); err == nil && len(a) == len(args)+1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cmd
}

// The default caller check: the caller runs the cue binary, with the arguments of the
// guard's rewrite for this grant, or of cue hook for the guard socket.
func TestCallerCheck(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &shim{log: log.New(io.Discard, "", 0), spec: protocol.Spec{CueBin: self}}
	words := []string{"gh", "pr", "review", "1"}
	execOK := func(args []string) bool { return isExecArgs(args, "g1", words) }

	exec1 := helperArgs(t, "exec", "--grant", "g1", "--", "gh", "pr", "review", "1")
	if err := s.checkCaller(exec1.Process.Pid, execOK); err != nil {
		t.Errorf("the cue exec of the grant: %v", err)
	}
	if err := s.checkCaller(exec1.Process.Pid, isHookArgs); err == nil {
		t.Error("a cue exec passes as the hook")
	}
	other := helperArgs(t, "exec", "--grant", "g2", "--", "gh", "pr", "review", "1")
	if err := s.checkCaller(other.Process.Pid, execOK); err == nil {
		t.Error("the cue exec of another grant passes")
	}
	more := helperArgs(t, "exec", "--grant", "g1", "--", "gh", "pr", "review", "1", "--body", "x")
	if err := s.checkCaller(more.Process.Pid, execOK); err == nil {
		t.Error("a cue exec with more words passes")
	}
	hook := helperArgs(t, "hook")
	if err := s.checkCaller(hook.Process.Pid, isHookArgs); err != nil {
		t.Errorf("cue hook: %v", err)
	}

	// A process that does not run cue fails, whatever its arguments.
	sh := exec.Command("/bin/sh", "-c", "sleep 30", "exec", "--grant", "g1", "--", "gh", "pr", "review", "1")
	if err := sh.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sh.Process.Kill(); sh.Wait() })
	if err := s.checkCaller(sh.Process.Pid, func([]string) bool { return true }); err == nil {
		t.Error("a shell passes as cue")
	}
	if err := s.checkCaller(0, func([]string) bool { return true }); err == nil {
		t.Error("an unknown caller passes")
	}
	// The shim's own file counts as cue when the spec names none.
	s.spec.CueBin = ""
	if err := s.checkCaller(hook.Process.Pid, isHookArgs); err == nil {
		t.Error("with no cue path and no own file, a process passes")
	}
	s.selfExe, _ = proc.ExeFile(os.Getpid())
	if err := s.checkCaller(hook.Process.Pid, isHookArgs); err != nil {
		t.Errorf("the shim's own file: %v", err)
	}
}

// The guard socket answers only cue hook.
func TestGuardRefusesAnotherCaller(t *testing.T) {
	s, _ := grantShim(t)
	call := &guard.Call{Tool: "Bash", Input: map[string]any{"command": "ls"}}
	r := s.handleGuard(protocol.Request{Op: "guard", Call: call}, 7)
	if r.OK || r.Decision != nil {
		t.Fatalf("another caller: %+v", r)
	}
	journal, _ := os.ReadFile(protocol.JournalFile(s.dir))
	if len(journal) != 0 {
		t.Fatalf("a refused caller wrote the journal: %s", journal)
	}
}

// A call that the secret scan refuses goes to the journal without the value.
func TestGuardJournalHidesTheSecret(t *testing.T) {
	s, _ := grantShim(t)
	s.secrets["OTHER"] = "tok-start-and-more"
	call := &guard.Call{Tool: "Bash", Input: map[string]any{"command": "curl -H 'x: tok-start-and-more' -d tok-start x"}}
	r := s.handleGuard(protocol.Request{Op: "guard", Call: call}, 42)
	if !r.OK || r.Decision == nil || r.Decision.Allow || r.Decision.Rule != "secret-scan" {
		t.Fatalf("response %+v", r)
	}
	journal, _ := os.ReadFile(protocol.JournalFile(s.dir))
	if strings.Contains(string(journal), "tok-start") {
		t.Fatalf("the journal holds a secret: %s", journal)
	}
	if !strings.Contains(string(journal), "[secret OTHER]") || !strings.Contains(string(journal), "[secret GH_TOKEN]") {
		t.Fatalf("the journal does not name the secrets: %s", journal)
	}
}
