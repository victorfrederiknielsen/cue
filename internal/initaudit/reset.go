package initaudit

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ResetPlan is what cue init --reset removes for one repository.
type ResetPlan struct {
	Repo   string   `json:"repo"`
	Jobs   []string `json:"jobs"`   // jobs that cue init wrote; the daemon removes them
	Files  []string `json:"files"`  // files that cue wrote and nobody changed since
	Edited []string `json:"edited"` // files that cue wrote and you changed; kept unless forced
	Dirs   []string `json:"dirs"`   // cue's folders for the repository
}

// Empty reports whether there is nothing to reset.
func (p ResetPlan) Empty() bool {
	return len(p.Jobs)+len(p.Files)+len(p.Edited)+len(p.Dirs) == 0
}

// PlanReset lists what cue init wrote for repo, from its recorded decisions. A file whose
// content no longer matches the hash that cue recorded is listed as edited.
func PlanReset(repo, shareDir, initDir, jobsDir string) (ResetPlan, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return ResetPlan{}, err
	}
	slug := Slug(abs)
	p := ResetPlan{Repo: abs}
	repoDir := RepoDir(shareDir, slug)
	choices, err := LoadChoices(repoDir)
	if err != nil {
		return p, err
	}
	seen := map[string]bool{}
	for _, c := range choices {
		for path, sum := range c.Files {
			if seen[path] {
				continue
			}
			seen[path] = true
			if filepath.Dir(path) == filepath.Clean(jobsDir) && strings.HasSuffix(path, ".yaml") {
				p.Jobs = append(p.Jobs, strings.TrimSuffix(filepath.Base(path), ".yaml"))
			}
			cur := FileSum(path)
			switch {
			case cur == "":
				// Gone already.
			case cur == sum:
				p.Files = append(p.Files, path)
			default:
				p.Edited = append(p.Edited, path)
			}
		}
	}
	for _, d := range []string{repoDir, filepath.Join(initDir, slug)} {
		if _, err := os.Stat(d); err == nil {
			p.Dirs = append(p.Dirs, d)
		}
	}
	sort.Strings(p.Jobs)
	sort.Strings(p.Files)
	sort.Strings(p.Edited)
	return p, nil
}
