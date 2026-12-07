package job

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const renderedBody = `{
  "version": 1,
  "skill": "x",
  "vars": { "repo": "acme/web" },
  "trigger": { "every": "3m" },
  "policy": { "commands": ["ls"] }
}
`

// writeRendered writes a job source and the job file that a render would write.
func writeRendered(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	src := []byte("export default {};\n")
	if err := os.WriteFile(filepath.Join(dir, "x.job.ts"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	sum, _ := HashFile(filepath.Join(dir, "x.job.ts"))
	head := Header([]Source{{Path: "x.job.ts", Sum: sum}})
	if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(head+renderedBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadIgnoresAJobSource(t *testing.T) {
	dir := writeRendered(t)
	os.WriteFile(filepath.Join(dir, "lonely.job.ts"), []byte("export default {};\n"), 0o644)
	jobs, errs := Load(dir)
	if len(errs) != 0 || len(jobs) != 1 || jobs["x"] == nil {
		t.Fatalf("jobs %v, errors %v", jobs, errs)
	}
}

func TestARenderedFileLoadsAndFitsTheSchema(t *testing.T) {
	dir := writeRendered(t)
	j, err := LoadFile(filepath.Join(dir, "x.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Name != "x" || j.Skill != "x" || j.Vars["repo"] != "acme/web" {
		t.Fatalf("job = %+v", j)
	}
	b, err := os.ReadFile("../../schema/job.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(renderedBody), &body); err != nil {
		t.Fatal(err)
	}
	for k := range body {
		if _, ok := schema.Properties[k]; !ok {
			t.Errorf("schema/job.v1.json has no property %q", k)
		}
	}
}

func TestParseHeader(t *testing.T) {
	raw := "# source x.job.ts sha256:aa\n# source lib/my policy.ts sha256:bb\n# a comment\n# source late.ts sha256:cc\n{}\n"
	got := ParseHeader([]byte(raw))
	if len(got) != 2 || got[0] != (Source{"x.job.ts", "aa"}) || got[1] != (Source{"lib/my policy.ts", "bb"}) {
		t.Fatalf("header = %+v", got)
	}
	if got := ParseHeader([]byte("version: 1\n# source x sha256:aa\n")); len(got) != 0 {
		t.Fatalf("a hand-written file has header %+v", got)
	}
	if got := ParseHeader([]byte("# source nohash\n")); len(got) != 0 {
		t.Fatalf("a line with no hash: %+v", got)
	}
	if h := Header(nil); h != "" {
		t.Fatalf("Header(nil) = %q", h)
	}
}

func TestSourceChanged(t *testing.T) {
	dir := writeRendered(t)
	yaml := filepath.Join(dir, "x.yaml")
	if has, changed, err := SourceChanged(yaml); !has || changed != "" || err != nil {
		t.Fatalf("fresh: %v %q %v", has, changed, err)
	}
	key := SourceKey(yaml)
	os.WriteFile(filepath.Join(dir, "x.job.ts"), []byte("export default { a: 1 };\n"), 0o644)
	if has, changed, _ := SourceChanged(yaml); !has || changed != "x.job.ts" {
		t.Fatalf("edited: %v %q", has, changed)
	}
	if SourceKey(yaml) == key {
		t.Error("the source key did not change with the source")
	}
	os.Remove(filepath.Join(dir, "x.job.ts"))
	if _, changed, _ := SourceChanged(yaml); changed != "x.job.ts" {
		t.Fatalf("missing: %q", changed)
	}
	// A job file with no header has nothing to check.
	hand := filepath.Join(dir, "hand.yaml")
	os.WriteFile(hand, []byte(strings.TrimSpace(renderedBody)+"\n"), 0o644)
	if has, changed, _ := SourceChanged(hand); has || changed != "" {
		t.Fatalf("hand-written: %v %q", has, changed)
	}
	if SourceKey(hand) != "" {
		t.Error("a hand-written file has a source key")
	}
}
