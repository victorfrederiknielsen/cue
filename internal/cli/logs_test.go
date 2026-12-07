package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

func TestItemLogsPrintTheFullErrorOfEachRow(t *testing.T) {
	at := time.Date(2026, 11, 6, 14, 2, 11, 0, time.Local).Unix()
	long := "gate ended exited: exit status 1: Error: refused: x is not a regular file\n" +
		"Error: refused: x is not a regular file\n" +
		"    at listFiles (file:///g/build.gate.ts:64:18)\n" + strings.Repeat("    at frame\n", 30) +
		"Error: refused: x is not a regular file"
	var b strings.Builder
	printItemChecks(&b, "i1", []store.GateCheck{
		{At: at, Hook: "prepare", Result: "prepared", Summary: "A title", Item: "i1"},
		{At: at, Hook: "ended", Result: "failed", Error: long, Item: "i1"},
	})
	want := "== 14:02:11 prepare prepared\nA title\n== 14:02:11 ended failed\n" + long + "\n"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestItemLogsSayWhenThereIsNoOutput(t *testing.T) {
	var b strings.Builder
	printItemChecks(&b, "i9", nil)
	if b.String() != "no hook output for item:i9\n" {
		t.Fatalf("got %q", b.String())
	}
}
