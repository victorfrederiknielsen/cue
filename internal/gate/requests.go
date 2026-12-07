package gate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// A request for a revision comes from a gate's check reply, and the gate takes it from the
// content of a third party's PR. cue checks the shape of each field and nothing else: the
// kit holds the trust rules. The request has no text field.

var (
	requestID    = regexp.MustCompile(`^[0-9]{1,20}$`)
	requestScope = regexp.MustCompile(`^[a-z]{1,8}:[0-9]{1,10}$`)
	// requestLogin is a GitHub login, with the suffix of a bot: at most 44 bytes.
	requestLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}(\[bot\])?$`)
)

// FeatureRequests is the feature that a check offers when the daemon can take requests.
const FeatureRequests = "requests"

// HasItemHooks reports whether the gate has an item hook: its items have folders, and a
// reopen waits for the ended hook. A request needs it.
func (t *Types) HasItemHooks() bool {
	return t.Has("prepare") || t.Has("ended") || t.Has("progress")
}

// CheckRequest checks the fields of a request against the table in the design. A gate
// that is not protocol 2 with hooks cannot report a request.
func CheckRequest(r *store.Request, t *Types) error {
	switch {
	case t == nil || !t.HasItemHooks():
		return errors.New("a request needs a gate with item hooks (prepare, ended, or progress)")
	case !requestID.MatchString(r.ID):
		return errors.New("id: expected 1 to 20 digits")
	case r.From != "writer" && r.From != "review-job":
		return errors.New("from: expected writer or review-job")
	case !requestScope.MatchString(r.Scope):
		return errors.New("scope: expected a short name, a colon, and a number, such as pr:42")
	case r.Imported != "" && r.Imported != "used" && r.Imported != "refused":
		return errors.New("imported: expected used or refused")
	case r.By == "" && r.Imported == "":
		return errors.New("by: required unless the request is imported")
	case r.By != "" && !requestLogin.MatchString(r.By):
		return errors.New("by: expected a GitHub login of at most 44 bytes")
	}
	return nil
}

// CheckNoticed checks the request IDs that a check reply reports as noticed.
func CheckNoticed(ids []string) error {
	if len(ids) > store.MaxNotices {
		return fmt.Errorf("check: noticed: %d IDs; the limit is %d", len(ids), store.MaxNotices)
	}
	for i, id := range ids {
		if !requestID.MatchString(id) {
			return fmt.Errorf("check: noticed[%d]: expected 1 to 20 digits", i)
		}
	}
	return nil
}

// CheckRefused checks the refused reason of a prepare reply.
func CheckRefused(reason string) error {
	if !slices.Contains(store.PrepareRefusals, reason) {
		return fmt.Errorf("prepare: refused: %q is not one of %v", reason, store.PrepareRefusals)
	}
	return nil
}
