package kit

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// tsc, when it is on PATH, flags the lines of testdata/job.types.ts that end in "// BAD" and no
// other line of that file: an env name outside the list, and an env list that is not literal.
// cue never runs tsc; the test skips on a machine without it.
func TestJobTypesFailTsc(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("tsc is not on PATH; cue never runs tsc")
	}
	src, err := os.ReadFile("testdata/job.types.ts")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for i, l := range strings.Split(string(src), "\n") {
		if strings.HasSuffix(l, "// BAD") {
			want[fmt.Sprint(i+1)] = true
		}
	}
	cmd := exec.Command(tsc, "--noEmit", "--strict", "--target", "es2022", "--module", "nodenext", "--moduleResolution", "nodenext",
		"--allowImportingTsExtensions", "--skipLibCheck", "job.types.ts")
	cmd.Dir = "testdata"
	out, _ := cmd.CombinedOutput()
	got := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^job\.types\.ts\((\d+),\d+\): error`).FindAllStringSubmatch(string(out), -1) {
		got[m[1]] = true
	}
	if len(want) != 2 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("tsc flagged lines %v, want %v\n%s", got, want, out)
	}
}

// The kit version in Go and in TypeScript agree, and kit 5 gates still run.
func TestVersionMatchesTheTypeScriptKit(t *testing.T) {
	if Version != 12 || MinVersion != 4 {
		t.Fatalf("Version %d, MinVersion %d; want 12 and 4", Version, MinVersion)
	}
	src := string(Files()["gate.ts"])
	m := regexp.MustCompile(`(?m)^export const KIT = (\d+);`).FindStringSubmatch(src)
	if m == nil || m[1] != fmt.Sprint(Version) {
		t.Fatalf("KIT in gate.ts = %v, Version = %d", m, Version)
	}
	if !strings.HasPrefix(src, fmt.Sprintf("// cue gate kit %d,", Version)) {
		t.Fatalf("the header of gate.ts does not name kit %d", Version)
	}
}

// The kit has three files that a gate imports and run.ts. github.ts imports only node: modules
// and gate.ts. output.ts imports only node: modules, gate.ts, and github.ts.
func TestFilesHoldGithub(t *testing.T) {
	fs := Files()
	for _, n := range []string{"gate.ts", "github.ts", "output.ts", "run.ts"} {
		if len(fs[n]) == 0 {
			t.Errorf("Files() lacks %s", n)
		}
	}
	if len(fs) != 4 {
		t.Errorf("Files() has %d files, want 4", len(fs))
	}
	imp := regexp.MustCompile(`(?m)^import .* from "([^"]+)";`)
	for _, m := range imp.FindAllStringSubmatch(string(fs["github.ts"]), -1) {
		if !strings.HasPrefix(m[1], "node:") && m[1] != "./gate.ts" {
			t.Errorf("github.ts imports %s; only node: modules and ./gate.ts are allowed", m[1])
		}
	}
	for _, m := range imp.FindAllStringSubmatch(string(fs["output.ts"]), -1) {
		if !strings.HasPrefix(m[1], "node:") && m[1] != "./gate.ts" && m[1] != "./github.ts" {
			t.Errorf("output.ts imports %s; only node: modules, ./gate.ts, and ./github.ts are allowed", m[1])
		}
	}
	if !strings.HasPrefix(string(fs["output.ts"]), fmt.Sprintf("// cue gate kit %d:", Version)) {
		t.Errorf("the header of output.ts does not name kit %d", Version)
	}
}

// jev() sends to one fixed endpoint with one pinned model; a caller has no option for either.
func TestJevEndpointAndModelAreConstants(t *testing.T) {
	src := string(Files()["gate.ts"])
	for _, want := range []string{
		`export const JEV_URL = "https://api.typesafe.ai/v1/systemone";`,
		`export const JEV_MODEL = "jev-1.14.0";`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("gate.ts lacks %s", want)
		}
	}
	// The only fetch of the endpoint reads the constant.
	if n := strings.Count(src, "tools.fetch(JEV_URL"); n != 1 {
		t.Errorf("tools.fetch(JEV_URL ...) appears %d times, want 1", n)
	}
	if strings.Contains(src, "api.typesafe.ai") && strings.Count(src, `"https://api.typesafe.ai`) != 1 {
		t.Error("the TypeSafe URL must appear as a string literal exactly once")
	}
}
