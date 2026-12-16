package gate

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// maxProtected is the most files that ProtectedFiles follows through imports for one job.
const maxProtected = 500

// importRe finds the module of an import or export statement, a side-effect import, and a
// dynamic import with a literal module name.
var importRe = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(\s*|\bimport\s+)["']([^"'\n]+)["']`)

// ProtectedFiles returns the files and folders that the daemon runs, or reads as code, for a
// job's gate, outside the sandbox: the gate file, every .ts file of its folder, its .cue kit
// folder, and each local module that these import, followed through imports; for a command
// gate, each word of the command that names a file; and the job sources that cue job render
// read. A run may never write them. The paths are absolute and clean, and the list is sorted.
func ProtectedFiles(j *job.Job) []string {
	var out []string
	add := func(p string) {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	g := j.Gate
	if g == nil {
		g = &job.Gate{}
	}
	if g.File != "" {
		file := GateFile(j)
		dir := filepath.Dir(file)
		add(file)
		add(filepath.Join(dir, ".cue"))
		queue := []string{file}
		for _, f := range tsFiles(dir) {
			add(f)
			queue = append(queue, f)
		}
		seen := map[string]bool{}
		for len(queue) > 0 && len(seen) < maxProtected {
			f := queue[0]
			queue = queue[1:]
			if seen[f] {
				continue
			}
			seen[f] = true
			for _, m := range localImports(f) {
				add(m)
				queue = append(queue, m)
			}
		}
	}
	for _, a := range g.Command {
		if p := commandFile(a, j.Cwd); p != "" {
			add(p)
		}
	}
	if j.File != "" {
		if raw, err := os.ReadFile(j.File); err == nil {
			for _, s := range job.ParseHeader(raw) {
				add(filepath.Clean(filepath.Join(filepath.Dir(j.File), s.Path)))
			}
		}
	}
	slices.Sort(out)
	return out
}

// commandFile returns the absolute path of a word of a gate command that names a regular
// file, or "". A word that is not absolute is read from the job's cwd.
func commandFile(a, cwd string) string {
	if strings.HasPrefix(a, "~/") {
		home, _ := os.UserHomeDir()
		a = filepath.Join(home, a[2:])
	}
	if !filepath.IsAbs(a) {
		if cwd == "" || !strings.ContainsAny(a, "/.") {
			return ""
		}
		a = filepath.Join(cwd, a)
	}
	if st, err := os.Stat(a); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return filepath.Clean(a)
}

// localImports returns the files of the local modules that a source file imports: a module
// name that starts with ./, ../, or /, resolved as node resolves it with or without an
// extension. A module that does not exist is left out.
func localImports(file string) []string {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range importRe.FindAllStringSubmatch(string(b), -1) {
		spec := m[1]
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") && !strings.HasPrefix(spec, "/") {
			continue
		}
		base := spec
		if !filepath.IsAbs(base) {
			base = filepath.Join(filepath.Dir(file), spec)
		}
		for _, c := range []string{base, base + ".ts", base + ".mts", base + ".js", base + ".mjs",
			filepath.Join(base, "index.ts"), filepath.Join(base, "index.js")} {
			if st, err := os.Stat(c); err == nil && st.Mode().IsRegular() {
				out = append(out, filepath.Clean(c))
				break
			}
		}
	}
	return out
}
