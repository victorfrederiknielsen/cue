package lifecycleinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// otherSource writes a second source folder with the lifecycle "other" and the given files,
// with its cwd in the cwd of the fixture.
func otherSource(t *testing.T, f *fixture, files map[string]string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "other")
	for rel, body := range files {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

func otherLifecycle(f *fixture, job string) string {
	return "version: 1\nname: other\ncwd: " + f.cwd + "\nstages:\n  - {job: " + job + ", approve: merge}\n"
}

// checkRefused plans the install of "other" and checks that CheckInstalled refuses it.
func checkRefused(t *testing.T, f *fixture, src, want string) {
	t.Helper()
	p, err := PlanFor(src, "other", f.dest())
	if err != nil {
		t.Fatal(err)
	}
	err = p.CheckInstalled(f.dest())
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
}

// Finding J2: an install that lists a job of another lifecycle stops before it writes.
func TestCheckInstalledRefusesAJobOfAnotherLifecycle(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	before := snapshot(t, f.jobs, f.cwd)
	src := otherSource(t, f, map[string]string{
		"other.lifecycle.yaml": otherLifecycle(f, "j1"),
		"j1.yaml":              jobBody("g9.gate.ts", "s9"),
		"g9.gate.ts":           "export {};\n",
		"skills/s9/SKILL.md":   "skill\n",
	})
	checkRefused(t, f, src, "job:j1 is in lifecycle:flow")
	if after := snapshot(t, f.jobs, f.cwd); len(after) != len(before) {
		t.Error("files were written")
	}
}

// A gate file that another installed lifecycle wrote, and that the install would change, stops it.
func TestCheckInstalledRefusesAGateOfAnotherLifecycle(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	src := otherSource(t, f, map[string]string{
		"other.lifecycle.yaml": otherLifecycle(f, "j3"),
		"j3.yaml":              jobBody("g3.gate.ts", "s9"),
		"g3.gate.ts":           "import { x } from \"./lib.ts\";\n",
		"lib.ts":               "export const x = 2;\n",
		"skills/s9/SKILL.md":   "skill\n",
	})
	checkRefused(t, f, src, "gate:lib.ts: lifecycle:flow installed")
}

// A gate file that another lifecycle wrote with the same bytes does not stop the install.
func TestCheckInstalledAllowsASameGate(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	util, err := os.ReadFile(filepath.Join(f.src, "util.ts"))
	if err != nil {
		t.Fatal(err)
	}
	src := otherSource(t, f, map[string]string{
		"other.lifecycle.yaml": otherLifecycle(f, "j3"),
		"j3.yaml":              jobBody("g3.gate.ts", "s9"),
		"g3.gate.ts":           "import { u } from \"./util.ts\";\n",
		"util.ts":              string(util),
		"skills/s9/SKILL.md":   "skill\n",
	})
	p, err := PlanFor(src, "other", f.dest())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CheckInstalled(f.dest()); err != nil {
		t.Fatal(err)
	}
}

// A job file that a job source in the jobs folder renders stops the install.
func TestCheckInstalledRefusesARenderedJob(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(filepath.Join(f.jobs, "j2.job.ts"), []byte("export default {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := f.mustPlan()
	err := p.CheckInstalled(f.dest())
	if err == nil || !strings.Contains(err.Error(), "job:j2 has a job source, j2.job.ts") {
		t.Fatalf("err = %v", err)
	}
}

// A reinstall of the same lifecycle passes.
func TestCheckInstalledAllowsAReinstall(t *testing.T) {
	f := newFixture(t)
	f.installWithSource()
	f.write("lib.ts", "import { u } from \"./util.ts\";\nexport const v = 2;\n")
	p, err := PlanFor(f.src, "flow", f.dest())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CheckInstalled(f.dest()); err != nil {
		t.Fatal(err)
	}
}
