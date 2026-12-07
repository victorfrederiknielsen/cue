package settings

import (
	"errors"
	"math"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const commentedConfig = `# cue config
max_runs: 4   # slots

daily_cost: 20
harnesses:
  claude-code:
    binary: claude
notify: grouped
`

const commentedJob = `# a job that I wrote
version: 1
skill: review # the skill
trigger:
  every: 10m
limit:
  max_runs: 2
  max_cost: 3 # per run
model: "sonnet" # fast
`

func mustScalar(t *testing.T, s string) Scalar {
	t.Helper()
	v, err := StringScalar(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustFloat(t *testing.T, f float64) Scalar {
	t.Helper()
	v, err := FloatScalar(f)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Each case makes one edit. Every byte outside the value's line stays the same.
func TestSetGolden(t *testing.T) {
	cases := []struct {
		name string
		in   string
		path string
		v    Scalar
		want string
	}{
		{"replace keeps the trailing comment", commentedConfig, "max_runs", IntScalar(6),
			strings.Replace(commentedConfig, "max_runs: 4   # slots", "max_runs: 6   # slots", 1)},
		{"replace a quoted value", commentedJob, "model", mustScalar(t, "opus"),
			strings.Replace(commentedJob, `model: "sonnet" # fast`, "model: opus # fast", 1)},
		{"replace a nested value", commentedJob, "limit.max_cost", mustFloat(t, 7.5),
			strings.Replace(commentedJob, "max_cost: 3 # per run", "max_cost: 7.5 # per run", 1)},
		{"add a key to the end", commentedConfig, "keep_runs", mustScalar(t, "7d"),
			commentedConfig + "keep_runs: 7d\n"},
		{"add a key to a block", commentedJob, "limit.daily_cost", mustFloat(t, 10),
			strings.Replace(commentedJob, "  max_cost: 3 # per run\n", "  max_cost: 3 # per run\n  daily_cost: 10\n", 1)},
		{"add a parent block", "version: 1\nskill: s\n", "limit.daily_cost", mustFloat(t, 10),
			"version: 1\nskill: s\nlimit:\n  daily_cost: 10\n"},
		{"add a block under an empty key", "version: 1\nlimit:\nmodel: x\n", "limit.max_runs", IntScalar(3),
			"version: 1\nlimit:\n  max_runs: 3\nmodel: x\n"},
		{"a file with no trailing newline", "max_runs: 4", "daily_cost", mustFloat(t, 30),
			"max_runs: 4\ndaily_cost: 30"},
		{"an empty file", "", "max_runs", IntScalar(5), "max_runs: 5\n"},
		{"CRLF replace", "max_runs: 4\r\nnotify: grouped\r\n", "max_runs", IntScalar(5), "max_runs: 5\r\nnotify: grouped\r\n"},
		{"CRLF add", "max_runs: 4\r\nnotify: grouped\r\n", "daily_cost", mustFloat(t, 30), "max_runs: 4\r\nnotify: grouped\r\ndaily_cost: 30\r\n"},
		{"add a nested key under harnesses", commentedConfig, "harnesses.claude-code.version", mustScalar(t, "2.0.0"),
			strings.Replace(commentedConfig, "    binary: claude\n", "    binary: claude\n    version: 2.0.0\n", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Set([]byte(tc.in), strings.Split(tc.path, "."), tc.v)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestClearGolden(t *testing.T) {
	cases := []struct {
		name string
		in   string
		path string
		want string
	}{
		{"clear a key", commentedJob, "limit.max_cost", strings.Replace(commentedJob, "  max_cost: 3 # per run\n", "", 1)},
		{"clear a top key", commentedConfig, "daily_cost", strings.Replace(commentedConfig, "daily_cost: 20\n", "", 1)},
		{"clear the last child and its parent", "version: 1\nlimit:\n  daily_cost: 5 # x\nmodel: sonnet\n", "limit.daily_cost",
			"version: 1\nmodel: sonnet\n"},
		{"a key that is not there", commentedJob, "limit.max_items", commentedJob},
		{"a block that is not there", commentedJob, "gate.model", commentedJob},
		{"CRLF", "a: 1\r\nb: 2\r\n", "a", "b: 2\r\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Clear([]byte(tc.in), strings.Split(tc.path, "."))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

// A file that the writer cannot splice gets a refusal, and nothing else.
func TestSetRefuses(t *testing.T) {
	cases := []struct {
		name string
		in   string
		path string
	}{
		{"flow mapping parent", "limit: {daily_cost: 5}\n", "limit.daily_cost"},
		{"flow mapping file", "{max_runs: 4}\n", "max_runs"},
		{"block scalar value", "args: |\n  one\n  two\n", "args"},
		{"folded value", "args: >\n  one\n  two\n", "args"},
		{"anchor", "a: &x 1\nb: *x\n", "a"},
		{"alias", "a: &x 1\nb: *x\n", "b"},
		{"several lines", "args: one\n  two\n", "args"},
		{"several quoted lines", "args: \"one\n  two\"\n", "args"},
		{"flow list value", "args: [a, b]\n", "args"},
		{"a mapping where a value goes", "limit:\n  max_runs: 1\n", "limit"},
		{"a value where a mapping goes", "limit: 5\n", "limit.daily_cost"},
		{"two documents", "a: 1\n---\nb: 2\n", "a"},
		{"a list file", "- a\n- b\n", "a"},
		{"a duplicate key", "a: 1\na: 2\n", "a"},
		{"a quoted key", "\"a\": 1\n", "a"},
		{"a byte order mark", "\xef\xbb\xbfa: 1\n", "a"},
		{"not yaml", "a: [1\n", "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Set([]byte(tc.in), strings.Split(tc.path, "."), IntScalar(1))
			if err == nil {
				t.Fatal("no refusal")
			}
			if !errors.Is(err, ErrCannotSplice) {
				t.Errorf("error %v is not ErrCannotSplice", err)
			}
		})
	}
}

func TestCanSet(t *testing.T) {
	if err := CanSet([]byte(commentedJob), []string{"limit", "daily_cost"}); err != nil {
		t.Errorf("CanSet: %v", err)
	}
	if err := CanSet([]byte("limit: {a: 1}\n"), []string{"limit", "daily_cost"}); err == nil {
		t.Error("CanSet accepted a flow mapping parent")
	}
}

func TestHas(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"model", true}, {"limit.max_cost", true}, {"limit.daily_cost", false}, {"gate.model", false}, {"skill.x", false},
	}
	for _, tc := range cases {
		got, err := Has([]byte(commentedJob), strings.Split(tc.path, "."))
		if err != nil || got != tc.want {
			t.Errorf("Has(%s) = %v, %v; want %v", tc.path, got, err, tc.want)
		}
	}
	if got, _ := Has([]byte("limit:\n"), []string{"limit"}); got {
		t.Error("an empty key counts as set")
	}
}

// Text that looks like syntax or another type stays a string.
func TestStringScalarStaysLiteral(t *testing.T) {
	values := []string{
		"{a: b}", "true", "false", "null", "~", "10", "1e309", "0x1f", "!!python/object", "&a x", "*a", "# x",
		"- x", "a: b", "a #b", "'quoted'", `"double"`, "", " padded ", "ünïcödé", "a\\b",
		strings.Repeat("x", 5000), "[1, 2]", "@at", "`tick", "%percent", "---", "...",
	}
	for _, v := range values {
		sc, err := StringScalar(v)
		if err != nil {
			t.Errorf("%q: %v", v, err)
			continue
		}
		out, err := Set([]byte("model: x\nother: 1\n"), []string{"model"}, sc)
		if err != nil {
			t.Errorf("%q: Set: %v", v, err)
			continue
		}
		var got map[string]any
		if err := yaml.Unmarshal(out, &got); err != nil {
			t.Errorf("%q: the result does not decode: %v\n%s", v, err, out)
			continue
		}
		if got["model"] != v || got["other"] != 1 || len(got) != 2 {
			t.Errorf("%q: decoded to %#v from\n%s", v, got, out)
		}
	}
}

// A value with a newline or a control character is refused, so it cannot add a second key.
func TestStringScalarRefusesControlCharacters(t *testing.T) {
	for _, v := range []string{"10\npermission: bypassPermissions", "a\rb", "a\x00b", "a\tb", "a\x1b[31m"} {
		if _, err := StringScalar(v); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

func TestFloatScalar(t *testing.T) {
	for in, want := range map[float64]string{10: "10", 2.5: "2.5", 0.01: "0.01", 1234.5: "1234.5"} {
		s, err := FloatScalar(in)
		if err != nil || s.Text() != want {
			t.Errorf("FloatScalar(%v) = %q, %v; want %q", in, s.Text(), err, want)
		}
	}
	for _, f := range []float64{math.NaN(), math.Inf(1), 1e20} {
		if _, err := FloatScalar(f); err == nil {
			t.Errorf("FloatScalar(%v) accepted", f)
		}
	}
}

// Any value that the writer takes decodes back to the same string.
func FuzzStringScalarRoundTrip(f *testing.F) {
	for _, s := range []string{"sonnet", "{a: b}", "true", "x y", "a: b", "#", "1e3", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		sc, err := StringScalar(s)
		if err != nil {
			return
		}
		out, err := Set([]byte("# c\nmodel: x\n"), []string{"model"}, sc)
		if err != nil {
			t.Fatalf("Set refused %q after StringScalar took it: %v", s, err)
		}
		var got map[string]any
		if err := yaml.Unmarshal(out, &got); err != nil {
			t.Fatalf("%q: %v\n%s", s, err, out)
		}
		if got["model"] != s || len(got) != 1 {
			t.Fatalf("%q came back as %#v", s, got)
		}
	})
}
