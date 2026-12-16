package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cue validate warns about a cwd and an exec command that do not exist on this machine. The
// job stays valid: the folder can appear later.
func TestValidateWarnsAboutStartProblems(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	lifecycleDir(t, map[string]string{
		"bad.yaml": "version: 1\nharness: exec\ncommand: [/nonexistent/bin]\ncwd: " + gone + "\ntrigger: {every: 3m}\n",
		"ok.yaml":  "version: 1\nharness: exec\ncommand: [/bin/sh, -c, \"true\"]\ncwd: " + t.TempDir() + "\ntrigger: {every: 3m}\n",
	})
	code, out := validateOut(t, "job:bad")
	if code != 0 || !strings.Contains(out, "✓ job:bad is valid") {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	for _, want := range []string{"warning   cwd " + gone + " does not exist", "warning   command /nonexistent/bin does not exist"} {
		if !strings.Contains(out, want) {
			t.Errorf("out lacks %q:\n%s", want, out)
		}
	}
	if _, out := validateOut(t, "job:ok"); strings.Contains(out, "warning") {
		t.Errorf("a good job has a warning:\n%s", out)
	}
}

// cue doctor fails its config check on a file that does not load, and warns, without a
// failure, on an unknown key.
func TestDoctorConfig(t *testing.T) {
	cases := []struct {
		body     string
		bad      int
		wantLine string
	}{
		{"max_runs: 3\n", 0, "✓ config"},
		{"max_runs: -1\n", 1, "✗ config       config.yaml: max_runs must be 0 or more, not -1"},
		{"max_runs: [3\n", 1, "✗ config       config.yaml:"},
		{"max_runs: 3\nmax_runz: 4\n", 0, "▲ config       unknown key max_runz"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		t.Setenv("CUE_CONFIG", dir)
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := 0
		out := captureStdout(t, func() {
			var b strings.Builder
			check := checkFunc(func(ok bool, what, detail string) {
				mark := "✓"
				if !ok {
					mark = "✗"
					bad++
				}
				b.WriteString(mark + " " + what + " " + detail + "\n")
			})
			doctorConfig(os.Stdout, check)
			os.Stdout.WriteString(b.String())
		})
		if bad != c.bad {
			t.Errorf("%q: %d failed checks, want %d:\n%s", c.body, bad, c.bad, out)
		}
		line := c.wantLine
		if strings.HasPrefix(line, "✓") || strings.HasPrefix(line, "✗") {
			// The fake check prints "<mark> config <detail>".
			line = strings.Replace(line, "config       ", "config ", 1)
		}
		if !strings.Contains(out, line) {
			t.Errorf("%q: out lacks %q:\n%s", c.body, line, out)
		}
	}
}
