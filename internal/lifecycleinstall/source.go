package lifecycleinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/version"
)

// ErrNoSource means that cue has no source file for the lifecycle: it was installed before cue
// recorded the source commit, or it was never installed.
var ErrNoSource = errors.New("no source file")

// The states of a Report.
const (
	StateSame          = "same"
	StateDrift         = "drift"
	StateSourceMissing = "source-missing"
	StateNoRecord      = "no-record"
	// StateError means that the source folder does not plan, so no comparison is possible. Err
	// says why.
	StateError = "error"
)

// nowFn is the clock of the install, a variable so that a test can set it.
var nowFn = time.Now

// Source is the content of a source file, installs/source/<name>.yaml.
type Source struct {
	Commit    string          `yaml:"commit"`   // the full SHA, or "" when unknown
	Modified  bool            `yaml:"modified"` // the source folder had uncommitted changes
	Installed string          `yaml:"installed"`
	Files     []InstalledFile `yaml:"files"`
}

// InstalledFile is one installed file, or one skill folder, with the hash of what the install wrote.
type InstalledFile struct {
	Dst    string `yaml:"dst"`
	SHA256 string `yaml:"sha256"`
}

// SourceFile returns the path of the source file of a lifecycle in installsDir.
func SourceFile(installsDir, name string) string {
	return filepath.Join(installsDir, "source", name+".yaml")
}

// ReadSource returns the source file of a lifecycle. It returns ErrNoSource when the file is
// missing. It refuses a file that is a symlink or not a regular file. It decodes without
// KnownFields, so a later field does not break an older binary.
func ReadSource(installsDir, name string) (Source, error) {
	var s Source
	if err := PlainName(name); err != nil {
		return s, fmt.Errorf("lifecycle name %w", err)
	}
	path := SourceFile(installsDir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, ErrNoSource
		}
		return s, err
	}
	if !fi.Mode().IsRegular() {
		return s, fmt.Errorf("the source file of %s is not a regular file", name)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return Source{}, fmt.Errorf("the source file of %s does not load: %w", name, err)
	}
	return s, nil
}

// sourceBytes returns the bytes of the source file for the entries of a plan. When the file on
// disk already holds the same commit and hashes, it keeps the old install time, so that an
// install that changes nothing leaves the file alone.
func sourceBytes(p *Plan, dest Dest) ([]byte, error) {
	s := Source{Commit: dest.Commit, Modified: dest.Modified}
	for _, e := range p.Entries {
		if e.Kind == KindRecord || e.Kind == KindSource {
			continue
		}
		h, err := entryHash(e)
		if err != nil {
			return nil, err
		}
		s.Files = append(s.Files, InstalledFile{Dst: e.Dst, SHA256: h})
	}
	s.Installed = nowFn().UTC().Format(time.RFC3339)
	if old, err := ReadSource(dest.InstallsDir, p.Name); err == nil && old.Commit == s.Commit &&
		old.Modified == s.Modified && sameFiles(old.Files, s.Files) && old.Installed != "" {
		s.Installed = old.Installed
	}
	return yaml.Marshal(s)
}

func sameFiles(a, b []InstalledFile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// entryHash returns the hex SHA-256 of what an entry writes. A skill folder has one hash that
// covers its sorted file list and the contents.
func entryHash(e Entry) (string, error) {
	if e.Dir {
		files, err := tree(e.Src)
		if err != nil {
			return "", err
		}
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		sort.Strings(names)
		h := sha256.New()
		for _, n := range names {
			fmt.Fprintf(h, "%s\x00%s\n", filepath.ToSlash(n), hashHex(files[n]))
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	b := e.Data
	if b == nil {
		var err error
		if b, err = os.ReadFile(e.Src); err != nil {
			return "", err
		}
	}
	return hashHex(b), nil
}

// Report is the drift of one lifecycle: how its installed files differ from the source folder.
type Report struct {
	Lifecycle string  `json:"lifecycle"`
	Commit    string  `json:"commit"` // from the source file; "" means unknown
	Modified  bool    `json:"modified,omitempty"`
	Installed string  `json:"installed,omitempty"` // RFC 3339, UTC
	State     string  `json:"state"`               // same, drift, source-missing, no-record, or error
	Changed   []Entry `json:"changed,omitempty"`   // entries that are not the same, without the record and the source
	// Removed lists the files that the source file names and the source folder no longer has.
	Removed []string `json:"removed,omitempty"`
	// Kit lists the gate folders whose .cue/kit.sum differs from the kit of this binary.
	Kit []string `json:"kit,omitempty"`
	// KitSource names the kit that Kit was compared with, such as "cue dev (8a1c22f03e9b)".
	KitSource string `json:"kit_source,omitempty"`
	Err       string `json:"err,omitempty"`
}

// Drift compares the installed files of a lifecycle with its recorded source folder.
// It runs no git and no job code, and it writes nothing. A missing commit is never drift.
func Drift(installsDir, name string, dest Dest) Report {
	r := Report{Lifecycle: name, KitSource: "cue " + version.String()}
	from, err := ReadRecord(installsDir, name)
	switch {
	case errors.Is(err, ErrNoRecord):
		r.State = StateNoRecord
		return r
	case errors.Is(err, ErrSourceGone):
		r.State, r.Err = StateSourceMissing, err.Error()
		return r
	case err != nil:
		r.State, r.Err = StateError, err.Error()
		return r
	}
	src, err := ReadSource(installsDir, name)
	switch {
	case err == nil:
		r.Commit, r.Modified, r.Installed = src.Commit, src.Modified, src.Installed
	case !errors.Is(err, ErrNoSource):
		r.Err = err.Error()
	}
	// The plan has no record and no source entry: with them, each new commit would mark the
	// record itself as changed.
	dest.InstallsDir = ""
	p, err := PlanFor(from, name, dest)
	if err != nil {
		r.State, r.Err = StateError, err.Error()
		return r
	}
	planned := map[string]bool{}
	gates := map[string]bool{}
	for _, e := range p.Entries {
		if e.Kind == KindRecord || e.Kind == KindSource {
			continue
		}
		planned[e.Dst] = true
		if e.Status != StatusSame {
			r.Changed = append(r.Changed, e)
		}
		if e.Kind == KindGate && e.Gate {
			gates[filepath.Dir(e.Dst)] = true
		}
	}
	for _, f := range src.Files {
		if !planned[f.Dst] {
			r.Removed = append(r.Removed, f.Dst)
		}
	}
	for dir := range gates {
		if kitDiffers(dir) {
			r.Kit = append(r.Kit, dir)
		}
	}
	sort.Strings(r.Kit)
	r.State = StateSame
	if len(r.Changed)+len(r.Removed)+len(r.Kit) > 0 {
		r.State = StateDrift
	}
	return r
}

// kitDiffers says whether the kit that the folder of a gate holds differs from the embedded
// kit: a missing or unreadable .cue/kit.sum, a missing name, or a different hash.
func kitDiffers(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".cue", "kit.sum"))
	if err != nil {
		return true
	}
	sums := map[string]string{}
	if json.Unmarshal(b, &sums) != nil {
		return true
	}
	files := kit.Files()
	if len(sums) != len(files) {
		return true
	}
	for name, content := range files {
		if sums[name] != kit.Sum(content) {
			return true
		}
	}
	return false
}

// Lines returns the text of the report: the lines that cue doctor, cue show, and the TUI print.
func (r Report) Lines() []string {
	var out []string
	switch {
	case r.State == StateNoRecord:
		return []string{"installed from: no install record (installed before cue recorded the folder)"}
	case r.Commit == "" && r.Installed == "":
		out = append(out, "installed from: source commit unknown (installed before cue recorded it)")
	case r.Commit == "":
		out = append(out, "installed from: source commit unknown (the source folder is not a git checkout)")
	default:
		line := "installed from " + shortCommit(r.Commit)
		if r.Modified {
			line += ", with uncommitted changes"
		}
		if t, err := time.Parse(time.RFC3339, r.Installed); err == nil {
			line += " (" + t.UTC().Format("2006-01-02 15:04") + ")"
		}
		out = append(out, line)
	}
	switch r.State {
	case StateSourceMissing:
		out = append(out, "drift: unknown, the source folder is gone")
	case StateError:
		out = append(out, "drift: unknown, "+r.Err)
	default:
		var names []string
		for _, e := range r.Changed {
			names = append(names, e.Kind+":"+e.Label)
		}
		for _, d := range r.Removed {
			names = append(names, "removed:"+filepath.Base(d))
		}
		if len(names) == 0 {
			out = append(out, "drift: none")
		} else {
			text := "1 file differs"
			if len(names) > 1 {
				text = fmt.Sprintf("%d files differ", len(names))
			}
			out = append(out, fmt.Sprintf("drift: %s from the source folder: %s", text, strings.Join(names, ", ")))
		}
	}
	if len(r.Kit) > 0 {
		out = append(out, fmt.Sprintf("kit: differs from %s in %d gate %s", r.KitSource, len(r.Kit),
			plural(len(r.Kit), "folder", "folders")))
	}
	return out
}

func shortCommit(c string) string {
	if len(c) > 12 {
		return c[:12]
	}
	return c
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
