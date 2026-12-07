package initaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// RepoDir holds what cue init keeps for one repository across audits: the decisions, the
// deploy marks, the mirror, and the cwd of the jobs it wrote.
func RepoDir(shareDir, slug string) string { return filepath.Join(shareDir, "repos", slug) }

// Choice is the user's decision on one suggestion, with the hash of each file that cue
// wrote for it, so a second init can tell a hand edit from its own file.
type Choice struct {
	Key      string            `json:"key"`      // recipe:unit
	Decision string            `json:"decision"` // written or declined
	Recipe   int               `json:"recipe_version"`
	Files    map[string]string `json:"files,omitempty"` // path -> sha256
	At       time.Time         `json:"at"`
}

// Choices are the decisions for one repository, by key.
type Choices map[string]Choice

// LoadChoices reads the decisions of a repository. A missing file is no decisions.
func LoadChoices(repoDir string) (Choices, error) {
	c := Choices{}
	b, err := os.ReadFile(filepath.Join(repoDir, "choices.json"))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	return c, json.Unmarshal(b, &c)
}

// Save writes the decisions of a repository.
func (c Choices) Save(repoDir string) error {
	return writeJSON(filepath.Join(repoDir, "choices.json"), c)
}

// Edited returns the files of a choice whose content differs from what cue wrote.
func (ch Choice) Edited() []string {
	var out []string
	for p, sum := range ch.Files {
		if FileSum(p) != sum {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// FileSum returns the sha256 of a file, or "" when it cannot be read.
func FileSum(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Mark records the commit of a unit that production runs. Only the user writes one.
type Mark struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
	By     string    `json:"by"` // cli or inbox
}

// LoadMarks reads the deploy marks of a repository, by unit.
func LoadMarks(repoDir string) (map[string]Mark, error) {
	m := map[string]Mark{}
	b, err := os.ReadFile(filepath.Join(repoDir, "marks.json"))
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	return m, json.Unmarshal(b, &m)
}

// ResolveCommit returns the full hash of a commit in repo.
func ResolveCommit(repo, ref string) (string, error) {
	out, err := git(repo, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s is not a commit in %s", ref, repo)
	}
	return string(out[:40]), nil
}

// SetMark records that production runs commit for unit.
func SetMark(repoDir, unit, commit, by string) error {
	if !slugRe.MatchString(unit) {
		return fmt.Errorf("unit %q is not a slug", unit)
	}
	if !shaRe.MatchString(commit) {
		return fmt.Errorf("%q is not a full commit hash", commit)
	}
	m, err := LoadMarks(repoDir)
	if err != nil {
		return err
	}
	m[unit] = Mark{Commit: commit, At: time.Now().UTC(), By: by}
	return writeJSON(filepath.Join(repoDir, "marks.json"), m)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
