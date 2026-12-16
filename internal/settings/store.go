package settings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// ErrConflict means that the file changed on disk after the form read it.
var ErrConflict = errors.New("the file changed on disk")

// ErrReadOnly means that the app does not write this job.
var ErrReadOnly = errors.New("the job is read-only here")

// Edit-in-file reasons.
const (
	EditInFile = "edit in file"
	// SetInCode is the value of a row that a source computes. The app does not change it.
	SetInCode = "set in code"
)

// RowState is one row of the Settings screen.
type RowState struct {
	Row      Row
	Key      string
	Value    string
	From     string // job, lifecycle, global, or default
	Set      bool   // the file sets the key
	Editable bool
	Why      string // when not editable: the reason
	// Entries holds the own entries of a KindList row, from the file.
	Entries []string
	// Groups holds the own lists of a KindPolicy row, by name, from the file.
	Groups map[string][]string
	// Servers holds the own servers of a KindServers row, from the file.
	Servers []Server
}

// View is the screen data for one file.
type View struct {
	Level Level
	Job   string // the job name, for LevelJob
	// Lifecycle is the lifecycle name: for LevelLifecycle the tab's lifecycle, for LevelJob the
	// lifecycle of the job, or "".
	Lifecycle string
	File      string // the base name of the first file of the save
	Path      string // the full path of the first file
	Hash      string // the hash of the bytes of the first file that the view read
	// Hashes holds the hash of each file of the save, by path.
	Hashes map[string]string
	// Source is the base name of the .job.ts source of a rendered job, or "".
	Source string
	// From is the install folder of a lifecycle job or of the Lifecycle tab, or "".
	From string
	// Writes is the text under the detail block: the first file, and what follows it.
	Writes []string
	Rows   []RowState
	// Widens lists the rows that widen a run, for the Job tab and the Lifecycle tab.
	Widens []RowState
	// Shared lists the values of the lifecycle file that the app shows and does not change
	// (vars and secrets), for the Lifecycle tab.
	Shared []RowState
	// Jobs lists the jobs of the lifecycle, for the Lifecycle tab.
	Jobs []string
	// Own maps each row key of the Lifecycle tab to the jobs that set their own value and so
	// keep it.
	Own map[string][]string
	// ReadOnly says why the whole file is read-only, or "".
	ReadOnly string
	// LoadErr is the loader's words when the file does not load, or "".
	LoadErr string
}

// Change is one save.
type Change struct {
	Level     Level
	Job       string // the job name, for LevelJob
	Lifecycle string // the lifecycle name, for LevelLifecycle
	Key       string
	Value     Value
	Clear     bool
	Hash      string // the hash of the first file that the view had
	// Hashes holds the hash of each file that the view had, by path. When it is empty, only
	// Hash counts.
	Hashes map[string]string
	// Confirm is the name that the user typed for a change that widens a run. Save writes a
	// widening change only when it is exactly Widening.Expect.
	Confirm string
	// Restore is set on an undo: the bytes that the edited file had before the change. Save
	// writes them in place of the edit, after the same hash, load, and widen checks.
	Restore []byte
}

// Result says what a save wrote.
type Result struct {
	File     string // the first file that the save wrote
	Key      string
	Old, New string // the displayed values
	Hash     string // the hash of the new bytes of the first file
	// Rendered is true when the save rendered a source.
	Rendered bool
	// DaemonDown is true when the reload call failed: the daemon is not running.
	DaemonDown bool
	// Undo is the change that puts the old value back, or nil when there is none. Its hashes are
	// those of the files after the write, so a hand edit makes the undo fail with ErrConflict. It
	// has no Confirm: an undo that widens a run asks again.
	Undo *Change
}

// Writer is what the TUI uses. A test gives it a fake.
type Writer interface {
	Job(name string) (*View, error)
	Lifecycle(name string) (*View, error)
	Global() (*View, error)
	Save(c Change) (Result, error)
	// Check runs the checks of Save and stops before any write, render, or announce. It returns
	// the widening of the change, or nil when the change does not widen a run.
	Check(c Change) (*Widening, error)
}

// Store reads and writes the real files.
type Store struct {
	ConfigFile string
	JobsDir    string
	// InstallsDir holds the install records of the lifecycles.
	InstallsDir string
	// Announce runs before the rename, with the base name of the file in the jobs folder and the
	// hash of its new bytes. The TUI tells the daemon, so that its log line says who made the
	// change.
	Announce func(file, hash string)
	// Reload runs after the rename. The TUI asks the daemon to reload. An error means that
	// the daemon is not running; the file is saved all the same.
	Reload func() error
}

// New returns a Store for the files of the user.
func New() *Store {
	return &Store{ConfigFile: paths.ConfigFile(), JobsDir: paths.JobsDir(), InstallsDir: paths.InstallsDir()}
}

var jobName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (s *Store) jobFile(name string) (string, error) {
	if !jobName.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".lifecycle") {
		return "", fmt.Errorf("%q is not a job name", name)
	}
	return filepath.Join(s.JobsDir, name+".yaml"), nil
}

func (s *Store) lifecycleFile(name string) (string, error) {
	if !jobName.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".lifecycle") {
		return "", fmt.Errorf("%q is not a lifecycle name", name)
	}
	return filepath.Join(s.JobsDir, name+job.LifecycleSuffix), nil
}

// readRegular reads a file that is not a symlink, in a folder that is not a symlink.
func readRegular(path string) ([]byte, error) {
	if err := checkTarget(path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// readFiles reads each file of a save. None may be a symlink, or in a folder that is one.
func readFiles(files []string) (map[string][]byte, error) {
	raw := map[string][]byte{}
	for _, f := range files {
		b, err := readRegular(f)
		if err != nil {
			return nil, err
		}
		raw[f] = b
	}
	return raw, nil
}

func checkTarget(path string) error {
	if fi, err := os.Lstat(filepath.Dir(path)); err != nil {
		return err
	} else if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink", filepath.Base(filepath.Dir(path)))
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	return nil
}

// Global reads the Global tab.
func (s *Store) Global() (*View, error) {
	raw, err := readRegular(s.ConfigFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			raw = nil
		} else {
			return nil, err
		}
	}
	return globalView(s.ConfigFile, raw), nil
}

func globalView(path string, raw []byte) *View {
	h := lifecycleinstall.HashHex(raw)
	v := &View{Level: LevelGlobal, File: filepath.Base(path), Path: path, Hash: h, Hashes: map[string]string{path: h}}
	v.Writes = []string{v.File}
	c, _, err := config.ParseChecked(raw)
	if err != nil {
		v.LoadErr = err.Error()
	}
	vals := GlobalValues(c)
	for _, r := range RowsFor(LevelGlobal) {
		rs := RowState{Row: r, Key: r.Key, Value: vals[r.Key], From: "default"}
		if err == nil {
			rs.Set, _ = Has(raw, r.Path())
			if rs.Set {
				rs.From = "global"
			}
			if e := CanSet(raw, r.Path()); e != nil {
				rs.Why = EditInFile + ": " + reason(e)
			} else {
				rs.Editable = true
			}
		} else {
			rs.Why = EditInFile + ": " + v.LoadErr
		}
		v.Rows = append(v.Rows, rs)
	}
	return v
}

// reason is the text of a refusal without its prefix.
func reason(err error) string {
	return strings.TrimPrefix(err.Error(), ErrCannotSplice.Error()+": ")
}

// Job reads the Job tab for one job.
func (s *Store) Job(name string) (*View, error) {
	path, err := s.jobFile(name)
	if err != nil {
		return nil, err
	}
	raw, err := readRegular(path)
	if err != nil {
		return nil, err
	}
	return s.jobView(name, path, raw), nil
}

func (s *Store) jobView(name, path string, raw []byte) *View {
	h := lifecycleinstall.HashHex(raw)
	v := &View{Level: LevelJob, Job: name, File: filepath.Base(path), Path: path, Hash: h, Hashes: map[string]string{path: h}}
	lcs := job.LoadLifecycles(s.JobsDir)
	t, why := s.jobTarget(name, raw, lcs)
	v.ReadOnly = why
	v.Writes = []string{v.File}
	var jts *JobTS
	var jtsErr error
	if t != nil {
		v.Lifecycle, v.From = t.LifecycleName, t.From
		v.Writes = t.Writes()
		v.Hashes = map[string]string{}
		for _, f := range t.Files() {
			b, err := readRegular(f)
			if err != nil {
				v.ReadOnly = err.Error()
				break
			}
			v.Hashes[f] = lifecycleinstall.HashHex(b)
			if f == t.Source {
				v.Source = filepath.Base(f)
				jts, jtsErr = ParseJobTS(b)
			}
		}
		v.File, v.Path = filepath.Base(t.First()), t.First()
		v.Hash = v.Hashes[t.First()]
	}
	j, err := job.LoadBytesIn(filepath.Base(path), raw, lcs.For(name))
	vals := map[string]string{}
	if err != nil {
		v.LoadErr = err.Error()
	} else {
		vals = JobValues(j)
		v.Lifecycle = j.Lifecycle
	}
	sourced := t != nil && t.Source != ""
	for _, r := range RowsFor(LevelJob) {
		rs := RowState{Row: r, Key: r.Key, Value: vals[r.Key], From: "default"}
		if rs.Value == "" {
			rs.Value = r.Default
		}
		var set bool
		var herr error
		switch {
		case sourced && v.ReadOnly == "":
			rs = s.sourceRow(rs, jts, jtsErr)
			set = rs.Set
		default:
			set, herr = Has(raw, r.Path())
			rs.Set = set
			switch {
			case v.ReadOnly != "":
				rs.Why = EditInFile
			case herr != nil:
				rs.Why = EditInFile + ": " + reason(herr)
			default:
				if e := canEditYAML(r, raw); e != nil {
					rs.Why = EditInFile + ": " + reason(e)
				} else {
					rs.Editable = true
				}
			}
		}
		if r.Widens {
			rs = fillOwn(rs, raw)
		}
		switch {
		case set:
			rs.From = "job"
		case j != nil && originLifecycle(j, r.Key):
			rs.From = "lifecycle"
		}
		if r.Widens {
			v.Widens = append(v.Widens, rs)
		} else {
			v.Rows = append(v.Rows, rs)
		}
	}
	return v
}

// sourceRow sets the edit state of a row of a job that a source renders. A key that the source
// sets as a literal shows FROM job and is editable. A key that code computes is "set in code".
func (s *Store) sourceRow(rs RowState, jts *JobTS, jtsErr error) RowState {
	if rs.Row.Kind == KindServers {
		rs.Why = EditInFile + ": mcp_servers is an object in the source"
		return rs
	}
	if rs.Row.Kind == KindPolicy {
		return policySourceRow(rs, jts, jtsErr)
	}
	sp, err := sourcePath(rs.Row.Path())
	switch {
	case err != nil:
		rs.Why = EditInFile + ": " + err.Error()
	case jtsErr != nil:
		rs.Why = SetInCode
	default:
		lit, have := jts.Get(sp)
		rs.Set = have
		switch e := jts.CanSet(sp); {
		case have && lit.Kind == Code, errors.Is(e, ErrSetInCode):
			rs.Why = SetInCode
		case e != nil:
			rs.Why = EditInFile + ": " + e.Error()
		default:
			rs.Editable = true
		}
	}
	return rs
}

// policySourceRow sets the edit state of the policy row of a job that a source renders. The row
// is editable when the source allows each of the ten lists.
func policySourceRow(rs RowState, jts *JobTS, jtsErr error) RowState {
	if jtsErr != nil {
		rs.Why = SetInCode
		return rs
	}
	for _, g := range rs.Row.Group {
		sp := []string{"policy", g}
		lit, have := jts.Get(sp)
		rs.Set = rs.Set || have
		switch e := jts.CanSet(sp); {
		case have && lit.Kind == Code, errors.Is(e, ErrSetInCode):
			rs.Why = SetInCode
			return rs
		case e != nil:
			rs.Why = EditInFile + ": policy." + g + ": " + e.Error()
			return rs
		}
	}
	rs.Editable = true
	return rs
}

// canEditYAML returns nil when the writer can change the row in the file, and the reason when
// it cannot. A policy row needs all of its lists.
func canEditYAML(r Row, raw []byte) error {
	switch r.Kind {
	case KindList:
		return CanSetNode(raw, r.Path(), yaml.SequenceNode)
	case KindServers:
		return CanSetNode(raw, r.Path(), yaml.MappingNode)
	case KindPolicy:
		for _, g := range r.Group {
			if err := CanSetNode(raw, []string{"policy", g}, yaml.SequenceNode); err != nil {
				return fmt.Errorf("%w: policy.%s: %s", ErrCannotSplice, g, reason(err))
			}
		}
		return nil
	}
	return CanSet(raw, r.Path())
}

// originLifecycle reports whether the lifecycle gave the value of a row to the job.
func originLifecycle(j *job.Job, key string) bool {
	if j.Origin[key] == "lifecycle" {
		return true
	}
	if key == "gate.env" {
		for k, v := range j.Origin {
			if v == "lifecycle" && strings.HasPrefix(k, "gate.env.") {
				return true
			}
		}
	}
	return false
}

// yamlAt returns the value at path in a decoded file.
func yamlAt(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// stringList reads a decoded list of text entries.
func stringList(v any) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	l, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(l))
	for _, e := range l {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// serversOf reads the decoded mcp_servers of a file, in name order.
func serversOf(v any) ([]Server, bool) {
	if v == nil {
		return nil, true
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Server
	for _, n := range names {
		sm, ok := m[n].(map[string]any)
		if !ok {
			return nil, false
		}
		s := Server{Name: n}
		s.Command, _ = sm["command"].(string)
		if a, ok := stringList(sm["args"]); ok {
			s.Args = a
		} else {
			return nil, false
		}
		if em, ok := sm["env"].(map[string]any); ok {
			s.Env = map[string]string{}
			for k, e := range em {
				s.Env[k] = fmt.Sprint(e)
			}
		}
		out = append(out, s)
	}
	return out, true
}

// fillOwn reads the own entries of a widening row from the bytes of the job file, for the form.
// A row whose entries the form cannot show is not editable.
func fillOwn(rs RowState, raw []byte) RowState {
	var m map[string]any
	if yaml.Unmarshal(raw, &m) != nil {
		return rs
	}
	bad := func(what string) RowState {
		rs.Editable = false
		rs.Why = EditInFile + ": " + what
		return rs
	}
	switch rs.Row.Kind {
	case KindList:
		v, _ := yamlAt(m, rs.Row.Path())
		l, ok := stringList(v)
		if !ok {
			return bad("an entry is not text")
		}
		rs.Entries = l
	case KindPolicy:
		rs.Groups = map[string][]string{}
		for _, g := range rs.Row.Group {
			v, _ := yamlAt(m, []string{"policy", g})
			l, ok := stringList(v)
			if !ok {
				return bad("policy." + g + " has an entry that is not text")
			}
			rs.Groups[g] = l
		}
	case KindServers:
		v, _ := yamlAt(m, rs.Row.Path())
		l, ok := serversOf(v)
		if !ok {
			return bad("a server has a shape that the form cannot show")
		}
		for _, s := range l {
			if strings.ContainsAny(s.Command, " \t") || s.Command == "" {
				return bad("the server " + s.Name + " has a command with a space")
			}
			for _, a := range s.Args {
				if a == "" || strings.ContainsAny(a, " \t") {
					return bad("the server " + s.Name + " has an argument with a space")
				}
			}
		}
		rs.Servers = l
	}
	return rs
}

// Lifecycle reads the Lifecycle tab for one lifecycle.
func (s *Store) Lifecycle(name string) (*View, error) {
	path, err := s.lifecycleFile(name)
	if err != nil {
		return nil, err
	}
	raw, err := readRegular(path)
	if err != nil {
		return nil, err
	}
	h := lifecycleinstall.HashHex(raw)
	v := &View{Level: LevelLifecycle, Lifecycle: name, File: filepath.Base(path), Path: path, Hash: h, Hashes: map[string]string{path: h}}
	v.Writes = []string{v.File}
	lcs := job.LoadLifecycles(s.JobsDir)
	l := lcs.OK[name]
	if err := lcs.Errs[name]; err != nil {
		v.LoadErr = err.Error()
	}
	if l != nil {
		v.Jobs = l.Jobs()
	}
	t, why := s.lifecycleTarget(name)
	v.ReadOnly = why
	if t != nil {
		v.From = t.From
		v.Writes = t.Writes()
		v.Hashes = map[string]string{}
		for _, f := range t.Files() {
			b, err := readRegular(f)
			if err != nil {
				v.ReadOnly = err.Error()
				break
			}
			v.Hashes[f] = lifecycleinstall.HashHex(b)
		}
		v.File, v.Path = filepath.Base(t.First()), t.First()
		v.Hash = v.Hashes[t.First()]
	}
	vals := LifecycleValues(l)
	v.Own = map[string][]string{}
	for _, r := range RowsFor(LevelLifecycle) {
		rs := RowState{Row: r, Key: r.Key, Value: vals[r.Key], From: "default"}
		set, herr := Has(raw, r.Path())
		rs.Set = set
		if set {
			rs.From = "lifecycle"
		}
		switch {
		case v.ReadOnly != "" || l == nil:
			rs.Why = EditInFile
		case herr != nil:
			rs.Why = EditInFile + ": " + reason(herr)
		default:
			if e := CanSet(raw, r.Path()); e != nil {
				rs.Why = EditInFile + ": " + reason(e)
			} else {
				rs.Editable = true
			}
		}
		if r.Widens {
			v.Widens = append(v.Widens, rs)
		} else {
			v.Rows = append(v.Rows, rs)
		}
		for _, jn := range v.Jobs {
			if s.jobOwns(jn, r) {
				v.Own[r.Key] = append(v.Own[r.Key], jn)
			}
		}
	}
	if l != nil {
		count := func(n int, unit string) string {
			if n == 0 {
				return "none"
			}
			if n == 1 {
				return "1 " + unit
			}
			return fmt.Sprintf("%d %ss", n, unit)
		}
		v.Shared = []RowState{
			{Key: "vars", Value: count(len(l.RawVars), "key"), From: "lifecycle", Why: EditInFile},
			{Key: "secrets", Value: count(len(l.Secrets), "name"), From: "lifecycle", Why: EditInFile},
		}
	}
	return v, nil
}

// jobOwns reports whether the jobs-folder file of a job sets its own value for the row. A count
// or a time of 0 is not a value: the job gets the value of the lifecycle.
func (s *Store) jobOwns(jobName string, r Row) bool {
	path, err := s.jobFile(jobName)
	if err != nil {
		return false
	}
	raw, err := readRegular(path)
	if err != nil {
		return false
	}
	var m map[string]any
	if yaml.Unmarshal(raw, &m) != nil {
		return false
	}
	var cur any = m
	for _, p := range r.Path() {
		mm, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		if cur, ok = mm[p]; !ok {
			return false
		}
	}
	switch t := cur.(type) {
	case nil:
		return false
	case int:
		return t != 0
	case float64:
		return t != 0
	case string:
		return t != ""
	}
	return true
}

// Save writes one change. A failure at any step writes nothing, and a failure after the write of
// a source restores the source.
//
// A change that widens a run needs Change.Confirm to be exactly the name in Widening.Expect.
// Without it, Save returns *NeedsConfirm and writes nothing.
func (s *Store) Save(c Change) (Result, error) {
	res, _, err := s.run(c, false)
	return res, err
}

// Check runs the steps of Save up to the first write, and the check of the secret names. It
// writes no file, runs no render, and calls neither Announce nor Reload. It returns the
// widening of the change, or nil when the change does not widen a run. It does not look at
// Change.Confirm.
func (s *Store) Check(c Change) (*Widening, error) {
	_, w, err := s.run(c, true)
	return w, err
}

func (s *Store) run(c Change, dry bool) (Result, *Widening, error) {
	switch c.Level {
	case LevelGlobal:
		res, err := s.saveGlobal(c, dry)
		return res, nil, err
	case LevelLifecycle:
		return s.saveLifecycle(c, dry)
	}
	return s.saveJob(c, dry)
}

// confirmed returns the refusal of a widening change that has no right name, or nil.
func confirmed(w *Widening, c Change) error {
	if w != nil && c.Confirm != w.Expect {
		return &NeedsConfirm{W: *w}
	}
	return nil
}

// checkSecrets checks that each secret name that the new job adds has a source in config.yaml,
// as cue validate does. A name that the old job had is not checked again.
func (s *Store) checkSecrets(old, new *job.Job) error {
	have := map[string]bool{}
	if old != nil {
		for _, n := range old.SecretNames() {
			have[n] = true
		}
	}
	var added []string
	for _, n := range new.SecretNames() {
		if !have[n] {
			added = append(added, n)
		}
	}
	if len(added) == 0 {
		return nil
	}
	raw, err := os.ReadFile(s.ConfigFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) && s.ConfigFile != "" {
		return err
	}
	cfg, _, _ := config.ParseChecked(raw)
	probe := &job.Job{Policy: job.Policy{Env: added}}
	var msgs []string
	for _, e := range config.CheckJobSecrets(probe, cfg.Secrets) {
		msgs = append(msgs, e.Error())
	}
	if len(msgs) > 0 {
		return errors.New(strings.Join(msgs, "; "))
	}
	return nil
}

func (s *Store) reload(res *Result) {
	if s.Reload != nil {
		if err := s.Reload(); err != nil {
			res.DaemonDown = true
		}
	}
}

// checkHashes compares the hash of each file with the hash that the form read.
func checkHashes(files []string, raw map[string][]byte, c Change) error {
	if len(c.Hashes) > 0 {
		for _, f := range files {
			if lifecycleinstall.HashHex(raw[f]) != c.Hashes[f] {
				return ErrConflict
			}
		}
		return nil
	}
	if lifecycleinstall.HashHex(raw[files[0]]) != c.Hash {
		return ErrConflict
	}
	return nil
}

// writeYAML writes the new bytes to each YAML file of the target with one Apply call: the
// install folder first, the jobs folder second. Apply checks each old hash again.
func writeYAML(files []string, raw map[string][]byte, out []byte) error {
	var entries []lifecycleinstall.Entry
	for _, f := range files {
		entries = append(entries, lifecycleinstall.Entry{
			Kind: lifecycleinstall.KindJob, Label: filepath.Base(f), Dst: f, Data: out,
			Status: lifecycleinstall.StatusChanged, OldHash: lifecycleinstall.HashHex(raw[f]),
		})
	}
	return applyEntries(entries)
}

func applyEntries(entries []lifecycleinstall.Entry) error {
	if err := lifecycleinstall.Apply(&lifecycleinstall.Plan{Entries: entries}); err != nil {
		if strings.Contains(err.Error(), "changed on disk") {
			return ErrConflict
		}
		return err
	}
	return nil
}

func (s *Store) announce(file string, out []byte) {
	if s.Announce != nil {
		s.Announce(file, lifecycleinstall.HashHex(out))
	}
}

func (s *Store) saveGlobal(c Change, dry bool) (Result, error) {
	row, ok := Lookup(LevelGlobal, c.Key)
	if !ok {
		return Result{}, fmt.Errorf("%s is not a setting that the app changes", c.Key)
	}
	path := s.ConfigFile
	file := filepath.Base(path)
	missing := false
	raw, err := readRegular(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			raw, missing = nil, true
		} else {
			return Result{}, err
		}
	}
	if lifecycleinstall.HashHex(raw) != c.Hash {
		return Result{}, ErrConflict
	}
	var out []byte
	switch {
	case c.Restore != nil:
		out = c.Restore
	case c.Clear || c.Value.Clear:
		out, err = Clear(raw, row.Path())
	default:
		out, err = Set(raw, row.Path(), c.Value.Scalar)
	}
	if err != nil {
		return Result{}, err
	}
	// Check the new bytes with the loader that loads the file in the daemon.
	cfg, _, lerr := config.ParseChecked(out)
	if lerr != nil {
		return Result{}, lerr
	}
	old, _, _ := config.ParseChecked(raw)
	oldVals, newVals := GlobalValues(old), GlobalValues(cfg)
	res := Result{File: file, Key: c.Key, Old: oldVals[c.Key], New: newVals[c.Key], Hash: lifecycleinstall.HashHex(out)}
	if out == nil {
		out = []byte{}
	}
	if dry {
		return res, nil
	}
	var oldMap map[string]any
	_ = yaml.Unmarshal(raw, &oldMap)
	if u := undoChange(row, []edit{{path: row.Path()}}, oldMap, nil); u != nil {
		u.Level, u.Hash, u.Hashes = LevelGlobal, res.Hash, map[string]string{path: res.Hash}
		if !missing {
			u.Restore = raw
		}
		res.Undo = u
	}
	s.announce(file, out)
	status := lifecycleinstall.StatusChanged
	oldHash := lifecycleinstall.HashHex(raw)
	if missing {
		status, oldHash = lifecycleinstall.StatusNew, ""
	}
	if err := applyEntries([]lifecycleinstall.Entry{{
		Kind: lifecycleinstall.KindJob, Label: file, Dst: path, Data: out, Status: status, OldHash: oldHash,
	}}); err != nil {
		return Result{}, err
	}
	s.reload(&res)
	return res, nil
}

func (s *Store) saveJob(c Change, dry bool) (Result, *Widening, error) {
	row, ok := Lookup(LevelJob, c.Key)
	if !ok {
		return Result{}, nil, fmt.Errorf("%s is not a setting that the app changes", c.Key)
	}
	path, err := s.jobFile(c.Job)
	if err != nil {
		return Result{}, nil, err
	}
	file := filepath.Base(path)
	jraw, err := readRegular(path)
	if err != nil {
		return Result{}, nil, err
	}
	// Classify the job, and refuse one that the app does not write.
	lcs := job.LoadLifecycles(s.JobsDir)
	t, why := s.jobTarget(c.Job, jraw, lcs)
	if why != "" {
		return Result{}, nil, fmt.Errorf("%w: %s", ErrReadOnly, why)
	}
	files := t.Files()
	raw, err := readFiles(files)
	if err != nil {
		return Result{}, nil, err
	}
	if !bytesEqual(raw[path], jraw) {
		return Result{}, nil, ErrConflict
	}
	if err := checkHashes(files, raw, c); err != nil {
		return Result{}, nil, err
	}
	if err := baseChecks(t, raw); err != nil {
		return Result{}, nil, err
	}
	if hookAfterBaseChecks != nil {
		hookAfterBaseChecks()
	}
	lc := lcs.For(c.Job)
	yamlFiles := t.YAMLFiles()
	oldYAML := raw[yamlFiles[0]]
	oldJob, err := job.LoadBytesIn(file, oldYAML, lc)
	if err != nil {
		return Result{}, nil, err
	}
	es, err := editsFor(row, c, oldJob)
	if err != nil {
		return Result{}, nil, err
	}
	var newYAML, newSrc []byte
	var oldJTS *JobTS
	var newJob, wantJob *job.Job
	res := Result{File: filepath.Base(t.First()), Key: c.Key}
	restore := func() string { return "" }
	if t.Source == "" {
		if newYAML = c.Restore; newYAML == nil {
			if newYAML, err = applyYAML(oldYAML, es); err != nil {
				return Result{}, nil, err
			}
		}
		if newJob, err = job.LoadBytesIn(file, newYAML, lc); err != nil {
			return Result{}, nil, err
		}
		wantJob = newJob
		res.Hash = lifecycleinstall.HashHex(newYAML)
	} else {
		srcRaw := raw[t.Source]
		if oldJTS, err = ParseJobTS(srcRaw); err != nil {
			return Result{}, nil, fmt.Errorf("%w: %s", ErrSetInCode, filepath.Base(t.Source))
		}
		if newSrc = c.Restore; newSrc == nil {
			if newSrc, err = applySource(srcRaw, es); err != nil {
				return Result{}, nil, err
			}
		}
		// The expected job is the old file with the edits, loaded. The widening is its difference
		// from the old job, and the render must equal it.
		if wantJob, err = expectedJob(c.Job, oldYAML, es, lc); err != nil {
			return Result{}, nil, err
		}
	}
	if err := s.checkSecrets(oldJob, wantJob); err != nil {
		return Result{}, nil, err
	}
	w := widening(Widens(oldJob, wantJob), c.Job)
	if dry {
		return res, w, nil
	}
	if err := confirmed(w, c); err != nil {
		return Result{}, w, err
	}
	if t.Source != "" {
		srcRaw := raw[t.Source]
		srcName := filepath.Base(t.Source)
		if err := applyEntries([]lifecycleinstall.Entry{{
			Kind: lifecycleinstall.KindJob, Label: srcName, Dst: t.Source, Data: newSrc,
			Status: lifecycleinstall.StatusChanged, OldHash: lifecycleinstall.HashHex(srcRaw),
		}}); err != nil {
			return Result{}, nil, err
		}
		restore = func() string {
			old := srcRaw
			if old == nil {
				old = []byte{}
			}
			if rerr := applyEntries([]lifecycleinstall.Entry{{
				Kind: lifecycleinstall.KindJob, Label: srcName, Dst: t.Source, Data: old,
				Status: lifecycleinstall.StatusChanged, OldHash: lifecycleinstall.HashHex(newSrc),
			}}); rerr != nil {
				return fmt.Sprintf("; %s is not restored; run git checkout or restore it by hand", srcName)
			}
			return ""
		}
		rendered, rerr := gate.RenderJobFile(context.Background(), t.Source, os.Environ(), gate.RenderOptions{})
		if rerr == nil {
			standalone, _ := job.LoadBytesIn(file, oldYAML, nil)
			rerr = checkRenderModules(filepath.Dir(t.Source), t.Source, job.ParseHeader(oldYAML), []*job.Job{oldJob, standalone}, rendered.Modules)
		}
		if rerr != nil {
			return Result{}, nil, fmt.Errorf("not saved: the render failed, and %s is as it was: %v%s", srcName, rerr, restore())
		}
		if newJob, rerr = checkRenderJob(c.Job, wantJob, rendered.Content, c.Key, lc); rerr != nil {
			if strings.HasPrefix(rerr.Error(), "not saved:") {
				return Result{}, nil, fmt.Errorf("%v%s", rerr, restore())
			}
			return Result{}, nil, fmt.Errorf("not saved: the render failed, and %s is as it was: %v%s", srcName, rerr, restore())
		}
		newYAML = rendered.Content
		res.Rendered = true
		res.Hash = lifecycleinstall.HashHex(newSrc)
	}
	res.Old, res.New = JobValues(oldJob)[c.Key], JobValues(newJob)[c.Key]
	if hookAfterRender != nil {
		hookAfterRender()
	}
	s.announce(file, newYAML)
	if err := writeYAML(yamlFiles, raw, newYAML); err != nil {
		if errors.Is(err, ErrConflict) {
			return Result{}, nil, fmt.Errorf("%w%s", ErrConflict, restore())
		}
		return Result{}, nil, fmt.Errorf("%w%s", err, restore())
	}
	// The undo puts the old values back, with the hashes of the files as they are now.
	var oldMap map[string]any
	_ = yaml.Unmarshal(oldYAML, &oldMap)
	if u := undoChange(row, es, oldMap, oldJTS); u != nil {
		u.Level, u.Job, u.Hash = LevelJob, c.Job, res.Hash
		u.Hashes = map[string]string{}
		for _, f := range yamlFiles {
			u.Hashes[f] = lifecycleinstall.HashHex(newYAML)
		}
		u.Restore = oldYAML
		if t.Source != "" {
			u.Hashes[t.Source] = lifecycleinstall.HashHex(newSrc)
			u.Restore = raw[t.Source]
		}
		res.Undo = u
	}
	s.reload(&res)
	return res, nil, nil
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

func (s *Store) saveLifecycle(c Change, dry bool) (Result, *Widening, error) {
	row, ok := Lookup(LevelLifecycle, c.Key)
	if !ok {
		return Result{}, nil, fmt.Errorf("%s is not a setting that the app changes", c.Key)
	}
	jobsPath, err := s.lifecycleFile(c.Lifecycle)
	if err != nil {
		return Result{}, nil, err
	}
	t, why := s.lifecycleTarget(c.Lifecycle)
	if why != "" {
		return Result{}, nil, fmt.Errorf("%w: %s", ErrReadOnly, why)
	}
	files := t.Files()
	raw, err := readFiles(files)
	if err != nil {
		return Result{}, nil, err
	}
	if err := checkHashes(files, raw, c); err != nil {
		return Result{}, nil, err
	}
	if err := baseChecks(t, raw); err != nil {
		return Result{}, nil, err
	}
	file := filepath.Base(jobsPath)
	old := raw[files[0]]
	oldL, err := job.LoadLifecycleBytes(file, old)
	if err != nil {
		return Result{}, nil, err
	}
	es, err := editsFor(row, c, &job.Job{})
	if err != nil {
		return Result{}, nil, err
	}
	out := c.Restore
	if out == nil {
		if out, err = applyYAML(old, es); err != nil {
			return Result{}, nil, err
		}
	}
	if out, err = fixLifecycleVersion(out); err != nil {
		return Result{}, nil, err
	}
	newL, err := job.LoadLifecycleBytes(file, out)
	if err != nil {
		return Result{}, nil, err
	}
	// Load each job of the lifecycle with the new lifecycle and the bytes of the jobs folder, and
	// with the old lifecycle, to see what the change adds to each job.
	jobs := newL.Jobs()
	perJob := map[string][]WideItem{}
	for _, jn := range jobs {
		jp, err := s.jobFile(jn)
		if err != nil {
			return Result{}, nil, err
		}
		b, err := readRegular(jp)
		if err != nil {
			return Result{}, nil, err
		}
		newJob, err := job.LoadBytesIn(jn+".yaml", b, newL)
		if err != nil {
			return Result{}, nil, fmt.Errorf("not saved: %w", err)
		}
		oldJob, err := job.LoadBytesIn(jn+".yaml", b, oldL)
		if err != nil {
			continue // no baseline to compare with
		}
		if err := s.checkSecrets(oldJob, newJob); err != nil {
			return Result{}, nil, err
		}
		// The sentences name "these jobs": the confirm lists the jobs that change.
		o, n := *oldJob, *newJob
		o.Name, n.Name = "these jobs", "these jobs"
		perJob[jn] = Widens(&o, &n)
	}
	w := lifecycleWidening(c.Lifecycle, perJob, jobs)
	res := Result{File: file, Key: c.Key, Old: LifecycleValues(oldL)[c.Key], New: LifecycleValues(newL)[c.Key], Hash: lifecycleinstall.HashHex(out)}
	if dry {
		return res, w, nil
	}
	if err := confirmed(w, c); err != nil {
		return Result{}, w, err
	}
	var oldMap map[string]any
	_ = yaml.Unmarshal(old, &oldMap)
	if u := undoChange(row, es, oldMap, nil); u != nil {
		u.Level, u.Lifecycle, u.Hash = LevelLifecycle, c.Lifecycle, res.Hash
		u.Hashes = map[string]string{}
		for _, f := range files {
			u.Hashes[f] = res.Hash
		}
		u.Restore = old
		res.Undo = u
	}
	s.announce(file, out)
	if err := writeYAML(files, raw, out); err != nil {
		return Result{}, nil, err
	}
	s.reload(&res)
	return res, nil, nil
}

// fixLifecycleVersion sets version to 2 when the lifecycle file sets model or limit, and to 1
// when it sets neither. Both changes go through the YAML writer on the one buffer.
func fixLifecycleVersion(out []byte) ([]byte, error) {
	var m map[string]any
	if err := yaml.Unmarshal(out, &m); err != nil {
		return nil, err
	}
	want := 1
	if m["model"] != nil || m["limit"] != nil {
		want = 2
	}
	if cur, _ := m["version"].(int); cur == want {
		return out, nil
	}
	return Set(out, []string{"version"}, IntScalar(want))
}
