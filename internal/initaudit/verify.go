package initaudit

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxQuote is the longest quote, in characters, that evidence may cite.
const MaxQuote = 120

func checkEvidence(e Evidence, files map[string]bool, read func(string) []string) string {
	p := path.Clean(e.Path)
	if p != e.Path || strings.HasPrefix(p, "../") || path.IsAbs(p) {
		return fmt.Sprintf("evidence path %q is not a clean path in the repository", e.Path)
	}
	if !files[p] {
		return fmt.Sprintf("evidence path %q is not in the snapshot", e.Path)
	}
	if utf8.RuneCountInString(e.Quote) > MaxQuote {
		return fmt.Sprintf("the quote at %s:%d is longer than %d characters", e.Path, e.Line, MaxQuote)
	}
	if strings.IndexFunc(e.Quote, unicode.IsControl) >= 0 {
		return fmt.Sprintf("the quote at %s:%d has control characters", e.Path, e.Line)
	}
	ls := read(p)
	if e.Line > len(ls) {
		return fmt.Sprintf("%s has %d lines, not %d", e.Path, len(ls), e.Line)
	}
	if !strings.Contains(ls[e.Line-1], e.Quote) {
		return fmt.Sprintf("%s:%d does not hold the quote", e.Path, e.Line)
	}
	return ""
}

func readLines(p string) []string {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxScan)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}
