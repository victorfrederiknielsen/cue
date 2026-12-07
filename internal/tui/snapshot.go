package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// goldenModel is a Jobs tab with no lifecycle: an active, a paused, a held, a waiting, and a
// job that did not load. It has no run and no clock text, so the frame is the same each time.
func goldenModel(w, h int) model {
	state := func() store.JobState {
		return store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}}
	}
	m := newModel(nil, nil)
	m.w, m.h = w, h
	held := state()
	held.Holds["budget"] = "spent $5.02 of $5"
	paused := state()
	paused.Paused = true
	m.data = dataMsg{
		status: map[string]any{"runs": 0.0, "max_runs": 4.0},
		jobs: []daemon.JobView{
			{Name: "alpha", Loaded: true, Trigger: "every 5m", Gate: "command", State: state(), Counts: map[string]int{}, CostToday: 0.25, DailyCost: 5},
			{Name: "bravo", Loaded: true, Trigger: "every 1h", Gate: "command", State: paused, Counts: map[string]int{}},
			{Name: "charlie", Loaded: true, Trigger: "every 30m + webhook", Gate: "kit", State: held, Counts: map[string]int{}, CostToday: 5.02, DailyCost: 5},
			{Name: "delta", Loaded: true, Trigger: "every 10m", Gate: "kit", State: state(), Counts: map[string]int{store.Waiting: 1}},
			{Name: "echo", Error: "echo.yaml: version must be 1", State: state()},
		},
	}
	m.job = "alpha"
	return m
}

// Snapshot returns the Jobs tab as a w by h frame of ANSI text, with the dark palette and the
// ANSI256 colour profile. It sets both package settings, and restores them before it returns,
// also after a panic. The settings are package state, so Snapshot is not safe to call from two
// goroutines.
func Snapshot(w, h int) string {
	return withSnapshotSettings(func() string { return goldenModel(w, h).View() })
}

// withSnapshotSettings runs draw with the dark palette and ANSI256, and restores the old
// settings when draw returns or panics.
func withSnapshotSettings(draw func() string) string {
	profile, dark := lipgloss.ColorProfile(), paletteDark
	defer func() {
		lipgloss.SetColorProfile(profile)
		setPalette(dark)
	}()
	setPalette(true)
	lipgloss.SetColorProfile(termenv.ANSI256)
	return draw()
}

// shotScreens lists the key screens that a build captures. Entry k is screen k of the task's
// ux.md. A build that changes another screen adds its entries, in the order of the ux.md images.
var shotScreens = []func(w, h int) string{Snapshot}
