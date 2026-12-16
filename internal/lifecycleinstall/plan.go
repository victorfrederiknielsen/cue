// Package lifecycleinstall installs a lifecycle from a source folder: the lifecycle file, its
// jobs, their gates, the files that the gates import, and their skills. Plan reads the source
// and writes nothing. Apply writes all the changes or none.
package lifecycleinstall

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// The kinds of an Entry, in the order of the output.
const (
	KindLifecycle = "lifecycle"
	KindJob       = "job"
	KindGate      = "gate"
	KindSkill     = "skill"
	// KindRecord is the install record: the folder that the install read, kept in the config
	// folder so that the settings screen can write the source files.
	KindRecord = "record"
	// KindSource is the source file: the commit of the install and one hash for each installed
	// file (see source.go).
	KindSource = "source"
)

// The states of an Entry.
const (
	StatusNew     = "new"
	StatusSame    = "same"
	StatusChanged = "changed"
)

// Dest says where the files go.
type Dest struct {
	// JobsDir holds the lifecycle file and the job files.
	JobsDir string
	// Home replaces a leading "~/" of a cwd.
	Home string
	// InstallsDir holds the install records. When it is empty, the plan has no record.
	InstallsDir string
	// Commit is the full SHA of the source folder, or "" when it is unknown. PlanFor runs no
	// git; the caller gives the commit.
	Commit string
	// Modified says that the source folder had uncommitted changes.
	Modified bool
	// RecordFrom is the folder that the install record names, in place of the source folder.
	// cue update sets it, so that the record names the user's checkout and not a temporary
	// folder. It must be an absolute, clean path to an existing folder, with no "..".
	RecordFrom string
}

// checkRecordFrom applies the rules of ReadRecord to a folder that a caller wants in a record.
func checkRecordFrom(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return fmt.Errorf("the record folder %q is not an absolute path", dir)
	}
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		if part == ".." {
			return fmt.Errorf("the record folder %q holds ..", dir)
		}
	}
	if filepath.Clean(dir) != dir {
		return fmt.Errorf("the record folder %q is not a clean path", dir)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("the record folder %s is not a folder", dir)
	}
	return nil
}

// Entry is one file, or one skill folder, of an install.
type Entry struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`  // the name that the output shows
	Src    string `json:"-"`      // a file, or a folder for a skill
	Dst    string `json:"dst"`    // the path that the install writes
	Dir    bool   `json:"dir"`    // a skill folder
	Gate   bool   `json:"gate"`   // the gate of a job, not a file that it imports
	Status string `json:"status"` // new, same, or changed
	// Data holds the new bytes of a file. When it is not nil, Apply writes it and does not
	// read Src.
	Data []byte `json:"-"`
	// OldHash is the hex SHA-256 of the bytes that Dst held when the caller read it. When it
	// is not empty, Apply reads Dst again before the rename and refuses on a mismatch.
	OldHash string `json:"-"`
}

// Plan is the list of changes that an install makes.
type Plan struct {
	Name    string   `json:"name"`
	Jobs    []string `json:"jobs"` // in stage order
	Entries []Entry  `json:"entries"`
	loaded  map[string]*job.Job
}

// Job returns a job of the plan as the source folder holds it, merged with the lifecycle of
// the source folder, or nil.
func (p *Plan) Job(name string) *job.Job { return p.loaded[name] }

// Count returns the number of entries of a kind.
func (p *Plan) Count(kind string) int {
	n := 0
	for _, e := range p.Entries {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// Find returns the entry of a kind and a label, or nil.
func (p *Plan) Find(kind, label string) *Entry {
	for i := range p.Entries {
		if p.Entries[i].Kind == kind && p.Entries[i].Label == label {
			return &p.Entries[i]
		}
	}
	return nil
}

// PlainName checks that a name is a plain file name: no "/", no "..", no leading ".".
func PlainName(name string) error {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return fmt.Errorf("%q is not a plain name", name)
	}
	return nil
}

// KnownIn returns the names of the *.lifecycle.yaml files in a folder.
func KnownIn(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !e.IsDir() && job.IsLifecycleFile(e.Name()) {
			out = append(out, job.LifecycleName(e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// PlanFor reads the source folder and returns the changes for the lifecycle name. It writes
// nothing. A problem in the source stops the plan.
func PlanFor(src, name string, dest Dest) (*Plan, error) {
	if err := PlainName(name); err != nil {
		return nil, fmt.Errorf("lifecycle name %w", err)
	}
	src, err := filepath.Abs(src)
	if err != nil {
		return nil, err
	}
	lcFile := filepath.Join(src, name+job.LifecycleSuffix)
	if _, err := os.Lstat(lcFile); err != nil {
		known := KnownIn(src)
		list := "none"
		if len(known) > 0 {
			list = strings.Join(known, ", ")
		}
		return nil, fmt.Errorf("no lifecycle %q in %s. Known: %s", name, src, list)
	}
	if err := regularInside(src, lcFile); err != nil {
		return nil, err
	}
	l, err := job.LoadLifecycleFile(lcFile)
	if err != nil {
		return nil, err
	}
	if probs := l.CheckJobFiles(src); len(probs) > 0 {
		return nil, fmt.Errorf("%s: %s", filepath.Base(lcFile), strings.Join(probs, "; "))
	}
	jobs := map[string]*job.Job{}
	for _, n := range l.Jobs() {
		if err := PlainName(n); err != nil {
			return nil, fmt.Errorf("job name %w", err)
		}
		j, err := job.LoadNamed(src, n)
		if err != nil {
			return nil, err
		}
		jobs[n] = j
	}
	if probs := l.CheckHandovers(jobs); len(probs) > 0 {
		return nil, fmt.Errorf("lifecycle:%s has a handover problem: %s", name, strings.Join(probs, "; "))
	}

	p := &Plan{Name: name, Jobs: l.Jobs(), loaded: jobs}
	seen := map[string]bool{}
	add := func(e Entry) {
		if seen[e.Kind+"\x00"+e.Dst] {
			return
		}
		seen[e.Kind+"\x00"+e.Dst] = true
		p.Entries = append(p.Entries, e)
	}
	add(Entry{Kind: KindLifecycle, Label: name, Src: lcFile, Dst: filepath.Join(dest.JobsDir, name+job.LifecycleSuffix)})
	for _, n := range p.Jobs {
		file := filepath.Join(src, n+".yaml")
		if err := regularInside(src, file); err != nil {
			return nil, err
		}
		add(Entry{Kind: KindJob, Label: n, Src: file, Dst: filepath.Join(dest.JobsDir, n+".yaml")})
	}
	var skills []Entry
	for _, n := range p.Jobs {
		j := jobs[n]
		cwd := j.Cwd
		if cwd == "~" || strings.HasPrefix(cwd, "~/") {
			cwd = filepath.Join(dest.Home, strings.TrimPrefix(cwd, "~"))
		}
		hasGate := j.Gate != nil && j.Gate.File != ""
		// A skill of a plugin (plugin:name) comes with the plugin: the install copies nothing.
		localSkill := j.Skill != "" && !strings.Contains(j.Skill, ":")
		if hasGate || localSkill {
			if cwd == "" {
				return nil, fmt.Errorf("job:%s has no cwd, so cue cannot place its gate or skill", n)
			}
			if err := checkCwd(cwd, dest.Home); err != nil {
				return nil, fmt.Errorf("job:%s: %w", n, err)
			}
		}
		if hasGate {
			rel := j.Gate.File
			if filepath.IsAbs(rel) || rel == "~" || strings.HasPrefix(rel, "~/") {
				return nil, fmt.Errorf("job:%s: gate.file %q must be a relative path; cue does not write to a path that the source names outright", n, rel)
			}
			rel = filepath.Clean(rel)
			if rel == ".." || strings.HasPrefix(rel, "../") {
				return nil, fmt.Errorf("job:%s: gate.file %q must stay inside the cwd", n, j.Gate.File)
			}
			if err := plainPath(rel); err != nil {
				return nil, fmt.Errorf("job:%s: gate.file: %w", n, err)
			}
			files, err := gateFiles(src, rel)
			if err != nil {
				return nil, fmt.Errorf("job:%s: %w", n, err)
			}
			for i, f := range files {
				add(Entry{Kind: KindGate, Label: f, Gate: i == 0, Src: filepath.Join(src, f), Dst: filepath.Join(cwd, f)})
			}
		}
		if localSkill {
			if err := PlainName(j.Skill); err != nil {
				return nil, fmt.Errorf("job:%s: skill name %w", n, err)
			}
			dir := filepath.Join(src, "skills", j.Skill)
			if err := checkTree(src, dir); err != nil {
				return nil, fmt.Errorf("job:%s: skill %q: %w", n, j.Skill, err)
			}
			skills = append(skills, Entry{Kind: KindSkill, Label: j.Skill, Src: dir, Dir: true,
				Dst: filepath.Join(cwd, ".claude", "skills", j.Skill)})
		}
	}
	for _, e := range skills {
		add(e)
	}
	if dest.InstallsDir != "" {
		recDir := src
		if dest.RecordFrom != "" {
			if err := checkRecordFrom(dest.RecordFrom); err != nil {
				return nil, err
			}
			recDir = dest.RecordFrom
		}
		rec, err := recordBytes(recDir)
		if err != nil {
			return nil, err
		}
		add(Entry{Kind: KindRecord, Label: name, Dst: filepath.Join(dest.InstallsDir, name+".yaml"), Data: rec})
		data, err := sourceBytes(p, dest)
		if err != nil {
			return nil, err
		}
		add(Entry{Kind: KindSource, Label: name, Dst: SourceFile(dest.InstallsDir, name), Data: data})
	}
	for i := range p.Entries {
		e := &p.Entries[i]
		e.Status, err = compare(*e)
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// gateFiles returns the gate (a path relative to src) and the files that it imports, in
// first-use order. An import comes after the file that names it.
func gateFiles(src, rel string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	var walk func(rel string) error
	walk = func(rel string) error {
		if seen[rel] {
			return nil
		}
		seen[rel] = true
		path := filepath.Join(src, rel)
		if err := regularInside(src, path); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		out = append(out, rel)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var next []string
		for _, imp := range Imports(b) {
			target, err := importTarget(rel, imp)
			if err != nil {
				return err
			}
			if target == "" {
				continue
			}
			if _, err := os.Lstat(filepath.Join(src, target)); err != nil {
				return fmt.Errorf("%s imports %s, which is not in the source folder", rel, imp)
			}
			next = append(next, target)
		}
		for _, t := range next {
			if err := walk(t); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(rel); err != nil {
		return nil, err
	}
	return out, nil
}

// checkCwd checks the folder that gets the gates and skills of a job: an absolute path that is
// not the home folder and does not hold it. home is Dest.Home; the home folder of the user
// counts too.
func checkCwd(cwd, home string) error {
	if !filepath.IsAbs(cwd) {
		return fmt.Errorf("cwd %q is not an absolute path", cwd)
	}
	cwd = filepath.Clean(cwd)
	homes := []string{home}
	if h, err := os.UserHomeDir(); err == nil {
		homes = append(homes, h)
	}
	cwds := []string{cwd}
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		cwds = append(cwds, r)
	}
	refuse := fmt.Errorf("cwd %s is the home folder or a folder that holds it; cue install does not write gates and skills there", cwd)
	for _, c := range cwds {
		if c == string(filepath.Separator) {
			return refuse
		}
	}
	for _, h := range homes {
		if h == "" || !filepath.IsAbs(h) {
			continue
		}
		hs := []string{filepath.Clean(h)}
		if r, err := filepath.EvalSymlinks(h); err == nil {
			hs = append(hs, r)
		}
		for _, h := range hs {
			for _, c := range cwds {
				if c == h || strings.HasPrefix(h, c+string(filepath.Separator)) {
					return refuse
				}
			}
		}
	}
	return nil
}

// importTarget returns the file, relative to the source folder, that the module name imp
// names in the file rel. It returns "" for a module that the install does not copy: a
// package, a node: module, or the kit in a .cue folder. It refuses a local module that is
// not a .ts file, that is outside the source folder, or whose path has a dot-folder or a
// dot-file.
func importTarget(rel, imp string) (string, error) {
	if strings.HasPrefix(imp, "/") || strings.HasPrefix(imp, "file:") {
		return "", fmt.Errorf("%s imports %s, which is outside the source folder", rel, imp)
	}
	if !strings.HasPrefix(imp, "./") && !strings.HasPrefix(imp, "../") {
		return "", nil
	}
	target := filepath.Clean(filepath.Join(filepath.Dir(rel), imp))
	if target == ".." || strings.HasPrefix(target, "../") {
		return "", fmt.Errorf("%s imports %s, which is outside the source folder", rel, imp)
	}
	parts := strings.Split(target, "/")
	for _, part := range parts[:len(parts)-1] {
		if part == ".cue" {
			return "", nil // the kit; cue gate init writes it
		}
	}
	if err := plainPath(target); err != nil {
		return "", fmt.Errorf("%s imports %s: %w", rel, imp, err)
	}
	return target, nil
}

// plainPath checks a clean relative path of a gate or a file that a gate imports: it is a
// .ts file, and no part of it starts with a dot.
func plainPath(rel string) error {
	if !strings.HasSuffix(rel, ".ts") {
		return fmt.Errorf("%s is not a .ts file; cue install copies only .ts files", rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("%s has a part that starts with a dot; cue install does not write a dot-file or into a dot-folder", rel)
		}
	}
	return nil
}

// regularInside checks that path is a regular file, not a symlink, and that it stays inside src.
func regularInside(src, path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; cue does not copy a symlink or a special file", path)
	}
	return inside(src, path)
}

// inside checks that path, with its symlinks resolved, stays inside src.
func inside(src, path string) error {
	rs, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	rp, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if rp != rs && !strings.HasPrefix(rp, rs+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the source folder", path)
	}
	return nil
}

// checkTree checks that dir is a folder of regular files and folders, with no symlink, inside src.
func checkTree(src, dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if err := inside(src, dir); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file; cue does not copy a symlink or a special file", p)
		}
		return nil
	})
}

// tree reads a folder as a map from a relative path to the bytes of the file.
func tree(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = b
		return nil
	})
	return out, err
}

// compare says whether the destination of an entry is new, the same, or changed.
func compare(e Entry) (string, error) {
	fi, err := os.Lstat(e.Dst)
	if os.IsNotExist(err) {
		return StatusNew, nil
	}
	if err != nil {
		return "", err
	}
	if e.Dir {
		if !fi.IsDir() {
			return StatusChanged, nil
		}
		a, err := tree(e.Src)
		if err != nil {
			return "", err
		}
		b, err := tree(e.Dst)
		if err != nil {
			return StatusChanged, nil
		}
		if len(a) != len(b) {
			return StatusChanged, nil
		}
		for k, v := range a {
			if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
				return StatusChanged, nil
			}
		}
		return StatusSame, nil
	}
	if !fi.Mode().IsRegular() {
		return StatusChanged, nil
	}
	a := e.Data
	if a == nil {
		var err error
		if a, err = os.ReadFile(e.Src); err != nil {
			return "", err
		}
	}
	b, err := os.ReadFile(e.Dst)
	if err != nil {
		return "", err
	}
	if bytes.Equal(a, b) {
		return StatusSame, nil
	}
	return StatusChanged, nil
}
