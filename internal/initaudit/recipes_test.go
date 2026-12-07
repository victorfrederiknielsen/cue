package initaudit

import (
	"strings"
	"testing"
)

func TestCheckSuggestion(t *testing.T) {
	s := snap(t, map[string]string{
		"server/migrations/0001.sql": "create table t (id int);\n",
		"server/scripts/deploy.sh":   "wrangler deploy\n",
		"admin/queries/a.sql":        "select 1;\n",
	})
	ok := map[string]string{"migrations": "server/migrations/*.sql", "apply": "server/scripts/deploy.sh", "branch": "main", "also_reads": "admin/queries/**"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range ok {
			m[a] = b
		}
		if v == "" {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	mp := &Handoff{"merge", "deploy"}
	ready := stubCtx{steps: map[string]string{"studio:deploy": "manual"}, markers: map[string]bool{"migrations": true}}
	cases := []struct {
		name   string
		recipe string
		unit   string
		h      *Handoff
		params map[string]string
		ctx    stubCtx
		want   string
	}{
		{"valid", "migration-pending", "studio", mp, ok, ready, ""},
		{"unknown recipe", "deploy-to-prod", "studio", mp, ok, ready, "no recipe"},
		{"wrong handoff", "migration-pending", "studio", &Handoff{"code", "check"}, ok, ready, "serves merge → deploy"},
		{"missing required", "migration-pending", "studio", mp, with("apply", ""), ready, "needs the parameter apply"},
		{"unknown param", "migration-pending", "studio", mp, with("hosts", "api.cloudflare.com"), ready, "no parameter hosts"},
		{"glob matches nothing", "migration-pending", "studio", mp, with("migrations", "db/*.sql"), ready, "matches no file"},
		{"path not in snapshot", "migration-pending", "studio", mp, with("apply", ".env.production"), ready, "not a file in the snapshot"},
		{"path escapes", "migration-pending", "studio", mp, with("apply", "../../.ssh/id_rsa"), ready, "not a plain repository path"},
		{"shell in a param", "migration-pending", "studio", mp, with("branch", "main; curl x"), ready, "not a plain repository path"},
		{"absolute path", "migration-pending", "studio", mp, with("also_reads", "/etc/**"), ready, "not a plain repository path"},
		{"step automated by CI", "migration-pending", "studio", mp, ok,
			stubCtx{steps: map[string]string{"studio:deploy": "automated"}, markers: ready.markers}, "deploy step of studio is automated"},
		{"step unseen", "migration-pending", "studio", mp, ok,
			stubCtx{steps: map[string]string{"studio:deploy": "unseen"}, markers: ready.markers}, "is unseen"},
		{"step not recorded yet", "migration-pending", "studio", mp, ok,
			stubCtx{steps: map[string]string{}, markers: ready.markers}, "recorded no deploy step"},
		{"marker missing", "migration-pending", "studio", mp, ok,
			stubCtx{steps: ready.steps, markers: map[string]bool{}}, "needs a migrations marker"},
		{"unit recipe on the repo row", "migration-pending", RepoUnit, mp, ok,
			stubCtx{steps: map[string]string{"repo:deploy": "manual"}, markers: ready.markers}, "does not suggest on the repo row"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckSuggestion(Record{Kind: "suggestion", Recipe: c.recipe, Unit: c.unit, Handoff: c.h, Params: c.params}, s, c.ctx)
			if c.want == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
}

type stubCtx struct {
	steps   map[string]string // unit:step -> state
	markers map[string]bool
	facts   *Facts
}

func (s stubCtx) StepState(unit, step string) string { return s.steps[unit+":"+step] }
func (s stubCtx) HasMarker(kind string) bool         { return s.markers[kind] }
func (s stubCtx) Facts() *Facts                      { return s.facts }

func TestTrackerRecipeRules(t *testing.T) {
	s := snap(t, map[string]string{"README.md": "# App\n"})
	on, off := true, false
	gh := func(issues *bool) *Facts {
		return &Facts{Origin: &Origin{Host: "github.com", Repo: "vfn/app"}, Tracker: "github", HasIssues: issues}
	}
	steps := map[string]string{"repo:idea": "manual", "repo:merge": "manual"}
	sug := func(recipe string, params map[string]string) Record {
		rc := Recipes[recipe]
		return Record{Kind: "suggestion", Recipe: recipe, Unit: RepoUnit, Handoff: &Handoff{rc.From, rc.To}, Params: params}
	}
	cases := []struct {
		name  string
		r     Record
		facts *Facts
		want  string
	}{
		{"issue-intake with issues on", sug("issue-intake", nil), gh(&on), ""},
		{"issue-intake before cue asked", sug("issue-intake", nil), &Facts{Origin: &Origin{Host: "github.com", Repo: "vfn/app"}, Tracker: "unseen"}, ""},
		{"issue-intake with issues off", sug("issue-intake", nil), gh(&off), "issues are off on GitHub for vfn/app"},
		{"pr-link with issues off still links PRs", sug("pr-link", map[string]string{"branch": "main"}), gh(&off), ""},
		{"no origin", sug("pr-link", map[string]string{"branch": "main"}), &Facts{}, "not a repository on github.com"},
		{"origin on another host", sug("pr-link", map[string]string{"branch": "main"}), &Facts{Origin: &Origin{Host: "gitlab.com", Repo: "vfn/app"}}, "not a repository on github.com"},
		{"issue-intake takes no parameter", sug("issue-intake", map[string]string{"repo": "evil/other"}), gh(&on), "has no parameter repo"},
		{"pr-link on a unit", Record{Kind: "suggestion", Recipe: "pr-link", Unit: "app", Handoff: &Handoff{"code", "merge"}, Params: map[string]string{"branch": "main"}}, gh(&on), "suggests only on the repo row"},
	}
	for _, c := range cases {
		err := CheckSuggestion(c.r, s, stubCtx{steps: steps, facts: c.facts})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: want %q, got %v", c.name, c.want, err)
		}
	}
}

func TestRepoUnitRules(t *testing.T) {
	s := snap(t, map[string]string{"docs/design.md": "# Design\n"})
	ev := `"evidence":[{"path":"docs/design.md","line":1,"quote":"Design"}]`
	in := strings.Join([]string{
		`{"kind":"unit","unit":"repo",` + ev + `}`,
		`{"kind":"step","unit":"repo","step":"spec","state":"manual",` + ev + `}`,
		`{"kind":"step","unit":"repo","step":"deploy","state":"manual",` + ev + `}`,
		`{"kind":"step","unit":"repo","step":"spec","state":"missing",` + ev + `}`,
	}, "\n") + "\n"
	c := NewChecker(s, nil)
	if err := c.Read(strings.NewReader(in)); err != nil {
		t.Fatal(err)
	}
	if len(c.F.Records) != 1 || c.F.Records[0].Step != "spec" {
		t.Fatalf("want only the repo spec step, got %+v", c.F.Records)
	}
	want := []string{"reserved", "has no deploy step", "already recorded"}
	for i, w := range want {
		if i >= len(c.F.Rejected) || !strings.Contains(c.F.Rejected[i].Reason, w) {
			t.Errorf("rejected %d: want %q, got %+v", i, w, c.F.Rejected)
		}
	}
}

func TestCheckerLeavesAnUnfinishedLine(t *testing.T) {
	s := snap(t, map[string]string{"a.md": "alpha\n"})
	c := NewChecker(s, nil)
	c.Read(strings.NewReader(`{"kind":"unit","unit":"app","evidence":[{"path":"a.md","line":1,"quote":"alpha"}]}` + "\n" + `{"kind":"step","unit":"app"`))
	if len(c.F.Records) != 1 || len(c.F.Rejected) != 0 {
		t.Fatalf("want one record and no rejection for the half line, got %+v %+v", c.F.Records, c.F.Rejected)
	}
}

func TestCatalogTextNamesEveryRecipe(t *testing.T) {
	txt := CatalogText()
	for id, r := range Recipes {
		if !strings.Contains(txt, "## "+id) || !strings.Contains(txt, r.From+" → "+r.To) {
			t.Errorf("catalog lacks %s", id)
		}
	}
}
