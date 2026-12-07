package initaudit

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// prodRule is a command that a job never runs. A production rule changes something that
// users see or pay for; the others run code from outside the repository.
type prodRule struct {
	name       string
	production bool
	re         *regexp.Regexp
}

// ProductionTable is the fixed list of commands that cue never grants to a job that cue
// init writes. The audit may add commands to a job's refused list, never remove one.
var ProductionTable = []prodRule{
	{"wrangler deploy", true, regexp.MustCompile(`\bwrangler\s+(deploy|publish)\b`)},
	{"wrangler secret", true, regexp.MustCompile(`\bwrangler\s+(secret|versions|r2|kv|queues|pages\s+deploy)\b`)},
	{"wrangler --remote", true, regexp.MustCompile(`\bwrangler\b[^\n|;&]*\s--remote\b`)},
	{"gh workflow run", true, regexp.MustCompile(`\bgh\s+(workflow\s+run|run\s+rerun|release\s+create)\b`)},
	{"git push", true, regexp.MustCompile(`\bgit\s+push\b`)},
	{"npm publish", true, regexp.MustCompile(`\b(npm|pnpm|yarn)\s+publish\b`)},
	{"terraform apply", true, regexp.MustCompile(`\b(terraform|tofu)\s+(apply|destroy)\b`)},
	{"kubectl apply", true, regexp.MustCompile(`\bkubectl\s+(apply|delete|rollout|scale|set)\b`)},
	{"helm upgrade", true, regexp.MustCompile(`\bhelm\s+(install|upgrade|uninstall|rollback)\b`)},
	{"fly deploy", true, regexp.MustCompile(`\b(fly|flyctl)\s+deploy\b`)},
	{"vercel deploy", true, regexp.MustCompile(`\bvercel\b[^\n|;&]*(\bdeploy\b|--prod\b)`)},
	{"npx", false, regexp.MustCompile(`\b(npx|bunx)\b|\b(npm|pnpm|yarn)\s+(exec|dlx)\b`)},
	{"wrangler", false, regexp.MustCompile(`\bwrangler\b`)},
}

// childProcessRe finds JavaScript and TypeScript code that starts other programs.
var childProcessRe = regexp.MustCompile(`\b(spawn|spawnSync|exec|execSync|execFile|execFileSync|execa)\s*\(|child_process`)

// Taint is a place in the repository that reaches a command in ProductionTable.
type Taint struct {
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Script     string `json:"script,omitempty"` // the package.json script, when the taint is one
	Rule       string `json:"rule"`
	Production bool   `json:"production"`
	Via        string `json:"via,omitempty"` // the script or file that it reaches the command through
}

// ScanProduction finds the scripts and files in the snapshot that reach a command in
// ProductionTable: package.json scripts (through npm run chains and the shell scripts
// they call), shell scripts, Makefiles, and JavaScript or TypeScript files that start
// programs. The scan is a hint for the policy and the screen; the sandbox is the fence.
func ScanProduction(s *Snapshot) []Taint {
	var out []Taint
	shell := map[string][]Taint{}
	for _, p := range s.Files {
		base := path.Base(p)
		switch {
		case strings.HasSuffix(base, ".sh") || base == "Makefile" || strings.HasSuffix(base, ".mk"):
			ts := scanLines(s, p, func(string) bool { return true })
			shell[p] = ts
			out = append(out, ts...)
		case isJS(base):
			if hasChildProcess(s, p) {
				out = append(out, scanLines(s, p, func(l string) bool { return true })...)
			}
		}
	}
	for _, p := range s.Files {
		if path.Base(p) == "package.json" {
			out = append(out, scanScripts(s, p, shell)...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

func isJS(base string) bool {
	for _, ext := range []string{".js", ".mjs", ".cjs", ".ts", ".mts", ".cts"} {
		if strings.HasSuffix(base, ext) && !strings.HasSuffix(base, ".d.ts") {
			return true
		}
	}
	return false
}

func hasChildProcess(s *Snapshot, p string) bool {
	for _, l := range readLines(filepath.Join(s.Dir, p)) {
		if childProcessRe.MatchString(l) {
			return true
		}
	}
	return false
}

// match returns the first rule in ProductionTable that a command line reaches.
func match(line string) (prodRule, bool) {
	if c := strings.TrimSpace(line); strings.HasPrefix(c, "#") || strings.HasPrefix(c, "//") {
		return prodRule{}, false
	}
	for _, r := range ProductionTable {
		if r.re.MatchString(line) {
			return r, true
		}
	}
	return prodRule{}, false
}

func scanLines(s *Snapshot, p string, keep func(string) bool) []Taint {
	var out []Taint
	for i, l := range readLines(filepath.Join(s.Dir, p)) {
		if !keep(l) {
			continue
		}
		if r, ok := match(l); ok {
			out = append(out, Taint{Path: p, Line: i + 1, Rule: r.name, Production: r.production})
		}
	}
	return out
}

var npmRunRe = regexp.MustCompile(`\b(?:npm|pnpm|yarn|bun)\s+(?:run\s+)?([A-Za-z0-9:_.-]+)`)
var shellRefRe = regexp.MustCompile(`(?:^|[\s;&|(])(?:bash\s+|sh\s+|zsh\s+|\./)?([A-Za-z0-9_./-]+\.sh)\b`)

// scanScripts taints each script in a package.json that reaches a production command,
// directly, through another script (npm run x), or through a shell script it calls.
func scanScripts(s *Snapshot, p string, shell map[string][]Taint) []Taint {
	b, err := os.ReadFile(filepath.Join(s.Dir, p))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil || len(pkg.Scripts) == 0 {
		return nil
	}
	lines := readLines(filepath.Join(s.Dir, p))
	lineOf := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, `"`+name+`"`) {
				return i + 1
			}
		}
		return 1
	}
	dir := path.Dir(p)
	var reach func(name string, seen map[string]bool) (prodRule, string, bool)
	reach = func(name string, seen map[string]bool) (prodRule, string, bool) {
		if seen[name] {
			return prodRule{}, "", false
		}
		seen[name] = true
		cmd := pkg.Scripts[name]
		best, via, found := prodRule{}, "", false
		take := func(r prodRule, v string) {
			if !found || (r.production && !best.production) {
				best, via, found = r, v, true
			}
		}
		if r, ok := match(cmd); ok {
			take(r, "")
		}
		for _, m := range npmRunRe.FindAllStringSubmatch(cmd, -1) {
			if _, ok := pkg.Scripts[m[1]]; ok {
				if r, _, ok := reach(m[1], seen); ok {
					take(r, "npm run "+m[1])
				}
			}
		}
		for _, m := range shellRefRe.FindAllStringSubmatch(cmd, -1) {
			sp := path.Clean(path.Join(dir, m[1]))
			for _, t := range shell[sp] {
				take(prodRule{name: t.Rule, production: t.Production}, sp)
			}
		}
		return best, via, found
	}
	names := make([]string, 0, len(pkg.Scripts))
	for n := range pkg.Scripts {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Taint
	for _, n := range names {
		if r, via, ok := reach(n, map[string]bool{}); ok {
			out = append(out, Taint{Path: p, Line: lineOf(n), Script: n, Rule: r.name, Production: r.production, Via: via})
		}
	}
	return out
}
