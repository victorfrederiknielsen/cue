package initaudit

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAskGitHub(t *testing.T) {
	gh := func(answers map[string]string) (GitHubRunner, *[][]string) {
		var calls [][]string
		return func(_ context.Context, args ...string) ([]byte, error) {
			calls = append(calls, args)
			key := args[1]
			if key == "-X" {
				key = args[3]
			}
			if a, ok := answers[key]; ok {
				return []byte(a), nil
			}
			return nil, errors.New("exit status 4")
		}, &calls
	}
	facts := func() *Facts { return &Facts{Origin: &Origin{Host: "github.com", Repo: "vfn/app"}, Tracker: "unseen"} }

	run, calls := gh(map[string]string{"repos/vfn/app": `{"has_issues":true,"default_branch":"main"}`, "search/issues": `{"total_count":12}`})
	f := facts()
	if err := AskGitHub(context.Background(), f, run); err != nil {
		t.Fatal(err)
	}
	if f.Tracker != "github" || !*f.HasIssues || *f.ClosedRefs30d != 12 {
		t.Errorf("facts %+v", f)
	}
	q := (*calls)[1]
	if !slices.Contains(q, "GET") || !strings.Contains(strings.Join(q, " "), "q=repo:vfn/app is:pr is:merged linked:issue merged:>=") || !strings.HasSuffix(q[5], " base:main") {
		t.Errorf("search %q", q)
	}
	if f.GitHubLine() != "GitHub vfn/app · issues on · 12 closing refs in 30 days" {
		t.Errorf("line %q", f.GitHubLine())
	}

	// A failure leaves the tracker unseen and the counts null.
	run, _ = gh(map[string]string{})
	f = facts()
	if err := AskGitHub(context.Background(), f, run); err == nil || f.Tracker != "unseen" || f.HasIssues != nil {
		t.Errorf("not logged in: %v, %+v", err, f)
	}
	run, _ = gh(map[string]string{"repos/vfn/app": `{"message":"Not Found"}`})
	if err := AskGitHub(context.Background(), facts(), run); err == nil || !strings.Contains(err.Error(), "no has_issues") {
		t.Errorf("a reply without has_issues: %v", err)
	}

	// cue never asks about an origin that is not on github.com, and a branch name that is
	// not plain stays out of the query.
	run, calls = gh(map[string]string{})
	if err := AskGitHub(context.Background(), &Facts{Origin: &Origin{Host: "gitlab.com", Repo: "vfn/app"}}, run); err == nil || len(*calls) != 0 {
		t.Errorf("gitlab.com: %v, %d calls", err, len(*calls))
	}
	run, calls = gh(map[string]string{"repos/vfn/app": `{"has_issues":false,"default_branch":"main repo:other/x"}`, "search/issues": `{"total_count":0}`})
	f = facts()
	if err := AskGitHub(context.Background(), f, run); err != nil {
		t.Fatal(err)
	}
	if strings.Contains((*calls)[1][5], "other/x") || *f.HasIssues {
		t.Errorf("a hostile default branch reached the query: %q", (*calls)[1][5])
	}
	if f.GitHubLine() != "GitHub vfn/app · issues off · 0 closing refs in 30 days" {
		t.Errorf("line %q", f.GitHubLine())
	}
}
