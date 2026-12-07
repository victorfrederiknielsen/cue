package initaudit

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/guard"
)

// DeniedFiles are repository paths that never enter a snapshot: secrets and local state.
var DeniedFiles = []string{
	"**/.env", "**/.env.*", "**/.dev.vars", "**/.dev.vars.*", "**/.wrangler/**", "**/.npmrc",
	"**/*.pem", "**/*.key", "**/*.p12", "**/*.pfx", "**/id_rsa", "**/id_rsa.*", "**/id_ed25519",
	"**/id_ed25519.*", "**/.netrc", "**/credentials.json",
}

// SettingsFiles are Claude Code settings that a run in the snapshot would load. They never
// enter a snapshot. The inventory reads them from the working tree instead.
var SettingsFiles = []string{"**/.claude/**", "**/.mcp.json"}

// CueFiles are cue's own files. cue writes them into the snapshot after it takes it, so
// a repository can never supply them, for example a forged .cue/facts.json.
var CueFiles = []string{".cue/**"}

// secretPatterns find secrets in file content. Each pattern is anchored to the shape of a
// real secret, so ordinary words such as "task-" do not match.
var secretPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{"a private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"an AWS access key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"a GitHub token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}\b`)},
	{"a GitHub token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`)},
	{"an API key (sk-)", regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{32,}`)},
	{"a Slack token", regexp.MustCompile(`\bxox[abpr]-[A-Za-z0-9-]{10,}`)},
}

// maxScan is how much of each file the secret scan reads.
const maxScan = 1 << 20

// Removed is a tracked file that cue left out of a snapshot, with the reason.
type Removed struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Snapshot is a copy of a repository's tracked files at HEAD, minus what cue removed.
type Snapshot struct {
	Dir     string    `json:"dir"`
	Head    string    `json:"head"`
	Branch  string    `json:"branch"`
	Files   []string  `json:"files"`
	Removed []Removed `json:"removed"`
}

// Tracked reports whether a path is tracked at HEAD, kept or removed.
func (s *Snapshot) Tracked(p string) bool {
	i := sort.SearchStrings(s.Files, p)
	if i < len(s.Files) && s.Files[i] == p {
		return true
	}
	for _, r := range s.Removed {
		if r.Path == p {
			return true
		}
	}
	return false
}

// TakeSnapshot copies the tracked files of repo at HEAD into dest, which must not exist.
// It leaves out symlinks, submodules, DeniedFiles, SettingsFiles, and files that match a
// secret pattern, and lists each one in Removed. It never reads the working tree.
func TakeSnapshot(repo, dest string) (*Snapshot, error) {
	if _, err := os.Stat(dest); err == nil {
		return nil, fmt.Errorf("%s exists", dest)
	}
	head, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("%s has no commit at HEAD: %w", repo, err)
	}
	branch, _ := git(repo, "rev-parse", "--abbrev-ref", "HEAD")
	s := &Snapshot{Dir: dest, Head: strings.TrimSpace(string(head)), Branch: strings.TrimSpace(string(branch))}

	tree, err := git(repo, "ls-tree", "-r", "-z", "--full-tree", "HEAD")
	if err != nil {
		return nil, err
	}
	keep := map[string]bool{}
	for _, entry := range strings.Split(strings.TrimRight(string(tree), "\x00"), "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		switch mode := strings.Fields(meta)[0]; {
		case mode == "120000":
			s.Removed = append(s.Removed, Removed{p, "a symlink"})
		case mode == "160000":
			s.Removed = append(s.Removed, Removed{p, "a submodule"})
		case matchAny(DeniedFiles, p):
			s.Removed = append(s.Removed, Removed{p, "a secret or local-state file"})
		case matchAny(SettingsFiles, p):
			s.Removed = append(s.Removed, Removed{p, "Claude Code settings"})
		case matchAny(CueFiles, p):
			s.Removed = append(s.Removed, Removed{p, "cue's own folder"})
		default:
			keep[p] = true
		}
	}

	if err := os.MkdirAll(dest, 0o700); err != nil {
		return nil, err
	}
	if err := extract(repo, dest, keep); err != nil {
		os.RemoveAll(dest)
		return nil, err
	}
	for p := range keep {
		if what := scanSecret(filepath.Join(dest, p)); what != "" {
			os.Remove(filepath.Join(dest, p))
			s.Removed = append(s.Removed, Removed{p, "holds " + what})
			continue
		}
		s.Files = append(s.Files, p)
	}
	sort.Strings(s.Files)
	sort.Slice(s.Removed, func(i, j int) bool { return s.Removed[i].Path < s.Removed[j].Path })
	return s, nil
}

// extract writes the files in keep from `git archive HEAD` into dest.
func extract(repo, dest string, keep map[string]bool) error {
	cmd := exec.Command("git", "-C", repo, "archive", "--format=tar", "HEAD")
	cmd.Env = gitEnv()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	tr := tar.NewReader(out)
	var werr error
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			werr = err
			break
		}
		if h.Typeflag != tar.TypeReg || !keep[h.Name] {
			continue
		}
		p := filepath.Join(dest, h.Name)
		if !strings.HasPrefix(p, filepath.Clean(dest)+string(filepath.Separator)) {
			werr = fmt.Errorf("archive path %q leaves the snapshot", h.Name)
			break
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			werr = err
			break
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			werr = err
			break
		}
		_, err = io.Copy(f, tr)
		f.Close()
		if err != nil {
			werr = err
			break
		}
	}
	io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil && werr == nil {
		werr = fmt.Errorf("git archive: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return werr
}

// scanSecret returns what kind of secret a file holds, or "".
func scanSecret(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, maxScan))
	for _, sp := range secretPatterns {
		if sp.re.Match(b) {
			return sp.name
		}
	}
	return ""
}

func matchAny(globs []string, p string) bool {
	for _, g := range globs {
		if guard.GlobMatch(g, p) {
			return true
		}
	}
	return false
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func gitEnv() []string {
	return append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}
