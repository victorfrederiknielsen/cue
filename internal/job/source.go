package job

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SourcePrefix starts each header line of a rendered job file (cue job render).
const SourcePrefix = "# source "

// SumPrefix starts the hash on a header line.
const SumPrefix = "sha256:"

// Source is one line of the header of a rendered job file: a file that the render read,
// as a path relative to the folder of the job file, and the SHA-256 of its content.
type Source struct {
	Path string
	Sum  string
}

// HashFile returns the hex SHA-256 of a file.
func HashFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// Header formats the header lines of a rendered job file, one for each source.
func Header(sources []Source) string {
	var b strings.Builder
	for _, s := range sources {
		b.WriteString(SourcePrefix + s.Path + " " + SumPrefix + s.Sum + "\n")
	}
	return b.String()
}

// ParseHeader reads the leading "# source" lines of a job file. It stops at the first
// line that is not one. A job file that a person wrote has no such line.
func ParseHeader(raw []byte) []Source {
	var out []Source
	for _, line := range strings.Split(string(raw), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), SourcePrefix)
		if !ok {
			break
		}
		i := strings.LastIndex(rest, " "+SumPrefix)
		if i <= 0 {
			break
		}
		out = append(out, Source{Path: rest[:i], Sum: rest[i+1+len(SumPrefix):]})
	}
	return out
}

// SourceChanged reads the header of a job file and hashes each file that it lists. It
// runs no job code. has is false when the job file has no header. changed is the first
// listed path whose file is missing or has another hash, or "".
func SourceChanged(jobFile string) (has bool, changed string, err error) {
	raw, err := readHead(jobFile)
	if err != nil {
		return false, "", err
	}
	has, changed = SourceChangedIn(raw, filepath.Dir(jobFile))
	return has, changed, nil
}

// SourceChangedIn is SourceChanged for the bytes of a job file whose folder is dir: it reads
// the header from raw, and hashes each file that it lists.
func SourceChangedIn(raw []byte, dir string) (has bool, changed string) {
	sources := ParseHeader(raw)
	for _, s := range sources {
		sum, err := HashFile(filepath.Join(dir, s.Path))
		if err != nil || sum != s.Sum {
			return true, s.Path
		}
	}
	return len(sources) > 0, ""
}

// SourceKey returns the current hashes of the files that the header of a job file lists,
// as text, or "" when the job file has no header. The gate's types cache adds it to its key.
func SourceKey(jobFile string) string {
	raw, err := readHead(jobFile)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(jobFile)
	var b strings.Builder
	for _, s := range ParseHeader(raw) {
		sum, _ := HashFile(filepath.Join(dir, s.Path))
		b.WriteString(s.Path + "\x00" + sum + "\x00")
	}
	return b.String()
}

// readHead reads the start of a job file: the header is at most a few KiB.
func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	// Drop a cut last line, so that a long header cannot give a wrong path.
	if n == len(buf) {
		if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
			n = i + 1
		}
	}
	return buf[:n], nil
}
