// Package runrec holds the records that describe what a run did, in a form that does not
// depend on one harness. It has no dependency on the store, the stats, or the harness.
package runrec

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Where says what the paths in a call are relative to. Both fields may be empty.
type Where struct {
	Root string // the worktree or the run folder
	Home string // the user's home folder
}

// Shape is the part of a tool call that is safe to keep: a program, a path class, a host,
// or a name. It never holds a flag, an argument, a URL, a header, or a search pattern.
// The field is unexported, so only NewShape makes a value.
type Shape struct{ s string }

// String returns the text of the shape. It is empty for a tool that has no shape.
func (s Shape) String() string { return s.s }

const (
	other        = "other"
	maxNameBytes = 64
	maxPathBytes = 128
)

// NewShape makes the shape of one tool call. main is the main field of the tool input: the
// command for a shell tool, the path for a file tool, the pattern for a search, the URL for
// a fetch, and the name for a skill.
func NewShape(tool, main string, w Where) Shape {
	main = clean(main)
	switch Tool(tool) {
	case "Bash":
		return Shape{shellShape(main)}
	case "Read", "Write", "Edit", "NotebookEdit":
		return Shape{pathShape(main, w)}
	case "Grep", "Glob":
		return Shape{"pattern"}
	case "WebFetch":
		return Shape{hostShape(main)}
	case "Skill":
		return Shape{nameShape(main)}
	}
	return Shape{}
}

// Tool returns the tool name when it follows the character rule and the length limit, and
// "other" when it does not.
func Tool(name string) string {
	name = clean(name)
	if name == "" || !validPart(name) || len(name) > maxNameBytes {
		return other
	}
	return name
}

func shellShape(command string) string {
	head := CallHead(command)
	if head == "" {
		return ""
	}
	if len(head) > maxNameBytes {
		return other
	}
	for _, f := range strings.Fields(head) {
		if !validPart(f) {
			return other
		}
	}
	return head
}

func pathShape(p string, w Where) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		p = filepath.Clean(p)
		if w.Root != "" {
			if rel, ok := under(p, w.Root); ok {
				return relShape(rel)
			}
		}
		for _, t := range []string{os.TempDir(), "/tmp"} {
			if _, ok := under(p, t); ok {
				return "/tmp"
			}
		}
		if w.Home != "" {
			if _, ok := under(p, w.Home); ok {
				return "~"
			}
		}
		return other
	}
	return relShape(p)
}

// relShape checks a relative path: each part follows the character rule, and the whole
// path is short.
func relShape(p string) string {
	if p == "" || len(p) > maxPathBytes {
		return other
	}
	for _, part := range strings.Split(p, "/") {
		if part != "" && !validPart(part) {
			return other
		}
	}
	return p
}

func hostShape(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return other
	}
	if len(u.Host) > maxNameBytes || !validPart(u.Host) {
		return other
	}
	return u.Host
}

func nameShape(name string) string {
	if name == "" {
		return ""
	}
	if len(name) > maxNameBytes || !validPart(name) {
		return other
	}
	return name
}

// under reports whether p is dir or a path inside dir, and gives the path relative to dir.
func under(p, dir string) (string, bool) {
	dir = filepath.Clean(dir)
	if p == dir {
		return ".", true
	}
	if dir == "/" {
		return strings.TrimPrefix(p, "/"), true
	}
	if rest, ok := strings.CutPrefix(p, dir+"/"); ok {
		return rest, true
	}
	return "", false
}

// validPart reports whether s holds only the characters [A-Za-z0-9_.:/-].
func validPart(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_', c == '.', c == ':', c == '/', c == '-':
		default:
			return false
		}
	}
	return true
}

// clean removes control characters (terminal escapes among them), keeping newlines and tabs.
func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CallHead is the program of a command, with its subcommand for a program that has
// subcommands: "git commit", "curl", or a path as it is.
func CallHead(call string) string {
	f := strings.Fields(call)
	switch {
	case len(f) == 0:
		return ""
	case len(f) >= 2 && subcommands[f[0]] && !strings.HasPrefix(f[1], "-"):
		return f[0] + " " + f[1]
	}
	return f[0]
}

var subcommands = map[string]bool{"git": true, "go": true, "gh": true, "cue": true, "npm": true, "docker": true, "kubectl": true, "cargo": true, "make": true}
