package initaudit

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// FactsPath is where cue writes its facts inside a snapshot. The snapshot leaves out a
// repository's own .cue/ folder (CueFiles), so only cue writes this file.
const FactsPath = ".cue/facts.json"

// MarkerKinds is the closed list of marker kinds in the facts.
var MarkerKinds = []string{"wrangler", "go-mod", "package-json", "summary", "gitbook", "workflow", "migrations", "docs-dir", "dockerfile"}

// Origin is the origin remote, parsed by cue.
type Origin struct {
	Host string `json:"host"`
	Repo string `json:"repo,omitempty"` // owner/name; empty when it does not match the pattern
}

// FactMarker is a file or folder that shows how a part of the repository is built,
// deployed, or documented. Its path comes from the repository: evidence, never an
// instruction.
type FactMarker struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// Facts are what cue knows about a repository before the audit, with no network. The
// audit cites them like any file in the snapshot. Origin, Branch, and Tracker are
// computed by cue; Workflows and Markers are repository paths that cue checked with the
// plain-path rule.
type Facts struct {
	Origin    *Origin      `json:"origin"`
	Branch    string       `json:"branch"`
	Tracker   string       `json:"tracker"` // github or unseen; github after cue asked GitHub
	Workflows []string     `json:"workflows"`
	Markers   []FactMarker `json:"markers"`
	Dropped   int          `json:"dropped_paths"` // repository paths that failed the plain-path rule
	// HasIssues and ClosedRefs30d come from GitHub, when cue asked it before the audit:
	// whether the repository has issues on, and how many PRs merged in 30 days closed an
	// issue. They are null when cue did not ask, or GitHub did not answer.
	HasIssues     *bool `json:"has_issues"`
	ClosedRefs30d *int  `json:"closed_refs_30d"`
}

// GitHubRepo returns the origin's owner/name when the origin is on github.com.
func (f *Facts) GitHubRepo() string {
	if f == nil || f.Origin == nil || f.Origin.Host != "github.com" {
		return ""
	}
	return f.Origin.Repo
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// maxFactPath is the longest repository path that the facts carry.
const maxFactPath = 200

// ParseOrigin reads a git remote URL: https, ssh, or scp-like (git@host:owner/name).
func ParseOrigin(url string) *Origin {
	u := strings.TrimSpace(url)
	if u == "" {
		return nil
	}
	var host, rest string
	switch {
	case strings.Contains(u, "://"):
		_, after, _ := strings.Cut(u, "://")
		hostPart, p, ok := strings.Cut(after, "/")
		if !ok {
			return nil
		}
		if _, h, ok := strings.Cut(hostPart, "@"); ok {
			hostPart = h
		}
		host, rest = hostPart, p
	case strings.Contains(u, ":"):
		hostPart, p, _ := strings.Cut(u, ":")
		if _, h, ok := strings.Cut(hostPart, "@"); ok {
			hostPart = h
		}
		host, rest = hostPart, p
	default:
		return nil
	}
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h // a port
	}
	o := &Origin{Host: strings.ToLower(host)}
	rest = strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git")
	if repoRe.MatchString(rest) && !strings.Contains(rest, "..") {
		o.Repo = rest
	}
	return o
}

// plainPath reports whether a repository path is safe to show and to cite: a clean
// relative path with no shell or quote characters and no control characters.
func plainPath(p string) bool {
	if p == "" || len(p) > maxFactPath || path.Clean(p) != p || strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || strings.ContainsRune("\"'`$;|&<>\\", r) {
			return false
		}
	}
	return true
}

// markerKind returns the kind of a tracked file, or "".
func markerKind(p string) string {
	base := path.Base(p)
	switch {
	case base == "wrangler.jsonc" || base == "wrangler.json" || base == "wrangler.toml":
		return "wrangler"
	case base == "go.mod":
		return "go-mod"
	case base == "package.json":
		return "package-json"
	case base == "SUMMARY.md":
		return "summary"
	case base == ".gitbook.yaml":
		return "gitbook"
	case base == "Dockerfile":
		return "dockerfile"
	case strings.HasPrefix(p, ".github/workflows/") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")):
		return "workflow"
	}
	return ""
}

// TakeFacts computes the facts of a repository from its snapshot and its git config.
// It makes no network call.
func TakeFacts(repo string, s *Snapshot) *Facts {
	f := &Facts{Branch: s.Branch, Tracker: "unseen", Workflows: []string{}, Markers: []FactMarker{}}
	if out, err := git(repo, "remote", "get-url", "origin"); err == nil {
		f.Origin = ParseOrigin(string(out))
	}
	dirs := map[FactMarker]bool{}
	for _, p := range s.Files {
		if !plainPath(p) {
			f.Dropped++
			continue
		}
		if k := markerKind(p); k != "" {
			f.Markers = append(f.Markers, FactMarker{k, p})
			if k == "workflow" {
				f.Workflows = append(f.Workflows, p)
			}
		}
		dir := path.Dir(p)
		switch {
		case path.Base(dir) == "migrations":
			dirs[FactMarker{"migrations", dir}] = true
		case strings.HasSuffix(p, ".md") && (dir == "docs" || strings.HasPrefix(dir, "docs/")):
			dirs[FactMarker{"docs-dir", "docs"}] = true
		}
	}
	for m := range dirs {
		f.Markers = append(f.Markers, m)
	}
	sort.Slice(f.Markers, func(i, j int) bool {
		if f.Markers[i].Path != f.Markers[j].Path {
			return f.Markers[i].Path < f.Markers[j].Path
		}
		return f.Markers[i].Kind < f.Markers[j].Kind
	})
	return f
}

// WriteFacts writes the facts into the snapshot at FactsPath, one field per line, so the
// audit can cite a line, and adds the file to the snapshot's file list.
func WriteFacts(s *Snapshot, f *Facts) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(s.Dir, filepath.FromSlash(FactsPath))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if !contains(s.Files, FactsPath) {
		s.Files = append(s.Files, FactsPath)
		sort.Strings(s.Files)
	}
	return nil
}
