package initaudit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"gopkg.in/yaml.v3"
)

func draftFor(t *testing.T) (*Workspace, *Draft, string, string) {
	t.Helper()
	repo := fixture(t)
	share, jobs := t.TempDir(), t.TempDir()
	w, err := Prepare(repo, filepath.Join(share, "init"))
	if err != nil {
		t.Fatal(err)
	}
	r := Record{Kind: "suggestion", Recipe: "migration-pending", Unit: "studio", Handoff: &Handoff{"merge", "deploy"},
		Params:   map[string]string{"migrations": "server/migrations/*.sql", "apply": "server/scripts/deploy.sh", "branch": "main"},
		Evidence: []Evidence{{"server/scripts/deploy.sh", 1, "--remote"}}}
	d, err := Render(w, r, share, jobs, ScanProduction(w.Snap))
	if err != nil {
		t.Fatal(err)
	}
	return w, d, share, jobs
}

func TestRenderDraft(t *testing.T) {
	_, d, share, jobs := draftFor(t)
	if d.Job != filepath.Base(d.JobFile()[:len(d.JobFile())-5]) || filepath.Dir(d.JobFile()) != jobs {
		t.Fatalf("job file %s", d.JobFile())
	}
	if d.Source.Kind != "clone" || d.Hook != nil {
		t.Errorf("a clone outside the protected folders needs no mirror: %+v", d.Source)
	}
	if len(d.Allowed) > 0 {
		t.Fatalf("the guard allows %v", d.Allowed)
	}
	for _, want := range []string{"wrangler deploy", "git push origin main", "bash server/scripts/deploy.sh", "curl https://example.com"} {
		found := false
		for _, c := range d.Refuses {
			found = found || c == want
		}
		if !found {
			t.Errorf("want %q refused, got %v", want, d.Refuses)
		}
	}
	for p := range d.Files {
		if !strings.HasPrefix(p, share) && !strings.HasPrefix(p, jobs) {
			t.Errorf("%s is outside cue's folders", p)
		}
	}
	// The draft holds every kit file, and kit.sum has the sum of each, github.ts too.
	sums := map[string]string{}
	var sumFile string
	for p, c := range d.Files {
		if strings.HasSuffix(p, filepath.Join(".cue", "kit.sum")) {
			sumFile = c
		}
	}
	if err := json.Unmarshal([]byte(sumFile), &sums); err != nil {
		t.Fatalf("kit.sum in the draft: %v", err)
	}
	for n, b := range kit.Files() {
		var found bool
		for p, c := range d.Files {
			found = found || (strings.HasSuffix(p, filepath.Join(".cue", n)) && c == string(b))
		}
		if !found || sums[n] != kit.Sum(b) {
			t.Errorf("the draft lacks .cue/%s or its sum", n)
		}
	}
	var lib, job string
	for p, c := range d.Files {
		switch {
		case strings.HasSuffix(p, "init-lib.ts"):
			lib = c
		case strings.HasSuffix(p, ".yaml"):
			job = c
		}
	}
	if !strings.Contains(lib, `"**/.env"`) || strings.Contains(lib, "/*DENY*/") {
		t.Error("the gate library lacks the deny list")
	}
	for _, want := range []string{"skill: cue-migration-pending", "every: 1h", "migrations: server/migrations/*.sql", "hosts: []", "# Evidence: server/scripts/deploy.sh:1"} {
		if !strings.Contains(job, want) {
			t.Errorf("job lacks %q:\n%s", want, job)
		}
	}
}

// TestEveryRecipeRenders renders a draft of each recipe: the job loads, the guard fences
// it, and the draft has the recipe's gate and skill.
func TestEveryRecipeRenders(t *testing.T) {
	repo := fixture(t)
	share, jobs := t.TempDir(), t.TempDir()
	w, err := Prepare(repo, filepath.Join(share, "init"))
	if err != nil {
		t.Fatal(err)
	}
	w.Facts.Origin = &Origin{Host: "github.com", Repo: "vfn/app"}
	for id, rc := range Recipes {
		if recipeGate[id] == "" || recipeSkill[id] == "" {
			t.Errorf("recipe %s has no gate or no skill", id)
			continue
		}
		params := map[string]string{}
		for _, p := range rc.Params {
			params[p.Name] = map[string]string{"glob": "server/**", "path": "server/scripts/deploy.sh", "branch": "main"}[p.Kind]
		}
		unit := "studio"
		if rc.RepoWide {
			unit = RepoUnit
		}
		r := Record{Kind: "suggestion", Recipe: id, Unit: unit, Handoff: &Handoff{rc.From, rc.To}, Params: params,
			Evidence: []Evidence{{"server/scripts/deploy.sh", 1, "x"}}}
		d, err := Render(w, r, share, jobs, ScanProduction(w.Snap))
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if len(d.Allowed) > 0 {
			t.Errorf("%s: the guard allows %v", id, d.Allowed)
		}
		var gate, skill bool
		for p, c := range d.Files {
			gate = gate || (strings.HasSuffix(p, id+".gate.ts") && c == recipeGate[id])
			skill = skill || (strings.HasSuffix(p, filepath.Join("cue-"+id, "SKILL.md")) && strings.Contains(c, "name: cue-"+id))
		}
		if !gate || !skill {
			t.Errorf("%s: gate %v, skill %v", id, gate, skill)
		}
		job := d.Files[d.JobFile()]
		if rc.Tracker {
			// Only the gate holds the token, and the repository comes from the facts.
			for _, want := range []string{"repo: vfn/app", "env:\n        - GH_READ", "hosts: []"} {
				if !strings.Contains(job, want) {
					t.Errorf("%s: job lacks %q:\n%s", id, want, job)
				}
			}
		} else if strings.Contains(job, "GH_READ") {
			t.Errorf("%s: a recipe that reads no tracker names GH_READ", id)
		}
		var spec struct {
			Policy map[string]any `yaml:"policy"`
		}
		if err := yaml.Unmarshal([]byte(job), &spec); err != nil {
			t.Fatal(err)
		}
		for k, v := range spec.Policy {
			if k != "read" && k != "commands" && !(k == "hosts" && len(v.([]any)) == 0) {
				t.Errorf("%s: the run's policy has %s: %v", id, k, v)
			}
		}
	}

	// A tracker recipe needs an origin on github.com.
	w.Facts.Origin = &Origin{Host: "gitlab.com", Repo: "vfn/app"}
	r := Record{Kind: "suggestion", Recipe: "pr-link", Unit: RepoUnit, Handoff: &Handoff{"code", "merge"}, Params: map[string]string{"branch": "main"},
		Evidence: []Evidence{{"server/scripts/deploy.sh", 1, "x"}}}
	if _, err := Render(w, r, share, jobs, nil); err == nil || !strings.Contains(err.Error(), "not a repository on github.com") {
		t.Errorf("pr-link on gitlab.com: %v", err)
	}
}

func TestWriteDraftKeepsHandEdits(t *testing.T) {
	_, d, _, _ := draftFor(t)
	sums, err := d.Write(Choice{})
	if err != nil {
		t.Fatal(err)
	}
	for p := range d.Files {
		if _, err := os.Stat(p); err != nil || sums[p] == "" {
			t.Fatalf("%s not written: %v", p, err)
		}
	}
	prev := Choice{Files: sums}
	if _, err := d.Write(prev); err != nil {
		t.Fatalf("cue's own file: want a rewrite, got %v", err)
	}
	os.WriteFile(d.JobFile(), []byte("# my edit\n"), 0o644)
	if _, err := d.Write(prev); err == nil || !strings.Contains(err.Error(), "leaves it alone") {
		t.Fatalf("an edited job: want a refusal, got %v", err)
	}
	if len(prev.Edited()) != 1 {
		t.Errorf("want one edited file, got %v", prev.Edited())
	}
}

func TestWriteRefusesAnUnfencedDraft(t *testing.T) {
	_, d, _, _ := draftFor(t)
	d.Allowed = []string{"wrangler deploy"}
	if _, err := d.Write(Choice{}); err == nil {
		t.Fatal("want a refusal")
	}
}

func TestHookPlanAndMirror(t *testing.T) {
	repo := fixture(t)
	mirror := filepath.Join(t.TempDir(), "mirror.git")
	if err := EnsureMirror(repo, mirror, "main"); err != nil {
		t.Fatal(err)
	}
	head, _ := git(repo, "rev-parse", "main")
	mh, err := git(mirror, "rev-parse", "main")
	if err != nil || string(mh) != string(head) {
		t.Fatalf("mirror main %s, clone main %s (%v)", mh, head, err)
	}
	if hp, _ := git(mirror, "config", "core.hooksPath"); strings.TrimSpace(string(hp)) != "/dev/null" {
		t.Errorf("the mirror runs hooks: %q", hp)
	}
	p, err := PlanHook(repo, mirror, "main")
	if err != nil || p.Blocked != "" || len(p.Files) != 3 {
		t.Fatalf("plan %+v, %v", p, err)
	}
	for _, c := range p.Files {
		if !strings.Contains(c, "'+refs/heads/main:refs/heads/main'") || !strings.Contains(c, "exit 0") || strings.Contains(c, "HEAD") {
			t.Errorf("hook pushes something other than main by name:\n%s", c)
		}
	}
	os.WriteFile(filepath.Join(p.Dir, "post-merge"), []byte("#!/bin/sh\n"), 0o755)
	if p, _ := PlanHook(repo, mirror, "main"); !strings.Contains(p.Blocked, "post-merge") {
		t.Errorf("an existing hook must block: %+v", p.Blocked)
	}
	if _, err := PlanHook(repo, "/tmp/it's", "main"); err == nil {
		t.Error("a quote in the mirror path must be refused")
	}
}
