package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The lexer reads the job({...}) literal of a .job.ts file. It does not parse TypeScript, and
// it runs no code. It finds the keys of the literal and the byte span of each value, so that
// one number, string, or list of strings can change in place. A value that code computes is
// "set in code" and the lexer never touches it.

// LitKind is the kind of a value in the literal.
type LitKind int

const (
	// Code is a value that code computes: an identifier, a call, a template, and so on.
	Code LitKind = iota
	// Number is a number literal.
	Number
	// String is a string literal, with ' or ", and no template.
	String
	// StringList is an array of string literals.
	StringList
	// Object is an object literal. Its members are keys of their own.
	Object
)

// Literal is the value of one key of the literal.
type Literal struct {
	Kind LitKind
	Num  float64  // Number
	Str  string   // String
	List []string // StringList
	// Start and End are the byte span of the value in the source.
	Start, End int
}

// The refusals of the lexer. Each one is a reason for "edit in file" or "set in code".
var (
	// ErrSetInCode means that the value, or a parent of the key, is computed by code.
	ErrSetInCode = errors.New("set in code")
	// ErrClosedObject means that an object has a spread or a computed key, so cue adds no key to it.
	ErrClosedObject = errors.New("the object has a spread or a computed key")
	// ErrNoJobCall means that the source has no single job({...}) call that the lexer can read.
	ErrNoJobCall = errors.New("cannot find one job({...}) call")
	errLex       = errors.New("cannot read the source")
)

// maxNest limits the nesting of templates and objects, so that a hostile file cannot make the
// lexer use the whole stack.
const maxNest = 200

type tokKind uint8

const (
	tIdent tokKind = iota
	tNum
	tStr
	tTmpl
	tRegex
	tPunct
)

type token struct {
	kind       tokKind
	start, end int
}

type lexer struct {
	src   []byte
	toks  []token
	depth int
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isIdentPart(c byte) bool { return isIdentStart(c) || isDigit(c) }

// lex splits the source into tokens. It skips comments and white space. It fails when a token
// cannot be placed with certainty.
func lex(src []byte) ([]token, error) {
	l := &lexer{src: src}
	if _, err := l.run(0, false); err != nil {
		return nil, err
	}
	return l.toks, nil
}

// run lexes from i. When nested, it is the inside of a ${ } of a template: it emits no token
// and returns the index of the "}" that closes it.
func (l *lexer) run(i int, nested bool) (int, error) {
	src := l.src
	braces := 0
	var prev token
	have := false
	emit := func(t token) {
		prev, have = t, true
		if !nested {
			l.toks = append(l.toks, t)
		}
	}
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			j := bytes.Index(src[i+2:], []byte("*/"))
			if j < 0 {
				return 0, errLex
			}
			i += j + 4
		case c == '\'' || c == '"':
			j, err := scanString(src, i)
			if err != nil {
				return 0, err
			}
			emit(token{tStr, i, j})
			i = j
		case c == '`':
			j, err := l.scanTemplate(i)
			if err != nil {
				return 0, err
			}
			emit(token{tTmpl, i, j})
			i = j
		case isDigit(c) || c == '.' && i+1 < len(src) && isDigit(src[i+1]):
			j := scanNumber(src, i)
			emit(token{tNum, i, j})
			i = j
		case isIdentStart(c):
			j := i + 1
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			emit(token{tIdent, i, j})
			i = j
		case c == '/':
			if regexAllowed(src, prev, have) {
				j, err := scanRegex(src, i)
				if err != nil {
					return 0, err
				}
				emit(token{tRegex, i, j})
				i = j
			} else {
				emit(token{tPunct, i, i + 1})
				i++
			}
		case c == '{':
			braces++
			emit(token{tPunct, i, i + 1})
			i++
		case c == '}':
			if nested && braces == 0 {
				return i, nil
			}
			braces--
			if braces < 0 {
				return 0, errLex
			}
			emit(token{tPunct, i, i + 1})
			i++
		default:
			emit(token{tPunct, i, i + 1})
			i++
		}
	}
	if nested || braces != 0 {
		return 0, errLex
	}
	return i, nil
}

// regexAllowed reports whether a "/" after the token prev starts a regular expression. The
// tokens that allow it are ( , = : [ ! & | ? { } ; and the word return.
func regexAllowed(src []byte, prev token, have bool) bool {
	if !have {
		return true
	}
	switch prev.kind {
	case tPunct:
		return bytes.IndexByte([]byte("(,=:[!&|?{};"), src[prev.start]) >= 0
	case tIdent:
		return string(src[prev.start:prev.end]) == "return"
	}
	return false
}

func scanString(src []byte, i int) (int, error) {
	q := src[i]
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
			if j >= len(src) {
				return 0, errLex
			}
		case '\n', '\r':
			return 0, errLex
		case q:
			return j + 1, nil
		}
	}
	return 0, errLex
}

func (l *lexer) scanTemplate(i int) (int, error) {
	if l.depth >= maxNest {
		return 0, errLex
	}
	l.depth++
	defer func() { l.depth-- }()
	src := l.src
	j := i + 1
	for j < len(src) {
		switch {
		case src[j] == '\\':
			j += 2
		case src[j] == '`':
			return j + 1, nil
		case src[j] == '$' && j+1 < len(src) && src[j+1] == '{':
			end, err := l.run(j+2, true)
			if err != nil {
				return 0, err
			}
			j = end + 1
		default:
			j++
		}
	}
	return 0, errLex
}

func scanRegex(src []byte, i int) (int, error) {
	inClass := false
	for j := i + 1; j < len(src); j++ {
		switch c := src[j]; {
		case c == '\\':
			j++
		case c == '\n' || c == '\r':
			return 0, errLex
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			j++
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			return j, nil
		}
	}
	return 0, errLex
}

func scanNumber(src []byte, i int) int {
	hex := i+1 < len(src) && src[i] == '0' && (src[i+1]|0x20 == 'x' || src[i+1]|0x20 == 'b' || src[i+1]|0x20 == 'o')
	j := i
	for j < len(src) {
		c := src[j]
		switch {
		case isIdentPart(c) || c == '.':
			j++
		case (c == '+' || c == '-') && j > i && !hex && src[j-1]|0x20 == 'e':
			j++
		default:
			return j
		}
	}
	return j
}

// decodeJSString reads the text of a ' or " literal, quotes included. It refuses an escape that
// it does not know.
func decodeJSString(lit string) (string, bool) {
	if len(lit) < 2 {
		return "", false
	}
	s := lit[1 : len(lit)-1]
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			i++
			continue
		}
		i++
		if i >= len(s) {
			return "", false
		}
		e := s[i]
		i++
		switch e {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case '0':
			if i < len(s) && isDigit(s[i]) {
				return "", false
			}
			b.WriteByte(0)
		case '\'', '"', '\\', '/', '`', '$':
			b.WriteByte(e)
		case '\n':
			// a line continuation
		case 'x':
			if i+2 > len(s) {
				return "", false
			}
			n, err := strconv.ParseUint(s[i:i+2], 16, 8)
			if err != nil {
				return "", false
			}
			b.WriteRune(rune(n))
			i += 2
		case 'u':
			var n uint64
			var err error
			if i < len(s) && s[i] == '{' {
				end := strings.IndexByte(s[i:], '}')
				if end < 0 {
					return "", false
				}
				n, err = strconv.ParseUint(s[i+1:i+end], 16, 32)
				i += end + 1
			} else {
				if i+4 > len(s) {
					return "", false
				}
				n, err = strconv.ParseUint(s[i:i+4], 16, 32)
				i += 4
			}
			if err != nil || n > unicode.MaxRune || n >= 0xD800 && n < 0xE000 {
				return "", false
			}
			b.WriteRune(rune(n))
		default:
			if isDigit(e) || e == 'u' || e == 'x' {
				return "", false
			}
			b.WriteByte(e)
		}
	}
	return b.String(), utf8.ValidString(b.String())
}

// member is one key of an object literal.
type member struct {
	key        string
	start, end int // the key's first byte, and the end of the value
	commaEnd   int // the end of the comma after the member, or -1
	lit        Literal
	obj        *object // for an Object value
}

// object is one object literal.
type object struct {
	open, close int // the byte offsets of "{" and "}"
	members     []*member
	// closed is true when the object has a spread or a computed key: cue adds no key to it.
	closed bool
}

// find returns the last member with the key, or nil. The last one wins in JavaScript.
func (o *object) find(key string) *member {
	var m *member
	for _, x := range o.members {
		if x.key == key {
			m = x
		}
	}
	return m
}

// JobTS is the job({...}) literal of one source.
type JobTS struct {
	src  []byte
	toks []token
	// match holds the index of the closing token for each opening bracket token.
	match map[int]int
	root  *object
}

// ParseJobTS reads the job({...}) literal of a source. An error means that the lexer cannot
// place a token or find one call. Then every row of the job is "set in code".
func ParseJobTS(src []byte) (*JobTS, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	j := &JobTS{src: src, toks: toks, match: map[int]int{}}
	if err := j.matchBrackets(); err != nil {
		return nil, err
	}
	open := -1
	calls := 0
	for i := range toks {
		if !j.isIdent(i, "job") || i > 0 && j.isPunct(i-1, '.') {
			continue
		}
		k := i + 1
		if k < len(toks) && j.isPunct(k, '<') {
			if k = j.skipAngle(k); k < 0 {
				continue
			}
		}
		if k+1 < len(toks) && j.isPunct(k, '(') && j.isPunct(k+1, '{') {
			calls++
			open = k + 1
		}
	}
	if calls != 1 {
		return nil, ErrNoJobCall
	}
	if j.root, err = j.parseObject(open, 0); err != nil {
		return nil, err
	}
	return j, nil
}

func (j *JobTS) isPunct(i int, c byte) bool {
	t := j.toks[i]
	return t.kind == tPunct && j.src[t.start] == c
}

func (j *JobTS) isIdent(i int, word string) bool {
	t := j.toks[i]
	return t.kind == tIdent && string(j.src[t.start:t.end]) == word
}

func (j *JobTS) matchBrackets() error {
	var stack []int
	for i, t := range j.toks {
		if t.kind != tPunct {
			continue
		}
		switch j.src[t.start] {
		case '(', '[', '{':
			stack = append(stack, i)
		case ')', ']', '}':
			if len(stack) == 0 {
				return errLex
			}
			o := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			want := map[byte]byte{'(': ')', '[': ']', '{': '}'}[j.src[j.toks[o].start]]
			if j.src[t.start] != want {
				return errLex
			}
			j.match[o] = i
		}
	}
	if len(stack) != 0 {
		return errLex
	}
	return nil
}

// skipAngle returns the index after the "<...>" type arguments that start at token k, or -1.
func (j *JobTS) skipAngle(k int) int {
	depth := 0
	for i := k; i < len(j.toks); i++ {
		switch {
		case j.isPunct(i, '<'):
			depth++
		case j.isPunct(i, '>') && !(i > 0 && j.isPunct(i-1, '=') && j.toks[i-1].end == j.toks[i].start):
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// skipExpr returns the index of the first token at or after i that is a comma outside any
// bracket, or end.
func (j *JobTS) skipExpr(i, end int) int {
	for i < end {
		if j.isPunct(i, ',') {
			return i
		}
		if m, ok := j.match[i]; ok {
			i = m
		}
		i++
	}
	return end
}

func (j *JobTS) parseObject(open, depth int) (*object, error) {
	if depth > maxNest {
		return nil, errLex
	}
	closeTok := j.match[open]
	o := &object{open: j.toks[open].start, close: j.toks[closeTok].start}
	p := open + 1
	for p < closeTok {
		switch {
		case j.isPunct(p, ','):
			p++
			continue
		case j.isPunct(p, '.') && p+2 < closeTok && j.isPunct(p+1, '.') && j.isPunct(p+2, '.'):
			o.closed = true
			p = j.skipExpr(p, closeTok)
			continue
		}
		t := j.toks[p]
		key, ok := "", false
		switch t.kind {
		case tIdent:
			key, ok = string(j.src[t.start:t.end]), true
		case tStr:
			key, ok = decodeJSString(string(j.src[t.start:t.end]))
		}
		if !ok {
			// A computed key, a number key, or a key that the lexer cannot read.
			o.closed = true
			p = j.skipExpr(p, closeTok)
			continue
		}
		m := &member{key: key, start: t.start, commaEnd: -1}
		vs, ve := p+1, p+1
		if p+1 < closeTok && j.isPunct(p+1, ':') {
			vs = p + 2
			ve = j.skipExpr(vs, closeTok)
			if vs >= ve {
				return nil, errLex
			}
		} else {
			// A shorthand key or a method: the value is code.
			ve = j.skipExpr(p, closeTok)
			vs = p
			m.lit = Literal{Kind: Code, Start: t.start, End: j.toks[ve-1].end}
		}
		m.end = j.toks[ve-1].end
		if vs != p {
			if err := j.classify(m, vs, ve, depth); err != nil {
				return nil, err
			}
		}
		if ve < closeTok && j.isPunct(ve, ',') {
			m.commaEnd = j.toks[ve].end
			p = ve + 1
		} else {
			p = ve
		}
		o.members = append(o.members, m)
	}
	return o, nil
}

// classify sets the literal of a member from the value tokens vs to ve.
func (j *JobTS) classify(m *member, vs, ve, depth int) error {
	first, last := j.toks[vs], j.toks[ve-1]
	lit := Literal{Kind: Code, Start: first.start, End: last.end}
	text := func(t token) string { return string(j.src[t.start:t.end]) }
	number := func(s string) (float64, bool) {
		if strings.Trim(s, "0123456789.eE+-_") != "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.ReplaceAll(s, "_", ""), 64)
		return f, err == nil
	}
	switch n := ve - vs; {
	case n == 1 && first.kind == tNum:
		if f, ok := number(text(first)); ok {
			lit.Kind, lit.Num = Number, f
		}
	case n == 1 && first.kind == tStr:
		if s, ok := decodeJSString(text(first)); ok {
			lit.Kind, lit.Str = String, s
		}
	case n == 2 && j.isPunct(vs, '-') && j.toks[vs+1].kind == tNum:
		if f, ok := number(text(j.toks[vs+1])); ok {
			lit.Kind, lit.Num = Number, -f
		}
	case j.isPunct(vs, '[') && j.match[vs] == ve-1:
		if list, ok := j.stringList(vs+1, ve-1); ok {
			lit.Kind, lit.List = StringList, list
		}
	case j.isPunct(vs, '{') && j.match[vs] == ve-1:
		obj, err := j.parseObject(vs, depth+1)
		if err != nil {
			return err
		}
		lit.Kind = Object
		m.obj = obj
	}
	m.lit = lit
	return nil
}

// stringList reads the tokens from a to b (exclusive) as string literals with commas.
func (j *JobTS) stringList(a, b int) ([]string, bool) {
	list := []string{}
	for i := a; i < b; {
		if j.toks[i].kind != tStr {
			return nil, false
		}
		s, ok := decodeJSString(string(j.src[j.toks[i].start:j.toks[i].end]))
		if !ok {
			return nil, false
		}
		list = append(list, s)
		i++
		if i < b {
			if !j.isPunct(i, ',') {
				return nil, false
			}
			i++
		}
	}
	return list, true
}

// Get returns the value at path. ok is false when the source does not set the key. A key
// below a computed parent is Code.
func (j *JobTS) Get(path []string) (Literal, bool) {
	o := j.root
	for i, k := range path {
		m := o.find(k)
		if m == nil {
			return Literal{}, false
		}
		if i == len(path)-1 {
			return m.lit, true
		}
		if m.obj == nil {
			return Literal{Kind: Code}, true
		}
		o = m.obj
	}
	return Literal{}, false
}

// CanSet returns nil when Set can write the key at path, and the reason when it cannot.
func (j *JobTS) CanSet(path []string) error {
	o := j.root
	for i, k := range path {
		m := o.find(k)
		if m == nil {
			if o.closed {
				return ErrClosedObject
			}
			return nil
		}
		if i == len(path)-1 {
			switch m.lit.Kind {
			case Number, String, StringList:
				return nil
			}
			return ErrSetInCode
		}
		if m.obj == nil {
			return ErrSetInCode
		}
		o = m.obj
	}
	return ErrSetInCode
}

// Set returns the source with the value at path set to v: a number or a string. Every byte
// outside the value stays as it was. A key that the source does not set is added at the end of
// its object.
func (j *JobTS) Set(path []string, v Scalar) ([]byte, error) {
	if s, ok := v.any.(string); ok && strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return nil, errors.New("a value cannot have a newline or a control character")
	}
	text, err := json.Marshal(v.any)
	if err != nil {
		return nil, err
	}
	return j.set(path, string(text), func(l Literal) bool { return scalarMatches(l, v.any) })
}

// SetList is Set for a list of strings.
func (j *JobTS) SetList(path []string, list []string) ([]byte, error) {
	for _, s := range list {
		if strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return nil, errors.New("a value cannot have a newline or a control character")
		}
	}
	if list == nil {
		list = []string{}
	}
	text, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return j.set(path, string(text), func(l Literal) bool {
		if l.Kind != StringList || len(l.List) != len(list) {
			return false
		}
		for i := range list {
			if l.List[i] != list[i] {
				return false
			}
		}
		return true
	})
}

func scalarMatches(l Literal, v any) bool {
	switch t := v.(type) {
	case int:
		return l.Kind == Number && l.Num == float64(t)
	case float64:
		return l.Kind == Number && l.Num == t
	case string:
		return l.Kind == String && l.Str == t
	}
	return false
}

func (j *JobTS) set(path []string, text string, ok func(Literal) bool) ([]byte, error) {
	if len(path) == 0 {
		return nil, errors.New("no key")
	}
	if err := j.CanSet(path); err != nil {
		return nil, err
	}
	var out []byte
	if lit, have := j.Get(path); have {
		out = append(append(append([]byte{}, j.src[:lit.Start]...), text...), j.src[lit.End:]...)
	} else {
		// Find the deepest object that exists, and add the rest as nested keys.
		o := j.root
		at := 0
		for i, k := range path {
			m := o.find(k)
			if m == nil {
				at = i
				break
			}
			o = m.obj
		}
		add := path[at:]
		nested := text
		for i := len(add) - 1; i >= 0; i-- {
			if i == len(add)-1 {
				nested = keyText(add[i]) + ": " + text
			} else {
				nested = keyText(add[i]) + ": { " + nested + " }"
			}
		}
		out = j.insert(o, nested+",")
	}
	p, err := ParseJobTS(out)
	if err != nil {
		return nil, fmt.Errorf("the edit would break the source: %w", err)
	}
	if got, have := p.Get(path); !have || !ok(got) {
		return nil, errors.New("the edit would change something else in the source")
	}
	return out, nil
}

// keyText writes a key as an identifier when it is one, and as a string otherwise.
func keyText(k string) string {
	ident := k != "" && isIdentStart(k[0]) && k[0] < 0x80
	for i := 1; ident && i < len(k); i++ {
		ident = isIdentPart(k[i]) && k[i] < 0x80
	}
	if ident {
		return k
	}
	b, _ := json.Marshal(k)
	return string(b)
}

// lineStart returns the index of the first byte of the line that holds i.
func lineStart(src []byte, i int) int {
	return bytes.LastIndexByte(src[:i], '\n') + 1
}

// indentAt returns the leading white space of the line that holds i.
func indentAt(src []byte, i int) string {
	ls := lineStart(src, i)
	e := ls
	for e < len(src) && (src[e] == ' ' || src[e] == '\t') {
		e++
	}
	return string(src[ls:e])
}

// insert returns the source with text added at the end of the object.
func (j *JobTS) insert(o *object, text string) []byte {
	src := j.src
	splice := func(at int, s string) []byte {
		return append(append(append([]byte{}, src[:at]...), s...), src[at:]...)
	}
	if len(o.members) == 0 {
		if bytes.IndexByte(src[o.open+1:o.close], '\n') >= 0 {
			return splice(o.open+1, "\n"+indentAt(src, o.close)+"  "+text)
		}
		return splice(o.open+1, " "+text+" ")
	}
	last := o.members[len(o.members)-1]
	pos, comma := last.end, ","
	if last.commaEnd >= 0 {
		pos, comma = last.commaEnd, ""
	}
	if bytes.IndexByte(src[pos:o.close], '\n') < 0 {
		return splice(pos, comma+" "+text)
	}
	indent := indentAt(src, last.start)
	if strings.TrimSpace(string(src[lineStart(src, last.start):last.start])) != "" {
		indent = indentAt(src, o.close) + "  "
	}
	// Put the new key on the line after the member, past a comment on the same line.
	eol := pos + bytes.IndexByte(src[pos:], '\n')
	if rest := strings.TrimSpace(string(src[pos:eol])); rest == "" || strings.HasPrefix(rest, "//") {
		out := append([]byte{}, src[:pos]...)
		out = append(out, comma...)
		out = append(out, src[pos:eol]...)
		out = append(out, "\n"+indent+text...)
		return append(out, src[eol:]...)
	}
	return splice(pos, comma+"\n"+indent+text)
}

// Clear returns the source without the key at path. A parent object that has no member left
// goes too. A key that the source does not set leaves the source as it is.
func (j *JobTS) Clear(path []string) ([]byte, error) {
	return j.clear(path, false)
}

func (j *JobTS) clear(path []string, parent bool) ([]byte, error) {
	if len(path) == 0 {
		return nil, errors.New("no key")
	}
	var o *object = j.root
	var m *member
	for i, k := range path {
		m = o.find(k)
		if m == nil {
			return append([]byte{}, j.src...), nil
		}
		if i == len(path)-1 {
			break
		}
		if m.obj == nil {
			return nil, ErrSetInCode
		}
		o = m.obj
	}
	if !parent {
		switch m.lit.Kind {
		case Number, String, StringList:
		default:
			return nil, ErrSetInCode
		}
	}
	if len(path) > 1 && len(o.members) == 1 && !o.closed {
		return j.clear(path[:len(path)-1], true)
	}
	src := j.src
	start, end := m.start, m.end
	if m.commaEnd >= 0 {
		end = m.commaEnd
	}
	ls := lineStart(src, start)
	eol := len(src)
	if i := bytes.IndexByte(src[end:], '\n'); i >= 0 {
		eol = end + i
	}
	rest := strings.TrimSpace(string(src[end:eol]))
	var out []byte
	if strings.TrimSpace(string(src[ls:start])) == "" && (rest == "" || strings.HasPrefix(rest, "//")) {
		cut := eol
		if cut < len(src) {
			cut++
		}
		out = append(append([]byte{}, src[:ls]...), src[cut:]...)
	} else {
		for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
			end++
		}
		out = append(append([]byte{}, src[:start]...), src[end:]...)
	}
	p, err := ParseJobTS(out)
	if err != nil {
		return nil, fmt.Errorf("the edit would break the source: %w", err)
	}
	if _, have := p.Get(path); have && !parent {
		// A duplicate key remains: the value that the source has is not the one that cue cleared.
		return nil, errors.New("the key appears twice in the source")
	}
	return out, nil
}
