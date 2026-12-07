package initaudit

import (
	"encoding/json"
	"os"
	"testing"
)

type cleanCase struct {
	Name string `json:"name"`
	In   string `json:"in"`
	Max  int    `json:"max"`
	Body bool   `json:"body"`
	Want string `json:"want"`
}

// TestCleanText runs the attack inputs of testdata/clean.json. The gate library's
// cleanText runs the same file in TestGapGates.
func TestCleanText(t *testing.T) {
	b, err := os.ReadFile("testdata/clean.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []cleanCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := CleanText(c.In, c.Max, c.Body); got != c.Want {
			t.Errorf("%s: got %q, want %q", c.Name, got, c.Want)
		}
	}
	if got := CleanText("a\xffb", 80, false); got != "ab" {
		t.Errorf("invalid UTF-8: %q", got)
	}
}
