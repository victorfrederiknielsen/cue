package initaudit

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// AuditJob is the name of the job that runs audits.
const AuditJob = "cue-init"

// AuditSkill is the name of the skill that the audit job runs.
const AuditSkill = "cue-init-audit"

//go:embed assets/audit-skill.md
var auditSkill string

// Workspace is one audit of one repository at one commit: the snapshot, the facts that cue
// collected, and the audit's output.
type Workspace struct {
	Dir   string     `json:"dir"`
	Repo  string     `json:"repo"`
	Slug  string     `json:"slug"`
	ID    string     `json:"id"` // <slug>-<head12>
	Snap  *Snapshot  `json:"-"`
	Inv   *Inventory `json:"-"`
	Facts *Facts     `json:"-"`
}

// TreeDir, Out, FindingsDir, and Audit are the paths inside a workspace. The audit writes
// its findings as part files in FindingsDir, one part per step, so its output grows
// linearly with the repository.
func (w *Workspace) TreeDir() string     { return filepath.Join(w.Dir, "tree") }
func (w *Workspace) Out() string         { return filepath.Join(w.Dir, "out") }
func (w *Workspace) FindingsDir() string { return filepath.Join(w.Out(), "findings") }
func (w *Workspace) Audit() string       { return filepath.Join(w.Dir, "audit.json") }

var nonSlug = regexp.MustCompile(`[^a-z0-9-]+`)

// Slug turns a repository folder name into a slug.
func Slug(repo string) string {
	s := nonSlug.ReplaceAllString(strings.ToLower(filepath.Base(filepath.Clean(repo))), "-")
	s = strings.Trim(s, "-")
	if len(s) > 30 {
		s = s[:30]
	}
	if s == "" {
		s = "repo"
	}
	return s
}

// Prepare makes the workspace of repo in initDir: the snapshot at HEAD, the inventory, the
// production scan, and the recipe catalog. A workspace for the same commit is made again.
func Prepare(repo, initDir string) (*Workspace, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	head, err := git(abs, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("%s is not a git repository with a commit: %w", repo, err)
	}
	slug := Slug(abs)
	h := strings.TrimSpace(string(head))
	w := &Workspace{Repo: abs, Slug: slug, ID: slug + "-" + h[:12]}
	w.Dir = filepath.Join(initDir, slug, h[:12])
	if err := os.RemoveAll(w.Dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(w.Out(), 0o700); err != nil {
		return nil, err
	}
	if w.Snap, err = TakeSnapshot(abs, w.TreeDir()); err != nil {
		return nil, err
	}
	if w.Inv, err = TakeInventory(abs, w.Snap); err != nil {
		return nil, err
	}
	files := map[string]any{
		"inventory.json":  w.Inv,
		"removed.json":    w.Snap.Removed,
		"production.json": ScanProduction(w.Snap),
		"workspace.json":  w,
	}
	for name, v := range files {
		b, _ := json.MarshalIndent(v, "", "  ")
		if err := os.WriteFile(filepath.Join(w.Dir, name), b, 0o600); err != nil {
			return nil, err
		}
	}
	// cue's facts go into the snapshot last, after the scans, so the audit can cite them.
	w.Facts = TakeFacts(abs, w.Snap)
	if err := WriteFacts(w.Snap, w.Facts); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "recipes.md"), []byte(CatalogText()), 0o600); err != nil {
		return nil, err
	}
	return w, nil
}

// AuditJobYAML is the job file of the audit. It reads only initDir, writes only the out
// folder of a workspace, and has no network, no secrets, and no agents. Its cwd holds
// only the audit skill, so no settings from a repository load.
func AuditJobYAML(initDir string) string {
	return fmt.Sprintf(`# Written by cue init. It runs the audit of a repository; cue init starts it.
version: 1
skill: %s
args: "{ws}"
params:
  id: { required: true, pattern: '^[a-z0-9-]{1,60}$' }
  ws: { required: true, pattern: '^/[A-Za-z0-9._/-]+$' }
item_id: "init:{id}"
cwd: %s
harness: claude-code
permission: auto
model: sonnet
policy:
  read: ["%s/**"]
  write: ["%s/**/out/**"]
  commands: ["ls", "cat", "head", "tail", "grep", "wc", "printenv CUE_INPUT"]
  hosts: []
limit:
  max_attempts: 1
  timeout: 25m
  max_cost: 1.50
`, AuditSkill, initDir, initDir, initDir)
}

// InstallAuditJob writes the audit skill into initDir and the audit job into jobsDir. It
// overwrites both, so they follow the version of cue.
func InstallAuditJob(initDir, jobsDir string) error {
	skillDir := filepath.Join(initDir, ".claude", "skills", AuditSkill)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(auditSkill), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(jobsDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(jobsDir, AuditJob+".yaml")
	want := AuditJobYAML(initDir)
	if b, err := os.ReadFile(path); err == nil && string(b) == want {
		return nil
	}
	return os.WriteFile(path, []byte(want), 0o644)
}

// Checker returns a checker for the workspace's snapshot and facts, loading them from
// disk when the workspace was not prepared in this process.
func (w *Workspace) Checker() *Checker {
	if w.Snap == nil {
		w.Snap = &Snapshot{Dir: w.TreeDir()}
		b, _ := os.ReadFile(filepath.Join(w.Dir, "removed.json"))
		json.Unmarshal(b, &w.Snap.Removed)
		filepath.WalkDir(w.TreeDir(), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(w.TreeDir(), p)
				w.Snap.Files = append(w.Snap.Files, filepath.ToSlash(rel))
			}
			return nil
		})
		sort.Strings(w.Snap.Files)
	}
	if w.Facts == nil {
		w.Facts = &Facts{}
		b, _ := os.ReadFile(filepath.Join(w.TreeDir(), filepath.FromSlash(FactsPath)))
		json.Unmarshal(b, w.Facts)
	}
	return NewChecker(w.Snap, w.Facts)
}

// Result reads and checks the findings of a workspace, and saves them as audit.json.
func (w *Workspace) Result() (*Findings, error) {
	parts := FindingParts(w.Out())
	if len(parts) == 0 {
		return nil, fmt.Errorf("the audit wrote no findings in %s", w.FindingsDir())
	}
	c := w.Checker()
	if err := c.ReadParts(parts); err != nil {
		return nil, err
	}
	fs := &c.F
	b, _ := json.MarshalIndent(fs, "", "  ")
	if err := os.WriteFile(w.Audit(), b, 0o600); err != nil {
		return nil, err
	}
	return fs, nil
}

// LatestWorkspace returns the newest audited workspace of a repository folder.
func LatestWorkspace(repo, initDir string) (*Workspace, *Findings, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return nil, nil, err
	}
	dirs, _ := filepath.Glob(filepath.Join(initDir, Slug(abs), "*", "audit.json"))
	var best string
	var bestT int64
	for _, p := range dirs {
		if st, err := os.Stat(p); err == nil && st.ModTime().UnixNano() > bestT {
			best, bestT = filepath.Dir(p), st.ModTime().UnixNano()
		}
	}
	if best == "" {
		return nil, nil, fmt.Errorf("no audit of %s yet; run cue init %s", repo, repo)
	}
	w := &Workspace{}
	b, err := os.ReadFile(filepath.Join(best, "workspace.json"))
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(b, w); err != nil {
		return nil, nil, err
	}
	// Checker loads the snapshot's file list and cue's facts, which Render and the tracker
	// rules read.
	w.Checker()
	fs := &Findings{}
	b, err = os.ReadFile(w.Audit())
	if err != nil {
		return nil, nil, err
	}
	return w, fs, json.Unmarshal(b, fs)
}

// Taints reads the production scan of a workspace.
func (w *Workspace) Taints() []Taint {
	var t []Taint
	b, _ := os.ReadFile(filepath.Join(w.Dir, "production.json"))
	json.Unmarshal(b, &t)
	return t
}

// Suggestion returns the suggestion of a key, recipe:unit.
func (f *Findings) Suggestion(key string) (Record, bool) {
	for _, r := range f.Of("suggestion") {
		if r.Recipe+":"+r.Unit == key {
			return r, true
		}
	}
	return Record{}, false
}

// Poster sends a request to the daemon's control API.
type Poster interface {
	Post(path string, in, out any) error
}

// StartAudit starts the audit run of a workspace and returns its ID. The daemon reads a
// new job file on its next tick, so the first starts may find the job not loaded yet.
func StartAudit(c Poster, w *Workspace) (string, error) {
	var res map[string]any
	params := map[string]string{"id": w.ID, "ws": w.Dir}
	for i := 0; ; i++ {
		err := c.Post("/jobs/"+AuditJob+"/run", map[string]any{"params": params, "once": true, "force": true}, &res)
		if err == nil {
			break
		}
		if i == 60 || !strings.Contains(err.Error(), "not loaded") {
			return "", err
		}
		time.Sleep(500 * time.Millisecond)
	}
	run, _ := res["run"].(string)
	if run == "" {
		return "", fmt.Errorf("the daemon started no run: %v", res)
	}
	return run, nil
}

// UseCanned writes canned findings as the audit's only part file. Tests and demos set
// CUE_INIT_FINDINGS to a file of findings, and no run starts.
func (w *Workspace) UseCanned(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(w.FindingsDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(w.FindingsDir(), "0001.ndjson"), b, 0o600)
}
