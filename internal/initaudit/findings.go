// Package initaudit audits a repository for cue init: it takes a snapshot, collects an
// inventory, and reads the findings that the audit run writes.
package initaudit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// Steps are the stages of a unit's path from idea to production, in order.
var Steps = []string{"idea", "spec", "code", "check", "merge", "release", "deploy", "operate"}

// States are what the audit found at a step.
var States = []string{"automated", "assisted", "partial", "manual", "missing", "unseen"}

// Sources are where production reads a unit's code: the local tree or pushed commits.
var Sources = []string{"local", "ci"}

// Kinds are the kinds of record in the findings file.
var Kinds = []string{"unit", "step", "shared", "source", "existing", "suggestion", "idea"}

// RepoUnit is the unit for the repository as a whole. cue defines it; the audit records
// only the RepoSteps of it, and only repo-wide recipes suggest on it.
const RepoUnit = "repo"

// RepoSteps are the steps that the repo unit carries.
var RepoSteps = []string{"idea", "spec", "merge", "release"}

// PassingStates are the states of a recipe's step where a recipe saves work.
var PassingStates = []string{"manual", "missing", "partial", "assisted"}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
var shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Evidence cites a line in the snapshot. Quote must be a substring of that line.
type Evidence struct {
	Path  string `json:"path"`
	Line  int    `json:"line"`
	Quote string `json:"quote"`
}

// Handoff is the move from one step to the next that a suggestion serves.
type Handoff struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Record is one line of the findings file. The audit writes one record per finding, so a
// reader can follow the file while the audit runs. Kind says which fields apply:
//
//	unit:       Unit, Evidence (its deploy file)
//	step:       Unit, Step, State, Evidence
//	shared:     Units, Evidence (a resource that two or more units use)
//	source:     Unit, Source, Evidence (where production reads the unit's code)
//	existing:   Name, Evidence (automation that already exists)
//	suggestion: Recipe, Unit, Handoff, Params, Evidence
//	idea:       Unit (optional), Evidence (work that no recipe covers)
type Record struct {
	Kind     string            `json:"kind"`
	Unit     string            `json:"unit,omitempty"`
	Units    []string          `json:"units,omitempty"`
	Step     string            `json:"step,omitempty"`
	State    string            `json:"state,omitempty"`
	Source   string            `json:"source,omitempty"`
	Name     string            `json:"name,omitempty"`
	Recipe   string            `json:"recipe,omitempty"`
	Handoff  *Handoff          `json:"handoff,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
	Evidence []Evidence        `json:"evidence"`
	// Line is the record's line in the findings file.
	Line int `json:"line"`
}

// Rejected is a line of the findings file that cue did not accept, with the reason.
type Rejected struct {
	Line   int    `json:"line"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// Findings are the accepted records of an audit, and the lines that cue rejected.
type Findings struct {
	Records  []Record   `json:"records"`
	Rejected []Rejected `json:"rejected"`
}

// Of returns the records of one kind, in file order.
func (f *Findings) Of(kind string) []Record {
	var out []Record
	for _, r := range f.Records {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// Units returns the units in the order the audit defined them, then the repo unit when a
// record names it.
func (f *Findings) Units() []string {
	var out []string
	repo := false
	for _, r := range f.Records {
		switch {
		case r.Kind == "unit":
			out = append(out, r.Unit)
		case r.Unit == RepoUnit:
			repo = true
		}
	}
	if repo {
		out = append(out, RepoUnit)
	}
	return out
}

// ReadFindings reads a findings file: one JSON record per line. A line that does not parse
// or does not pass Check is rejected, and the others are kept. A record that names a unit
// must come after that unit's record.
func ReadFindings(r io.Reader) (*Findings, error) {
	f := &Findings{}
	units := map[string]bool{RepoUnit: true}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec Record
		if err := json.Unmarshal(line, &rec); err != nil {
			f.Rejected = append(f.Rejected, Rejected{n, clip(string(line)), "not a JSON record"})
			continue
		}
		if err := rec.Check(units); err != nil {
			f.Rejected = append(f.Rejected, Rejected{n, clip(string(line)), err.Error()})
			continue
		}
		if rec.Kind == "unit" {
			units[rec.Unit] = true
		}
		rec.Line = n
		f.Records = append(f.Records, rec)
	}
	return f, sc.Err()
}

// Check reports what is wrong with a record's fields. units holds the units seen so far.
// It does not check the evidence against the snapshot.
func (r *Record) Check(units map[string]bool) error {
	if !slices.Contains(Kinds, r.Kind) {
		return fmt.Errorf("unknown kind %q", r.Kind)
	}
	if len(r.Evidence) == 0 {
		return fmt.Errorf("a %s needs evidence", r.Kind)
	}
	for _, e := range r.Evidence {
		if e.Path == "" || e.Line < 1 || e.Quote == "" {
			return fmt.Errorf("evidence needs a path, a line from 1, and a quote")
		}
	}
	knownUnit := func(u string) error {
		if !units[u] {
			return fmt.Errorf("unknown unit %q", u)
		}
		return nil
	}
	switch r.Kind {
	case "unit":
		if r.Unit == RepoUnit {
			return fmt.Errorf("unit %q is reserved for the repository as a whole; cue defines it", RepoUnit)
		}
		if !slugRe.MatchString(r.Unit) {
			return fmt.Errorf("unit %q is not a slug (a-z, 0-9, -)", r.Unit)
		}
		if units[r.Unit] {
			return fmt.Errorf("unit %q is already defined", r.Unit)
		}
	case "step":
		if err := knownUnit(r.Unit); err != nil {
			return err
		}
		if !slices.Contains(Steps, r.Step) {
			return fmt.Errorf("unknown step %q", r.Step)
		}
		if r.Unit == RepoUnit && !slices.Contains(RepoSteps, r.Step) {
			return fmt.Errorf("the %s row has no %s step; it carries only %s", RepoUnit, r.Step, strings.Join(RepoSteps, ", "))
		}
		if !slices.Contains(States, r.State) {
			return fmt.Errorf("unknown state %q", r.State)
		}
	case "shared":
		if len(r.Units) < 2 {
			return fmt.Errorf("a shared resource needs two or more units")
		}
		for _, u := range r.Units {
			if err := knownUnit(u); err != nil {
				return err
			}
		}
	case "source":
		if err := knownUnit(r.Unit); err != nil {
			return err
		}
		if !slices.Contains(Sources, r.Source) {
			return fmt.Errorf("unknown source %q", r.Source)
		}
	case "existing":
		if !slugRe.MatchString(r.Name) {
			return fmt.Errorf("existing automation needs a slug name")
		}
	case "suggestion":
		if err := knownUnit(r.Unit); err != nil {
			return err
		}
		if !slugRe.MatchString(r.Recipe) {
			return fmt.Errorf("recipe %q is not a slug", r.Recipe)
		}
		if r.Handoff == nil || !slices.Contains(Steps, r.Handoff.From) || !slices.Contains(Steps, r.Handoff.To) {
			return fmt.Errorf("a suggestion needs a handoff between two steps")
		}
	case "idea":
		if r.Unit != "" {
			if err := knownUnit(r.Unit); err != nil {
				return err
			}
		}
	}
	return nil
}

func clip(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
