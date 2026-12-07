package initaudit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPlanResetKeepsEditedFiles(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "my-app")
	share, jobs := t.TempDir(), t.TempDir()
	initDir := filepath.Join(share, "init")
	repoDir := RepoDir(share, "my-app")
	os.MkdirAll(filepath.Join(initDir, "my-app", "abc"), 0o700)

	job := filepath.Join(jobs, "my-app-api-migration-pending.yaml")
	gate := filepath.Join(repoDir, "jobs", "migration-pending.gate.ts")
	hook := filepath.Join(repo, ".git", "hooks", "post-commit")
	for _, f := range []string{job, gate, hook} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("cue wrote "+f), 0o644)
	}
	gone := filepath.Join(repoDir, "jobs", "gone.ts")
	c := Choices{"migration-pending:api": {Key: "migration-pending:api", Decision: "written", At: time.Now(),
		Files: map[string]string{job: FileSum(job), gate: FileSum(gate), hook: FileSum(hook), gone: "x"}}}
	if err := c.Save(repoDir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(hook, []byte("#!/bin/sh\n# my own hook now\n"), 0o755)

	p, err := PlanReset(repo, share, initDir, jobs)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Jobs, []string{"my-app-api-migration-pending"}) {
		t.Errorf("jobs %v", p.Jobs)
	}
	if !slices.Contains(p.Files, job) || !slices.Contains(p.Files, gate) || slices.Contains(p.Files, hook) {
		t.Errorf("files %v", p.Files)
	}
	if !slices.Equal(p.Edited, []string{hook}) {
		t.Errorf("edited %v, want the changed hook", p.Edited)
	}
	if !slices.Contains(p.Dirs, repoDir) || !slices.Contains(p.Dirs, filepath.Join(initDir, "my-app")) {
		t.Errorf("dirs %v", p.Dirs)
	}
	if slices.Contains(p.Files, gone) {
		t.Error("a file that is gone is not to remove")
	}
}

func TestPlanResetOfAnUnknownRepoIsEmpty(t *testing.T) {
	p, err := PlanReset(filepath.Join(t.TempDir(), "x"), t.TempDir(), t.TempDir(), t.TempDir())
	if err != nil || !p.Empty() {
		t.Fatalf("want an empty plan, got %+v, %v", p, err)
	}
}
