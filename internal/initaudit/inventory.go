package initaudit

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Signal is automation that already exists in a repository.
type Signal struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Tracked bool   `json:"tracked"`
}

// Marker is a file that shows how a part of the repository is built or deployed.
type Marker struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// Inventory holds the facts that cue collects before the audit, so the audit never has to
// guess them: git activity, existing automation, and deploy markers.
type Inventory struct {
	Head         string    `json:"head"`
	Branch       string    `json:"branch"`
	Commits30d   int       `json:"commits_30d"`
	Merges30d    int       `json:"merges_30d"`
	Tags         int       `json:"tags"`
	LastCommit   time.Time `json:"last_commit"`
	FetchedAt    time.Time `json:"fetched_at,omitzero"`
	HooksPath    string    `json:"hooks_path,omitempty"`
	Signals      []Signal  `json:"signals"`
	Markers      []Marker  `json:"markers"`
	TrackedFiles int       `json:"tracked_files"`
	RemovedFiles int       `json:"removed_files"`
}

// signalGlobs find existing automation in the working tree. The working tree, not the
// snapshot, because some of these files are not tracked.
var signalGlobs = []struct{ kind, glob string }{
	{"github-workflow", ".github/workflows/*.yml"},
	{"github-workflow", ".github/workflows/*.yaml"},
	{"gitlab-ci", ".gitlab-ci.yml"},
	{"circleci", ".circleci/config.yml"},
	{"hive", ".hive/config.toml"},
	{"claude-scheduled-tasks", ".claude/scheduled_tasks.lock"},
	{"claude-scheduled-tasks", ".claude/scheduled_tasks.json"},
	{"claude-settings", ".claude/settings.json"},
	{"claude-settings", ".claude/settings.local.json"},
	{"husky", ".husky/*"},
	{"dependabot", ".github/dependabot.yml"},
	{"renovate", "renovate.json"},
}

// markerNames are deploy and build files, by file name.
var markerNames = map[string]string{
	"wrangler.jsonc": "cloudflare-worker", "wrangler.json": "cloudflare-worker", "wrangler.toml": "cloudflare-worker",
	"Dockerfile": "container", "fly.toml": "fly", "vercel.json": "vercel", "netlify.toml": "netlify",
	"Procfile": "procfile", "app.yaml": "app-engine", "serverless.yml": "serverless",
	"Chart.yaml": "helm-chart", "kustomization.yaml": "kustomize",
}

// TakeInventory collects the inventory of repo. Git facts and signals come from the
// repository and its working tree; deploy markers come from the tracked files in snap.
func TakeInventory(repo string, snap *Snapshot) (*Inventory, error) {
	inv := &Inventory{Head: snap.Head, Branch: snap.Branch, TrackedFiles: len(snap.Files), RemovedFiles: len(snap.Removed)}

	since := time.Now().AddDate(0, 0, -30).Format(time.RFC3339)
	// Each line is "c" and the parents, so a root commit (no parents) still has a line.
	if out, err := git(repo, "log", "--since="+since, "--format=c %P", "HEAD"); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if f := strings.Fields(l); len(f) > 0 {
				inv.Commits30d++
				if len(f) > 2 {
					inv.Merges30d++
				}
			}
		}
	}
	if out, err := git(repo, "log", "-1", "--format=%ct", "HEAD"); err == nil {
		if sec, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil {
			inv.LastCommit = time.Unix(sec, 0).UTC()
		}
	}
	if out, err := git(repo, "tag", "--list"); err == nil {
		inv.Tags = len(strings.Fields(string(out)))
	}
	if out, err := git(repo, "rev-parse", "--path-format=absolute", "--git-path", "FETCH_HEAD"); err == nil {
		if st, err := os.Stat(strings.TrimSpace(string(out))); err == nil {
			inv.FetchedAt = st.ModTime().UTC()
		}
	}
	if out, err := git(repo, "config", "--get", "core.hooksPath"); err == nil {
		inv.HooksPath = strings.TrimSpace(string(out))
	}

	for _, sg := range signalGlobs {
		matches, _ := filepath.Glob(filepath.Join(repo, sg.glob))
		for _, m := range matches {
			rel, _ := filepath.Rel(repo, m)
			inv.Signals = append(inv.Signals, Signal{sg.kind, rel, snap.Tracked(rel)})
		}
	}
	if out, err := git(repo, "rev-parse", "--path-format=absolute", "--git-path", "hooks"); err == nil {
		entries, _ := os.ReadDir(strings.TrimSpace(string(out)))
		for _, e := range entries {
			if !e.IsDir() && !strings.HasSuffix(e.Name(), ".sample") {
				inv.Signals = append(inv.Signals, Signal{"git-hook", ".git/hooks/" + e.Name(), false})
			}
		}
	}

	for _, p := range snap.Files {
		base := path.Base(p)
		switch {
		case markerNames[base] != "":
			inv.Markers = append(inv.Markers, Marker{markerNames[base], p})
		case strings.HasSuffix(base, ".sh") && strings.Contains(strings.ToLower(base), "deploy"):
			inv.Markers = append(inv.Markers, Marker{"deploy-script", p})
		case strings.HasSuffix(path.Dir(p), "/migrations") || path.Dir(p) == "migrations":
			inv.Markers = append(inv.Markers, Marker{"migrations", path.Dir(p)})
		}
	}
	inv.Markers = uniqueMarkers(inv.Markers)
	return inv, nil
}

func uniqueMarkers(ms []Marker) []Marker {
	seen := map[Marker]bool{}
	var out []Marker
	for _, m := range ms {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
