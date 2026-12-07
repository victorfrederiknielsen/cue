package initaudit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Board is what a screen shows of an audit: the grid of units and steps, and each
// suggestion with the user's decision on it.
type Board struct {
	Units    []string
	Cells    map[string]map[string]string // unit -> step -> state
	Rows     []Row
	Rejected []Rejected
	Ideas    []Record
	// Ask is set when tracker rows wait for your answer to the tracker question: cue
	// could not ask GitHub, and you have not answered github or none.
	Ask bool
}

// Row is one suggestion of a board.
type Row struct {
	Key    string // recipe:unit
	Record Record
	Recipe Recipe
	Choice Choice
	// State is new, declined, written, or edited: written, and you changed a file. A
	// tracker row is waits while the tracker question is open, and untracked when you
	// answered none.
	State string
	// Before is set on a new row that you declined for an older version of the recipe.
	Before bool
}

// NewBoard builds the board of the findings so far, with the decisions of the repository
// and cue's facts about it.
func NewBoard(fs *Findings, choices Choices, facts *Facts) Board {
	b := Board{Units: fs.Units(), Cells: map[string]map[string]string{}, Rejected: fs.Rejected, Ideas: fs.Of("idea")}
	tracker := TrackerAnswer(facts, choices)
	for _, r := range fs.Of("step") {
		if b.Cells[r.Unit] == nil {
			b.Cells[r.Unit] = map[string]string{}
		}
		b.Cells[r.Unit][r.Step] = r.State
	}
	for _, r := range fs.Of("suggestion") {
		key := r.Recipe + ":" + r.Unit
		rc := Recipes[r.Recipe]
		row := Row{Key: key, Record: r, Recipe: rc, Choice: choices[key], State: "new"}
		switch c := choices[key]; c.Decision {
		case "declined":
			if c.Recipe >= rc.Version {
				row.State = "declined"
			} else {
				row.Before = true
			}
		case "written":
			row.State = "written"
			if len(c.Edited()) > 0 {
				row.State = "edited"
			}
		}
		if rc.Tracker && row.State == "new" {
			switch tracker {
			case "":
				row.State, b.Ask = "waits", true
			case "none":
				row.State = "untracked"
			}
		}
		b.Rows = append(b.Rows, row)
	}
	return b
}

// OnRow reports whether a unit's row carries a step. The repo row carries only RepoSteps.
func OnRow(unit, step string) bool {
	return unit != RepoUnit || slices.Contains(RepoSteps, step)
}

// Hidden reports whether a list hides a row unless you filter for it: you declined it,
// or you answered that the repository has no tracker.
func (r Row) Hidden() bool { return r.State == "declined" || r.State == "untracked" }

// Count returns the number of rows of a unit that a list shows.
func (b Board) Count(unit string) int {
	n := 0
	for _, r := range b.Rows {
		if r.Record.Unit == unit && !r.Hidden() {
			n++
		}
	}
	return n
}

// Waiting returns the keys of the rows that wait for the tracker answer.
func (b Board) Waiting() []string {
	var out []string
	for _, r := range b.Rows {
		if r.State == "waits" {
			out = append(out, r.Key)
		}
	}
	return out
}

// Decline records that you do not want a suggestion. It keeps the files of an earlier
// write, so that --reset still knows them.
func (c Choices) Decline(key string, rc Recipe) {
	c[key] = Choice{Key: key, Decision: "declined", Recipe: rc.Version, Files: c[key].Files, At: time.Now().UTC()}
}

// Restore puts a declined suggestion back in the list as new. It writes and deletes no file.
func (c Choices) Restore(key string) {
	ch := c[key]
	if ch.Decision != "declined" {
		return
	}
	if len(ch.Files) == 0 {
		delete(c, key)
		return
	}
	c[key] = Choice{Key: key, Files: ch.Files, At: time.Now().UTC()}
}

// WriteDraft writes the files of a draft and records the decision. It fills the mirror
// first when the draft reads one. It returns a note when cue wrote no hook.
func (c Choices) WriteDraft(w *Workspace, d *Draft, r Record) (string, error) {
	if d.Source.Kind == "mirror" {
		if err := EnsureMirror(w.Repo, d.Source.Git, r.Params["branch"]); err != nil {
			return "", fmt.Errorf("the mirror: %w", err)
		}
	}
	sums, err := d.Write(c[d.Key])
	if err != nil {
		return "", err
	}
	c[d.Key] = Choice{Key: d.Key, Decision: "written", Recipe: d.Recipe.Version, Files: sums, At: time.Now().UTC()}
	if d.Hook != nil && d.Hook.Blocked != "" {
		return fmt.Sprintf("%s, so cue wrote no hook. Add this to each of post-commit, post-merge, and post-rewrite:\n    ( git push --force --quiet '%s' '+refs/heads/%s:refs/heads/%s' >/dev/null 2>&1 & )",
			d.Hook.Blocked, d.Source.Git, r.Params["branch"], r.Params["branch"]), nil
	}
	return "", nil
}

// Forget removes the files that cue wrote for a written suggestion and puts it back in the
// list as new. It keeps a file that you changed, a file that another written suggestion
// uses, and the shared files: the kit and the gate library. The daemon removes the job.
// It returns the files that it kept because you changed them.
func (c Choices) Forget(key string) []string {
	ch, ok := c[key]
	if !ok || ch.Decision != "written" {
		return nil
	}
	used := map[string]bool{}
	for k, o := range c {
		if k != key && o.Decision == "written" {
			for p := range o.Files {
				used[p] = true
			}
		}
	}
	var kept []string
	for p, sum := range ch.Files {
		switch cur := FileSum(p); {
		case used[p] || strings.Contains(p, string(filepath.Separator)+".cue"+string(filepath.Separator)) || filepath.Base(p) == "init-lib.ts":
		case cur == "":
		case cur != sum:
			kept = append(kept, p)
		default:
			os.Remove(p)
			// The skill's folder holds only its SKILL.md.
			if filepath.Base(p) == "SKILL.md" {
				os.Remove(filepath.Dir(p))
			}
		}
	}
	delete(c, key)
	slices.Sort(kept)
	return kept
}
