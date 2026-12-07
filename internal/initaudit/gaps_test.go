package initaudit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
)

// TestGapGates runs the gates of the recipes with node against a fixture repository, and
// every testdata/*.test.ts. A is the first commit, with a guide whose summary lists its
// one page; B changes code and its test; C changes code and no test; D changes the spec,
// adds a secret file, adds a guide page that the summary does not list and that links to
// a missing page, and changes no code.
func TestGapGates(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	repo := t.TempDir()
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		t.Helper()
		gitIn(t, repo, "add", "-A")
		gitIn(t, repo, "commit", "-q", "-m", msg)
		out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	write("docs/spec.md", "# Spec\n\nThe a value is 1.\n")
	write("src/a.ts", "export const a = 1;\n")
	write("src/a.test.ts", "// a is 1\n")
	write("README.md", "readme\n")
	write("guide/SUMMARY.md", "# Summary\n\n* [Intro](intro.md)\n")
	write("guide/intro.md", "# Intro\n\nSee [the spec](../docs/spec.md) and [the web](https://example.com).\n")
	a := commit("first")
	write("src/a.ts", "export const a = 2;\n")
	write("src/a.test.ts", "// a is 2\n")
	b := commit("change a with a test")
	write("src/a.ts", "export const a = 3;\n")
	c := commit("change a without a test")
	write("docs/spec.md", "# Spec\n\nThe a value is 3.\n")
	write("src/.env", "TOKEN=secret\n")
	write("guide/new.md", "# New\n\n[Old page](old.md), [intro](intro.md#top), [top](#new), [mail](mailto:a@b.c)\n")
	d := commit("update the spec")

	dir := t.TempDir()
	put := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, b := range kit.Files() {
		put(filepath.Join(".cue", n), string(b))
	}
	deny, _ := json.Marshal(append(append([]string{}, DeniedFiles...), SettingsFiles...))
	put("init-lib.ts", strings.Replace(gateLib, "/*DENY*/[]", string(deny), 1))
	for id, g := range recipeGate {
		put(id+".gate.ts", g)
	}
	tests, _ := filepath.Glob("testdata/*.test.ts")
	shared, _ := filepath.Glob("testdata/*.json")
	var names []string
	for _, f := range append(tests, shared...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		put(filepath.Base(f), string(b))
		if strings.HasSuffix(f, ".test.ts") {
			names = append(names, filepath.Base(f))
		}
	}

	cmd := exec.Command("node", append([]string{"--disable-warning=ExperimentalWarning", "--test"}, names...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SRC="+repo, "ITEMS="+t.TempDir(),
		"COMMIT_A="+a, "COMMIT_B="+b, "COMMIT_C="+c, "COMMIT_D="+d)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the gate tests failed: %v\n%s", err, out)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "✔") || strings.HasPrefix(l, "ℹ tests") || strings.HasPrefix(l, "ℹ pass") {
			t.Log(l)
		}
	}
}
