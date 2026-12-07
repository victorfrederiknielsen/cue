package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Snapshot prints the frame that the golden files hold.
func TestSnapshotGolden(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		name := filepath.Join("testdata", "jobs-"+strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1])+".golden")
		want, err := os.ReadFile(name)
		if err != nil {
			t.Skipf("%s is missing: write it with TestJobsGolden -update", name)
		}
		if got := tagged(Snapshot(size[0], size[1])); string(want) != got {
			t.Errorf("%s differs from Snapshot(%d, %d):\n--- want\n%s\n--- got\n%s", name, size[0], size[1], want, got)
		}
	}
}

// Snapshot leaves the colour profile and the palette as it found them, also after a panic.
func TestSnapshotRestores(t *testing.T) {
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); setPalette(true) })
	for _, dark := range []bool{true, false} {
		setPalette(dark)
		lipgloss.SetColorProfile(termenv.TrueColor)
		Snapshot(80, 24)
		if p := lipgloss.ColorProfile(); p != termenv.TrueColor {
			t.Errorf("after Snapshot the profile is %v, want TrueColor", p)
		}
		if paletteDark != dark {
			t.Errorf("after Snapshot paletteDark is %v, want %v", paletteDark, dark)
		}

		func() {
			defer func() {
				if recover() == nil {
					t.Error("the panic of the model did not reach the caller")
				}
			}()
			withSnapshotSettings(func() string { panic("model") })
		}()
		if p := lipgloss.ColorProfile(); p != termenv.TrueColor {
			t.Errorf("after a panic the profile is %v, want TrueColor", p)
		}
		if paletteDark != dark {
			t.Errorf("after a panic paletteDark is %v, want %v", paletteDark, dark)
		}
	}
}
