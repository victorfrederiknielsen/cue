package gate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The stderr of a syntax error in a job source, as node 24 prints it.
const syntaxStderr = `node:internal/modules/run_main:107
    triggerUncaughtException(
    ^
/src/x.job.ts:4
  name: "x" foo,
            ^^^
}

SyntaxError [ERR_INVALID_TYPESCRIPT_SYNTAX]: Expected ',', got 'foo'
    at parseTypeScript (node:internal/modules/typescript:72:36)
    at processTypeScriptCode (node:internal/modules/typescript:146:42)
    at ModuleLoader.load (node:internal/modules/esm/loader:821:12)
    at async render (file:///tmp/cue-render-1/run.ts:67:11)
    at #getJobFromResolveResult (node:internal/modules/esm/loader:329:34) {
  code: 'ERR_INVALID_TYPESCRIPT_SYNTAX'
}

Node.js v24.11.1`

// Finding J4: the error of a failed render keeps the file and line, the code, and the error,
// and leaves out the frames of Node and the kit.
func TestRenderDiagKeepsTheLocation(t *testing.T) {
	var lines []string
	for _, l := range strings.Split(syntaxStderr, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	got := renderDiag(lines, "/tmp/cue-render-1")
	want := "/src/x.job.ts:4\n  name: \"x\" foo,\n            ^^^\n}\nSyntaxError [ERR_INVALID_TYPESCRIPT_SYNTAX]: Expected ',', got 'foo'"
	if got != want {
		t.Errorf("renderDiag =\n%s\nwant\n%s", got, want)
	}
}

// A long stderr keeps its first lines, where the location is.
func TestRenderDiagKeepsTheHead(t *testing.T) {
	lines := []string{"/src/x.job.ts:1", "Error: boom"}
	for i := 0; i < 40; i++ {
		lines = append(lines, "    at f (file:///src/lib.ts:1:1)")
	}
	got := strings.Split(renderDiag(lines, ""), "\n")
	if got[0] != "/src/x.job.ts:1" || len(got) != maxDiag+1 || got[maxDiag] != "(22 more lines)" {
		t.Errorf("renderDiag = %q", got)
	}
}

// A syntax error in a job source names the file and the line.
func TestRenderSyntaxErrorNamesTheLine(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{"x.job.ts": "export default {\n  version: 1,\n  skill: \"x\" oops,\n};\n"})
	_, err := RenderFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err == nil {
		t.Fatal("a syntax error rendered")
	}
	if !strings.Contains(err.Error(), filepath.Join(dir, "x.job.ts")+":3") || strings.Contains(err.Error(), "node:internal") {
		t.Errorf("err = %v", err)
	}
}

// WriteJobFile does not replace a job file that a person wrote, and runs no code for it.
// Replace replaces it.
func TestWriteJobFileKeepsAHandWrittenFile(t *testing.T) {
	dir := jobsDir(t, map[string]string{"x.job.ts": "throw new Error('the render ran');\n", "x.yaml": plainTwin})
	_, err := WriteJobFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if !errors.Is(err, ErrHandWritten) {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); string(b) != plainTwin {
		t.Fatalf("the job file changed:\n%s", b)
	}
	needNode(t)
	dir = jobsDir(t, map[string]string{"x.job.ts": plainSource, "x.yaml": plainTwin})
	if _, err := WriteJobFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); !strings.HasPrefix(string(b), "# source x.job.ts sha256:") {
		t.Fatalf("Replace did not write the job file:\n%s", b)
	}
}
