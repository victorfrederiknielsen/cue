package guard

import (
	"errors"
	"strings"
)

// Redirect is one file redirect of a command.
type Redirect struct {
	Target string
	Write  bool
}

// Segment is one simple command from a Bash command line.
type Segment struct {
	Words     []string   // the command and its arguments, unquoted
	Redirects []Redirect // file redirects
	Raw       string
}

var errUnsafe = errors.New("unsafe shell syntax: command substitution")

// Variables a command may expand. Every other $ is refused, so a call cannot print or
// pass on an environment value.
var allowedVars = map[string]bool{"CUE_INPUT": true, "CUE_RUN_ID": true, "CUE_JOB": true, "TMPDIR": true}

// SplitCommand splits a command line on ;, &&, ||, |, & and newlines, and parses each
// part into words the way the shell would. It skips comments, and refuses command
// substitution, subshells, heredocs, process substitution, variable expansion other
// than allowedVars, $'...' and $"..." quoting, and assignments in front of a command. It
// also refuses each expansion of bash and zsh that would change a word after the guard
// checks it (expansionError): globs, brace lists, a tilde other than ~/, and zsh's =cmd
// and <n-m>.
func SplitCommand(cmd string) ([]Segment, error) {
	var segs []Segment
	var words []string
	var redirects []Redirect
	// cur holds the word as the command gets it. bare holds the same word with each
	// quoted or escaped rune as 0, so that only the unquoted runes can be expansions.
	var cur, bare strings.Builder
	inWord := false
	expectRedirect := false
	redirectWrite := false
	start := 0
	quoted := func(s string) {
		cur.WriteString(s)
		for range s {
			bare.WriteByte(0)
		}
	}

	flushWord := func() error {
		if !inWord {
			return nil
		}
		w, b := cur.String(), bare.String()
		cur.Reset()
		bare.Reset()
		inWord = false
		if err := expansionError(w, b); err != nil {
			return err
		}
		if expectRedirect {
			if w == "" || strings.ContainsAny(w, "$*?[") || strings.HasPrefix(w, "~") && !strings.HasPrefix(w, "~/") ||
				strings.HasPrefix(b, "!") {
				return errors.New("redirect target " + w + " is refused: use a plain path")
			}
			redirects = append(redirects, Redirect{Target: w, Write: redirectWrite})
			expectRedirect = false
			return nil
		}
		words = append(words, w)
		return nil
	}
	flushSeg := func(end int) error {
		if err := flushWord(); err != nil {
			return err
		}
		if expectRedirect {
			return errors.New("redirect without a target")
		}
		if len(words) == 0 && len(redirects) > 0 {
			return errors.New("a redirect without a command is refused")
		}
		if len(words) > 0 {
			if strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "=") {
				return errors.New("variable assignment before a command is refused")
			}
			segs = append(segs, Segment{Words: words, Redirects: redirects, Raw: strings.TrimSpace(cmd[start:end])})
		}
		words, redirects = nil, nil
		return nil
	}

	rs := []rune(cmd)
	byteAt := func(i int) int { return len(string(rs[:i])) }
	// variable checks $NAME at rs[i] (rs[i] == '$') and returns the index of its last rune.
	// inDQ is true inside double quotes. A $ that starts no name is a literal only before a
	// blank, the end of the command, an operator, or the closing double quote; every other
	// rune after it is refused, because bash or zsh reads it as an expansion: $'...',
	// $"...", $[...], and zsh's $~name, $=name, $^name, and $+name.
	variable := func(i int, inDQ bool) (int, error) {
		if i+1 >= len(rs) {
			return i, nil // a lone $ is a literal
		}
		n := rs[i+1]
		if n == '(' {
			return 0, errUnsafe
		}
		if n == '{' {
			return 0, errors.New("${...} expansion is refused")
		}
		j := i + 1
		for j < len(rs) && (rs[j] == '_' || rs[j] >= 'A' && rs[j] <= 'Z' || rs[j] >= 'a' && rs[j] <= 'z' || rs[j] >= '0' && rs[j] <= '9' && j > i+1) {
			j++
		}
		name := string(rs[i+1 : j])
		if name == "" {
			if strings.ContainsRune("?#@*!$-0123456789", n) {
				return 0, errors.New("special parameter $" + string(n) + " is refused")
			}
			if !inDQ && (n == '\'' || n == '"') {
				return 0, errors.New("$" + string(n) + "..." + string(n) + " quoting is refused: use plain quotes")
			}
			if n == ' ' || n == '\t' || n == '\n' || inDQ && n == '"' || !inDQ && strings.ContainsRune(";&|<>", n) {
				return i, nil
			}
			return 0, errors.New("$" + string(n) + " is refused: a $ must start an allowed variable or stand alone")
		}
		if !allowedVars[name] {
			return 0, errors.New("$" + name + " is refused: commands may expand only $" + strings.Join(sortedVars(), ", $"))
		}
		return j - 1, nil
	}

	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '#' && !inWord:
			// A comment runs to the end of the line, as in bash.
			for i+1 < len(rs) && rs[i+1] != '\n' {
				i++
			}
		case c == '\\':
			if i+1 < len(rs) {
				if rs[i+1] == '\n' {
					i++
					continue
				}
				quoted(string(rs[i+1]))
				inWord = true
				i++
			}
		case c == '\'':
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				j++
			}
			if j >= len(rs) {
				return nil, errors.New("unclosed single quote")
			}
			quoted(string(rs[i+1 : j]))
			inWord = true
			i = j
		case c == '"':
			j := i + 1
			var b strings.Builder
			for j < len(rs) && rs[j] != '"' {
				switch {
				case rs[j] == '\\' && j+1 < len(rs):
					if strings.ContainsRune("\"\\$`\n", rs[j+1]) {
						if rs[j+1] != '\n' {
							b.WriteRune(rs[j+1])
						}
					} else {
						b.WriteRune('\\')
						b.WriteRune(rs[j+1])
					}
					j += 2
					continue
				case rs[j] == '`':
					return nil, errUnsafe
				case rs[j] == '$':
					end, err := variable(j, true)
					if err != nil {
						return nil, err
					}
					b.WriteString(string(rs[j : end+1]))
					j = end + 1
					continue
				}
				b.WriteRune(rs[j])
				j++
			}
			if j >= len(rs) {
				return nil, errors.New("unclosed double quote")
			}
			quoted(b.String())
			inWord = true
			i = j
		case c == '`':
			return nil, errUnsafe
		case c == '$':
			end, err := variable(i, false)
			if err != nil {
				return nil, err
			}
			// The value of an allowed variable is a path that cue sets; it counts as quoted.
			quoted(string(rs[i : end+1]))
			inWord = true
			i = end
		case c == '(' || c == ')' || c == '{' && !inWord:
			return nil, errors.New("subshells and groups are refused")
		case c == '<':
			if i+1 < len(rs) && (rs[i+1] == '<' || rs[i+1] == '(' || rs[i+1] == '>' || rs[i+1] == '&') {
				return nil, errors.New("heredocs, here-strings, and descriptor tricks are refused")
			}
			if inWord && !isDigits(cur.String()) {
				return nil, errors.New("a < inside a word is refused: zsh reads <n-m> as a pattern; put a blank before a redirect")
			}
			if err := flushWord(); err != nil {
				return nil, err
			}
			expectRedirect, redirectWrite = true, false
		case c == '>':
			if i+1 < len(rs) && rs[i+1] == '(' {
				return nil, errors.New("process substitution is refused")
			}
			// "2>&1" and ">&2" duplicate a descriptor and write no file.
			if inWord && isDigits(cur.String()) {
				cur.Reset()
				bare.Reset()
				inWord = false
			} else if err := flushWord(); err != nil {
				return nil, err
			}
			if i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '|') {
				i++
			}
			if i+1 < len(rs) && rs[i+1] == '&' {
				i++
				k := i + 1
				for k < len(rs) && (rs[k] >= '0' && rs[k] <= '9' || rs[k] == '-') {
					k++
				}
				if k > i+1 && (k >= len(rs) || strings.ContainsRune(" \t\n;&|", rs[k])) {
					i = k - 1
					continue
				}
				// ">& word" writes stdout and stderr to the file word.
			}
			expectRedirect, redirectWrite = true, true
		case c == '&' && i+1 < len(rs) && rs[i+1] == '>':
			// "&>" and "&>>" write stdout and stderr to a file.
			if err := flushWord(); err != nil {
				return nil, err
			}
			i++
			if i+1 < len(rs) && rs[i+1] == '>' {
				i++
			}
			expectRedirect, redirectWrite = true, true
		case c == ';' || c == '\n':
			if err := flushSeg(byteAt(i)); err != nil {
				return nil, err
			}
			start = byteAt(i + 1)
		case c == '&' || c == '|':
			if err := flushSeg(byteAt(i)); err != nil {
				return nil, err
			}
			if i+1 < len(rs) && (rs[i+1] == c || c == '|' && rs[i+1] == '&') {
				i++
			}
			start = byteAt(i + 1)
		case c == ' ' || c == '\t':
			if err := flushWord(); err != nil {
				return nil, err
			}
		default:
			cur.WriteRune(c)
			bare.WriteRune(c)
			inWord = true
		}
	}
	if err := flushSeg(len(cmd)); err != nil {
		return nil, err
	}
	for _, s := range segs {
		switch s.Words[0] {
		case "eval", "source", ".", "exec", "command", "builtin", "env", "nohup", "xargs", "time", "nice", "timeout", "sudo", "doas":
			return nil, errors.New(s.Words[0] + " is refused: it runs another command")
		}
	}
	return segs, nil
}

// expansionError returns a refusal when the unquoted part of a word asks bash or zsh for an
// expansion that changes the word after the guard checks it. word is the word as the
// command gets it; bare is the same word with each quoted rune as 0. It refuses:
//   - the glob characters *, ?, and [;
//   - a brace list, {a,b} or {a..b};
//   - a tilde at the start of the word that is not ~ or ~/ (~user, ~+, ~-, ~1);
//   - a tilde after = or : (bash expands it in a word that looks like an assignment);
//   - zsh's =cmd at the start of the word, which zsh replaces with the path of cmd.
func expansionError(word, bare string) error {
	if strings.ContainsAny(bare, "*?[") {
		return errors.New(word + ": unquoted * ? and [ are refused, because the shell expands them: quote the word, or name each file")
	}
	if open, end := strings.IndexByte(bare, '{'), strings.LastIndexByte(bare, '}'); open >= 0 && end > open {
		if in := bare[open+1 : end]; strings.Contains(in, ",") || strings.Contains(in, "..") {
			return errors.New(word + ": brace lists are refused, because the shell expands them: write each word")
		}
	}
	for k := 0; k < len(bare); k++ {
		if bare[k] != '~' {
			continue
		}
		if k == 0 && (len(bare) == 1 || bare[1] == '/') {
			continue
		}
		if k == 0 || bare[k-1] == '=' || bare[k-1] == ':' {
			return errors.New(word + ": this ~ is refused, because the shell expands it: write ~/ at the start of the word, or the full path")
		}
	}
	if len(bare) > 1 && bare[0] == '=' {
		return errors.New(word + ": a word that starts with = is refused, because zsh replaces it with the path of a command")
	}
	return nil
}

func sortedVars() []string {
	return []string{"CUE_INPUT", "CUE_JOB", "CUE_RUN_ID", "TMPDIR"}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// hasPrefixWords reports whether words start with the words of prefix.
func hasPrefixWords(words []string, prefix string) bool {
	p := strings.Fields(prefix)
	if len(p) == 0 || len(words) < len(p) {
		return false
	}
	for i := range p {
		if words[i] != p[i] {
			return false
		}
	}
	return true
}
