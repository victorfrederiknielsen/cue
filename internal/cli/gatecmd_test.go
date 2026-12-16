package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestGateInit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pr.gate.ts")
	wrote, err := gateInit(file, false)
	if err != nil || len(wrote) != 5 {
		t.Fatalf("init: %v %v", wrote, err)
	}
	// The kit has github.ts and output.ts, and kit.sum records their sums.
	sums := map[string]string{}
	b, _ := os.ReadFile(filepath.Join(dir, ".cue", "kit.sum"))
	if err := json.Unmarshal(b, &sums); err != nil {
		t.Fatalf("kit.sum = %s, %v", b, err)
	}
	for _, n := range []string{"github.ts", "output.ts"} {
		if got, _ := os.ReadFile(filepath.Join(dir, ".cue", n)); string(got) != string(kit.Files()[n]) {
			t.Fatalf("init did not write .cue/%s", n)
		}
		if sums[n] != kit.Sum(kit.Files()[n]) {
			t.Fatalf("kit.sum = %s, want the sum of %s", b, n)
		}
	}
	if b, _ := os.ReadFile(file); string(b) != string(kit.Template()) {
		t.Fatal("no template")
	}
	// A second init replaces the kit and keeps the gate.
	os.WriteFile(file, []byte("// mine"), 0o644)
	if _, err := gateInit(file, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "// mine" {
		t.Fatal("init replaced the gate")
	}
	// A hand edit to the kit stops init, unless --force.
	os.WriteFile(filepath.Join(dir, ".cue", "gate.ts"), []byte("// edited"), 0o644)
	if _, err := gateInit(file, false); err == nil || !strings.Contains(err.Error(), "changed by hand") {
		t.Fatalf("edited kit: %v", err)
	}
	if _, err := gateInit(file, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".cue", "gate.ts")); string(b) != string(kit.Files()["gate.ts"]) {
		t.Fatal("--force did not write the kit")
	}
}

// A gate path that is a folder is an error, and init writes nothing.
func TestGateInitRefusesAFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.ts")
	os.Mkdir(file, 0o755)
	wrote, err := gateInit(file, false)
	if err == nil || !strings.Contains(err.Error(), "is not a regular file") || len(wrote) != 0 {
		t.Fatalf("wrote %v, err %v", wrote, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".cue")); !os.IsNotExist(err) {
		t.Fatal("init wrote the kit")
	}
}

// A .cue/ folder of kit 8 has no github.ts and no entry for it in kit.sum. cue gate init writes
// the file and reports no hand edit.
func TestGateInitOnAnOldKitFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pr.gate.ts")
	cue := filepath.Join(dir, ".cue")
	if err := os.MkdirAll(cue, 0o755); err != nil {
		t.Fatal(err)
	}
	sums := map[string]string{}
	for _, n := range []string{"gate.ts", "run.ts"} {
		b := []byte("// kit 8 " + n)
		os.WriteFile(filepath.Join(cue, n), b, 0o644)
		sums[n] = kit.Sum(b)
	}
	b, _ := json.Marshal(sums)
	os.WriteFile(filepath.Join(cue, "kit.sum"), b, 0o644)
	if _, err := gateInit(file, false); err != nil {
		t.Fatalf("init on an old kit folder: %v", err)
	}
	for _, n := range []string{"github.ts", "output.ts"} {
		if got, _ := os.ReadFile(filepath.Join(cue, n)); string(got) != string(kit.Files()[n]) {
			t.Fatalf("init did not write %s", n)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(cue, "gate.ts")); string(got) != string(kit.Files()["gate.ts"]) {
		t.Fatal("init did not update gate.ts")
	}
}

func TestDoctorGateNamesTheProblem(t *testing.T) {
	dir := t.TempDir()
	j := &job.Job{Name: "dg", Cwd: dir, Gate: &job.Gate{File: "missing.gate.ts", Runtime: "node"}}
	ok, what, detail := doctorGate(j)
	if ok || what != "gate:dg" || !strings.Contains(detail, "run cue gate init") && !strings.Contains(detail, "node") {
		t.Fatalf("doctor = %v %s %s", ok, what, detail)
	}
}
