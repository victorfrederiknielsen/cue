package settings

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// TargetKind says which files a save writes.
type TargetKind int

const (
	// Plain is a job file with no source and no lifecycle.
	Plain TargetKind = iota
	// Sourced is a job that a .job.ts source renders, with no lifecycle.
	Sourced
	// Installed is a job file of a lifecycle that cue install copied, with no source.
	Installed
	// InstalledSourced is an installed job that a .job.ts source renders.
	InstalledSourced
	// Lifecycle is a lifecycle file, for a save on the Lifecycle tab.
	Lifecycle
)

// Target is the list of files that one save writes, in write order.
type Target struct {
	Kind TargetKind
	// Name is the job, or the lifecycle for Kind Lifecycle.
	Name string
	// LifecycleName is the lifecycle of the job, or "".
	LifecycleName string
	Jobs          string // the jobs folder
	From          string // the install folder; "" when Kind has no install folder
	Source        string // the .job.ts path; "" when there is no source
}

// yamlName is the file name of the job, or of the lifecycle file.
func (t *Target) yamlName() string {
	if t.Kind == Lifecycle {
		return t.Name + job.LifecycleSuffix
	}
	return t.Name + ".yaml"
}

// YAMLFiles returns the YAML files that the save writes: the install folder first, then the
// jobs folder.
func (t *Target) YAMLFiles() []string {
	var out []string
	if t.From != "" {
		out = append(out, filepath.Join(t.From, t.yamlName()))
	}
	return append(out, filepath.Join(t.Jobs, t.yamlName()))
}

// Files returns every file of the save in write order: the source, then the YAML files.
func (t *Target) Files() []string {
	var out []string
	if t.Source != "" {
		out = append(out, t.Source)
	}
	return append(out, t.YAMLFiles()...)
}

// First returns the first file of the save.
func (t *Target) First() string { return t.Files()[0] }

// Writes returns the two lines under the detail block: the first file, and what follows it.
func (t *Target) Writes() []string {
	first := filepath.Base(t.First())
	if t.From != "" {
		first += " (" + t.lifecycleOf() + " install folder)"
	}
	switch t.Kind {
	case Sourced:
		return []string{first, "then renders it and writes " + t.yamlName()}
	case Installed:
		return []string{first, "then updates the copy in the jobs folder"}
	case InstalledSourced:
		return []string{first, "then renders it and updates the copy in the jobs folder"}
	case Lifecycle:
		return []string{first, "then updates the copy in the jobs folder"}
	}
	return []string{first}
}

func (t *Target) lifecycleOf() string {
	if t.Kind == Lifecycle {
		return t.Name
	}
	return t.LifecycleName
}

// noRecordText is the refusal for a lifecycle that cue installed before it kept a record.
func noRecordText(lifecycle string) string {
	return fmt.Sprintf("%s was installed before cue recorded its folder. Run cue install lifecycle:%s --from <dir> once, then try again.", lifecycle, lifecycle)
}

// folderOf returns the install folder of a lifecycle, or the reason that the app cannot write it.
func (s *Store) folderOf(lifecycle string) (string, string) {
	if s.InstallsDir == "" {
		return "", noRecordText(lifecycle)
	}
	from, err := lifecycleinstall.ReadRecord(s.InstallsDir, lifecycle)
	switch {
	case errors.Is(err, lifecycleinstall.ErrNoRecord):
		return "", noRecordText(lifecycle)
	case err != nil:
		return "", err.Error()
	case filepath.Clean(from) == filepath.Clean(s.JobsDir):
		return "", fmt.Sprintf("the install folder of %s is the jobs folder, so there is no source to write", lifecycle)
	}
	return from, ""
}

// jobTarget classifies a job from the bytes of its jobs-folder file. why is the reason that the
// app cannot write the job, or "".
func (s *Store) jobTarget(name string, raw []byte, lcs *job.Lifecycles) (t *Target, why string) {
	t = &Target{Name: name, Jobs: s.JobsDir}
	if lc, cause := lcs.Broken(name); cause != nil {
		return nil, fmt.Sprintf("%s belongs to the lifecycle %s, which does not load. Fix the lifecycle first.", name, lc)
	}
	if l := lcs.For(name); l != nil {
		from, why := s.folderOf(l.Name)
		if why != "" {
			return nil, why
		}
		t.LifecycleName, t.From = l.Name, from
	}
	srcs := job.ParseHeader(raw)
	if len(srcs) > 0 {
		if want := name + gate.SourceSuffix; srcs[0].Path != want {
			return nil, fmt.Sprintf("%s.yaml is rendered from %s, not from %s. Edit it in the file.", name, srcs[0].Path, want)
		}
		dir := t.Jobs
		if t.From != "" {
			dir = t.From
		}
		t.Source = filepath.Join(dir, name+gate.SourceSuffix)
	}
	switch {
	case t.Source != "" && t.From != "":
		t.Kind = InstalledSourced
	case t.Source != "":
		t.Kind = Sourced
	case t.From != "":
		t.Kind = Installed
	default:
		t.Kind = Plain
	}
	return t, ""
}

// lifecycleTarget classifies a save on the Lifecycle tab.
func (s *Store) lifecycleTarget(name string) (*Target, string) {
	from, why := s.folderOf(name)
	if why != "" {
		return nil, why
	}
	return &Target{Kind: Lifecycle, Name: name, Jobs: s.JobsDir, From: from}, ""
}

// The test hooks of the save. A test sets one to change a file at the point that the name says.
var (
	hookAfterBaseChecks func()
	hookAfterRender     func()
)

// baseError is the message of a failed base check. file is the file that changed.
func baseError(t *Target, file string) error {
	end := "then run cue install."
	if t.Kind == Sourced {
		end = "then run cue job render " + filepath.Base(t.Source) + "."
	}
	return fmt.Errorf("not saved: %s changed since the last install or render. Check it, %s", file, end)
}

// baseChecks runs the checks that come before any render and before any write that reads an
// install folder. raw holds the bytes that the save read, by path. They apply to every kind
// except Plain.
func baseChecks(t *Target, raw map[string][]byte) error {
	if t.Kind == Plain {
		return nil
	}
	// 1. The install-folder file is the installed copy, byte for byte.
	if t.From != "" {
		files := t.YAMLFiles()
		if !bytes.Equal(raw[files[0]], raw[files[1]]) {
			return baseError(t, filepath.Base(files[0]))
		}
	}
	if t.Source == "" {
		return nil
	}
	dir := filepath.Dir(t.Source)
	yamlBytes := raw[filepath.Join(dir, t.yamlName())]
	// 3. The header paths stay inside the folder.
	for _, src := range job.ParseHeader(yamlBytes) {
		if !insideFolder(dir, src.Path) {
			return baseError(t, src.Path)
		}
	}
	// 2. The source matches its last render.
	if _, changed := job.SourceChangedIn(yamlBytes, dir); changed != "" {
		return baseError(t, changed)
	}
	return nil
}

// insideFolder reports whether a header path is relative, has no "..", and resolves, with its
// symlinks resolved, inside the folder.
func insideFolder(dir, rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return false
		}
	}
	rd, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	rp, err := filepath.EvalSymlinks(filepath.Join(dir, rel))
	if err != nil {
		return false
	}
	return rp == rd || strings.HasPrefix(rp, rd+string(filepath.Separator))
}

// sourcePath maps a row's key path to the key path in a job source. gate.env is the top-level
// env of job(). A source has a code gate, so the other gate keys are not keys of a source.
func sourcePath(path []string) ([]string, error) {
	if len(path) > 0 && path[0] == "gate" {
		if len(path) == 2 && path[1] == "env" {
			return []string{"env"}, nil
		}
		return nil, errors.New("a source has a code gate")
	}
	return path, nil
}

// checkRenderModules checks the modules of a render against the old header: the modules and the
// source must equal the files of the header, without the gate file, and each file except the
// source must still have the hash of the header.
//
// The render adds the gate file to the header from the job that it loads on its own, so the gate
// file may be named by the job with its lifecycle or without it. gateOf lists both loads of the
// old job; a nil entry is a load that failed.
func checkRenderModules(dir, source string, oldHeader []job.Source, gateOf []*job.Job, modules []string) error {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	srcAbs := filepath.Join(realDir, filepath.Base(source))
	header := map[string]bool{}
	for _, h := range oldHeader {
		header[filepath.Join(realDir, filepath.FromSlash(h.Path))] = true
	}
	isGate := map[string]bool{}
	for _, j := range gateOf {
		if j == nil || j.Gate == nil || j.Gate.File == "" {
			continue
		}
		g := gate.GateFile(j)
		if !filepath.IsAbs(g) {
			g = filepath.Join(realDir, g)
		}
		if real, err := filepath.EvalSymlinks(g); err == nil {
			g = real
		}
		isGate[g] = true
	}
	loaded := map[string]bool{srcAbs: true}
	for _, m := range modules {
		loaded[m] = true
	}
	for m := range loaded {
		if !header[m] {
			return fmt.Errorf("the render loaded %s, which the header does not list", relTo(realDir, m))
		}
	}
	for h := range header {
		if !loaded[h] && !isGate[h] {
			return fmt.Errorf("the render did not load %s, which the header lists", relTo(realDir, h))
		}
	}
	for _, h := range oldHeader {
		if filepath.Join(realDir, filepath.FromSlash(h.Path)) == srcAbs {
			continue
		}
		sum, err := job.HashFile(filepath.Join(dir, filepath.FromSlash(h.Path)))
		if err != nil || sum != h.Sum {
			return fmt.Errorf("%s changed during the render", h.Path)
		}
	}
	return nil
}

func relTo(dir, p string) string {
	if r, err := filepath.Rel(dir, p); err == nil {
		return r
	}
	return p
}

// edit is the change of one key: a scalar, a list or a mapping (node), or a clear. path is the
// key path in the YAML file; a source maps it with sourcePath.
type edit struct {
	path   []string
	scalar Scalar
	node   *yaml.Node // a list or a mapping; nil for a scalar or a clear
	list   []string   // the entries of a list, for a source
	clear  bool
}

// want returns the value that the file holds after the edit, as a decoder gives it back.
func (e edit) want() (any, error) {
	if e.node == nil {
		return e.scalar.any, nil
	}
	var v any
	if err := e.node.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// applyMap applies the edits to a decoded file.
func applyMap(m map[string]any, es []edit) error {
	for _, e := range es {
		if e.clear {
			clearPath(m, e.path)
			continue
		}
		w, err := e.want()
		if err != nil {
			return err
		}
		if !setPath(m, e.path, w) {
			return fmt.Errorf("%s is not a mapping", strings.Join(e.path, "."))
		}
	}
	return nil
}

// applyYAML applies the edits to the bytes of a YAML file, one at a time.
func applyYAML(raw []byte, es []edit) ([]byte, error) {
	out := raw
	var err error
	for _, e := range es {
		switch {
		case e.clear:
			out, err = Clear(out, e.path)
		case e.node != nil:
			out, err = SetNode(out, e.path, e.node)
		default:
			out, err = Set(out, e.path, e.scalar)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// applySource applies the edits to the bytes of a job source, one at a time. It refuses a
// mapping: the lexer reads an object as code.
func applySource(src []byte, es []edit) ([]byte, error) {
	out := src
	for _, e := range es {
		jts, err := ParseJobTS(out)
		if err != nil {
			return nil, fmt.Errorf("%w: the source", ErrSetInCode)
		}
		sp, err := sourcePath(e.path)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrReadOnly, err)
		}
		switch {
		case e.clear:
			out, err = jts.Clear(sp)
		case e.node != nil && e.node.Kind == yaml.SequenceNode:
			out, err = jts.SetList(sp, e.list)
		case e.node != nil:
			return nil, fmt.Errorf("%w: %s is an object in the source", ErrReadOnly, strings.Join(e.path, "."))
		default:
			out, err = jts.Set(sp, e.scalar)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// expectedJob makes the job that a save must produce: the old job file with the edits applied,
// loaded with the lifecycle l. It writes nothing and renders nothing.
func expectedJob(name string, oldYAML []byte, es []edit, l *job.Lifecycle) (*job.Job, error) {
	var m map[string]any
	if err := yaml.Unmarshal(oldYAML, &m); err != nil {
		return nil, fmt.Errorf("the old job file does not decode: %v", err)
	}
	if m == nil {
		m = map[string]any{}
	}
	if err := applyMap(m, es); err != nil {
		return nil, err
	}
	b, err := yaml.Marshal(m)
	if err != nil {
		return nil, err
	}
	return job.LoadBytesIn(name+".yaml", b, l)
}

// checkRenderJob loads the new render with the lifecycle l and requires it to equal the expected
// job. label names the key that the user changed, for the message.
func checkRenderJob(name string, want *job.Job, rendered []byte, label string, l *job.Lifecycle) (*job.Job, error) {
	file := name + ".yaml"
	got, err := job.LoadBytesIn(file, rendered, l)
	if err != nil {
		return nil, err
	}
	if reflect.DeepEqual(want, got) {
		return got, nil
	}
	var diff []string
	t := reflect.TypeOf(*want)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		key := strings.Split(f.Tag.Get("yaml"), ",")[0]
		if !f.IsExported() || key == "" || key == "-" {
			continue
		}
		if !reflect.DeepEqual(reflect.ValueOf(*want).Field(i).Interface(), reflect.ValueOf(*got).Field(i).Interface()) {
			diff = append(diff, key)
		}
	}
	if len(diff) == 0 {
		diff = []string{"the job"}
	}
	return nil, fmt.Errorf("not saved: the render changes more than %s: %s", label, strings.Join(diff, ", "))
}
