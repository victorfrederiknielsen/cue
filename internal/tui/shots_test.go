package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/shot"
)

// shotSizes are the two sizes that the gate renders. The gate takes the size of the approved
// image, which the build run does not know, so the test writes both.
var shotSizes = [][2]int{{80, 24}, {100, 30}}

// maxShotScreens is the most key screens that a UX document has images for.
const maxShotScreens = 3

// TestShots writes the ANSI text of each key screen, at both sizes, to CUE_SHOTS as
// <k>-<cols>x<rows>.ans. The build gate renders these files. It writes no other file.
func TestShots(t *testing.T) {
	dir := os.Getenv("CUE_SHOTS")
	if dir == "" {
		t.Skip("CUE_SHOTS is not set")
	}
	if len(shotScreens) > maxShotScreens {
		t.Fatalf("shotScreens has %d entries; the most is %d", len(shotScreens), maxShotScreens)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i, screen := range shotScreens {
		for _, size := range shotSizes {
			name := strconv.Itoa(i+1) + "-" + strconv.Itoa(size[0]) + "x" + strconv.Itoa(size[1]) + ".ans"
			if err := os.WriteFile(filepath.Join(dir, name), []byte(screen(size[0], size[1])), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestShotsWritesFixedNames checks the names that TestShots writes.
func TestShotsWritesFixedNames(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CUE_SHOTS", dir)
	TestShots(t)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for i := range shotScreens {
		for _, size := range shotSizes {
			want[strconv.Itoa(i+1)+"-"+strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1])+".ans"] = true
		}
	}
	for _, e := range entries {
		if !want[e.Name()] {
			t.Errorf("TestShots wrote %q, which is not a fixed name", e.Name())
		}
		delete(want, e.Name())
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", e.Name(), info.Mode().Perm())
		}
	}
	for name := range want {
		t.Errorf("TestShots did not write %s", name)
	}
}

// TestShotScreensRender runs without CUE_SHOTS: the renderer accepts each screen at both
// sizes, so a missing glyph or a line that is too wide fails here, before the gate sees it.
func TestShotScreensRender(t *testing.T) {
	for i, screen := range shotScreens {
		for _, size := range shotSizes {
			if _, err := shot.Render([]byte(screen(size[0], size[1])), size[0], size[1]); err != nil {
				t.Errorf("screen %d at %dx%d: %v", i+1, size[0], size[1], err)
			}
		}
	}
}
