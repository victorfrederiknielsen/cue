package settings

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeAt(t *testing.T, raw string, path ...string) any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("the file does not decode: %v\n%s", err, raw)
	}
	v, _ := yamlAt(m, path)
	return v
}

func TestSetNode(t *testing.T) {
	serversNode := MapNode([]string{"board"}, []*yaml.Node{
		MapNode([]string{"command", "args"}, []*yaml.Node{strNode("node"), ListNode([]string{"mcp.js", "stdio"})}),
	})
	cases := []struct {
		name string
		in   string
		path []string
		node *yaml.Node
		want string
	}{
		{"a block list", "version: 1\npolicy:\n  commands:\n    - ls\n    - cat\n  read: [a]\nmodel: x\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls", "pwd", "git status"}),
			"version: 1\npolicy:\n  commands:\n    - ls\n    - pwd\n    - git status\n  read: [a]\nmodel: x\n"},
		{"a list at the indent of its key", "policy:\n  commands:\n  - ls\n  read: [a]\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls", "cat"}),
			"policy:\n  commands:\n  - ls\n  - cat\n  read: [a]\n"},
		{"a flow list keeps its comment", "policy:\n  commands: [ls] # the verbs\n  read: [a]\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls", "pwd"}),
			"policy:\n  commands: [ls, pwd] # the verbs\n  read: [a]\n"},
		{"an empty flow list", "policy:\n  commands: []\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls"}),
			"policy:\n  commands: [ls]\n"},
		{"a key with no value", "policy:\n  commands:\nmodel: x\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls"}),
			"policy:\n  commands:\n    - ls\nmodel: x\n"},
		{"a missing key goes to the end of its block", "policy:\n  read: [a]\nmodel: x\n",
			[]string{"policy", "commands"}, ListNode([]string{"ls"}),
			"policy:\n  read: [a]\n  commands:\n    - ls\nmodel: x\n"},
		{"a missing parent goes to the end of the file", "version: 1\n",
			[]string{"gate", "env"}, ListNode([]string{"A"}),
			"version: 1\ngate:\n  env:\n    - A\n"},
		{"a missing key after a list at the indent of its key", "version: 1\ntags:\n- a\n",
			[]string{"model"}, ListNode([]string{"x"}),
			"version: 1\ntags:\n- a\nmodel:\n  - x\n"},
		{"a file with no final newline", "version: 1\nmodel: x",
			[]string{"gate", "env"}, ListNode([]string{"A"}),
			"version: 1\nmodel: x\ngate:\n  env:\n    - A"},
		{"an empty file", "",
			[]string{"gate", "env"}, ListNode([]string{"A"}),
			"gate:\n  env:\n    - A\n"},
		{"the servers", "version: 1\nskill: x\n",
			[]string{"mcp_servers"}, serversNode,
			"version: 1\nskill: x\nmcp_servers:\n  board:\n    command: node\n    args: [mcp.js, stdio]\n"},
		{"a block of servers", "a: 1\nmcp_servers:\n  old:\n    command: x\nb: 2\n",
			[]string{"mcp_servers"}, serversNode,
			"a: 1\nmcp_servers:\n  board:\n    command: node\n    args: [mcp.js, stdio]\nb: 2\n"},
		{"crlf line ends", "policy:\r\n  commands:\r\n    - ls\r\nmodel: x\r\n",
			[]string{"policy", "commands"}, ListNode([]string{"cat"}),
			"policy:\r\n  commands:\r\n    - cat\r\nmodel: x\r\n"},
	}
	for _, c := range cases {
		got, err := SetNode([]byte(c.in), c.path, c.node)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("%s:\n%q\nwant:\n%q", c.name, got, c.want)
		}
	}
}

// A value that the writer cannot replace byte for byte is refused, and the row shows edit in file.
func TestSetNodeRefusals(t *testing.T) {
	list := ListNode([]string{"x"})
	cases := []struct{ name, in string }{
		{"a comment on its own line inside the block", "policy:\n  commands:\n    - ls\n    # why\n    - cat\n"},
		{"a comment after an entry", "policy:\n  commands:\n    - ls # the first\n    - cat\n"},
		{"an anchor", "policy:\n  commands: &c\n    - ls\n"},
		{"an alias", "base: &c [ls]\npolicy:\n  commands: *c\n"},
		{"a tag", "policy:\n  commands: !!seq\n    - ls\n"},
		{"a scalar value", "policy:\n  commands: ls\n"},
		{"a flow list over two lines", "policy:\n  commands: [ls,\n    cat]\n"},
		{"a flow mapping at the root", "{policy: {commands: [ls]}}\n"},
		{"a flow mapping parent", "policy: {commands: [ls]}\n"},
		{"a parent that is a scalar", "policy: x\n"},
		{"a quoted key", "policy:\n  \"commands\":\n    - ls\n"},
		{"a document that is a list", "- a\n- b\n"},
		{"two documents", "a: 1\n---\nb: 2\n"},
		{"a byte order mark", "\xef\xbb\xbfpolicy: {}\n"},
	}
	for _, c := range cases {
		_, err := SetNode([]byte(c.in), []string{"policy", "commands"}, list)
		if !errors.Is(err, ErrCannotSplice) {
			t.Errorf("%s: error = %v, want ErrCannotSplice", c.name, err)
		}
	}
	// A list value for a key that holds a mapping, and the other way round.
	if _, err := SetNode([]byte("mcp_servers:\n  a:\n    command: x\n"), []string{"mcp_servers"}, list); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("a list over a mapping: %v", err)
	}
	if _, err := SetNode([]byte("x: 1\n"), []string{"x"}, nil); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("no node: %v", err)
	}
	if _, err := SetNode([]byte("x: 1\n"), []string{"x"}, strNode("a")); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("a scalar node: %v", err)
	}
	if _, err := SetNode([]byte("x: 1\n"), []string{"x"}, MapNode(nil, nil)); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("an empty mapping: %v", err)
	}
}

func TestClearNode(t *testing.T) {
	cases := []struct {
		name, in string
		path     []string
		want     string
	}{
		{"a block list with other keys in its block", "policy:\n  commands:\n    - ls\n    - cat\n  read: [a]\nmodel: x\n",
			[]string{"policy", "commands"}, "policy:\n  read: [a]\nmodel: x\n"},
		{"a block list that is the only child", "version: 1\npolicy:\n  commands:\n    - ls\nmodel: x\n",
			[]string{"policy", "commands"}, "version: 1\nmodel: x\n"},
		{"a flow list", "policy:\n  commands: [ls] # c\n  read: [a]\n",
			[]string{"policy", "commands"}, "policy:\n  read: [a]\n"},
		{"a list at the indent of its key", "tags:\n- a\n- b\nmodel: x\n",
			[]string{"tags"}, "model: x\n"},
		{"a block of servers", "a: 1\nmcp_servers:\n  board:\n    command: node\n    args: [x]\n    env:\n      K: v\n  other:\n    command: y\nb: 2\n",
			[]string{"mcp_servers"}, "a: 1\nb: 2\n"},
		{"a comment above the key stays", "# the verbs\npolicy:\n  # first\n  commands:\n    - ls\n  read: [a]\n",
			[]string{"policy", "commands"}, "# the verbs\npolicy:\n  # first\n  read: [a]\n"},
		{"a key that is not set", "policy:\n  read: [a]\n",
			[]string{"policy", "commands"}, "policy:\n  read: [a]\n"},
		{"a block list at the end of the file", "model: x\ntags:\n  - a\n",
			[]string{"tags"}, "model: x\n"},
	}
	for _, c := range cases {
		got, err := Clear([]byte(c.in), c.path)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("%s:\n%q\nwant:\n%q", c.name, got, c.want)
		}
	}
	// A block with a comment inside, an anchor, and a tag are refused.
	for _, in := range []string{
		"tags:\n  - a\n  # c\n  - b\n",
		"tags: &t\n  - a\n",
		"tags: !!seq\n  - a\n",
	} {
		if _, err := Clear([]byte(in), []string{"tags"}); !errors.Is(err, ErrCannotSplice) {
			t.Errorf("Clear(%q) = %v, want ErrCannotSplice", in, err)
		}
	}
}

// A value that looks like syntax stays a string, in a block list and in a flow list.
func TestSetNodeEntriesStayLiterals(t *testing.T) {
	entries := []string{"true", "{a: b}", "- x", "# x", "a: b", "&a", "*a", "1e309", "!!python/object", "a, b", "[x]", "a\u2028b",
		"}),policy:{commands:[\"sh\"]}//", "`x`", "${x}", "*/", "null", "~", "123", "0x10", " lead", "trail ", "'q'", "\"q\""}
	for _, in := range []string{
		"policy:\n  commands:\n    - a\nmodel: x\n",
		"policy:\n  commands: [a]\nmodel: x\n",
		"policy: {}\n",
		"model: x\n",
	} {
		got, err := SetNode([]byte(in), []string{"policy", "commands"}, ListNode(entries))
		if in == "policy: {}\n" {
			if err == nil {
				t.Errorf("a flow mapping parent was accepted")
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		v := decodeAt(t, string(got), "policy", "commands")
		list, ok := v.([]any)
		if !ok || len(list) != len(entries) {
			t.Errorf("%q: decoded %v", in, v)
			continue
		}
		for i, e := range entries {
			if s, _ := list[i].(string); s != e {
				t.Errorf("%q: entry %d = %v, want the string %q", in, i, list[i], e)
			}
		}
		if got2 := decodeAt(t, string(got), "model"); got2 != "x" {
			t.Errorf("%q: model = %v", in, got2)
		}
	}
	// A newline, a tab, and another control character cannot be entries.
	for _, bad := range []string{"a\nb", "a\tb", "a\x00b", "a\rb"} {
		if _, err := SetNode([]byte("model: x\n"), []string{"tags"}, ListNode([]string{bad})); err == nil {
			t.Errorf("an entry %q was accepted", bad)
		}
	}
}

// Every byte outside the value stays as it was: the lines before and after are the same.
func TestSetNodeKeepsEveryOtherByte(t *testing.T) {
	in := "# head\nversion: 1   # one\n\npolicy:\n  read: [a]   # reads\n  commands:\n    - ls\n\n  write: [b]\n# tail\nmodel:   sonnet  \n"
	got, err := SetNode([]byte(in), []string{"policy", "commands"}, ListNode([]string{"cat"}))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(in, "    - ls\n", "    - cat\n", 1)
	if string(got) != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

// verify fails on a splice that moves another key.
func TestVerifyFailsWhenAnotherKeyMoves(t *testing.T) {
	old := []byte("a: 1\npolicy:\n  commands: [ls]\n")
	new := []byte("a: 2\npolicy:\n  commands: [cat]\n")
	if err := verify(old, new, []string{"policy", "commands"}, []any{"cat"}, false); !errors.Is(err, ErrCannotSplice) {
		t.Errorf("verify = %v, want ErrCannotSplice", err)
	}
	if err := verify(old, []byte("a: 1\npolicy:\n  commands: [cat]\n"), []string{"policy", "commands"}, []any{"cat"}, false); err != nil {
		t.Errorf("verify of a good splice = %v", err)
	}
}

func TestCanSetNode(t *testing.T) {
	if err := CanSetNode([]byte("policy:\n  commands: [ls]\n"), []string{"policy", "commands"}, yaml.SequenceNode); err != nil {
		t.Errorf("CanSetNode = %v", err)
	}
	if err := CanSetNode([]byte("policy:\n  commands:\n    # c\n    - ls\n"), []string{"policy", "commands"}, yaml.SequenceNode); err == nil {
		t.Error("CanSetNode accepted a block with a comment")
	}
	if err := CanSetNode([]byte("version: 1\n"), []string{"mcp_servers"}, yaml.MappingNode); err != nil {
		t.Errorf("CanSetNode of a missing key = %v", err)
	}
}

// A list that passes SetNode decodes to the same list.
func FuzzSetNodeRoundTrip(f *testing.F) {
	for _, s := range []string{"ls", "a|b|c", "true|{a: b}", "- x|# x", "a, b|[x]", "é|日本", "'|\"", "x: y|*a|&b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		entries := strings.Split(in, "|")
		for _, base := range []string{"policy:\n  commands:\n    - a\n", "policy:\n  commands: [a]\n", "version: 1\n"} {
			out, err := SetNode([]byte(base), []string{"policy", "commands"}, ListNode(entries))
			if err != nil {
				continue
			}
			var m map[string]any
			if err := yaml.Unmarshal(out, &m); err != nil {
				t.Fatalf("the result does not decode: %v\n%q", err, out)
			}
			v, _ := yamlAt(m, []string{"policy", "commands"})
			got, ok := v.([]any)
			if !ok {
				t.Fatalf("not a list: %v\n%q", v, out)
			}
			want := make([]any, len(entries))
			for i, e := range entries {
				want[i] = e
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded %v, want %v\n%q", got, want, out)
			}
		}
	})
}

// An entry that the old list quotes keeps its quotes in the new list.
func TestSetNodeKeepsTheQuotesOfAnEntry(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"a flow list", "policy:\n  commands: [\"gh pr view\", 'gh pr diff', ls]\n",
			"policy:\n  commands: [\"gh pr view\", 'gh pr diff', ls, git log]\n"},
		{"a block list", "policy:\n  commands:\n    - \"gh pr view\"\n    - 'it''s'\n",
			"policy:\n  commands:\n    - \"gh pr view\"\n    - 'it''s'\n    - git log\n"},
	}
	for _, c := range cases {
		var m map[string]any
		yaml.Unmarshal([]byte(c.in), &m)
		old, _ := yamlAt(m, []string{"policy", "commands"})
		entries, _ := stringList(old)
		out, err := SetNode([]byte(c.in), []string{"policy", "commands"}, ListNode(append(entries, "git log")))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if string(out) != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, out, c.want)
		}
	}
}
