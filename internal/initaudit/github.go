package initaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// GitHubRunner runs gh with arguments and returns its standard output.
type GitHubRunner func(ctx context.Context, args ...string) ([]byte, error)

// GhRunner runs the gh command with the user's own login. CUE_GH names another
// program, for tests.
func GhRunner(ctx context.Context, args ...string) ([]byte, error) {
	bin := "gh"
	if b := os.Getenv("CUE_GH"); b != "" {
		bin = b
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh %s: %w", args[0], err)
	}
	return out, nil
}

// AskGitHub asks GitHub once, read only, about the origin of a repository: whether it has
// issues on, and how many PRs merged into the default branch in 30 days closed an issue.
// On an answer, it sets the tracker to github. On any failure, it leaves the facts as
// they are, with the tracker unseen, and returns the reason. It never asks about a
// repository that is not on github.com.
func AskGitHub(ctx context.Context, f *Facts, gh GitHubRunner) error {
	repo := f.GitHubRepo()
	if repo == "" {
		return fmt.Errorf("the origin is not a repository on github.com")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := gh(ctx, "api", "repos/"+repo)
	if err != nil {
		return err
	}
	var r struct {
		HasIssues     *bool  `json:"has_issues"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.HasIssues == nil {
		return fmt.Errorf("GitHub's answer about %s has no has_issues", repo)
	}
	since := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	q := fmt.Sprintf("repo:%s is:pr is:merged linked:issue merged:>=%s", repo, since)
	if branchRe.MatchString(r.DefaultBranch) {
		q += " base:" + r.DefaultBranch
	}
	out, err = gh(ctx, "api", "-X", "GET", "search/issues", "-f", "q="+q, "-f", "per_page=1")
	if err != nil {
		return err
	}
	var s struct {
		Total *int `json:"total_count"`
	}
	if err := json.Unmarshal(out, &s); err != nil || s.Total == nil || *s.Total < 0 {
		return fmt.Errorf("GitHub's search answer has no total_count")
	}
	f.Tracker, f.HasIssues, f.ClosedRefs30d = "github", r.HasIssues, s.Total
	return nil
}

// GitHubLine is the line that a screen shows of what GitHub said, or why cue does not know.
func (f *Facts) GitHubLine() string {
	repo := f.GitHubRepo()
	switch {
	case repo == "":
		return "no GitHub origin · no tracker recipes"
	case f.Tracker != "github" || f.HasIssues == nil:
		return "GitHub " + repo + " · not asked · tracker unseen"
	}
	issues := "issues off"
	if *f.HasIssues {
		issues = "issues on"
	}
	refs := 0
	if f.ClosedRefs30d != nil {
		refs = *f.ClosedRefs30d
	}
	return fmt.Sprintf("GitHub %s · %s · %d closing refs in 30 days", repo, issues, refs)
}

// TrackerKey is the key of your answer to the tracker question in a repository's choices.
const TrackerKey = "tracker"

// TrackerAnswer is the tracker that tracker recipes may use: github when cue asked GitHub
// or you answered github; none when you answered none or the origin is not on github.com;
// "" while the question is open.
func TrackerAnswer(f *Facts, choices Choices) string {
	switch {
	case f.GitHubRepo() == "":
		return "none"
	case f.Tracker == "github":
		return "github"
	}
	return choices[TrackerKey].Decision
}

// AnswerTracker records your answer to the tracker question: github or none.
func (c Choices) AnswerTracker(answer string) error {
	if answer != "github" && answer != "none" {
		return fmt.Errorf("the tracker is github or none, not %q", answer)
	}
	c[TrackerKey] = Choice{Key: TrackerKey, Decision: answer, At: time.Now().UTC()}
	return nil
}

// AskGitHub asks GitHub about the workspace's origin, as AskGitHub does, and writes the
// answer into the snapshot's facts, so the audit can cite it.
func (w *Workspace) AskGitHub(ctx context.Context, gh GitHubRunner) error {
	if err := AskGitHub(ctx, w.Facts, gh); err != nil {
		return err
	}
	return WriteFacts(w.Snap, w.Facts)
}
