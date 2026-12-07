package gate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

func requestTypes(t *testing.T, hooks ...string) *Types {
	t.Helper()
	ty, err := ParseTypes([]byte(describeJSON))
	if err != nil {
		t.Fatal(err)
	}
	ty.Hooks = append([]string{"check"}, hooks...)
	return ty
}

func requestReply(request string) string {
	return `{"types":"h1","items":[{"id":"a","title":"A","data":{"url":"u"},"request":` + request + `}]}`
}

func TestCheckReplyRefusesABadRequest(t *testing.T) {
	ty := requestTypes(t, "ended")
	good := `{"id":"2381234567","from":"writer","by":"vic","scope":"pr:42"}`
	cases := []struct{ name, request, want string }{
		{"non-numeric id", `{"id":"12ab","from":"writer","by":"vic","scope":"pr:42"}`, "id:"},
		{"long id", `{"id":"` + strings.Repeat("1", 21) + `","from":"writer","by":"vic","scope":"pr:42"}`, "id:"},
		{"from outside the list", `{"id":"1","from":"admin","by":"vic","scope":"pr:42"}`, "from:"},
		{"login with an escape", `{"id":"1","from":"writer","by":"vic\u001b[31m","scope":"pr:42"}`, "by:"},
		{"login with a newline", `{"id":"1","from":"writer","by":"vic\nx","scope":"pr:42"}`, "by:"},
		{"login too long", `{"id":"1","from":"writer","by":"` + strings.Repeat("a", 45) + `","scope":"pr:42"}`, "by:"},
		{"empty by", `{"id":"1","from":"writer","by":"","scope":"pr:42"}`, "by: required"},
		{"bad scope", `{"id":"1","from":"writer","by":"vic","scope":"PR 42"}`, "scope:"},
		{"bad imported", `{"id":"1","from":"writer","by":"vic","scope":"pr:42","imported":"maybe"}`, "imported:"},
		{"unknown field", `{"id":"1","from":"writer","by":"vic","scope":"pr:42","text":"hello"}`, "unknown field"},
	}
	for _, c := range cases {
		var r Reply
		err := json.Unmarshal([]byte(requestReply(c.request)), &r)
		if err == nil {
			err = CheckReply(&r, ty)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.name, err, c.want)
		}
	}
	// Good requests pass: a person, a bot, and an imported record with no login.
	for _, req := range []string{
		good,
		`{"id":"1","from":"review-job","by":"cue-app[bot]","scope":"pr:1"}`,
		`{"id":"1","from":"writer","by":"","scope":"pr:1","imported":"used"}`,
	} {
		var r Reply
		if err := json.Unmarshal([]byte(requestReply(req)), &r); err != nil {
			t.Fatal(err)
		}
		if err := CheckReply(&r, ty); err != nil {
			t.Errorf("%s: %v", req, err)
		}
	}
}

func TestARequestNeedsAGateWithItemHooks(t *testing.T) {
	var r Reply
	if err := json.Unmarshal([]byte(requestReply(`{"id":"1","from":"writer","by":"vic","scope":"pr:1"}`)), &r); err != nil {
		t.Fatal(err)
	}
	if err := CheckReply(&r, requestTypes(t)); err == nil || !strings.Contains(err.Error(), "item hooks") {
		t.Fatalf("a gate with no hooks: %v", err)
	}
}

func TestOneItemCanCarryManyRequests(t *testing.T) {
	ty := requestTypes(t, "prepare")
	item := func(id string) string {
		return `{"id":"a","title":"A","data":{"url":"u"},"request":{"id":"` + id + `","from":"writer","by":"vic","scope":"pr:1"}}`
	}
	var r Reply
	if err := json.Unmarshal([]byte(`{"types":"h1","items":[`+item("1")+`,`+item("2")+`]}`), &r); err != nil {
		t.Fatal(err)
	}
	if err := CheckReply(&r, ty); err != nil {
		t.Fatal(err)
	}
	r = Reply{}
	json.Unmarshal([]byte(`{"types":"h1","items":[`+item("1")+`,`+item("1")+`]}`), &r)
	if err := CheckReply(&r, ty); err == nil || !strings.Contains(err.Error(), "appears twice") {
		t.Fatalf("the same request twice: %v", err)
	}
}

func TestNoticedRoundTripsAndIsChecked(t *testing.T) {
	ty := requestTypes(t, "ended")
	var r Reply
	if err := json.Unmarshal([]byte(`{"types":"h1","noticed":["12","13"]}`), &r); err != nil {
		t.Fatal(err)
	}
	if err := CheckReply(&r, ty); err != nil || len(r.Noticed) != 2 {
		t.Fatalf("noticed %v: %v", r.Noticed, err)
	}
	r = Reply{}
	json.Unmarshal([]byte(`{"types":"h1","noticed":["x\u001b"]}`), &r)
	if err := CheckReply(&r, ty); err == nil {
		t.Fatal("a bad noticed ID passed")
	}
	// The check input carries features and notices.
	b, _ := json.Marshal(Request{Hook: "check", Features: []string{FeatureRequests},
		Notices: []store.Notice{{Source: "a", Request: "12", Scope: "pr:1", Reason: "limit"}}})
	for _, want := range []string{`"features":["requests"]`, `"notices":[{"source":"a","request":"12","scope":"pr:1","reason":"limit"}]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", b, want)
		}
	}
}

func TestACheckReplyCannotSetMaxRevisions(t *testing.T) {
	var r Reply
	if err := json.Unmarshal([]byte(`{"types":"h1","max_revisions":99,"items":[]}`), &r); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "max_revisions") {
		t.Fatalf("the reply kept max_revisions: %s", b)
	}
	// Inside a request it is an unknown field.
	var r2 Reply
	err := json.Unmarshal([]byte(requestReply(`{"id":"1","from":"writer","by":"vic","scope":"pr:1","max_revisions":99}`)), &r2)
	if err == nil {
		t.Fatal("max_revisions in a request passed")
	}
}

func TestCheckRefused(t *testing.T) {
	for _, ok := range []string{"stopped", "stale", "not-writer", "bad-review", "bad-commit", "hand-push", "dismissed"} {
		if err := CheckRefused(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "limit", "ended", "stale\x1b[0m"} {
		if err := CheckRefused(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}
