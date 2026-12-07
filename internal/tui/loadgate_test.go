package tui

import "testing"

// A load that comes while one runs does not start; it asks for one more after.
func TestLoadGateOneAtATime(t *testing.T) {
	g := &loadGate{}
	if !g.start() {
		t.Fatal("first load did not start")
	}
	if g.start() || g.start() {
		t.Fatal("a second load started while the first ran")
	}
	g.stop()
	if !g.takeAgain() {
		t.Fatal("the skipped loads asked for no load after the first")
	}
	if g.takeAgain() {
		t.Fatal("takeAgain did not clear")
	}
	if !g.start() {
		t.Fatal("a load did not start after the first ended")
	}
	var none *loadGate
	if !none.start() || none.takeAgain() {
		t.Fatal("a model with no gate must load as before")
	}
}
