package settings

import (
	"errors"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// This file holds the part of the YAML writer that sets and clears a list or a mapping. Like
// the scalar writer, it changes only the lines of the value: every byte outside them stays.

// ListNode makes a list of strings for SetNode.
func ListNode(entries []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, e := range entries {
		n.Content = append(n.Content, strNode(e))
	}
	return n
}

func strNode(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// MapNode makes a mapping for SetNode from keys and their values, in order.
func MapNode(keys []string, values []*yaml.Node) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i, k := range keys {
		n.Content = append(n.Content, strNode(k), values[i])
	}
	return n
}

// textOf returns the YAML text of a scalar node: a string is quoted when plain text would read
// back as another type.
func textOf(n *yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode {
		return "", refuse("a list entry is not a single value")
	}
	if n.Tag != "!!str" {
		return n.Value, nil
	}
	// An entry that keepQuotes marked keeps the quotes that the file gave it.
	switch {
	case n.Style&yaml.DoubleQuotedStyle != 0:
		if q := strconv.Quote(n.Value); readsBack(q, n.Value) {
			return q, nil
		}
	case n.Style&yaml.SingleQuotedStyle != 0:
		if q := "'" + strings.ReplaceAll(n.Value, "'", "''") + "'"; readsBack(q, n.Value) {
			return q, nil
		}
	}
	s, err := StringScalar(n.Value)
	if err != nil {
		return "", err
	}
	return s.text, nil
}

// flowText is textOf for a list in flow style, where a comma or a bracket ends a plain value.
func flowText(n *yaml.Node) (string, error) {
	t, err := textOf(n)
	if err != nil {
		return "", err
	}
	if n.Tag == "!!str" && strings.ContainsAny(t, ",[]{}") && !strings.HasPrefix(t, `"`) && !strings.HasPrefix(t, "'") {
		q := strconv.Quote(n.Value)
		if !readsBack(q, n.Value) {
			return "", errors.New("the value cannot be written as one line")
		}
		return q, nil
	}
	return t, nil
}

// flowList returns a list as one line: [a, b].
func flowList(n *yaml.Node) (string, error) {
	var parts []string
	for _, c := range n.Content {
		t, err := flowText(c)
		if err != nil {
			return "", err
		}
		parts = append(parts, t)
	}
	return "[" + strings.Join(parts, ", ") + "]", nil
}

// keyTextOf returns the text of a mapping key.
func keyTextOf(n *yaml.Node) (string, error) { return textOf(n) }

// renderBody returns the lines of the children of a list or a mapping, at pad.
func renderBody(n *yaml.Node, pad string) ([]string, error) {
	var out []string
	switch n.Kind {
	case yaml.SequenceNode:
		for _, c := range n.Content {
			t, err := textOf(c)
			if err != nil {
				return nil, err
			}
			out = append(out, pad+"- "+t)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, err := keyTextOf(n.Content[i])
			if err != nil {
				return nil, err
			}
			v := n.Content[i+1]
			switch v.Kind {
			case yaml.ScalarNode:
				t, err := textOf(v)
				if err != nil {
					return nil, err
				}
				out = append(out, pad+k+": "+t)
			case yaml.SequenceNode:
				t, err := flowList(v)
				if err != nil {
					return nil, err
				}
				out = append(out, pad+k+": "+t)
			case yaml.MappingNode:
				if len(v.Content) == 0 {
					out = append(out, pad+k+": {}")
					continue
				}
				body, err := renderBody(v, pad+"  ")
				if err != nil {
					return nil, err
				}
				out = append(out, pad+k+":")
				out = append(out, body...)
			default:
				return nil, refuse("a value is not a scalar, a list, or a mapping")
			}
		}
	default:
		return nil, refuse("not a list or a mapping")
	}
	return out, nil
}

// SetNode returns the file with the value of the key at path replaced by a list or a mapping.
// When the old value is a flow list on one line, the new list is a flow list on one line.
// Otherwise it is a block. A missing key goes at the end of its block. It refuses, with
// ErrCannotSplice, a value that has an anchor, an alias, or a tag, a block that has a comment,
// and a value that is not in a block mapping.
func SetNode(raw []byte, path []string, n *yaml.Node) ([]byte, error) {
	if len(path) == 0 {
		return nil, refuse("no key")
	}
	if n == nil || (n.Kind != yaml.SequenceNode && n.Kind != yaml.MappingNode) {
		return nil, refuse("the new value is not a list or a mapping")
	}
	if n.Kind == yaml.MappingNode && len(n.Content) == 0 {
		return nil, refuse("the new mapping is empty")
	}
	d, err := parseDoc(raw)
	if err != nil {
		return nil, err
	}
	var want any
	if err := n.Decode(&want); err != nil {
		return nil, refuse("%v", err)
	}
	out, err := d.setNode(path, n)
	if err != nil {
		return nil, err
	}
	if err := verify(raw, out, path, want, false); err != nil {
		return nil, err
	}
	return out, nil
}

// CanSetNode returns nil when SetNode can write a list or a mapping at path, and the reason
// when it cannot. kind is yaml.SequenceNode or yaml.MappingNode.
func CanSetNode(raw []byte, path []string, kind yaml.Kind) error {
	probe := ListNode([]string{"x"})
	if kind == yaml.MappingNode {
		probe = MapNode([]string{"x"}, []*yaml.Node{strNode("x")})
	}
	_, err := SetNode(raw, path, probe)
	return err
}

func (d *doc) setNode(path []string, n *yaml.Node) ([]byte, error) {
	if d.root == nil {
		return d.appendNode(path, n, -1, 0)
	}
	m := d.root
	indent := d.mapIndent(m)
	for i, p := range path {
		k, val := find(m, p)
		if k == nil {
			at := d.blockEnd(m, indent)
			return d.appendNode(path[i:], n, at, indent)
		}
		if i == len(path)-1 {
			return d.replaceNode(k, val, n)
		}
		switch {
		case val.Kind == yaml.MappingNode && val.Style&yaml.FlowStyle != 0:
			return nil, refuse("%s is a flow mapping", p)
		case val.Kind == yaml.MappingNode:
			m = val
			indent = d.mapIndent(m)
		case val.Kind == yaml.ScalarNode && val.Tag == "!!null" && val.Value == "":
			line := strings.TrimSuffix(d.lines[k.Line-1], "\r")
			if !strings.HasSuffix(strings.TrimRight(stripComment(line), " \t"), ":") {
				return nil, refuse("%s is not a mapping", p)
			}
			return d.appendNode(path[i+1:], n, k.Line-1, indent+2)
		default:
			return nil, refuse("%s is not a mapping", p)
		}
	}
	return nil, refuse("cannot find the key")
}

// appendNode adds path as nested keys with a list or a mapping at the end, after line at.
func (d *doc) appendNode(path []string, n *yaml.Node, at, indent int) ([]byte, error) {
	var add []string
	for i, p := range path[:len(path)-1] {
		add = append(add, strings.Repeat(" ", indent+2*i)+p+":")
	}
	pad := strings.Repeat(" ", indent+2*(len(path)-1))
	leaf, err := renderLeaf(pad, path[len(path)-1], n, false, pad+"  ")
	if err != nil {
		return nil, err
	}
	return d.appendLines(append(add, leaf...), at)
}

// renderLeaf returns the lines of one key with a list or a mapping. A flow list is one line.
// A block has its children at childPad.
func renderLeaf(pad, key string, n *yaml.Node, flow bool, childPad string) ([]string, error) {
	if flow && n.Kind == yaml.SequenceNode {
		t, err := flowList(n)
		if err != nil {
			return nil, err
		}
		return []string{pad + key + ": " + t}, nil
	}
	body, err := renderBody(n, childPad)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return []string{pad + key + ": []"}, nil
	}
	return append([]string{pad + key + ":"}, body...), nil
}

// eolLines adds the line end that the file uses to each new line. The last line of a file that
// has no final newline gets none.
func (d *doc) eolLines(add []string, atEnd bool) []string {
	eol := ""
	if d.crlf {
		eol = "\r"
	}
	out := make([]string, 0, len(add))
	for i, a := range add {
		if atEnd && !d.finalNL && i == len(add)-1 {
			out = append(out, a)
		} else {
			out = append(out, a+eol)
		}
	}
	return out
}

func (d *doc) replaceNode(k, val, n *yaml.Node) ([]byte, error) {
	if k.Style != 0 {
		return nil, refuse("the key %s is quoted", k.Value)
	}
	if err := checkPlainNode(k, val); err != nil {
		return nil, err
	}
	keyIdx := k.Line - 1
	keyIndent := k.Column - 1
	keepQuotes(val, n)
	switch {
	case val.Kind == yaml.ScalarNode && val.Tag == "!!null":
		_, empty, err := d.valueSpan(k, val)
		if err != nil {
			return nil, err
		}
		if !empty {
			return nil, refuse("the value of %s is not a list or a mapping", k.Value)
		}
		body, err := renderBody(n, strings.Repeat(" ", keyIndent+2))
		if err != nil {
			return nil, err
		}
		return d.join(d.spliceLines(keyIdx+1, keyIdx, d.eolLines(body, keyIdx == len(d.lines)-1))), nil
	case val.Kind != n.Kind || (val.Kind != yaml.SequenceNode && val.Kind != yaml.MappingNode):
		return nil, refuse("the value of %s is not a %s", k.Value, kindName(n.Kind))
	case val.Style&yaml.FlowStyle != 0:
		if val.Kind != yaml.SequenceNode {
			return nil, refuse("the value of %s is a flow mapping", k.Value)
		}
		sp, err := d.flowSpan(k)
		if err != nil {
			return nil, err
		}
		t, err := flowList(n)
		if err != nil {
			return nil, err
		}
		lines := append([]string{}, d.lines...)
		line := lines[keyIdx]
		lines[keyIdx] = line[:sp.start] + t + line[sp.end:]
		return d.join(lines), nil
	}
	// A block value.
	if err := d.emptyAfterColon(k); err != nil {
		return nil, err
	}
	last, err := d.blockValueEnd(k, val)
	if err != nil {
		return nil, err
	}
	childPad := strings.Repeat(" ", keyIndent+2)
	if len(val.Content) > 0 && val.Content[0].Line-1 < len(d.lines) && val.Content[0].Line-1 > keyIdx {
		child := val.Content[0]
		if val.Kind == yaml.MappingNode {
			childPad = strings.Repeat(" ", child.Column-1)
		} else {
			childPad = strings.Repeat(" ", indentOf(d.lines[child.Line-1]))
		}
	}
	body, err := renderBody(n, childPad)
	if err != nil {
		return nil, err
	}
	return d.join(d.spliceLines(keyIdx+1, last, d.eolLines(body, last == len(d.lines)-1))), nil
}

// keepQuotes gives each string entry of the new list n the quote style of the same entry in the
// old list old, so that a save keeps the quotes of the entries that it does not change. In a
// mapping it does the same for each list under the same key.
func keepQuotes(old, n *yaml.Node) {
	switch {
	case old.Kind == yaml.SequenceNode && n.Kind == yaml.SequenceNode:
		style := map[string]yaml.Style{}
		for _, c := range old.Content {
			if c.Kind == yaml.ScalarNode && c.Tag == "!!str" && c.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
				style[c.Value] = c.Style & (yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle)
			}
		}
		for _, c := range n.Content {
			if st, ok := style[c.Value]; ok && c.Kind == yaml.ScalarNode && c.Tag == "!!str" && c.Style == 0 {
				c.Style = st
			}
		}
	case old.Kind == yaml.MappingNode && n.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if _, ov := find(old, n.Content[i].Value); ov != nil {
				keepQuotes(ov, n.Content[i+1])
			}
		}
	}
}

func kindName(k yaml.Kind) string {
	if k == yaml.MappingNode {
		return "mapping"
	}
	return "list"
}

// spliceLines returns the lines with lines first through last replaced by add.
func (d *doc) spliceLines(first, last int, add []string) []string {
	out := append([]string{}, d.lines[:first]...)
	out = append(out, add...)
	return append(out, d.lines[last+1:]...)
}

// checkPlainNode refuses a value that has an anchor, an alias, or a tag, at any depth.
func checkPlainNode(k, v *yaml.Node) error {
	var walk func(n *yaml.Node) bool
	walk = func(n *yaml.Node) bool {
		if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
			return true
		}
		for _, c := range n.Content {
			if walk(c) {
				return true
			}
		}
		return false
	}
	if walk(v) {
		return refuse("the value of %s has an anchor, an alias, or a tag", k.Value)
	}
	return nil
}

// emptyAfterColon requires that the key line has nothing after the colon but a comment.
func (d *doc) emptyAfterColon(k *yaml.Node) error {
	_, empty, err := d.keyLine(k)
	if err != nil {
		return err
	}
	if !empty {
		return refuse("the value of %s is not written as a block", k.Value)
	}
	return nil
}

// keyLine finds the colon after key k. It returns the index of the first byte after the colon,
// and whether the rest of the line is empty or a comment.
func (d *doc) keyLine(k *yaml.Node) (int, bool, error) {
	if k.Line < 1 || k.Line > len(d.lines) {
		return 0, false, refuse("cannot find the key %s", k.Value)
	}
	line := strings.TrimSuffix(d.lines[k.Line-1], "\r")
	col := byteOffset(line, k.Column-1)
	if col < 0 || !strings.HasPrefix(line[col:], k.Value) {
		return 0, false, refuse("cannot find the key %s", k.Value)
	}
	i := col + len(k.Value)
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != ':' {
		return 0, false, refuse("the key %s is not written as key: value", k.Value)
	}
	i++
	j := i
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	if j >= len(line) || (line[j] == '#' && j > i) {
		return i, true, nil
	}
	if j == i {
		return 0, false, refuse("the key %s is not written as key: value", k.Value)
	}
	return j, false, nil
}

// flowSpan returns the span of a flow list on the line of key k: from "[" to "]".
func (d *doc) flowSpan(k *yaml.Node) (span, error) {
	j, empty, err := d.keyLine(k)
	if err != nil {
		return span{}, err
	}
	line := strings.TrimSuffix(d.lines[k.Line-1], "\r")
	if empty || line[j] != '[' {
		return span{}, refuse("the value of %s is not a list on one line", k.Value)
	}
	depth := 0
	for e := j; e < len(line); e++ {
		switch line[e] {
		case '"':
			e++
			for e < len(line) && line[e] != '"' {
				if line[e] == '\\' {
					e++
				}
				e++
			}
		case '\'':
			e++
			for e < len(line) {
				if line[e] == '\'' {
					if e+1 < len(line) && line[e+1] == '\'' {
						e += 2
						continue
					}
					break
				}
				e++
			}
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if err := d.checkTail(k, line[e+1:]); err != nil {
					return span{}, err
				}
				return span{j, e + 1}, nil
			}
		}
	}
	return span{}, refuse("the value of %s is over several lines", k.Value)
}

// blockValueEnd returns the index of the last line of the block value of key k. It refuses a
// block that has a comment inside it, on a line of its own or after an entry.
func (d *doc) blockValueEnd(k, v *yaml.Node) (int, error) {
	keyIdx := k.Line - 1
	keyIndent := k.Column - 1
	last := keyIdx
	comment := -1
	for i := keyIdx + 1; i < len(d.lines); i++ {
		l := d.lines[i]
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "#") {
			if comment < 0 {
				comment = i
			}
			continue
		}
		in := indentOf(l) > keyIndent || (v.Kind == yaml.SequenceNode && indentOf(l) == keyIndent && isSeqItem(l))
		if !in {
			break
		}
		if comment >= 0 {
			return 0, refuse("the value of %s has a comment inside it", k.Value)
		}
		if hasComment(l) {
			return 0, refuse("the value of %s has a comment inside it", k.Value)
		}
		last = i
	}
	if last == keyIdx {
		return 0, refuse("the value of %s is not a block", k.Value)
	}
	return last, nil
}

// hasComment reports whether a line has a comment after its content, outside quotes.
func hasComment(l string) bool {
	var quote byte
	for i := 0; i < len(l); i++ {
		c := l[i]
		switch {
		case quote == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				quote = 0
			}
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '"' || c == '\'':
			if i == 0 || strings.ContainsRune(" [{,:-", rune(l[i-1])) {
				quote = c
			}
		case c == '#' && (i == 0 || l[i-1] == ' ' || l[i-1] == '\t'):
			return true
		}
	}
	return false
}

// valueLines returns the first and the last line of the value of key k: the key line alone for
// a scalar or a flow list on one line, and the key line and its block for a block value.
func (d *doc) valueLines(k, v *yaml.Node) (first, last int, err error) {
	first = k.Line - 1
	switch {
	case v.Kind == yaml.ScalarNode:
		_, _, err = d.valueSpan(k, v)
		return first, first, err
	case v.Kind != yaml.SequenceNode && v.Kind != yaml.MappingNode:
		return 0, 0, refuse("the value of %s is not a single value", k.Value)
	}
	if k.Style != 0 {
		return 0, 0, refuse("the key %s is quoted", k.Value)
	}
	if err = checkPlainNode(k, v); err != nil {
		return 0, 0, err
	}
	if v.Style&yaml.FlowStyle != 0 {
		if v.Kind != yaml.SequenceNode {
			return 0, 0, refuse("the value of %s is a flow mapping", k.Value)
		}
		_, err = d.flowSpan(k)
		return first, first, err
	}
	if err = d.emptyAfterColon(k); err != nil {
		return 0, 0, err
	}
	last, err = d.blockValueEnd(k, v)
	return first, last, err
}
