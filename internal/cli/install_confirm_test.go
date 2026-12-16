package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

func flowDaemon() *fakeDaemon {
	return &fakeDaemon{
		lcs:  []daemon.LifecycleView{{Name: "flow", Jobs: []string{"a"}}},
		jobs: map[string]daemon.JobView{"a": {Name: "a", Loaded: true}},
	}
}

// Finding J1: cue install shows the plan and asks. Without a terminal and without --yes it
// refuses; an answer other than y writes nothing; y installs.
func TestInstallAsksFirst(t *testing.T) {
	c, jobsDir := startFakeDaemon(t, flowDaemon())
	src, cwd := installSource(t, t.TempDir())
	job := filepath.Join(jobsDir, "a.yaml")

	answerOnStdin(t, "", false)
	var err error
	got := captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err == nil || !strings.Contains(err.Error(), "run it in a terminal to confirm, or pass --yes") {
		t.Fatalf("no terminal: err = %v", err)
	}
	if !strings.Contains(got, "job:a") || !strings.Contains(got, job) || !strings.Contains(got, filepath.Join(cwd, ".claude", "skills", "s1")) {
		t.Errorf("the plan does not name what it writes:\n%s", got)
	}
	if _, err := os.Stat(job); err == nil {
		t.Fatal("the install wrote the job without a confirm")
	}

	answerOnStdin(t, "n\n", true)
	got = captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err == nil || err.Error() != "not installed" || !strings.Contains(got, "Install? [y/N] ") {
		t.Fatalf("answer n: err = %v\n%s", err, got)
	}
	if _, err := os.Stat(job); err == nil {
		t.Fatal("the install wrote the job after the answer n")
	}

	answerOnStdin(t, "y\n", true)
	got = captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err != nil || !strings.Contains(got, "reloaded: 1 jobs, 1 lifecycle") {
		t.Fatalf("answer y: err = %v\n%s", err, got)
	}
	if _, err := os.Stat(job); err != nil {
		t.Fatal(err)
	}

	// An install that changes nothing does not ask.
	answerOnStdin(t, "", false)
	got = captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err != nil || strings.Contains(got, "Install?") {
		t.Fatalf("no change: err = %v\n%s", err, got)
	}
}

// --json needs --yes, because the prompt would break the JSON.
func TestInstallJSONNeedsYes(t *testing.T) {
	c, jobsDir := startFakeDaemon(t, flowDaemon())
	src, _ := installSource(t, t.TempDir())
	answerOnStdin(t, "y\n", true)
	var err error
	captureStdout(t, func() { err = cmdInstall(c, &out{json: true}, []string{"lifecycle:flow", "--from", src}) })
	if err == nil || !strings.Contains(err.Error(), "--json needs --yes") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(jobsDir, "a.yaml")); err == nil {
		t.Fatal("the install wrote the job")
	}
	got := captureStdout(t, func() { err = cmdInstall(c, &out{json: true}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err != nil || !strings.HasPrefix(got, "{") {
		t.Fatalf("err = %v\n%s", err, got)
	}
}

// Finding J3: an install that widens a run lists what it adds, and needs the lifecycle name.
func TestInstallShowsWhatWidens(t *testing.T) {
	c, jobsDir := startFakeDaemon(t, flowDaemon())
	src, _ := installSource(t, t.TempDir())
	var err error
	captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.yaml"), []byte("version: 1\nskill: s1\ntrigger: {every: 5m}\npolicy: {commands: [ls, rm]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	answerOnStdin(t, "y\n", true)
	got := captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err == nil || err.Error() != "not installed" {
		t.Fatalf("y for a widening install: err = %v\n%s", err, got)
	}
	if !strings.Contains(got, "widens a run:\n  job:a + policy.commands: rm\n") || !strings.Contains(got, "Type flow to confirm: ") {
		t.Errorf("output:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(jobsDir, "a.yaml")); strings.Contains(string(b), "rm") {
		t.Fatal("the install wrote the job")
	}
	answerOnStdin(t, "flow\n", true)
	got = captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src}) })
	if err != nil {
		t.Fatalf("the name: err = %v\n%s", err, got)
	}
	if b, _ := os.ReadFile(filepath.Join(jobsDir, "a.yaml")); !strings.Contains(string(b), "rm") {
		t.Fatal("the install did not write the job")
	}
}

// Finding J2: an install that lists a job of another lifecycle writes nothing, also no kit.
func TestInstallRefusesAJobOfAnotherLifecycle(t *testing.T) {
	c, jobsDir := startFakeDaemon(t, flowDaemon())
	if err := os.WriteFile(filepath.Join(jobsDir, "other.lifecycle.yaml"), []byte("version: 1\nname: other\nstages:\n  - {job: a, approve: none}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobsDir, "a.yaml"), []byte("version: 1\nskill: s1\ntrigger: {every: 5m}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, cwd := installSource(t, t.TempDir())
	var err error
	captureStdout(t, func() { err = cmdInstall(c, &out{}, []string{"lifecycle:flow", "--from", src, "--yes"}) })
	if err == nil || !strings.Contains(err.Error(), "job:a is in lifecycle:other") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(jobsDir, "flow.lifecycle.yaml")); err == nil {
		t.Error("the install wrote the lifecycle file")
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Errorf("the install wrote %d entries to the cwd", len(entries))
	}
}
