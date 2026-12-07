package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
)

// headRow returns the heading row of the dev-cue lifecycle.
func headRow(t *testing.T, m model) jobRow {
	t.Helper()
	for _, r := range m.jobRows() {
		if r.head != nil {
			return r
		}
	}
	t.Fatal("no heading row")
	return jobRow{}
}

// The head row shows drift for the state drift, and nothing for same and for an old install.
func TestHeadRowShowsDrift(t *testing.T) {
	m := devCueModel(100, 30)
	base := ansi.Strip(m.jobCells(headRow(t, m)).state)
	for _, c := range []struct {
		name  string
		drift *lifecycleinstall.Report
		want  bool
	}{
		{"no report", nil, false},
		{"same", &lifecycleinstall.Report{State: lifecycleinstall.StateSame}, false},
		{"old install", &lifecycleinstall.Report{State: lifecycleinstall.StateSame, Commit: ""}, false},
		{"no record", &lifecycleinstall.Report{State: lifecycleinstall.StateNoRecord}, false},
		{"source missing", &lifecycleinstall.Report{State: lifecycleinstall.StateSourceMissing}, false},
		{"drift", &lifecycleinstall.Report{State: lifecycleinstall.StateDrift}, true},
	} {
		m.data.lifecycles[0].Drift = c.drift
		got := ansi.Strip(m.jobCells(headRow(t, m)).state)
		if has := strings.Contains(got, "drift"); has != c.want {
			t.Errorf("%s: state cell = %q (drift shown: %v, want %v)", c.name, got, has, c.want)
		}
		if !c.want && got != base {
			t.Errorf("%s: state cell = %q, want %q", c.name, got, base)
		}
	}
}

// The detail of a heading prints the lines of the report: the same text as cue doctor and
// cue show.
func TestHeadDetailShowsTheDriftLines(t *testing.T) {
	m := devCueModel(100, 30)
	r := &lifecycleinstall.Report{
		Lifecycle: "dev-cue", Commit: "4f2a9c1e0b7d5a6c8e9f00112233445566778899", Installed: "2026-11-10T09:12:00Z",
		State:   lifecycleinstall.StateDrift,
		Changed: []lifecycleinstall.Entry{{Kind: "gate", Label: "build.gate.ts"}, {Kind: "skill", Label: "build"}},
		Kit:     []string{"/x/gates"}, KitSource: "cue dev (8a1c22f03e9b)",
	}
	m.data.lifecycles[0].Drift = r
	d := ansi.Strip(strings.Join(m.headDetail(headRow(t, m)), "\n"))
	d = strings.NewReplacer(metaMark, " ", lowMark, " ").Replace(d)
	d = strings.Join(strings.Fields(d), " ")
	for _, l := range r.Lines() {
		if !strings.Contains(d, strings.Join(strings.Fields(l), " ")) {
			t.Errorf("detail lacks %q:\n%s", l, d)
		}
	}
	if !strings.Contains(d, "installed from 4f2a9c1e0b7d (2026-11-10 09:12)") ||
		!strings.Contains(d, "drift: 2 files differ from the source folder: gate:build.gate.ts, skill:build") {
		t.Errorf("detail:\n%s", d)
	}
	m.data.lifecycles[0].Drift = nil
	if d := ansi.Strip(strings.Join(m.headDetail(headRow(t, m)), "\n")); strings.Contains(d, "installed from") {
		t.Errorf("a lifecycle with no report shows drift lines:\n%s", d)
	}
}
