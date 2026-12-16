package lifecycleinstall

import "strings"

// token is one significant token of a TypeScript source: an identifier, a keyword, or a
// number (word), a string literal (str, with its value), or one punctuation character.
type token struct {
	kind byte // 'w' word, 's' string, 'p' punctuation
	text string
}

// regexAfter holds the keywords after which a "/" starts a regular expression.
var regexAfter = map[string]bool{
	"return": true, "typeof": true, "instanceof": true, "in": true, "of": true, "new": true,
	"delete": true, "void": true, "throw": true, "case": true, "do": true, "else": true,
	"yield": true, "await": true,
}

// Imports returns the module names of a TypeScript source: each static import, each
// export-from, each side-effect import, and each dynamic import with a string literal. It
// reads past comments, strings, template literals, and regular expressions, so a module name
// in one of them does not count.
func Imports(src []byte) []string {
	toks := tokens(src)
	var out []string
	for i, t := range toks {
		if t.kind != 'w' || i > 0 && toks[i-1].kind == 'p' && toks[i-1].text == "." {
			continue
		}
		switch t.text {
		case "from":
			if i+1 < len(toks) && toks[i+1].kind == 's' {
				out = append(out, toks[i+1].text)
			}
		case "import":
			if i+1 < len(toks) && toks[i+1].kind == 's' {
				out = append(out, toks[i+1].text)
			} else if i+2 < len(toks) && toks[i+1].text == "(" && toks[i+2].kind == 's' {
				out = append(out, toks[i+2].text)
			}
		}
	}
	return out
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c == '#' || c >= 0x80 ||
		c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// tokens splits a source into its significant tokens. A template literal adds no token, but
// the code of each ${...} in it does.
func tokens(src []byte) []token {
	var toks []token
	var tmpl []int // one brace depth for each open ${ of a template literal
	n := len(src)
	i := 0
	if strings.HasPrefix(string(src), "#!") {
		for i < n && src[i] != '\n' {
			i++
		}
	}
	// regexOK says whether a "/" at this point starts a regular expression.
	regexOK := func() bool {
		if len(toks) == 0 {
			return true
		}
		t := toks[len(toks)-1]
		switch t.kind {
		case 's':
			return false
		case 'w':
			return regexAfter[t.text]
		}
		return t.text != ")" && t.text != "]" && t.text != "}"
	}
	// template reads the text of a template literal from i, after the opening backtick or
	// the closing brace of a ${...}. It returns where the code goes on.
	template := func(i int) int {
		for i < n {
			switch src[i] {
			case '\\':
				i += 2
				continue
			case '`':
				return i + 1
			case '$':
				if i+1 < n && src[i+1] == '{' {
					tmpl = append(tmpl, 0)
					return i + 2
				}
			}
			i++
		}
		return n
	}
	for i < n {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			end := strings.Index(string(src[i+2:]), "*/")
			if end < 0 {
				return toks
			}
			i += 2 + end + 2
		case c == '/' && regexOK():
			// A regular expression is a value, as a word is: a "/" after it divides.
			i = skipRegex(src, i)
			toks = append(toks, token{kind: 'w', text: "/re/"})
		case c == '"' || c == '\'':
			val, next := readString(src, i)
			toks = append(toks, token{kind: 's', text: val})
			i = next
		case c == '`':
			i = template(i + 1)
			toks = append(toks, token{kind: 'w', text: "`"})
		case c == '{':
			if len(tmpl) > 0 {
				tmpl[len(tmpl)-1]++
			}
			toks = append(toks, token{kind: 'p', text: "{"})
			i++
		case c == '}':
			if len(tmpl) > 0 && tmpl[len(tmpl)-1] == 0 {
				tmpl = tmpl[:len(tmpl)-1]
				i = template(i + 1)
				toks = append(toks, token{kind: 'w', text: "`"})
				continue
			}
			if len(tmpl) > 0 {
				tmpl[len(tmpl)-1]--
			}
			toks = append(toks, token{kind: 'p', text: "}"})
			i++
		case isWordByte(c):
			j := i
			for j < n && isWordByte(src[j]) {
				j++
			}
			toks = append(toks, token{kind: 'w', text: string(src[i:j])})
			i = j
		default:
			toks = append(toks, token{kind: 'p', text: string(c)})
			i++
		}
	}
	return toks
}

// readString reads a string literal that starts at i, and returns its value and the index
// after it. A line end ends a string that has no closing quote.
func readString(src []byte, i int) (string, int) {
	q := src[i]
	var b strings.Builder
	i++
	for i < len(src) {
		c := src[i]
		switch {
		case c == q:
			return b.String(), i + 1
		case c == '\n':
			return b.String(), i
		case c == '\\' && i+1 < len(src):
			b.WriteByte(src[i+1])
			i += 2
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String(), i
}

// skipRegex returns the index after a regular expression literal that starts at i, with
// its flags. A line end ends one that has no closing slash.
func skipRegex(src []byte, i int) int {
	i++
	class := false
	for i < len(src) {
		switch c := src[i]; {
		case c == '\\':
			i += 2
			continue
		case c == '\n':
			return i
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			i++
			for i < len(src) && isWordByte(src[i]) {
				i++
			}
			return i
		}
		i++
	}
	return i
}
