package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// The writer changes the bytes of one value in a YAML file. It never encodes a whole
// document: every byte outside the changed line stays as it was.
//
// It handles a block mapping at the root, with plain keys, and scalar values that fit on
// one line. It refuses the rest with a reason (ErrCannotSplice) so that the caller can show
// "edit in file".

// ErrCannotSplice is the cause of every refusal of the writer.
var ErrCannotSplice = errors.New("cannot change this file here")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrCannotSplice, fmt.Sprintf(format, a...))
}

// Scalar is the new value of a key.
type Scalar struct {
	text string // the YAML text of the value, one line
	any  any    // the value as a decoder gives it back
}

// StringScalar makes a text value. The writer quotes it when plain text would read back as
// another type or as syntax, so the text `true` or `{a: b}` stays a string.
func StringScalar(s string) (Scalar, error) {
	for _, r := range s {
		if unicode.IsControl(r) {
			return Scalar{}, errors.New("a value cannot have a newline or a control character")
		}
	}
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
	out, err := yaml.Marshal(n)
	text := strings.TrimSuffix(string(out), "\n")
	if err != nil || strings.Contains(text, "\n") || strings.ContainsAny(text, "\u0085  ") || !readsBack(text, s) {
		text = strconv.Quote(s)
		if !readsBack(text, s) {
			return Scalar{}, errors.New("the value cannot be written as one line")
		}
	}
	return Scalar{text: text, any: s}, nil
}

// IntScalar makes a whole-number value.
func IntScalar(n int) Scalar { return Scalar{text: strconv.Itoa(n), any: n} }

// FloatScalar makes a decimal value, such as a dollar amount.
func FloatScalar(f float64) (Scalar, error) {
	if f != f || f > 1e15 || f < -1e15 {
		return Scalar{}, errors.New("the number is out of range")
	}
	text := strconv.FormatFloat(f, 'f', -1, 64)
	if i, err := strconv.Atoi(text); err == nil {
		return Scalar{text: text, any: i}, nil
	}
	return Scalar{text: text, any: f}, nil
}

// Text returns the YAML text of the value.
func (s Scalar) Text() string { return s.text }

// readsBack reports whether text decodes to the string want.
func readsBack(text, want string) bool {
	var m map[string]any
	if err := yaml.Unmarshal([]byte("k: "+text+"\n"), &m); err != nil {
		return false
	}
	got, ok := m["k"].(string)
	return ok && got == want && len(m) == 1
}

// doc is a parsed file.
type doc struct {
	raw     []byte
	lines   []string // without "\n"; a "\r" stays at the end of the line
	finalNL bool
	crlf    bool
	root    *yaml.Node // the root mapping
}

func parseDoc(raw []byte) (*doc, error) {
	if bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")) {
		return nil, refuse("the file starts with a byte order mark")
	}
	if bytes.ContainsAny(raw, "\u0085  ") || bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\r")) {
		return nil, refuse("the file has an unusual line break")
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var n yaml.Node
	if err := dec.Decode(&n); err != nil && err != io.EOF {
		return nil, fmt.Errorf("%w: %v", ErrCannotSplice, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, refuse("the file has more than one document")
	}
	d := &doc{raw: raw}
	text := string(raw)
	d.finalNL = strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	if text != "" || d.finalNL {
		d.lines = strings.Split(text, "\n")
	}
	d.crlf = len(d.lines) > 0 && strings.HasSuffix(d.lines[0], "\r")
	if n.Kind == 0 { // an empty file
		return d, nil
	}
	if n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
		return nil, refuse("the file is not a mapping")
	}
	d.root = n.Content[0]
	if d.root.Style&yaml.FlowStyle != 0 {
		return nil, refuse("the file is a flow mapping")
	}
	var tree any
	if err := yaml.Unmarshal(raw, &tree); err != nil { // finds a duplicate key
		return nil, fmt.Errorf("%w: %v", ErrCannotSplice, err)
	}
	return d, nil
}

// find returns the pair for key in a mapping: the key node and the value node.
func find(m *yaml.Node, key string) (k, v *yaml.Node) {
	if m == nil {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key && m.Content[i].Kind == yaml.ScalarNode {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// Has reports whether the file sets the key at path.
func Has(raw []byte, path []string) (bool, error) {
	d, err := parseDoc(raw)
	if err != nil {
		return false, err
	}
	m := d.root
	for i, p := range path {
		_, v := find(m, p)
		if v == nil {
			return false, nil
		}
		if i == len(path)-1 {
			return !(v.Kind == yaml.ScalarNode && v.Tag == "!!null"), nil
		}
		m = v
	}
	return false, nil
}

// CanSet returns nil when Set can change the key at path in the file, and the reason when
// it cannot.
func CanSet(raw []byte, path []string) error {
	_, err := Set(raw, path, Scalar{text: "x", any: "x"})
	return err
}

// span is the part of a line that holds a value, in bytes.
type span struct{ start, end int }

// valueSpan finds the value after "key:" on the line of the key. empty is true when the line
// has no value after the colon. It refuses a value that is not a scalar on one line.
func (d *doc) valueSpan(k, v *yaml.Node) (sp span, empty bool, err error) {
	if k.Style != 0 {
		return sp, false, refuse("the key %s is quoted", k.Value)
	}
	if k.Line < 1 || k.Line > len(d.lines) {
		return sp, false, refuse("cannot find the key %s", k.Value)
	}
	line := strings.TrimSuffix(d.lines[k.Line-1], "\r")
	col := byteOffset(line, k.Column-1)
	if col < 0 || !strings.HasPrefix(line[col:], k.Value) {
		return sp, false, refuse("cannot find the key %s", k.Value)
	}
	i := col + len(k.Value)
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i >= len(line) || line[i] != ':' {
		return sp, false, refuse("the key %s is not written as key: value", k.Value)
	}
	i++
	j := i
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	if j >= len(line) || (line[j] == '#' && j > i) {
		return span{i, i}, true, nil
	}
	if j == i {
		return sp, false, refuse("the key %s is not written as key: value", k.Value)
	}
	if v.Anchor != "" || v.Kind == yaml.AliasNode {
		return sp, false, refuse("the value of %s is an anchor or an alias", k.Value)
	}
	if v.Kind != yaml.ScalarNode {
		return sp, false, refuse("the value of %s is not a single value", k.Value)
	}
	if v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return sp, false, refuse("the value of %s is a block scalar", k.Value)
	}
	switch line[j] {
	case '&', '*', '!', '|', '>', '[', '{', '@', '`':
		return sp, false, refuse("the value of %s is not a plain value", k.Value)
	case '"':
		e := j + 1
		for e < len(line) {
			if line[e] == '\\' {
				e += 2
				continue
			}
			if line[e] == '"' {
				break
			}
			e++
		}
		if e >= len(line) {
			return sp, false, refuse("the value of %s is over several lines", k.Value)
		}
		return span{j, e + 1}, false, d.checkTail(k, line[e+1:])
	case '\'':
		e := j + 1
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
		if e >= len(line) {
			return sp, false, refuse("the value of %s is over several lines", k.Value)
		}
		return span{j, e + 1}, false, d.checkTail(k, line[e+1:])
	}
	e := len(line)
	if c := strings.Index(line[j:], " #"); c >= 0 {
		e = j + c
	}
	if c := strings.Index(line[j:], "\t#"); c >= 0 && j+c < e {
		e = j + c
	}
	raw := strings.TrimRight(line[j:e], " \t")
	if raw != v.Value {
		return sp, false, refuse("the value of %s is over several lines", k.Value)
	}
	return span{j, j + len(raw)}, false, nil
}

// checkTail refuses text after a closing quote that is not a comment.
func (d *doc) checkTail(k *yaml.Node, tail string) error {
	t := strings.TrimLeft(tail, " \t")
	if t == "" || strings.HasPrefix(t, "#") {
		return nil
	}
	return refuse("the value of %s is over several lines", k.Value)
}

// byteOffset converts a column in characters to an offset in bytes. It returns -1 when the
// column is past the end.
func byteOffset(line string, col int) int {
	if col < 0 {
		return -1
	}
	n := 0
	for i := range line {
		if n == col {
			return i
		}
		n++
	}
	if n == col {
		return len(line)
	}
	return -1
}

// indentOf returns the number of leading spaces of a line.
func indentOf(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func isBlankOrComment(s string) bool {
	t := strings.TrimSpace(s)
	return t == "" || strings.HasPrefix(t, "#")
}

// blockEnd returns the index of the last content line of the mapping m that has indent
// indent, scanning from the line of its last key. It never returns an index before that line.
func (d *doc) blockEnd(m *yaml.Node, indent int) int {
	if len(m.Content) < 2 {
		return -1
	}
	start := m.Content[len(m.Content)-2].Line - 1
	end := start
	for i := start + 1; i < len(d.lines); i++ {
		l := d.lines[i]
		if isBlankOrComment(l) {
			continue
		}
		if indentOf(l) <= indent && !(indentOf(l) == indent && isSeqItem(l)) {
			break
		}
		end = i
	}
	return end
}

// isSeqItem reports whether a line starts a block list item: a "-" and a space, or a lone "-".
func isSeqItem(l string) bool {
	t := strings.TrimLeft(strings.TrimSuffix(l, "\r"), " ")
	return t == "-" || strings.HasPrefix(t, "- ")
}

// insertAfter returns the lines with the new lines placed after index at.
func (d *doc) insertAfter(at int, add []string) []string {
	eol := ""
	if d.crlf {
		eol = "\r"
	}
	out := append([]string{}, d.lines[:at+1]...)
	atEnd := at == len(d.lines)-1
	if atEnd && !d.finalNL && d.crlf && !strings.HasSuffix(out[at], "\r") {
		out[at] += "\r"
	}
	for i, a := range add {
		if atEnd && !d.finalNL && i == len(add)-1 {
			out = append(out, a)
		} else {
			out = append(out, a+eol)
		}
	}
	return append(out, d.lines[at+1:]...)
}

func (d *doc) join(lines []string) []byte {
	s := strings.Join(lines, "\n")
	if d.finalNL && len(lines) > 0 {
		s += "\n"
	}
	return []byte(s)
}

// Set returns the file with the value at path set to v. The key and its parent blocks are
// added when missing.
func Set(raw []byte, path []string, v Scalar) ([]byte, error) {
	if len(path) == 0 {
		return nil, refuse("no key")
	}
	d, err := parseDoc(raw)
	if err != nil {
		return nil, err
	}
	out, err := d.set(path, v)
	if err != nil {
		return nil, err
	}
	if err := verify(raw, out, path, v.any, false); err != nil {
		return nil, err
	}
	return out, nil
}

func (d *doc) set(path []string, v Scalar) ([]byte, error) {
	if d.root == nil { // an empty file, or only comments
		return d.appendBlock(path, v, -1, 0)
	}
	m := d.root
	indent := d.mapIndent(m)
	for i, p := range path {
		k, val := find(m, p)
		last := i == len(path)-1
		if k == nil {
			at := d.blockEnd(m, indent)
			return d.appendBlock(path[i:], v, at, indent)
		}
		if last {
			if val.Kind != yaml.ScalarNode {
				return nil, refuse("the value of %s is not a single value", p)
			}
			sp, empty, err := d.valueSpan(k, val)
			if err != nil {
				return nil, err
			}
			line := d.lines[k.Line-1]
			s := sp.start
			text := v.text
			if empty {
				text = " " + text
			}
			lines := append([]string{}, d.lines...)
			lines[k.Line-1] = line[:s] + text + line[sp.end:]
			return d.join(lines), nil
		}
		switch {
		case val.Kind == yaml.MappingNode && val.Style&yaml.FlowStyle != 0:
			return nil, refuse("%s is a flow mapping", p)
		case val.Kind == yaml.MappingNode:
			m = val
			indent = d.mapIndent(m)
		case val.Kind == yaml.ScalarNode && val.Tag == "!!null" && val.Value == "":
			// "limit:" with no children: add the children after its line.
			line := strings.TrimSuffix(d.lines[k.Line-1], "\r")
			if !strings.HasSuffix(strings.TrimRight(stripComment(line), " \t"), ":") {
				return nil, refuse("%s is not a mapping", p)
			}
			return d.appendBlock(path[i+1:], v, k.Line-1, indent+2)
		default:
			return nil, refuse("%s is not a mapping", p)
		}
	}
	return nil, refuse("cannot find the key")
}

func stripComment(line string) string {
	if i := strings.Index(line, " #"); i >= 0 {
		return line[:i]
	}
	return line
}

func (d *doc) mapIndent(m *yaml.Node) int {
	if len(m.Content) == 0 {
		return 0
	}
	return m.Content[0].Column - 1
}

// appendBlock adds path as nested keys with value v after line at, at indent. When at is -1
// the lines go to the end of the file.
func (d *doc) appendBlock(path []string, v Scalar, at, indent int) ([]byte, error) {
	var add []string
	for i, p := range path {
		pad := strings.Repeat(" ", indent+2*i)
		if i == len(path)-1 {
			add = append(add, pad+p+": "+v.text)
		} else {
			add = append(add, pad+p+":")
		}
	}
	return d.appendLines(add, at)
}

// appendLines adds the lines after line at. When at is -1 the lines go to the end of the file.
func (d *doc) appendLines(add []string, at int) ([]byte, error) {
	if at < 0 {
		at = len(d.lines) - 1
		for at >= 0 && strings.TrimSpace(d.lines[at]) == "" {
			at--
		}
	}
	if len(d.lines) == 0 {
		eol := "\n"
		if d.crlf {
			eol = "\r\n"
		}
		return []byte(strings.Join(add, eol) + eol), nil
	}
	return d.join(d.insertAfter(at, add)), nil
}

// Clear returns the file without the key at path. The key may hold a scalar, a list, or a
// mapping: its lines go. A parent block that has no children left goes too. A key that the file
// does not set leaves the file as it is.
func Clear(raw []byte, path []string) ([]byte, error) {
	d, err := parseDoc(raw)
	if err != nil {
		return nil, err
	}
	if d.root == nil {
		return raw, nil
	}
	// Walk down, and record each mapping and the pair of each level.
	type level struct {
		m *yaml.Node
		k *yaml.Node
	}
	var chain []level
	var first, last int
	m := d.root
	for i, p := range path {
		k, val := find(m, p)
		if k == nil {
			return raw, nil
		}
		chain = append(chain, level{m, k})
		if i == len(path)-1 {
			var err error
			if first, last, err = d.valueLines(k, val); err != nil {
				return nil, err
			}
			break
		}
		if val.Kind != yaml.MappingNode {
			return nil, refuse("%s is not a mapping", p)
		}
		if val.Style&yaml.FlowStyle != 0 {
			return nil, refuse("%s is a flow mapping", p)
		}
		m = val
	}
	// Remove the key line, and each parent line whose block has no other child.
	drop := map[int]bool{}
	for i := len(chain) - 1; i >= 0; i-- {
		if i == len(chain)-1 {
			for l := first; l <= last; l++ {
				drop[l] = true
			}
		} else {
			drop[chain[i].k.Line-1] = true
		}
		if len(chain[i].m.Content) != 2 || i == 0 {
			break
		}
	}
	var lines []string
	for i, l := range d.lines {
		if !drop[i] {
			lines = append(lines, l)
		}
	}
	out := d.join(lines)
	if err := verify(raw, out, path, nil, true); err != nil {
		return nil, err
	}
	return out, nil
}

// verify decodes the old and the new bytes and checks that the new tree is the old tree with
// exactly the one change. A splice that moved something else fails here, and the caller
// writes nothing.
func verify(old, new []byte, path []string, want any, clear bool) error {
	var o, n any
	if err := yaml.Unmarshal(old, &o); err != nil {
		return refuse("%v", err)
	}
	if err := yaml.Unmarshal(new, &n); err != nil {
		return refuse("the result does not decode: %v", err)
	}
	exp := deepCopy(o)
	if exp == nil {
		exp = map[string]any{}
	}
	root, ok := exp.(map[string]any)
	if !ok {
		return refuse("the file is not a mapping")
	}
	if clear {
		clearPath(root, path)
	} else if !setPath(root, path, want) {
		return refuse("%s is not a mapping", strings.Join(path, "."))
	}
	if n == nil {
		n = map[string]any{}
	}
	if !reflect.DeepEqual(exp, n) {
		return refuse("the file has a shape that the writer cannot keep (check the key %s)", strings.Join(path, "."))
	}
	return nil
}

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, e := range t {
			s[i] = deepCopy(e)
		}
		return s
	}
	return v
}

func setPath(m map[string]any, path []string, v any) bool {
	for i, p := range path {
		if i == len(path)-1 {
			m[p] = v
			return true
		}
		next, ok := m[p]
		if !ok || next == nil {
			c := map[string]any{}
			m[p] = c
			m = c
			continue
		}
		c, ok := next.(map[string]any)
		if !ok {
			return false
		}
		m = c
	}
	return false
}

func clearPath(m map[string]any, path []string) {
	if len(path) == 0 {
		return
	}
	if len(path) == 1 {
		delete(m, path[0])
		return
	}
	c, ok := m[path[0]].(map[string]any)
	if !ok {
		return
	}
	clearPath(c, path[1:])
	if len(c) == 0 {
		delete(m, path[0])
	}
}
