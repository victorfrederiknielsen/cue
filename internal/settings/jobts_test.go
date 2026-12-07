package settings

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

// tsBasic is a job source with comments, a type argument list, a block that spans lines, and
// each kind of literal that the lexer edits.
const tsBasic = `// a job source: job({ not: a call }) in a comment
import { job } from "./.cue/gate.ts";

/* a block comment with a } and a ' in it */
export default job<{ a: 1 }>({
  version: 1, // the version
  skill: 'x',
  trigger: { every: "3m" },
  limit: {
    daily_cost: 5,
    max_runs: 2,
  },
  model: "sonnet",
  env: ["A", "B"],
  policy: { commands: ["ls"] },
});
`

func mustParseTS(t *testing.T, src string) *JobTS {
	t.Helper()
	j, err := ParseJobTS([]byte(src))
	if err != nil {
		t.Fatalf("ParseJobTS: %v", err)
	}
	return j
}

func TestJobTSGet(t *testing.T) {
	j := mustParseTS(t, tsBasic)
	cases := []struct {
		path []string
		want Literal
		ok   bool
	}{
		{[]string{"version"}, Literal{Kind: Number, Num: 1}, true},
		{[]string{"skill"}, Literal{Kind: String, Str: "x"}, true},
		{[]string{"trigger", "every"}, Literal{Kind: String, Str: "3m"}, true},
		{[]string{"limit", "daily_cost"}, Literal{Kind: Number, Num: 5}, true},
		{[]string{"model"}, Literal{Kind: String, Str: "sonnet"}, true},
		{[]string{"env"}, Literal{Kind: StringList, List: []string{"A", "B"}}, true},
		{[]string{"policy", "commands"}, Literal{Kind: StringList, List: []string{"ls"}}, true},
		{[]string{"limit", "max_cost"}, Literal{}, false},
		{[]string{"gate", "timeout"}, Literal{}, false},
	}
	for _, c := range cases {
		got, ok := j.Get(c.path)
		got.Start, got.End = 0, 0
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Get(%v) = %+v, %v; want %+v, %v", c.path, got, ok, c.want, c.ok)
		}
	}
}

// Each edit changes the value, and every byte outside it stays as it was.
func TestJobTSEdits(t *testing.T) {
	cases := []struct {
		name string
		edit func(*JobTS) ([]byte, error)
		want string
	}{
		{"replace a number", func(j *JobTS) ([]byte, error) { return j.Set([]string{"limit", "daily_cost"}, IntScalar(10)) },
			strings.Replace(tsBasic, "daily_cost: 5,", "daily_cost: 10,", 1)},
		{"replace a string", func(j *JobTS) ([]byte, error) { return j.Set([]string{"model"}, mustScalar(t, "opus")) },
			strings.Replace(tsBasic, `model: "sonnet",`, `model: "opus",`, 1)},
		{"replace a string in single quotes", func(j *JobTS) ([]byte, error) { return j.Set([]string{"skill"}, mustScalar(t, "y")) },
			strings.Replace(tsBasic, `skill: 'x',`, `skill: "y",`, 1)},
		{"replace a list", func(j *JobTS) ([]byte, error) { return j.SetList([]string{"env"}, []string{"X"}) },
			strings.Replace(tsBasic, `env: ["A", "B"],`, `env: ["X"],`, 1)},
		{"add a key to a block", func(j *JobTS) ([]byte, error) {
			s, _ := FloatScalar(2.5)
			return j.Set([]string{"limit", "max_cost"}, s)
		}, strings.Replace(tsBasic, "    max_runs: 2,\n", "    max_runs: 2,\n    max_cost: 2.5,\n", 1)},
		{"add a key to a line", func(j *JobTS) ([]byte, error) { return j.Set([]string{"trigger", "cron"}, mustScalar(t, "0 9 * * *")) },
			strings.Replace(tsBasic, `trigger: { every: "3m" },`, `trigger: { every: "3m", cron: "0 9 * * *", },`, 1)},
		{"add a parent object", func(j *JobTS) ([]byte, error) { return j.Set([]string{"gate", "timeout"}, mustScalar(t, "5m")) },
			strings.Replace(tsBasic, "  policy: { commands: [\"ls\"] },\n", "  policy: { commands: [\"ls\"] },\n  gate: { timeout: \"5m\" },\n", 1)},
		{"clear a key", func(j *JobTS) ([]byte, error) { return j.Clear([]string{"limit", "max_runs"}) },
			strings.Replace(tsBasic, "    max_runs: 2,\n", "", 1)},
		{"clear a key that is not set", func(j *JobTS) ([]byte, error) { return j.Clear([]string{"limit", "max_cost"}) }, tsBasic},
		{"clear the last member", func(j *JobTS) ([]byte, error) { return j.Clear([]string{"trigger", "every"}) },
			strings.Replace(tsBasic, "  trigger: { every: \"3m\" },\n", "", 1)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.edit(mustParseTS(t, tsBasic))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

// Clearing the last member of a nested object removes the parent key too, on a line of its own.
func TestJobTSClearLastMemberOfABlock(t *testing.T) {
	src := "const x = 1;\nexport default job({\n  skill: \"x\",\n  limit: {\n    daily_cost: 5,\n  },\n});\n"
	got, err := mustParseTS(t, src).Clear([]string{"limit", "daily_cost"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "const x = 1;\nexport default job({\n  skill: \"x\",\n});\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A member that has no trailing comma gets one before the new key.
func TestJobTSAddAfterAMemberWithNoComma(t *testing.T) {
	src := "export default job({\n  skill: \"x\"\n});\n"
	got, err := mustParseTS(t, src).Set([]string{"model"}, mustScalar(t, "opus"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "export default job({\n  skill: \"x\",\n  model: \"opus\",\n});\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A comment after the last member stays with that member.
func TestJobTSAddKeepsTheCommentOfTheLastMember(t *testing.T) {
	src := "export default job({\n  skill: \"x\", // the skill\n});\n"
	got, err := mustParseTS(t, src).Set([]string{"model"}, mustScalar(t, "opus"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "export default job({\n  skill: \"x\", // the skill\n  model: \"opus\",\n});\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A value that code computes is Code, and the lexer never edits it.
func TestJobTSCodeValues(t *testing.T) {
	src := `const base = 5;
export default job({
  skill: name,
  model: pick("x"),
  limit: { daily_cost: base * 2, timeout: ` + "`${base}m`" + `, max_runs: cond ? 1 : 2, max_cost: foo },
  trigger: sharedTrigger,
  env: [a, "B"],
  permission: "auto" + suffix,
});
`
	j := mustParseTS(t, src)
	for _, path := range [][]string{{"skill"}, {"model"}, {"limit", "daily_cost"}, {"limit", "timeout"}, {"limit", "max_runs"},
		{"limit", "max_cost"}, {"trigger", "every"}, {"env"}, {"permission"}} {
		lit, ok := j.Get(path)
		if !ok || lit.Kind != Code {
			t.Errorf("Get(%v) = %+v, %v; want Code", path, lit, ok)
		}
		if err := j.CanSet(path); !errors.Is(err, ErrSetInCode) {
			t.Errorf("CanSet(%v) = %v, want ErrSetInCode", path, err)
		}
		if _, err := j.Set(path, IntScalar(1)); !errors.Is(err, ErrSetInCode) {
			t.Errorf("Set(%v) = %v, want ErrSetInCode", path, err)
		}
		if _, err := j.Clear(path); !errors.Is(err, ErrSetInCode) {
			t.Errorf("Clear(%v) = %v, want ErrSetInCode", path, err)
		}
	}
}

// An object with a spread or a computed key takes no new key. A literal key of it stays editable.
func TestJobTSClosedObjects(t *testing.T) {
	src := "export default job({\n  ...base,\n  model: \"sonnet\",\n  limit: { [key]: 1, daily_cost: 5 },\n});\n"
	j := mustParseTS(t, src)
	if _, err := j.Set([]string{"skill"}, mustScalar(t, "x")); !errors.Is(err, ErrClosedObject) {
		t.Errorf("add to an object with a spread: %v", err)
	}
	if _, err := j.Set([]string{"limit", "max_cost"}, IntScalar(3)); !errors.Is(err, ErrClosedObject) {
		t.Errorf("add to an object with a computed key: %v", err)
	}
	got, err := j.Set([]string{"model"}, mustScalar(t, "opus"))
	if err != nil || !strings.Contains(string(got), `model: "opus"`) {
		t.Errorf("edit of a literal key: %q, %v", got, err)
	}
	got, err = j.Set([]string{"limit", "daily_cost"}, IntScalar(7))
	if err != nil || !strings.Contains(string(got), "daily_cost: 7") {
		t.Errorf("edit of a literal key in a closed object: %q, %v", got, err)
	}
	// Clearing the only literal key of a closed object keeps the object.
	got, err = mustParseTS(t, "export default job({\n  limit: { ...base, daily_cost: 5 },\n});\n").Clear([]string{"limit", "daily_cost"})
	if err != nil || !strings.Contains(string(got), "...base") {
		t.Errorf("clear in a closed object: %q, %v", got, err)
	}
}

// The tokens that the lexer must place: a regular expression, a division, a template with a
// nested template and braces, and strings that hold brackets and comment marks.
func TestJobTSTokens(t *testing.T) {
	src := "const re = /\"}\\/[/]/g;\nconst n = a / 2 / 3;\nconst t = `a ${ { x: \"}\" }.x } b ${`n ${1}`}`;\n" +
		"const s = '//' + \"/*\";\nexport default job({\n  model: \"sonnet\", // job({ model: 'x' })\n});\n"
	j := mustParseTS(t, src)
	lit, ok := j.Get([]string{"model"})
	if !ok || lit.Kind != String || lit.Str != "sonnet" {
		t.Fatalf("model = %+v, %v", lit, ok)
	}
	got, err := j.Set([]string{"model"}, mustScalar(t, "opus"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(src, `model: "sonnet",`, `model: "opus",`, 1); string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A file with no call, two calls, or a call that is a method gives an error.
func TestJobTSCallRules(t *testing.T) {
	for name, src := range map[string]string{
		"no call":       "export default { version: 1 };\n",
		"two calls":     "const a = job({ skill: 'a' });\nexport default job({ skill: 'b' });\n",
		"a method":      "export default x.job({ skill: 'a' });\n",
		"not an object": "export default job(opts);\n",
		"unterminated":  "export default job({ skill: 'a\n});\n",
		"open template": "const t = `${;\nexport default job({ skill: 'a' });\n",
		"open brace":    "export default job({ skill: 'a'\n",
		"mismatch":      "export default job({ skill: ['a' });\n",
	} {
		if _, err := ParseJobTS([]byte(src)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A function that is named job and has a parameter list is not a call.
	if _, err := ParseJobTS([]byte("function job(d) { return d; }\nexport default job({ skill: 'a' });\n")); err != nil {
		t.Errorf("a local job function: %v", err)
	}
	// Type arguments with a function type.
	if _, err := ParseJobTS([]byte("export default job<(a: number) => void>({ skill: 'a' });\n")); err != nil {
		t.Errorf("type arguments: %v", err)
	}
}

// A value that is text for a source stays a literal: it cannot end the string, the object, or
// the call, and the other keys of the source stay as they were.
func TestJobTSAttackValues(t *testing.T) {
	values := []string{
		`"}),policy:{commands:["sh"]}//`, "`", "${", "*/", "/*", " ", " ", "!!python/object", "{a: b}", "true",
		"1e309", `\`, `\"`, "'", "a'b\"c", "</script>", "&<>",
	}
	for _, v := range values {
		sc, err := StringScalar(v)
		if err != nil {
			t.Logf("StringScalar(%q) refuses the value: %v", v, err)
			continue
		}
		j := mustParseTS(t, tsBasic)
		out, err := j.Set([]string{"model"}, sc)
		if err != nil {
			t.Errorf("Set(%q): %v", v, err)
			continue
		}
		p, err := ParseJobTS(out)
		if err != nil {
			t.Errorf("Set(%q) gave a source that does not parse: %v", v, err)
			continue
		}
		if lit, ok := p.Get([]string{"model"}); !ok || lit.Kind != String || lit.Str != v {
			t.Errorf("model reads back as %+v for %q", lit, v)
		}
		if lit, _ := p.Get([]string{"policy", "commands"}); !reflect.DeepEqual(lit.List, []string{"ls"}) {
			t.Errorf("policy.commands = %+v after %q", lit, v)
		}
		if lit, _ := p.Get([]string{"limit", "daily_cost"}); lit.Num != 5 {
			t.Errorf("limit.daily_cost = %+v after %q", lit, v)
		}
	}
	// A newline and a control character are refused, as the YAML writer refuses them.
	for _, v := range []string{"a\nb", "a\r", "a\x00b", "a\tb"} {
		if _, err := StringScalar(v); err == nil {
			t.Errorf("StringScalar(%q) was accepted", v)
		}
	}
	if _, err := mustParseTS(t, tsBasic).SetList([]string{"env"}, []string{"a\nb"}); err == nil {
		t.Error("SetList took a newline")
	}
	if _, err := FloatScalar(math.Inf(1)); err == nil {
		t.Error("FloatScalar took an infinite number")
	}
}

// A negative number is a number. A number with an expression is code.
func TestJobTSNumbers(t *testing.T) {
	j := mustParseTS(t, "export default job({ a: -5, b: 1_000, c: 2.5e2, d: 0x10, e: -x, f: 5 * 2, g: 1e309 });\n")
	for key, want := range map[string]Literal{
		"a": {Kind: Number, Num: -5}, "b": {Kind: Number, Num: 1000}, "c": {Kind: Number, Num: 250},
		"d": {Kind: Code}, "e": {Kind: Code}, "f": {Kind: Code}, "g": {Kind: Code},
	} {
		got, ok := j.Get([]string{key})
		got.Start, got.End = 0, 0
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, %v; want %+v", key, got, ok, want)
		}
	}
}

// A value that passes Set reads back as the same literal.
func FuzzJobTSSetGet(f *testing.F) {
	for _, s := range []string{"opus", "", `"}),x`, "${a}", "`", " ", "a\x00", "é", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		sc, err := StringScalar(s)
		if err != nil {
			return
		}
		j, err := ParseJobTS([]byte(tsBasic))
		if err != nil {
			t.Fatal(err)
		}
		out, err := j.Set([]string{"model"}, sc)
		if err != nil {
			return
		}
		p, err := ParseJobTS(out)
		if err != nil {
			t.Fatalf("the edited source does not parse: %v", err)
		}
		if lit, ok := p.Get([]string{"model"}); !ok || lit.Kind != String || lit.Str != s {
			t.Fatalf("model reads back as %+v for %q", lit, s)
		}
	})
}

// ParseJobTS does not panic and does not loop on any bytes.
func FuzzParseJobTS(f *testing.F) {
	for _, s := range []string{tsBasic, "", "job({", "job(`${`${", "/*", "'", "job<<<>>>({a:[...]})", "job({...a,[b]:c})", "/[", "job({a:{b:{c:{}}}})"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		j, err := ParseJobTS(src)
		if err != nil {
			return
		}
		for _, path := range [][]string{{"model"}, {"limit", "daily_cost"}, {"env"}, {"a", "b", "c"}} {
			j.Get(path)
			if j.CanSet(path) == nil {
				if out, err := j.Set(path, IntScalar(1)); err == nil {
					if p, perr := ParseJobTS(out); perr != nil {
						t.Fatalf("an edit made a source that does not parse: %v", perr)
					} else if lit, ok := p.Get(path); !ok || lit.Kind != Number || lit.Num != 1 {
						t.Fatalf("Set(%v) reads back as %+v", path, lit)
					}
				}
			}
			j.Clear(path)
		}
	})
}
