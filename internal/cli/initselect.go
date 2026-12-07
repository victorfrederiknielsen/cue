package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/initaudit"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// shownFile records the drafts that --show printed, so --select writes only what the user saw.
func shownFile(repoDir string) string { return filepath.Join(repoDir, "shown.json") }

func loadShown(repoDir string) map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(shownFile(repoDir))
	json.Unmarshal(b, &m)
	return m
}

// cmdInitChoose runs --show, --select, and --decline on the latest audit of a folder.
func cmdInitChoose(repo, action string, keys []string) int {
	w, fs, err := initaudit.LatestWorkspace(repo, paths.InitDir())
	if err != nil {
		return fail(err)
	}
	repoDir := initaudit.RepoDir(paths.ShareDir(), w.Slug)
	choices, err := initaudit.LoadChoices(repoDir)
	if err != nil {
		return fail(err)
	}
	shown := loadShown(repoDir)
	bad := 0
	if action == "tracker" {
		if w.Facts.GitHubRepo() == "" {
			return fail(fmt.Errorf("the origin of %s is not a repository on github.com, so it has no tracker recipes", repo))
		}
		if err := choices.AnswerTracker(strings.Join(keys, "")); err != nil {
			return fail(err)
		}
		if err := choices.Save(repoDir); err != nil {
			return fail(err)
		}
		fmt.Printf("The tracker of %s is %s.\n", w.Slug, choices[initaudit.TrackerKey].Decision)
		return 0
	}
	tracker := initaudit.TrackerAnswer(w.Facts, choices)
	for _, key := range keys {
		r, ok := fs.Suggestion(key)
		if !ok {
			fmt.Printf("✗ %s is not a suggestion of the last audit\n", key)
			bad++
			continue
		}
		switch action {
		case "decline":
			choices.Decline(key, initaudit.Recipes[r.Recipe])
			fmt.Printf("Declined %s. A second cue init does not offer it again.\n", key)
			continue
		}
		d, err := initaudit.Render(w, r, paths.ShareDir(), paths.JobsDir(), w.Taints())
		if err != nil {
			fmt.Printf("✗ %s: %v\n", key, err)
			bad++
			continue
		}
		switch action {
		case "show":
			printDraft(d, r, choices[key])
			shown[key] = d.Sum
		case "select":
			if d.Recipe.Tracker && tracker != "github" {
				fmt.Printf("✗ %s reads GitHub: answer the tracker question first, with cue init %s --tracker github\n", key, repo)
				bad++
				continue
			}
			if shown[key] != d.Sum {
				fmt.Printf("✗ %s: run cue init %s --show %s first; --select writes only a draft that you saw\n", key, repo, key)
				bad++
				continue
			}
			note, err := choices.WriteDraft(w, d, r)
			if err != nil {
				fmt.Printf("✗ %s: %v\n", key, err)
				bad++
				continue
			}
			fmt.Printf("✓ wrote job:%s (paused)\n", d.Job)
			if note != "" {
				fmt.Println("  " + note)
			}
			fmt.Printf("  next: cue validate job:%s, then cue resume job:%s\n", d.Job, d.Job)
		}
	}
	if err := choices.Save(repoDir); err != nil {
		return fail(err)
	}
	b, _ := json.MarshalIndent(shown, "", "  ")
	os.WriteFile(shownFile(repoDir), b, 0o600)
	return boolExit(bad == 0)
}

// printDraft prints what a job does, when it fires, what it reads and refuses, its
// evidence, and every file that --select would write.
func printDraft(d *initaudit.Draft, r initaudit.Record, prev initaudit.Choice) {
	for _, l := range initaudit.DraftLines(d, r, prev) {
		fmt.Println(l)
	}
	fmt.Println()
}

// cmdMark records that production runs a commit of a unit: cue mark deployed <folder> <unit> [<commit>].
func cmdMark(args []string) int {
	if len(args) < 3 || args[0] != "deployed" {
		fmt.Fprintln(os.Stderr, "usage: cue mark deployed <folder> <unit> [<commit>]")
		return 2
	}
	repo, unit := args[1], args[2]
	abs, err := filepath.Abs(repo)
	if err != nil {
		return fail(err)
	}
	ref := "HEAD"
	if len(args) > 3 {
		ref = args[3]
	}
	commit, err := initaudit.ResolveCommit(abs, ref)
	if err != nil {
		return fail(err)
	}
	if err := initaudit.SetMark(initaudit.RepoDir(paths.ShareDir(), initaudit.Slug(abs)), unit, commit, "cli"); err != nil {
		return fail(err)
	}
	fmt.Printf("Marked %s as deployed at %s.\n", unit, commit[:7])
	return 0
}
