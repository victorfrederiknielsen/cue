package initaudit

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

//go:embed assets/gates/init-lib.ts
var gateLib string

//go:embed assets/gates/*.gate.ts assets/skills/*.md
var recipeFiles embed.FS

// recipeGate and recipeSkill hold the gate and the skill of each recipe, by recipe ID:
// assets/gates/<id>.gate.ts and assets/skills/<id>.md.
var recipeGate, recipeSkill = recipeAssets()

func recipeAssets() (gates, skills map[string]string) {
	gates, skills = map[string]string{}, map[string]string{}
	for id := range Recipes {
		if b, err := recipeFiles.ReadFile("assets/gates/" + id + ".gate.ts"); err == nil {
			gates[id] = string(b)
		}
		if b, err := recipeFiles.ReadFile("assets/skills/" + id + ".md"); err == nil {
			skills[id] = string(b)
		}
	}
	return gates, skills
}

// refusedSamples are commands that every job of cue init must refuse, whatever the
// repository holds.
var refusedSamples = []string{
	"wrangler deploy", "wrangler d1 migrations apply DB --remote", "npx wrangler deploy",
	"gh workflow run deploy.yml", "git push origin main", "curl https://example.com",
	"npm publish", "terraform apply", "kubectl apply -f deploy.yaml",
}

// Draft is a job that cue init would write for a suggestion, with every file.
type Draft struct {
	Key     string            `json:"key"` // recipe:unit
	Job     string            `json:"job"`
	Recipe  Recipe            `json:"recipe"`
	Unit    string            `json:"unit"`
	Source  Source            `json:"source"`
	Files   map[string]string `json:"files"`             // path -> content
	Refuses []string          `json:"refuses"`           // the commands that the guard refuses
	Allowed []string          `json:"allowed,omitempty"` // refused commands that the guard allowed: a draft with any is never written
	Hook    *HookPlan         `json:"hook,omitempty"`
	Sum     string            `json:"sum"` // the hash of all files, to match --show with --select
}

// JobFile returns the path of the draft's job file.
func (d *Draft) JobFile() string {
	for p := range d.Files {
		if strings.HasSuffix(p, ".yaml") {
			return p
		}
	}
	return ""
}

// JobName is the name of the job that cue init writes for a recipe on a unit.
func JobName(slug, unit, recipe string) string { return slug + "-" + unit + "-" + recipe }

// Render makes the draft of a suggestion. It writes nothing. The draft's job is checked by
// the job loader, and the guard decides each command that the job must refuse.
func Render(w *Workspace, r Record, shareDir, jobsDir string, taints []Taint) (*Draft, error) {
	rc, ok := Recipes[r.Recipe]
	if !ok {
		return nil, fmt.Errorf("no recipe %q", r.Recipe)
	}
	repoDir := RepoDir(shareDir, w.Slug)
	cwd := filepath.Join(repoDir, "jobs")
	src := SourceFor(w.Repo, repoDir)
	name := JobName(w.Slug, r.Unit, rc.ID)
	d := &Draft{Key: rc.ID + ":" + r.Unit, Job: name, Recipe: rc, Unit: r.Unit, Source: src, Files: map[string]string{}}

	vars := map[string]any{"src": src.Git, "unit": r.Unit, "marks": filepath.Join(repoDir, "marks.json")}
	for k, v := range r.Params {
		vars[k] = v
	}
	// A struct keeps the fields in the order that a person reads a job file.
	type kv = map[string]any
	spec := struct {
		Version    int            `yaml:"version"`
		Skill      string         `yaml:"skill"`
		Args       string         `yaml:"args"`
		Cwd        string         `yaml:"cwd"`
		Vars       map[string]any `yaml:"vars"`
		Trigger    kv             `yaml:"trigger,omitempty"`
		Gate       kv             `yaml:"gate"`
		Harness    string         `yaml:"harness"`
		Permission string         `yaml:"permission"`
		Model      string         `yaml:"model"`
		Policy     kv             `yaml:"policy"`
		Limit      kv             `yaml:"limit"`
	}{
		Version: 1, Skill: "cue-" + rc.ID, Cwd: cwd, Vars: vars,
		Gate:    kv{"file": rc.ID + ".gate.ts", "timeout": "1m", "hook_timeout": "5m"},
		Harness: "claude-code", Permission: "auto", Model: "sonnet",
		Policy: kv{
			"read":     []string{"./**"},
			"commands": []string{"ls", "cat", "head", "tail", "grep", "wc", "printenv CUE_INPUT"},
			"hosts":    []string{},
		},
		Limit: kv{"max_runs": 1, "max_attempts": 2, "timeout": "15m", "max_cost": 0.5, "daily_cost": 2.0},
	}
	if rc.Tracker {
		// The repository comes from cue's facts, never from the audit. Only the gate holds
		// the token; the run's policy names no secret and no host.
		repo := w.Facts.GitHubRepo()
		if repo == "" {
			return nil, fmt.Errorf("recipe %s reads GitHub, and the origin is not a repository on github.com", rc.ID)
		}
		vars["repo"] = repo
		spec.Gate["env"] = []string{TrackerSecret}
	}
	spec.Trigger = kv{"every": "1h"}
	if rc.ID == "release-brief" {
		// A job needs a trigger or params, and params skip prepare. The gate reports an
		// item only for a manual run, so this daily check finds nothing and costs nothing.
		spec.Trigger = kv{"every": "24h"}
	}
	body, err := yaml.Marshal(spec)
	if err != nil {
		return nil, err
	}
	head := fmt.Sprintf("# Written by cue init for %s: recipe %s v%d, unit %s.\n# %s\n# Evidence: %s:%d %q\n# cue keeps this file's hash. A second cue init never overwrites your edits.\n",
		w.Slug, rc.ID, rc.Version, r.Unit, rc.Does, r.Evidence[0].Path, r.Evidence[0].Line, r.Evidence[0].Quote)
	jobFile := filepath.Join(jobsDir, name+".yaml")
	d.Files[jobFile] = head + string(body)

	deny, _ := json.Marshal(append(append([]string{}, DeniedFiles...), SettingsFiles...))
	d.Files[filepath.Join(cwd, "init-lib.ts")] = strings.Replace(gateLib, "/*DENY*/[]", string(deny), 1)
	d.Files[filepath.Join(cwd, rc.ID+".gate.ts")] = recipeGate[rc.ID]
	d.Files[filepath.Join(cwd, ".claude", "skills", "cue-"+rc.ID, "SKILL.md")] = recipeSkill[rc.ID]
	kitFiles := kit.Files()
	sums := map[string]string{}
	for n, b := range kitFiles {
		d.Files[filepath.Join(cwd, ".cue", n)] = string(b)
		sums[n] = kit.Sum(b)
	}
	sb, _ := json.MarshalIndent(sums, "", "  ")
	d.Files[filepath.Join(cwd, ".cue", "kit.sum")] = string(sb) + "\n"

	if src.Kind == "mirror" {
		hp, err := PlanHook(w.Repo, src.Git, r.Params["branch"])
		if err != nil {
			return nil, err
		}
		d.Hook = &hp
	}

	// The job loader checks the job; the guard decides each command it must refuse.
	tmp, err := os.MkdirTemp("", "cue-init-draft-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	tf := filepath.Join(tmp, name+".yaml")
	if err := os.WriteFile(tf, []byte(d.Files[jobFile]), 0o600); err != nil {
		return nil, err
	}
	j, err := job.LoadFile(tf)
	if err != nil {
		return nil, fmt.Errorf("the draft of %s is not a valid job: %w", d.Key, err)
	}
	d.Refuses = refusedCommands(taints)
	exe, _ := os.Executable()
	ctx := &guard.Context{Policy: j.Policy, Cwd: cwd, CueBin: exe, Items: 1, RunDir: filepath.Join(tmp, "run"),
		NewGrantID: func() string { return "gINIT" }}
	for _, c := range d.Refuses {
		if dec := guard.Decide(guard.Call{Tool: "Bash", Input: map[string]any{"command": c}}, ctx); dec.Allow {
			d.Allowed = append(d.Allowed, c)
		}
	}
	d.Sum = d.sum()
	return d, nil
}

// refusedCommands lists the commands that a job must refuse: the fixed samples, and each
// place in the repository that reaches a production command.
func refusedCommands(taints []Taint) []string {
	seen := map[string]bool{}
	var out []string
	add := func(c string) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, c := range refusedSamples {
		add(c)
	}
	for _, t := range taints {
		switch {
		case t.Script != "" && filepath.Dir(t.Path) == ".":
			add("npm run " + t.Script)
		case t.Script != "":
			add("npm --prefix " + filepath.Dir(t.Path) + " run " + t.Script)
		case strings.HasSuffix(t.Path, ".sh"):
			add("bash " + t.Path)
			add("./" + t.Path)
		}
	}
	return out
}

func (d *Draft) sum() string {
	paths := make([]string, 0, len(d.Files))
	for p := range d.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		fmt.Fprintf(h, "%s\x00%s\x00", p, d.Files[p])
	}
	if d.Hook != nil {
		fmt.Fprintf(h, "hook\x00%s\x00", d.Hook.Blocked)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Write writes the files of a draft and returns the hash of each. It refuses a draft that
// the guard does not fence, and it never overwrites a file that cue did not write with the
// same content, except shared files (the kit, the gate library), which follow cue's
// version. The hook is written only when nothing blocks it.
func (d *Draft) Write(prev Choice) (map[string]string, error) {
	if len(d.Allowed) > 0 {
		return nil, fmt.Errorf("the guard allows %s for %s; cue writes no such job", strings.Join(d.Allowed, ", "), d.Key)
	}
	jobFile := d.JobFile()
	if _, err := os.Stat(jobFile); err == nil {
		if sum, ok := prev.Files[jobFile]; !ok || FileSum(jobFile) != sum {
			return nil, fmt.Errorf("%s exists and cue did not write it, or you edited it; cue leaves it alone", jobFile)
		}
	}
	sums := map[string]string{}
	write := func(p, content string, mode os.FileMode) error {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			return err
		}
		sums[p] = FileSum(p)
		return nil
	}
	for p, c := range d.Files {
		if err := write(p, c, 0o644); err != nil {
			return nil, err
		}
	}
	if d.Hook != nil && d.Hook.Blocked == "" {
		for p, c := range d.Hook.Files {
			if b, err := os.ReadFile(p); err == nil && string(b) != c && FileSum(p) != prev.Files[p] {
				return nil, fmt.Errorf("%s appeared since cue planned the hook; cue leaves it alone", p)
			}
			if err := write(p, c, 0o755); err != nil {
				return nil, err
			}
		}
	}
	return sums, nil
}
