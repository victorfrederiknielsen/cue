package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/shot"
)

func TestShotProbe(t *testing.T) {
	var code int
	got := captureStdout(t, func() { code = Main([]string{"shot", "--probe"}) })
	if code != 0 || strings.TrimSpace(got) != shot.Version {
		t.Fatalf("probe: code %d, output %q", code, got)
	}
}

func TestShotBadArguments(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.ans")
	if err := os.WriteFile(in, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.png")
	cases := map[string][]string{
		"no size":        {"shot", "--in", in, "--out", out},
		"bad size":       {"shot", "--cols", "81", "--rows", "24", "--in", in, "--out", out},
		"mixed size":     {"shot", "--cols", "80", "--rows", "30", "--in", in, "--out", out},
		"no files":       {"shot", "--cols", "80", "--rows", "24"},
		"unknown flag":   {"shot", "--cols", "80", "--rows", "24", "--in", in, "--out", out, "--x"},
		"extra argument": {"shot", "--cols", "80", "--rows", "24", "--in", in, "--out", out, "more"},
	}
	for name, args := range cases {
		if code := Main(args); code == 0 {
			t.Errorf("%s: exit 0", name)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: wrote an image", name)
		}
	}
}

func TestShotWritesPNG(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.ans")
	out := filepath.Join(dir, "out.png")
	if err := os.WriteFile(in, []byte("\x1b[31m●\x1b[0m ┌─┐\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Main([]string{"shot", "--cols", "100", "--rows", "30", "--in", in, "--out", out}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	b, err := os.ReadFile(out)
	if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Fatalf("no PNG: %v", err)
	}
}

func TestShotRefusalExitsNonZero(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.ans")
	out := filepath.Join(dir, "out.png")
	if err := os.WriteFile(in, []byte("\x1b]0;title\x07"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Main([]string{"shot", "--cols", "80", "--rows", "24", "--in", in, "--out", out}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused screen left an image")
	}
}
