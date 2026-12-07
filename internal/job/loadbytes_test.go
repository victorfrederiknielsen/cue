package job

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// LoadBytesIn and LoadFileIn refuse the same inputs, with the same words.
func TestLoadBytesInMatchesLoadFileIn(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"ok", "version: 1\nskill: x\ntrigger: {every: 3m}\npolicy: {commands: [ls]}\n", ""},
		{"unknown field", "version: 1\nskill: x\ntrigger: {every: 3m}\nbogus: 1\n", "field bogus not found"},
		{"no trigger", "version: 1\nskill: x\npolicy: {commands: [ls]}\n", "needs trigger"},
		{"every too short", "version: 1\nskill: x\ntrigger: {every: 5s}\npolicy: {commands: [ls]}\n", "at least 30s"},
		{"bad syntax", "version: 1\nskill: [x\n", "x.yaml"},
		{"flag as model", "version: 1\nskill: x\nmodel: --dangerously-skip-permissions\ntrigger: {every: 3m}\npolicy: {commands: [ls]}\n", "model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "x.yaml")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			jf, errF := LoadFileIn(path, nil)
			jb, errB := LoadBytesIn("x.yaml", []byte(tc.body), nil)
			if (errF == nil) != (errB == nil) {
				t.Fatalf("LoadFileIn: %v; LoadBytesIn: %v", errF, errB)
			}
			if errF != nil {
				if errF.Error() != errB.Error() {
					t.Errorf("LoadFileIn: %q; LoadBytesIn: %q", errF, errB)
				}
				if !strings.Contains(errB.Error(), tc.want) {
					t.Errorf("error %q lacks %q", errB, tc.want)
				}
				return
			}
			if tc.want != "" {
				t.Fatalf("no error, want %q", tc.want)
			}
			if jb.Name != "x" || jf.Name != "x" {
				t.Errorf("names: %q, %q", jf.Name, jb.Name)
			}
			if jf.File != path || jb.File != "" {
				t.Errorf("files: %q, %q", jf.File, jb.File)
			}
			if !reflect.DeepEqual(jf.Limit, jb.Limit) || jf.Permission != jb.Permission {
				t.Errorf("defaults differ: %+v and %+v", jf.Limit, jb.Limit)
			}
		})
	}
}

func TestCheckModelName(t *testing.T) {
	ok := []string{"", "sonnet", "claude-sonnet-4-5", "claude-opus-4-1[1m]", "us.anthropic.claude:v1", "opus_4"}
	bad := []string{"-x", "--dangerously-skip-permissions", "a b", "a;b", "$(x)", "a\nb", "a/b", "`x`", "a'b", `a"b`, "[x]", ".x"}
	for _, s := range ok {
		if err := CheckModelName(s); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
	for _, s := range bad {
		if err := CheckModelName(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

// The check applies to the model of the run and the model of a gate.
func TestModelNameCheckOnLoad(t *testing.T) {
	const base = "version: 1\nskill: x\ntrigger: {every: 3m}\npolicy: {commands: [ls]}\n"
	if _, err := LoadBytesIn("x.yaml", []byte(base+"model: sonnet\n"), nil); err != nil {
		t.Errorf("a plain model: %v", err)
	}
	for _, body := range []string{
		base + "model: \"-x\"\n",
		base + "model: \"a b\"\n",
		base + "gate: {model: \"--dangerously-skip-permissions\", prompt: p}\n",
	} {
		_, err := LoadBytesIn("x.yaml", []byte(body), nil)
		if err == nil || !strings.Contains(err.Error(), "model") {
			t.Errorf("%q: error = %v", body, err)
		}
	}
}
