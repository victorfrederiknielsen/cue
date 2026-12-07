package initaudit

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/guard"
)

// Param is a typed parameter of a recipe. The audit fills it; cue checks it.
type Param struct {
	Name     string `json:"name"`
	Doc      string `json:"doc"`
	Kind     string `json:"kind"` // glob, path, branch
	Required bool   `json:"required"`
}

// Recipe is a kind of job that cue init can write. The audit picks a recipe and fills its
// parameters; it never writes a job, a gate, or a policy itself.
type Recipe struct {
	ID       string  `json:"id"`
	Version  int     `json:"version"`
	Does     string  `json:"does"` // one fixed sentence that the screen shows
	From, To string  // the hand-off that the recipe serves
	Fires    string  `json:"fires"`
	Params   []Param `json:"params"`
	ReadOnly bool    `json:"read_only"`
	// Fills is the step that the recipe covers. Go accepts a suggestion only when the
	// unit's record of that step is in PassingStates, so a step that CI already automates
	// gets no recipe.
	Fills string `json:"fills"`
	// Requires lists marker kinds that the facts must hold.
	Requires []string `json:"requires,omitempty"`
	// RepoWide recipes suggest only on the repo unit, and the others never do.
	RepoWide bool `json:"repo_wide,omitempty"`
	// Tracker recipes read the origin's issues and PRs on GitHub. Their gate holds the
	// GH_READ secret; their run gets only cleaned ticket text, and no token or network.
	Tracker bool `json:"tracker,omitempty"`
	// Issues recipes need the repository's issues on.
	Issues bool `json:"issues,omitempty"`
}

// TrackerSecret is the secret that the gate of a tracker recipe reads GitHub with: a
// token with read access to issues and pull requests, and nothing else.
const TrackerSecret = "GH_READ"

// SuggestionContext is what Go knows when a suggestion arrives: the step records so far,
// and cue's facts.
type SuggestionContext interface {
	StepState(unit, step string) string // "" when the audit recorded no such step
	HasMarker(kind string) bool
	Facts() *Facts
}

// Recipes are the recipes of this version of cue, by ID.
var Recipes = map[string]Recipe{
	"migration-pending": {
		ID: "migration-pending", Version: 1, From: "merge", To: "deploy", ReadOnly: true,
		Fills: "deploy", Requires: []string{"migrations"},
		Does:  "Reviews each new database migration on the main branch, gives you the command that applies it, and asks you when it is deployed.",
		Fires: "hourly, when a new migration file reaches the main branch",
		Params: []Param{
			{"migrations", "a glob of the unit's migration files, for example server/migrations/*.sql", "glob", true},
			{"apply", "the script or file that applies migrations to production, as evidence for the human", "path", true},
			{"branch", "the branch that production deploys from", "branch", true},
			{"also_reads", "a glob of code that uses the same database, which the review checks against the new schema", "glob", false},
		},
	},
	"spec-gap": {
		ID: "spec-gap", Version: 1, From: "spec", To: "code", ReadOnly: true,
		Fills: "spec",
		Does:  "Lists what a changed spec or design file promises that the code does not back.",
		Fires: "hourly, when a spec file changes on the branch",
		Params: []Param{
			{"specs", "a glob of the unit's spec or design files, for example docs/**/*.md", "glob", true},
			{"code", "a glob of the code that the specs describe, for example src/**", "glob", true},
			{"branch", "the branch to watch", "branch", true},
		},
	},
	"test-gap": {
		ID: "test-gap", Version: 1, From: "check", To: "merge", ReadOnly: true,
		Fills: "check",
		Does:  "Lists the behaviour changes of each commit on the branch that changes code and no tests.",
		Fires: "hourly, when a commit changes the unit's code and none of its tests",
		Params: []Param{
			{"code", "a glob of the unit's code, for example src/**", "glob", true},
			{"tests", "a glob of the unit's tests, for example src/**/*.test.ts", "glob", true},
			{"branch", "the branch to watch", "branch", true},
		},
	},
	"issue-intake": {
		ID: "issue-intake", Version: 1, From: "idea", To: "spec", ReadOnly: true,
		Fills: "idea", RepoWide: true, Tracker: true, Issues: true,
		Does:   "Sorts each new GitHub issue: a duplicate of an open issue, unclear with what it lacks, or ready.",
		Fires:  "hourly, when a new issue opens",
		Params: []Param{},
	},
	"pr-link": {
		ID: "pr-link", Version: 1, From: "code", To: "merge", ReadOnly: true,
		Fills: "merge", RepoWide: true, Tracker: true,
		Does:  "Lists each PR merged into the branch that closes no issue, or whose issue stays open, with the open issues it may belong to.",
		Fires: "hourly, when a PR merges into the branch",
		Params: []Param{
			{"branch", "the default branch, which PRs merge into", "branch", true},
		},
	},
	"docs-links": {
		ID: "docs-links", Version: 1, From: "check", To: "merge", ReadOnly: true,
		Fills: "check", Requires: []string{"summary"},
		Does:  "Finds internal doc links that point to no file, and pages that the summary does not list, and proposes the fixes.",
		Fires: "hourly, when a doc page or the summary changes on the branch",
		Params: []Param{
			{"docs", "a glob of the doc pages, for example docs/**/*.md", "glob", true},
			{"summary", "the table of contents, for example docs/SUMMARY.md", "path", true},
			{"branch", "the branch to watch", "branch", true},
		},
	},
	"docs-drift": {
		ID: "docs-drift", Version: 1, From: "merge", To: "release", ReadOnly: true,
		Fills: "release",
		Does:  "Lists the doc pages that code reaching the branch makes stale.",
		Fires: "hourly, when the unit's code changes on the branch",
		Params: []Param{
			{"docs", "a glob of the doc pages, for example docs/**/*.md", "glob", true},
			{"code", "a glob of the code that the docs describe, for example src/**", "glob", true},
			{"branch", "the branch to watch", "branch", true},
		},
	},
	"release-brief": {
		ID: "release-brief", Version: 1, From: "merge", To: "release", ReadOnly: true,
		Fills: "release",
		Does:  "Lists the changes of a unit since its last deploy, with the new migrations and the deploy command, when you ask for it.",
		Fires: "when you run it",
		Params: []Param{
			{"paths", "a glob of the unit's files, for example server/**", "glob", true},
			{"deploy", "the script or file that deploys the unit", "path", true},
			{"branch", "the branch that production deploys from", "branch", true},
		},
	},
}

var branchRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,100}$`)

// CheckSuggestion reports what is wrong with a suggestion: the recipe must exist and
// serve the hand-off; it must suggest on the repo unit exactly when it is repo-wide; the
// unit's step that the recipe fills must be recorded and in PassingStates; the facts must
// hold each marker kind it requires; each parameter must be known and of its kind, a glob
// must match a file in the snapshot, and a path must be a file in the snapshot.
func CheckSuggestion(r Record, s *Snapshot, ctx SuggestionContext) error {
	rc, ok := Recipes[r.Recipe]
	if !ok {
		return fmt.Errorf("no recipe %q", r.Recipe)
	}
	if r.Handoff.From != rc.From || r.Handoff.To != rc.To {
		return fmt.Errorf("recipe %s serves %s → %s, not %s → %s", rc.ID, rc.From, rc.To, r.Handoff.From, r.Handoff.To)
	}
	switch {
	case rc.RepoWide && r.Unit != RepoUnit:
		return fmt.Errorf("recipe %s suggests only on the %s row", rc.ID, RepoUnit)
	case !rc.RepoWide && r.Unit == RepoUnit:
		return fmt.Errorf("recipe %s does not suggest on the %s row", rc.ID, RepoUnit)
	}
	if rc.Tracker {
		f := ctx.Facts()
		if f.GitHubRepo() == "" {
			return fmt.Errorf("recipe %s reads GitHub, and the origin is not a repository on github.com", rc.ID)
		}
		if rc.Issues && f.HasIssues != nil && !*f.HasIssues {
			return fmt.Errorf("recipe %s reads issues, and issues are off on GitHub for %s", rc.ID, f.GitHubRepo())
		}
	}
	switch state := ctx.StepState(r.Unit, rc.Fills); {
	case state == "":
		return fmt.Errorf("recipe %s fills the %s step, and the audit recorded no %s step for %s before this suggestion", rc.ID, rc.Fills, rc.Fills, r.Unit)
	case !slices.Contains(PassingStates, state):
		return fmt.Errorf("the %s step of %s is %s; recipe %s fills only a %s step", rc.Fills, r.Unit, state, rc.ID, strings.Join(PassingStates, ", "))
	}
	for _, k := range rc.Requires {
		if !ctx.HasMarker(k) {
			return fmt.Errorf("recipe %s needs a %s marker in the facts", rc.ID, k)
		}
	}
	known := map[string]Param{}
	for _, p := range rc.Params {
		known[p.Name] = p
		if p.Required && r.Params[p.Name] == "" {
			return fmt.Errorf("recipe %s needs the parameter %s", rc.ID, p.Name)
		}
	}
	for name, v := range r.Params {
		p, ok := known[name]
		if !ok {
			return fmt.Errorf("recipe %s has no parameter %s", rc.ID, name)
		}
		if err := checkParam(p, v, s); err != nil {
			return fmt.Errorf("parameter %s: %w", name, err)
		}
	}
	return nil
}

func checkParam(p Param, v string, s *Snapshot) error {
	if v == "" || strings.ContainsAny(v, "\x00\n\r\"'`$;|&<>") || strings.Contains(v, "..") || strings.HasPrefix(v, "/") || strings.HasPrefix(v, "~") {
		return fmt.Errorf("%q is not a plain repository path", v)
	}
	switch p.Kind {
	case "branch":
		if !branchRe.MatchString(v) {
			return fmt.Errorf("%q is not a branch name", v)
		}
	case "path":
		if !contains(s.Files, v) {
			return fmt.Errorf("%q is not a file in the snapshot", v)
		}
	case "glob":
		for _, f := range s.Files {
			if guard.GlobMatch(v, f) {
				return nil
			}
		}
		return fmt.Errorf("%q matches no file in the snapshot", v)
	}
	return nil
}

func contains(sorted []string, v string) bool {
	i := sort.SearchStrings(sorted, v)
	return i < len(sorted) && sorted[i] == v
}

// CatalogText describes the recipes for the audit's prompt.
func CatalogText() string {
	ids := make([]string, 0, len(Recipes))
	for id := range Recipes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	for _, id := range ids {
		r := Recipes[id]
		fmt.Fprintf(&b, "## %s\n\nHand-off: %s → %s. Fires: %s.\n%s\n\n", r.ID, r.From, r.To, r.Fires, r.Does)
		fmt.Fprintf(&b, "Fills the `%s` step: suggest it only when that step of the unit is %s.\n", r.Fills, strings.Join(PassingStates, ", "))
		if len(r.Requires) > 0 {
			fmt.Fprintf(&b, "Needs these marker kinds in the facts: %s.\n", strings.Join(r.Requires, ", "))
		}
		if r.RepoWide {
			fmt.Fprintf(&b, "Repo-wide: suggest it only on the `%s` unit.\n", RepoUnit)
		} else {
			fmt.Fprintf(&b, "Suggest it on a unit, never on `%s`.\n", RepoUnit)
		}
		b.WriteString("\nParameters:\n")
		for _, p := range r.Params {
			req := "optional"
			if p.Required {
				req = "required"
			}
			fmt.Fprintf(&b, "- `%s` (%s, %s): %s\n", p.Name, p.Kind, req, p.Doc)
		}
		b.WriteString("\n")
	}
	return b.String()
}
