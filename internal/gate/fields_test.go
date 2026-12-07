package gate

import (
	"slices"
	"strings"
	"testing"
)

const listenTypes = `{"version":2,"kit":4,"hooks":["check","prepare","ended"],"hash":"x",
"types":{"vars":{"type":"object","properties":{},"additionalProperties":false},"cursor":{"type":"null"},
"data":{"oneOf":[
  {"type":"object","description":"a PR that a teammate posted","properties":{"kind":{"type":"string","const":"review"},
    "url":{"type":"string","description":"the PR"},"repo":{"type":"string"},"slack_ts":{"type":"string","description":"the Slack message"}},
    "required":["kind","url","repo","slack_ts"],"additionalProperties":false},
  {"type":"object","properties":{"kind":{"type":"string","const":"rereview"},
    "url":{"type":"string","description":"the PR"},"repo":{"type":"string"},
    "reason":{"type":"string","enum":["re-requested","reply and new commits"]},
    "prior":{"type":"object","properties":{"commit":{"type":"string"},"review_url":{"type":["string","null"]}},"required":["commit"],"additionalProperties":false}},
    "required":["kind","url","repo","reason","prior"],"additionalProperties":false}]},
"prepared":{"type":"object","properties":{"worktree":{"type":"string","description":"the PR head | checked out"},
  "diff":{"type":"string","format":"file","description":"the PR diff"},
  "labels":{"type":"array","items":{"type":"string"}},"checks":{"type":"object","additionalProperties":{"type":"integer"}},
  "note":{"type":"string"}},"required":["worktree","diff","labels","checks"],"additionalProperties":false}}}`

func TestFieldTable(t *testing.T) {
	ty, err := ParseTypes([]byte(listenTypes))
	if err != nil {
		t.Fatal(err)
	}
	got := FieldTable(ty)
	for _, want := range []string{
		`data.kind tells the kinds apart: "review", "rereview".`,
		"Every kind has:\n| field | type | meaning |\n|---|---|---|\n| data.url | string | the PR |\n| data.repo | string |  |\n",
		"When data.kind is \"review\" (a PR that a teammate posted):\n| field | type | meaning |\n|---|---|---|\n| data.slack_ts | string | the Slack message |\n",
		`| data.reason | "re-requested" or "reply and new commits" |  |`,
		"| data.prior | object |  |\n| data.prior.commit | string |  |\n| data.prior.review_url | string or null, optional |  |",
		`| prepared.worktree | string | the PR head \| checked out |`,
		`| prepared.diff | file | the PR diff |`,
		`| prepared.labels | list of string |  |`,
		`| prepared.checks | map of integer |  |`,
		`| prepared.note | string, optional |  |`,
		`"files" gives the same file as an absolute path`,
		`Write your own files only to <dir>/out/.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the table lacks:\n%s\n---- table:\n%s", want, got)
		}
	}
	if strings.Index(got, "data.url") > strings.Index(got, "data.slack_ts") {
		t.Error("shared fields do not come first")
	}
}

func TestKinds(t *testing.T) {
	ty, err := ParseTypes([]byte(listenTypes))
	if err != nil {
		t.Fatal(err)
	}
	got := Kinds(ty)
	want := []Kind{{"review", "a PR that a teammate posted"}, {"rereview", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("Kinds = %+v, want %+v", got, want)
	}

	// One kind is the job itself: it draws no loop.
	one := `{"version":2,"kit":4,"hooks":["check"],"hash":"x","types":{"vars":{"type":"object"},"cursor":{"type":"null"},
"data":{"oneOf":[{"type":"object","description":"a thing","properties":{"kind":{"type":"string","const":"only"}},"required":["kind"]}]}}}`
	ty, err = ParseTypes([]byte(one))
	if err != nil {
		t.Fatal(err)
	}
	if got := Kinds(ty); len(got) != 0 {
		t.Errorf("a gate with one kind gives %+v", got)
	}

	// No union, and no types at all.
	plain := `{"version":2,"kit":4,"hooks":["check"],"hash":"x","types":{"vars":{"type":"object"},"cursor":{"type":"null"},
"data":{"type":"object","properties":{"url":{"type":"string"}}}}}`
	ty, err = ParseTypes([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	if got := Kinds(ty); len(got) != 0 {
		t.Errorf("a gate with no union gives %+v", got)
	}
	if got := Kinds(nil); len(got) != 0 {
		t.Errorf("nil types give %+v", got)
	}
}

func TestFieldTableIsCutAt4KiB(t *testing.T) {
	var props []string
	for i := 0; i < 200; i++ {
		props = append(props, `"field_`+strings.Repeat("x", 10)+string(rune('a'+i%26))+strings.Repeat("y", i%7)+`_`+string(rune('a'+i/26))+`":{"type":"string","description":"`+strings.Repeat("words ", 5)+`"}`)
	}
	raw := `{"version":2,"kit":4,"hooks":["check"],"hash":"x","types":{"vars":{"type":"object"},"cursor":{"type":"null"},"data":{"type":"object","properties":{` + strings.Join(props, ",") + `}}}}`
	ty, err := ParseTypes([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	got := FieldTable(ty)
	if len(got) > MaxFieldTable+60 || !strings.HasSuffix(got, "(the table is longer; the rest is left out)\n") {
		t.Fatalf("length %d, end %q", len(got), got[len(got)-60:])
	}
}
