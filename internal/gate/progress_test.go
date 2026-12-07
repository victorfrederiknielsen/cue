package gate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

func TestDescribeAcceptsTheProgressHook(t *testing.T) {
	b := strings.Replace(describeJSON, `"hooks":["check"]`, `"hooks":["check","ended","progress"]`, 1)
	ty, err := ParseTypes([]byte(b))
	if err != nil {
		t.Fatal(err)
	}
	if !ty.Has("progress") || !ty.Has("ended") || ty.Has("prepare") {
		t.Fatalf("hooks = %v", ty.Hooks)
	}
	b = strings.Replace(describeJSON, `"hooks":["check"]`, `"hooks":["check","progres"]`, 1)
	if _, err := ParseTypes([]byte(b)); err == nil || !strings.Contains(err.Error(), "unknown hook") {
		t.Fatalf("a misspelt hook: %v", err)
	}
}

func TestCheckProgressReply(t *testing.T) {
	ok := []Reply{
		{},
		{Gone: []string{"CUE-6:ux"}},
		{Link: "https://github.com/acme/cue/pull/142"},
	}
	for _, r := range ok {
		if err := CheckProgressReply(&r, "CUE-6:ux"); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	bad := []struct {
		r    Reply
		want string
	}{
		{Reply{Gone: []string{"CUE-7:ux"}}, "gone can name only the item CUE-6:ux"},
		{Reply{Gone: []string{"CUE-6:ux", "CUE-7:ux"}}, "gone can name only"},
		{Reply{Items: []store.GateItem{}}, "cannot give items"},
		{Reply{Cursor: json.RawMessage(`{}`)}, "cannot give a cursor"},
		{Reply{Link: "http://github.com/acme/cue/pull/142"}, "expected an https:// URL"},
		{Reply{Link: "https://github.com/" + strings.Repeat("x", 381)}, "longer than 300 bytes"},
		{Reply{Link: "https://github.com/a\x1b[31m"}, "control character"},
		{Reply{Link: "https://github.com/a b"}, "control character"},
	}
	for _, c := range bad {
		if err := CheckProgressReply(&c.r, "CUE-6:ux"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err %v, want %q", c.r, err, c.want)
		}
	}
}

func TestEndedAndProgressRequestsCarryTheRunAndThePR(t *testing.T) {
	j, dir := fakeGate(t, `{"version":2,"types":"h1"}`)
	it := ItemWithPR(store.Item{ID: "i1", SourceID: "CUE-6:ux", Gen: 1, Status: store.Done, Data: json.RawMessage(`{"url":"u"}`),
		PRLink: "https://github.com/acme/cue/pull/142"})
	req := Request{Hook: "ended", Item: &it, Reason: "done", Attempt: 1, MaxAttempts: 3, Run: "r4k9x"}
	if _, _, err := Hook(context.Background(), j, req, env(), nil, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "req.json"))
	json.Unmarshal(b, &got)
	item := got["item"].(map[string]any)
	if got["run"] != "r4k9x" || got["max_attempts"] != 3.0 || item["pr_link"] != "https://github.com/acme/cue/pull/142" || got["progress"] != nil {
		t.Fatalf("ended request = %s", b)
	}
	// An item with no PR yet still sends pr_link, as "".
	empty := ItemWithPR(store.Item{ID: "i1", SourceID: "CUE-6:ux", Data: json.RawMessage(`{}`)})
	if b, _ := json.Marshal(empty); !strings.Contains(string(b), `"pr_link":""`) {
		t.Fatalf("item = %s", b)
	}
	// A check sees no pr_link.
	if b, _ := json.Marshal(ItemOf(store.Item{ID: "i1"})); strings.Contains(string(b), "pr_link") {
		t.Fatalf("check item = %s", b)
	}
	req = Request{Hook: "progress", Item: &it, Attempt: 1, MaxAttempts: 3, Run: "r4k9x",
		Progress: &ProgressInfo{Text: "Round 2 of 2", At: "2026-11-06T14:31:15Z", Steps: []ProgressStep{{Seq: 4, Text: "Round 1 done", At: "2026-11-06T14:20:00Z"}}}}
	if _, _, err := Hook(context.Background(), j, req, env(), nil, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "req.json"))
	got = nil
	json.Unmarshal(b, &got)
	p := got["progress"].(map[string]any)
	if got["hook"] != "progress" || p["text"] != "Round 2 of 2" || p["steps"].([]any)[0].(map[string]any)["seq"] != 4.0 || p["question"] != "" {
		t.Fatalf("progress request = %s", b)
	}
}
