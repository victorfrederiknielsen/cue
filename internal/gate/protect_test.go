package gate

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// ProtectedFiles holds the gate file, the .ts files of its folder, its kit folder, and each
// local module that they import, followed through imports, with or without an extension.
// A package import and a missing module are left out.
func TestProtectedFilesOfAKitGate(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	files := map[string]string{
		"gates/a.gate.ts":      "import { x } from \"./lib.ts\";\nimport y from '../shared/util';\nimport \"node:fs\";\nimport z from \"./missing\";\n",
		"gates/lib.ts":         "export const x = 1;\n",
		"gates/other.ts":       "export {};\n",
		"gates/.cue/run.ts":    "export {};\n",
		"shared/util.ts":       "export * from \"./deep/index.js\";\nconst m = await import('./dyn.mts');\n",
		"shared/deep/index.js": "export const d = 1;\n",
		"shared/dyn.mts":       "export {};\n",
		"shared/unused.ts":     "export {};\n",
	}
	for name, body := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	j := &job.Job{Name: "a", Cwd: root, Gate: &job.Gate{File: "gates/a.gate.ts"}}
	got := ProtectedFiles(j)
	for _, want := range []string{"gates/a.gate.ts", "gates/lib.ts", "gates/other.ts", "gates/.cue", "gates/.cue/run.ts",
		"shared/util.ts", "shared/deep/index.js", "shared/dyn.mts"} {
		if !slices.Contains(got, filepath.Join(root, want)) {
			t.Errorf("no %s in %v", want, got)
		}
	}
	for _, not := range []string{"shared/unused.ts", "gates/missing"} {
		if slices.Contains(got, filepath.Join(root, not)) {
			t.Errorf("%s in %v", not, got)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("not sorted: %v", got)
	}
}

// For a command gate, ProtectedFiles holds each word of the command that names a file,
// read from the job's cwd. A program on PATH and an argument that is no file are left out.
func TestProtectedFilesOfACommandGate(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	for _, f := range []string{"check.sh", "lib/x.js"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("x"), 0o755)
	}
	j := &job.Job{Name: "c", Cwd: root, Gate: &job.Gate{Command: []string{"./check.sh", "node", "lib/x.js", "--flag", "lib"}}}
	got := ProtectedFiles(j)
	want := []string{filepath.Join(root, "check.sh"), filepath.Join(root, "lib", "x.js")}
	if !slices.Equal(got, want) {
		t.Errorf("ProtectedFiles = %v, want %v", got, want)
	}
}

// A job without a gate has no gate files.
func TestProtectedFilesWithoutAGate(t *testing.T) {
	if got := ProtectedFiles(&job.Job{Name: "n", Cwd: t.TempDir()}); len(got) != 0 {
		t.Errorf("ProtectedFiles = %v", got)
	}
}
