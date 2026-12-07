package initaudit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Checker takes the findings of an audit one record at a time, in the order the audit
// wrote them, and checks each one when it arrives: its fields, its citations, and, for a
// suggestion, the recipe's rules. A screen can show each accepted record at once, because
// nothing later changes it.
type Checker struct {
	snap    *Snapshot
	markers map[string]bool
	files   map[string]bool
	lines   map[string][]string
	units   map[string]bool
	dropped map[string]bool
	steps   map[string]map[string]string
	facts   *Facts
	n       int
	F       Findings
}

// NewChecker makes a checker for a snapshot and its facts. The repo unit exists from the
// start: cue defines it.
func NewChecker(s *Snapshot, f *Facts) *Checker {
	c := &Checker{snap: s, markers: map[string]bool{}, files: map[string]bool{}, lines: map[string][]string{},
		units: map[string]bool{RepoUnit: true}, dropped: map[string]bool{}, steps: map[string]map[string]string{}, facts: f}
	for _, p := range s.Files {
		c.files[p] = true
	}
	if f != nil {
		for _, m := range f.Markers {
			c.markers[m.Kind] = true
		}
	}
	return c
}

// StepState returns the state of a unit's step, or "" when the audit recorded none.
func (c *Checker) StepState(unit, step string) string { return c.steps[unit][step] }

// Facts returns cue's facts about the repository; nil when there are none.
func (c *Checker) Facts() *Facts { return c.facts }

// HasMarker reports whether the facts hold a marker of the kind.
func (c *Checker) HasMarker(kind string) bool { return c.markers[kind] }

func (c *Checker) read(p string) []string {
	if l, ok := c.lines[p]; ok {
		return l
	}
	l := readLines(filepath.Join(c.snap.Dir, filepath.FromSlash(p)))
	c.lines[p] = l
	return l
}

func (c *Checker) reject(line []byte, reason string) {
	c.F.Rejected = append(c.F.Rejected, Rejected{Line: c.n, Text: clip(string(line)), Reason: reason})
}

// Add takes one line of the findings. It returns true when cue accepts the record.
func (c *Checker) Add(line []byte) bool {
	c.n++
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return false
	}
	var rec Record
	if err := json.Unmarshal(line, &rec); err != nil {
		c.reject(line, "not a JSON record")
		return false
	}
	// A record of a rejected unit says so, before the field checks call the unit unknown.
	for _, u := range append([]string{rec.Unit}, rec.Units...) {
		if rec.Kind != "unit" && c.dropped[u] {
			c.reject(line, fmt.Sprintf("unit %q was rejected", u))
			return false
		}
	}
	if err := rec.Check(c.units); err != nil {
		c.reject(line, err.Error())
		return false
	}
	for _, e := range rec.Evidence {
		if reason := checkEvidence(e, c.files, c.read); reason != "" {
			if rec.Kind == "unit" {
				c.dropped[rec.Unit] = true
			}
			c.reject(line, reason)
			return false
		}
	}
	switch rec.Kind {
	case "unit":
		c.units[rec.Unit] = true
	case "step":
		if c.steps[rec.Unit] == nil {
			c.steps[rec.Unit] = map[string]string{}
		}
		if _, dup := c.steps[rec.Unit][rec.Step]; dup {
			c.reject(line, fmt.Sprintf("the %s step of %s is already recorded", rec.Step, rec.Unit))
			return false
		}
		c.steps[rec.Unit][rec.Step] = rec.State
	case "suggestion":
		if err := CheckSuggestion(rec, c.snap, c); err != nil {
			c.reject(line, err.Error())
			return false
		}
	}
	rec.Line = c.n
	c.F.Records = append(c.F.Records, rec)
	return true
}

// Read takes every complete line of r. A last line without a newline is still being
// written, so it is left for the next read.
func (c *Checker) Read(r io.Reader) error {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			c.Add(line)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// FindingParts lists the files of an audit's findings in the order the audit wrote them:
// the part files out/findings/<n>.ndjson by name.
func FindingParts(out string) []string {
	parts, _ := filepath.Glob(filepath.Join(out, "findings", "*.ndjson"))
	sort.Strings(parts)
	return parts
}

// ReadParts checks every part file in order.
func (c *Checker) ReadParts(parts []string) error {
	for _, p := range parts {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		err = c.Read(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
