package gate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// plainSource is a plain-data job source. plainTwin is the YAML that it must render to.
const plainSource = `export default {
  version: 1,
  skill: "x",
  vars: { repo: "acme/web" },
  trigger: { every: "3m" },
  policy: { commands: ["ls"] },
};
`

const plainTwin = `version: 1
skill: x
vars: { repo: acme/web }
trigger: { every: 3m }
policy: { commands: [ls] }
`

// jobsDir writes files (name to content) into a new jobs folder and returns it.
func jobsDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// limits sets the render limits for one test.
func limits(t *testing.T, d time.Duration, n int) {
	t.Helper()
	oldD, oldN := RenderLimit, MaxRender
	RenderLimit, MaxRender = d, n
	t.Cleanup(func() { RenderLimit, MaxRender = oldD, oldN })
}

func TestRenderEqualsItsYAMLTwin(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{"x.job.ts": plainSource})
	twinDir := jobsDir(t, map[string]string{"x.yaml": plainTwin})
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if dest != filepath.Join(dir, "x.yaml") {
		t.Fatalf("dest = %s", dest)
	}
	raw, _ := os.ReadFile(dest)
	if !strings.HasPrefix(string(raw), "# source x.job.ts sha256:") {
		t.Fatalf("no header:\n%s", raw)
	}
	got, err := job.LoadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := job.LoadFile(filepath.Join(twinDir, "x.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got.File, want.File = "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("render and twin differ:\n%+v\n%+v", got, want)
	}
	// The header hashes the source, and the stale check agrees.
	if has, changed, err := job.SourceChanged(dest); !has || changed != "" || err != nil {
		t.Fatalf("SourceChanged = %v %q %v", has, changed, err)
	}
	os.WriteFile(filepath.Join(dir, "x.job.ts"), []byte(plainSource+"// edit\n"), 0o644)
	if _, changed, _ := job.SourceChanged(dest); changed != "x.job.ts" {
		t.Fatalf("after an edit, changed = %q", changed)
	}
}

// The plain-data job source in contrib renders to a job equal to its YAML twin.
func TestContribJobSourceRendersToItsYAMLTwin(t *testing.T) {
	needNode(t)
	b, err := os.ReadFile("../../contrib/dev-cue/testdata/council-engineering.job.ts")
	if err != nil {
		t.Fatal(err)
	}
	dir := jobsDir(t, map[string]string{"council-engineering.job.ts": string(b)})
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "council-engineering.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := job.LoadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := job.LoadFile("../../contrib/dev-cue/council-engineering.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got.File, want.File = "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("render and twin differ:\n%+v\n%+v", got, want)
	}
}

// The plain-data source of council-plain also renders to a job equal to its YAML twin.
func TestContribPlainJobSourceRendersToItsYAMLTwin(t *testing.T) {
	needNode(t)
	b, err := os.ReadFile("../../contrib/dev-cue/testdata/council-plain.job.ts")
	if err != nil {
		t.Fatal(err)
	}
	dir := jobsDir(t, map[string]string{"council-plain.job.ts": string(b)})
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "council-plain.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := job.LoadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := job.LoadFile("../../contrib/dev-cue/council-plain.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got.File, want.File = "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("render and twin differ:\n%+v\n%+v", got, want)
	}
}

func TestRenderListsImportsInTheHeader(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{
		"x.job.ts":      "import { policy } from \"./lib/policy.ts\";\nexport default { version: 1, skill: \"x\", trigger: { every: \"3m\" }, policy };\n",
		"lib/policy.ts": "export const policy = { commands: [\"ls\"] };\n",
	})
	b, err := RenderFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	h := job.ParseHeader(b)
	if len(h) != 2 || h[0].Path != "x.job.ts" || h[1].Path != "lib/policy.ts" {
		t.Fatalf("header = %+v", h)
	}
}

// RenderJobFile gives the same content as RenderFile, and the modules that the render loaded.
func TestRenderJobFileReturnsTheModules(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{
		"x.job.ts":      "import { policy } from \"./lib/policy.ts\";\nexport default { version: 1, skill: \"x\", trigger: { every: \"3m\" }, policy };\n",
		"lib/policy.ts": "export const policy = { commands: [\"ls\"] };\n",
	})
	src := filepath.Join(dir, "x.job.ts")
	f, err := RenderJobFile(context.Background(), src, os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := RenderFile(context.Background(), src, os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Content) != string(b) {
		t.Errorf("RenderJobFile and RenderFile differ:\n%s\n%s", f.Content, b)
	}
	// The modules are the files that the import loaded, the source included, in sorted order.
	if want := []string{filepath.Join(dir, "lib", "policy.ts"), filepath.Join(dir, "x.job.ts")}; !reflect.DeepEqual(f.Modules, want) {
		t.Errorf("modules = %v, want %v", f.Modules, want)
	}
	if len(f.Sources) != 2 || f.Sources[0].Path != "x.job.ts" || f.Sources[1].Path != "lib/policy.ts" {
		t.Errorf("sources = %+v", f.Sources)
	}
}

// writeKit writes the gate kit to <dir>/.cue, as cue gate init does.
func writeKit(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".cue"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, b := range kit.Files() {
		if err := os.WriteFile(filepath.Join(dir, ".cue", name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The job() example in contrib renders to a job equal to its YAML twin.
func TestContribTypedJobSourceRendersToItsYAMLTwin(t *testing.T) {
	needNode(t)
	b, err := os.ReadFile("../../contrib/dev-cue/testdata/council-engineering.typed.job.ts")
	if err != nil {
		t.Fatal(err)
	}
	dir := jobsDir(t, map[string]string{"council-engineering.typed.job.ts": string(b)})
	writeKit(t, dir)
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "council-engineering.typed.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := job.LoadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := job.LoadFile("../../contrib/dev-cue/council-engineering.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got.File, want.File, got.Name, want.Name = "", "", "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("render and twin differ:\n%+v\n%+v", got, want)
	}
}

// typedSource is a job source with hooks. Its gate.file names the source.
const typedSource = `import { job, t } from "./.cue/gate.ts";
export default job({
  version: 1, skill: "x", trigger: { every: "3m" }, policy: { commands: ["ls"] },
  gate: { file: "x.job.ts" },
  env: ["CUE_DEV_TOKEN"],
  vars: { type: t.object({ repo: t.string() }), value: { repo: "acme/web" } },
  data: t.object({}),
}).hooks({ check: () => ({}) });
`

// The header of a typed job file lists the source and the kit. A new kit makes the file stale.
func TestTypedSourceHeaderListsTheKit(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{"x.job.ts": typedSource})
	writeKit(t, dir)
	dest, err := WriteJobFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(dest)
	var paths []string
	for _, s := range job.ParseHeader(raw) {
		paths = append(paths, s.Path)
	}
	if strings.Join(paths, ",") != "x.job.ts,.cue/gate.ts" {
		t.Fatalf("header paths = %v", paths)
	}
	if has, changed, err := job.SourceChanged(dest); !has || changed != "" || err != nil {
		t.Fatalf("SourceChanged = %v %q %v", has, changed, err)
	}
	f := filepath.Join(dir, ".cue", "gate.ts")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, append(b, []byte("\n// a newer kit\n")...), 0o644)
	if _, changed, _ := job.SourceChanged(dest); changed != ".cue/gate.ts" {
		t.Fatalf("after a kit change, changed = %q", changed)
	}
}

func TestRenderRecordsThePermissionFlag(t *testing.T) {
	needNode(t)
	dir := jobsDir(t, map[string]string{"x.job.ts": plainSource})
	r, err := Render(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("permission flag used: %s", r.Flag)
	if r.Flag != "--permission" && r.Flag != "--experimental-permission" {
		t.Fatalf("flag = %q", r.Flag)
	}
	r, err = Render(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{TrustSource: true})
	if err != nil || r.Flag != "" {
		t.Fatalf("trust-source: %+v %v", r, err)
	}
}

func TestFlagFromHelp(t *testing.T) {
	for _, c := range []struct {
		help, want string
		err        error
	}{
		{"  --permission               enable the permission system\n", "--permission", nil},
		{"  --experimental-permission  enable the permission system\n", "--experimental-permission", nil},
		{"  --experimental-permission\n  --permission\n", "--permission", nil},
		{"  --allow-fs-read  x\n  --pending-deprecation\n", "", ErrNoPermission},
	} {
		got, err := flagFromHelp(c.help)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("flagFromHelp(%q) = %q, %v; want %q, %v", c.help, got, err, c.want, c.err)
		}
	}
}

func TestRenderStopsAtTheTimeLimit(t *testing.T) {
	needNode(t)
	limits(t, 2*time.Second, 1<<20)
	dir := jobsDir(t, map[string]string{"x.job.ts": "while (true) {}\nexport default {};\n"})
	start := time.Now()
	_, err := Render(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("the render ran %s", time.Since(start))
	}
}

func TestRenderStopsAtTheOutputLimit(t *testing.T) {
	needNode(t)
	limits(t, 10*time.Second, 1024)
	dir := jobsDir(t, map[string]string{"x.job.ts": "export default { version: 1, skill: \"x\".repeat(5000) };\n"})
	_, err := Render(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
	if err == nil || !strings.Contains(err.Error(), "output is larger than 1024 bytes") {
		t.Fatalf("err = %v", err)
	}
}

func TestRenderFailsWhenTwoRendersDiffer(t *testing.T) {
	needNode(t)
	for name, body := range map[string]string{
		"date":    "export default { version: 1, skill: Date.now() > 1000000000000 ? \"a\" : \"b\" };\n",
		"random":  "export default { version: 1, skill: Math.random() > 0.5 ? \"a\" : \"b\", x: Math.random() };\n",
		"ci":      "export default { version: 1, skill: process.env.CI ? \"a\" : \"b\" };\n",
		"year":    "export default { version: 1, skill: String(new Date().getFullYear()) };\n",
		"month":   "export default { version: 1, skill: String(new Date().getUTCMonth()) };\n",
		"home":    "export default { version: 1, skill: String(process.env.HOME) };\n",
		"user":    "export default { version: 1, skill: String(process.env.USER) + String(process.env.LOGNAME) };\n",
		"os home": "import { homedir } from \"node:os\";\nexport default { version: 1, skill: homedir() };\n",
		"os user": "import { userInfo } from \"node:os\";\nexport default { version: 1, skill: userInfo().username + userInfo().homedir };\n",
		"host":    "import os from \"node:os\";\nexport default { version: 1, skill: os.hostname() };\n",
	} {
		dir := jobsDir(t, map[string]string{"x.job.ts": body})
		_, err := Render(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{})
		if err == nil || !strings.Contains(err.Error(), "different output") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestRenderRefusesAnImportOutsideTheFolder(t *testing.T) {
	needNode(t)
	root := jobsDir(t, map[string]string{
		"jobs/x.job.ts": "import { skill } from \"../other.ts\";\nexport default { version: 1, skill, trigger: { every: \"3m\" }, policy: { commands: [\"ls\"] } };\n",
		"other.ts":      "export const skill = \"x\";\n",
	})
	src := filepath.Join(root, "jobs", "x.job.ts")
	if _, err := Render(context.Background(), src, os.Environ(), RenderOptions{}); err == nil {
		t.Fatal("the render read a file outside the jobs folder")
	}
	// With no grant, the prefix check still refuses.
	_, err := RenderFile(context.Background(), src, os.Environ(), RenderOptions{TrustSource: true})
	if err == nil || !strings.Contains(err.Error(), "outside the jobs folder") {
		t.Fatalf("trust-source: err = %v", err)
	}
}

func TestRenderRefusesASymlinkOutOfTheFolder(t *testing.T) {
	needNode(t)
	root := jobsDir(t, map[string]string{
		"jobs/x.job.ts": "import { skill } from \"./link.ts\";\nexport default { version: 1, skill, trigger: { every: \"3m\" }, policy: { commands: [\"ls\"] } };\n",
		"outside.ts":    "export const skill = \"x\";\n",
	})
	if err := os.Symlink(filepath.Join(root, "outside.ts"), filepath.Join(root, "jobs", "link.ts")); err != nil {
		t.Skip(err)
	}
	src := filepath.Join(root, "jobs", "x.job.ts")
	if _, err := RenderFile(context.Background(), src, os.Environ(), RenderOptions{}); err == nil {
		t.Fatal("the render followed a symlink out of the jobs folder")
	}
	_, err := RenderFile(context.Background(), src, os.Environ(), RenderOptions{TrustSource: true})
	if err == nil || !strings.Contains(err.Error(), "outside the jobs folder") {
		t.Fatalf("trust-source: err = %v", err)
	}
}

func TestRenderKeepsTheOldJobFileOnFailure(t *testing.T) {
	needNode(t)
	old := "# source x.job.ts sha256:00\n" + plainTwin
	dir := jobsDir(t, map[string]string{"x.job.ts": "export default { version: 1, bogus: 1 };\n", "x.yaml": old})
	if _, err := WriteJobFile(context.Background(), filepath.Join(dir, "x.job.ts"), os.Environ(), RenderOptions{}); err == nil {
		t.Fatal("an unknown key rendered")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "x.yaml")); string(b) != old {
		t.Fatalf("the old job file changed:\n%s", b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("a temp file stays: %s", e.Name())
		}
	}
}

// The describe cache key holds the hashes of the job source and its imports.
func TestDescribeKeyChangesWithTheJobSource(t *testing.T) {
	needNode(t)
	// The job source sits in a subfolder of the gate's folder, which tsFiles does not
	// list, so only the hash in the header can change the key.
	dir := jobsDir(t, map[string]string{"jobs/x.job.ts": plainSource, "g.gate.ts": "export default {};\n"})
	os.MkdirAll(filepath.Join(dir, ".cue"), 0o755)
	for name, b := range kit.Files() {
		os.WriteFile(filepath.Join(dir, ".cue", name), b, 0o644)
	}
	if _, err := WriteJobFile(context.Background(), filepath.Join(dir, "jobs", "x.job.ts"), os.Environ(), RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	j := &job.Job{Name: "x", Cwd: dir, File: filepath.Join(dir, "jobs", "x.yaml"), Gate: &job.Gate{File: "g.gate.ts"}}
	_, k1, err := argv(j, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if _, k2, _ := argv(j, os.Environ()); k1 != k2 {
		t.Fatal("the key changes with no change")
	}
	os.WriteFile(filepath.Join(dir, "jobs", "x.job.ts"), []byte(plainSource+"// edit\n"), 0o644)
	_, k3, _ := argv(j, os.Environ())
	if k1 == k3 {
		t.Fatal("the key did not change with the job source")
	}
}
