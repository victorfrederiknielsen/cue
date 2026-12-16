package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

const cliSource = `export default { version: 1, skill: "x", trigger: { every: "3m" }, policy: { commands: ["ls"] } };
`

// jobsHome points the jobs folder at a new folder and writes files into it.
func jobsHome(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CUE_CONFIG", t.TempDir())
	t.Setenv("CUE_HOME", t.TempDir())
	dir := paths.JobsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func needNodeForRender(t *testing.T) {
	t.Helper()
	if _, _, err := gate.FindNode(os.Environ()); err != nil {
		t.Skip(err)
	}
}

// grab runs fn and returns what it prints to stdout.
func grab(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	os.Stdout = old
	w.Close()
	return <-done
}

func TestJobRenderWritesTheJobFile(t *testing.T) {
	needNodeForRender(t)
	dir := jobsHome(t, map[string]string{"x.job.ts": cliSource})
	var code int
	out := grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code != 0 || !strings.Contains(out, "wrote ") || !strings.Contains(out, "x.yaml (1 sources)") {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	if _, err := job.LoadFile(filepath.Join(dir, "x.yaml")); err != nil {
		t.Fatal(err)
	}
	// A render and a fresh validate --render agree.
	out = grab(t, func() { code = cmdValidate([]string{"--render"}, false) })
	if code != 0 || !strings.Contains(out, "✓ job:x matches its job source") {
		t.Fatalf("validate --render: exit code %d, output:\n%s", code, out)
	}
	// A hand edit of the job file fails validate --render.
	b, _ := os.ReadFile(filepath.Join(dir, "x.yaml"))
	os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(strings.Replace(string(b), "3m", "5m", 1)), 0o644)
	out = grab(t, func() { code = cmdValidate([]string{"--render", filepath.Join(dir, "x.job.ts")}, false) })
	if code != 1 || !strings.Contains(out, "differs from a fresh render") {
		t.Fatalf("after a hand edit: exit code %d, output:\n%s", code, out)
	}
}

// renderedOld is a job file that an earlier render wrote: it has the render header.
const renderedOld = "# source x.job.ts sha256:00\nversion: 1\n"

// A render does not replace a job file that a person wrote, and runs no source code for it.
// --replace replaces it.
func TestJobRenderKeepsAHandWrittenJobFile(t *testing.T) {
	needNodeForRender(t)
	dir := jobsHome(t, map[string]string{"x.job.ts": cliSource, "x.yaml": "version: 1\n# mine\n"})
	var code int
	stderr := grabStderr(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code == 0 || !strings.Contains(stderr, "has no render header, so a person wrote it") || !strings.Contains(stderr, "--replace") {
		t.Fatalf("exit code %d, stderr:\n%s", code, stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); string(b) != "version: 1\n# mine\n" {
		t.Fatalf("the job file changed:\n%s", b)
	}
	grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts"), "--replace"}) })
	if code != 0 {
		t.Fatalf("--replace: exit code %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); !strings.HasPrefix(string(b), "# source x.job.ts sha256:") {
		t.Fatalf("--replace did not write the job file:\n%s", b)
	}
	// A rendered job file is replaced with no flag.
	grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code != 0 {
		t.Fatalf("a second render: exit code %d", code)
	}
}

func TestJobRenderKeepsTheOldFileOnFailure(t *testing.T) {
	needNodeForRender(t)
	dir := jobsHome(t, map[string]string{"x.job.ts": "export default { version: 1, bogus: 1 };\n", "x.yaml": renderedOld})
	if code := cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}); code == 0 {
		t.Fatal("a bad source rendered")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); string(b) != renderedOld {
		t.Fatalf("the job file changed:\n%s", b)
	}
}

// typedCLISource is a job source that uses job(). The kit that it imports goes to <jobs dir>/.cue.
const typedCLISource = `import { job, t } from "./.cue/gate.ts";
export default job({
  version: 1, skill: "x", trigger: { every: "3m" }, policy: { commands: ["ls"] },
  gate: { file: "x.job.ts" },
  env: ["CUE_DEV_TOKEN"],
  vars: { type: t.object({ repo: t.string() }), value: { repo: VALUE } },
  data: t.object({}),
}).hooks({ check: () => ({}) });
`

// typedJobsHome is jobsHome with a typed source and the gate kit in the jobs folder.
func typedJobsHome(t *testing.T, value string, files map[string]string) string {
	t.Helper()
	files["x.job.ts"] = strings.Replace(typedCLISource, "VALUE", value, 1)
	dir := jobsHome(t, files)
	if err := os.MkdirAll(filepath.Join(dir, ".cue"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, b := range kit.Files() {
		if err := os.WriteFile(filepath.Join(dir, ".cue", name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// grabStderr runs fn and returns what it prints to stderr.
func grabStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	os.Stderr = old
	w.Close()
	return <-done
}

func TestJobRenderWritesATypedSource(t *testing.T) {
	needNodeForRender(t)
	dir := typedJobsHome(t, `"acme/web"`, map[string]string{})
	var code int
	out := grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code != 0 || !strings.Contains(out, "wrote ") || !strings.Contains(out, "x.yaml (2 sources)") {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	j, err := job.LoadFile(filepath.Join(dir, "x.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if j.RawVars["repo"] != "acme/web" || len(j.Gate.Env) != 1 || j.Gate.Env[0] != "CUE_DEV_TOKEN" {
		t.Fatalf("vars %v, gate %+v", j.RawVars, j.Gate)
	}
}

// cue job render prints the card of the new job after the wrote line.
func TestJobRenderPrintsTheCard(t *testing.T) {
	needNodeForRender(t)
	dir := jobsHome(t, map[string]string{"x.job.ts": cliSource})
	var code int
	out := grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	wrote := strings.Index(out, "wrote ")
	head := strings.Index(out, "job:x")
	if wrote < 0 || head < wrote {
		t.Fatalf("the card does not follow the wrote line:\n%s", out)
	}
	for _, want := range []string{"ITEMS      the job has no gate", "RUN        skill x", "LIMITS", "HAND-OVER"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// A job whose gate cue may not run still gets a card, and the render does not fail.
func TestJobRenderCardSurvivesAGateThatIsNotDescribed(t *testing.T) {
	needNodeForRender(t)
	dir := typedJobsHome(t, `"acme/web"`, map[string]string{})
	var code int
	out := grab(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "ITEMS      the gate does not declare its kinds") || !strings.Contains(out, "card: gate not described: ") {
		t.Fatalf("output:\n%s", out)
	}
}

// A vars value of the wrong type names the source, the key, and the fix, and keeps the old job file.
func TestJobRenderRefusesATypedVarsError(t *testing.T) {
	needNodeForRender(t)
	dir := typedJobsHome(t, "3", map[string]string{"x.yaml": renderedOld})
	var code int
	stderr := grabStderr(t, func() { code = cmdJob([]string{"render", filepath.Join(dir, "x.job.ts")}) })
	if code == 0 {
		t.Fatal("a bad vars value rendered")
	}
	if !strings.Contains(stderr, "x.job.ts: vars.repo: expected a string, got 3. Fix the value in vars.value.") {
		t.Fatalf("stderr:\n%s", stderr)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); string(b) != renderedOld {
		t.Fatalf("the job file changed:\n%s", b)
	}
}

func TestJobRenderUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"render"}, {"render", "x.yaml"}, {"build", "x.job.ts"}} {
		if code := cmdJob(args); code == 0 {
			t.Errorf("cmdJob(%v) = 0", args)
		}
	}
}

// Plain validate hashes the listed files. It starts no process: PATH is empty here.
func TestValidateFailsAStaleHashWithNoProcess(t *testing.T) {
	t.Setenv("PATH", "")
	jobsHome(t, nil)
	dir := paths.JobsDir()
	os.WriteFile(filepath.Join(dir, "x.job.ts"), []byte("export default {};\n"), 0o644)
	sum, _ := job.HashFile(filepath.Join(dir, "x.job.ts"))
	body := job.Header([]job.Source{{Path: "x.job.ts", Sum: sum}}) +
		`{ "version": 1, "skill": "x", "trigger": { "every": "3m" }, "policy": { "commands": ["ls"] } }` + "\n"
	os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(body), 0o644)
	var code int
	out := grab(t, func() { code = cmdValidate([]string{"job:x"}, false) })
	if code != 0 || !strings.Contains(out, "✓ job:x is valid") {
		t.Fatalf("fresh: exit code %d, output:\n%s", code, out)
	}
	os.WriteFile(filepath.Join(dir, "x.job.ts"), []byte("export default { a: 1 };\n"), 0o644)
	out = grab(t, func() { code = cmdValidate([]string{"job:x"}, false) })
	if code != 1 || !strings.Contains(out, "✗ job:x is stale") || !strings.Contains(out, "x.job.ts changed; run cue job render") {
		t.Fatalf("stale: exit code %d, output:\n%s", code, out)
	}
}

func TestValidateWarnsForAJobSourceWithNoJobFile(t *testing.T) {
	jobsHome(t, map[string]string{"x.job.ts": cliSource})
	var code int
	out := grab(t, func() { code = cmdValidate(nil, false) })
	if code != 0 || !strings.Contains(out, "! x.job.ts has no job file; run cue job render") {
		t.Fatalf("exit code %d, output:\n%s", code, out)
	}
}
