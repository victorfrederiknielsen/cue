package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestItemFoldersInTheSettings(t *testing.T) {
	j := &job.Job{Name: "j", Policy: job.Policy{Commands: []string{"ls"}}}
	s := ClaudeCode{}.Settings(j, "/tmp/cue-run", "cue", "/tmp/cue-cwd", "/s/items/j/i_a-1")
	allow := s["permissions"].(map[string]any)["allow"].([]string)
	for _, want := range []string{"Read(//s/items/j/i_a-1/**)", "Glob(//s/items/j/i_a-1/**)", "Edit(//s/items/j/i_a-1/out/**)", "Write(//s/items/j/i_a-1/out/**)"} {
		if !slices.Contains(allow, want) {
			t.Errorf("allow lacks %s: %v", want, allow)
		}
	}
	if slices.Contains(allow, "Edit(//s/items/j/i_a-1/**)") {
		t.Error("the whole item folder is writable")
	}
	// The out folder is an additional directory, so a cd into it lasts to the next Bash call.
	if dirs, _ := s["permissions"].(map[string]any)["additionalDirectories"].([]string); !slices.Equal(dirs, []string{"/s/items/j/i_a-1/out"}) {
		t.Errorf("additionalDirectories = %v", dirs)
	}
	writes := s["sandbox"].(map[string]any)["filesystem"].(map[string]any)["allowWrite"].([]string)
	// On Linux every run also writes its private temp folder (RunTemp); macOS has none.
	var tmp []string
	if rt := RunTemp("/tmp/cue-run"); rt != "" {
		tmp = []string{rt}
	}
	if !slices.Equal(writes, append([]string{"/s/items/j/i_a-1/out"}, tmp...)) {
		t.Errorf("allowWrite = %v", writes)
	}
	// A protocol 1 job gets no item rules.
	s = ClaudeCode{}.Settings(j, "/tmp/cue-run", "cue", "/tmp/cue-cwd")
	if w := s["sandbox"].(map[string]any)["filesystem"].(map[string]any)["allowWrite"].([]string); !slices.Equal(w, tmp) {
		t.Errorf("allowWrite = %v", w)
	}
	if _, ok := s["permissions"].(map[string]any)["additionalDirectories"]; ok {
		t.Error("a protocol 1 job got additionalDirectories")
	}
}

// A run that may run go build or go vet gets its own build cache and a fixed Go
// environment. Other runs get neither.
func TestGoRunsGetTheirOwnCache(t *testing.T) {
	dir := t.TempDir()
	runDir := filepath.Join(dir, "state", "runs", "r1")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(cmds ...string) ([]string, []string) {
		j := &job.Job{Name: "build", Cwd: dir, Policy: job.Policy{Commands: cmds}}
		s := ClaudeCode{}.Settings(j, runDir, "cue", dir)
		writes := s["sandbox"].(map[string]any)["filesystem"].(map[string]any)["allowWrite"].([]string)
		l, err := ClaudeCode{}.Build(Request{Job: j, RunDir: runDir, Binary: "claude", BaseEnv: []string{"PATH=/bin", "GOFLAGS=-toolexec=sh", "GOCACHE=/shared"}})
		if err != nil {
			t.Fatal(err)
		}
		return writes, l.Env
	}
	cache := filepath.Join(dir, "state", "gocache", "build")
	writes, env := run("ls", "go build", "go vet")
	if !slices.Contains(writes, cache) {
		t.Errorf("allowWrite = %v", writes)
	}
	if st, err := os.Stat(cache); err != nil || !st.IsDir() {
		t.Errorf("the cache folder was not made: %v", err)
	}
	for _, want := range []string{"GOCACHE=" + cache, "GOTMPDIR=" + cache + "/tmp", "CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOPROXY=off", "GOTOOLCHAIN=auto"} {
		if !slices.Contains(env, want) {
			t.Errorf("env lacks %s: %v", want, env)
		}
	}
	// The daemon's own GOFLAGS and GOCACHE never reach the run.
	for _, bad := range []string{"GOFLAGS=-toolexec=sh", "GOCACHE=/shared"} {
		if slices.Contains(env, bad) {
			t.Errorf("env has %s", bad)
		}
	}
	writes, env = run("ls", "go version")
	// Only the run's private temp folder, on a platform that has one (Linux).
	writes = slices.DeleteFunc(writes, func(w string) bool { return w == RunTemp(runDir) })
	if len(writes) != 0 || slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "GO") }) {
		t.Errorf("a run without go build got %v and %v", writes, env)
	}
}
