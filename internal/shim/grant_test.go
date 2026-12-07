package shim

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// grantShim is a shim with a journal, the secret GH_TOKEN from the start of the run,
// and a source that returns the values in turn, or an error for an empty value.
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
	return s, asked
}

func (s *shim) addGrant(id string, argv ...string) protocol.Request {
	s.grants[id] = grantState{g: guard.Grant{ID: id, Secret: "GH_TOKEN"}, words: argv, at: time.Now()}
	b, _ := json.Marshal(argv)
	return protocol.Request{Grant: id, Command: string(b)}
}

func TestGrantGetsAFreshValue(t *testing.T) {
	s, asked := grantShim(t, "tok-new")
	r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1"))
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
	if r := s.handleGrant(protocol.Request{Grant: "g1", Command: `["gh","pr","review","1"]`}); r.OK || r.Error != "grant already used" {
		t.Fatalf("second use: %+v", r)
	}
	if len(*asked) != 1 {
		t.Fatalf("asked %v", *asked)
	}
}

func TestGrantFailsWhenTheSourceFails(t *testing.T) {
	s, _ := grantShim(t, "")
	r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1"))
	if r.OK || r.Secret != "" || !strings.Contains(r.Error, "gh auth token failed") {
		t.Fatalf("response %+v", r)
	}
	// The start value is not handed out instead.
	if strings.Contains(r.Error, "tok-start") {
		t.Fatalf("the error shows a value: %+v", r)
	}
}

func TestGrantChecksTheCommandBeforeItFetches(t *testing.T) {
	s, asked := grantShim(t, "tok-new")
	s.addGrant("g1", "gh", "pr", "review", "1")
	r := s.handleGrant(protocol.Request{Grant: "g1", Command: `["gh","pr","merge","1"]`})
	if r.OK || len(*asked) != 0 {
		t.Fatalf("response %+v, asked %v", r, *asked)
	}
}

func TestGrantWithoutSourceUsesTheStartValue(t *testing.T) {
	s, _ := grantShim(t)
	s.source = nil
	if r := s.handleGrant(s.addGrant("g1", "gh", "pr", "review", "1")); !r.OK || r.Secret != "tok-start" {
		t.Fatalf("response %+v", r)
	}
}
