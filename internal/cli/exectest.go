package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// testCacheMax is the most bytes that the Go cache of an item may hold during a test call.
// Tests lower it.
var testCacheMax int64 = 1 << 30

// goModCache returns the module cache of the run: go env GOMODCACHE, run in the run's own
// environment. The child gets this value, because its HOME is not the run's. Tests replace it.
var goModCache = func(goBin string) (string, error) {
	out, err := exec.Command(goBin, "env", "GOMODCACHE").Output()
	return strings.TrimSpace(string(out)), err
}

// execTest runs one go test call for cue exec --test. The guard approved the call and wrote
// the time limit, but the wrapper checks the words again with the same rules, and it does
// not read the job file. It runs go in the working folder, in a new out/tests/<n> folder of
// the item that holds that folder, with a fixed environment and the limits of runLimited.
func execTest(timeout string, argv []string) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "cue exec --test: "+format+"\n", a...)
		return 1
	}
	limit, err := job.ParseDuration(timeout)
	if err != nil || limit <= 0 || limit > job.MaxSpikeTimeout {
		return fail("the time limit must be above 0 and at most %s", job.MaxSpikeTimeout)
	}
	if r := job.CheckTestArgv(argv); r != "" {
		return fail("%s", r)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail("%v", err)
	}
	if real, err := filepath.EvalSymlinks(cwd); err != nil || real != cwd {
		return fail("the working folder %s is not a canonical path; a link is refused", cwd)
	}
	item := guard.TestItem(cwd)
	if item == "" || (cwd != filepath.Join(item, "out") && !strings.HasPrefix(cwd, filepath.Join(item, "out")+string(filepath.Separator))) {
		return fail("the working folder %s is not inside the out folder of an item", cwd)
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fail("%v", err)
	}
	mod, err := goModCache(goBin)
	if err != nil || !filepath.IsAbs(mod) {
		return fail("go env GOMODCACHE gave no folder (%q): %v", mod, err)
	}

	tests := filepath.Join(item, "out", "tests")
	if fi, err := os.Lstat(tests); err == nil && !fi.IsDir() {
		return fail("%s is not a folder", tests)
	}
	if err := os.MkdirAll(tests, 0o700); err != nil {
		return fail("%v", err)
	}
	var dir string
	for n := 1; n < 10000; n++ {
		d := filepath.Join(tests, fmt.Sprint(n))
		err := os.Mkdir(d, 0o700)
		if err == nil {
			dir = d
			break
		}
		if !os.IsExist(err) {
			return fail("%v", err)
		}
	}
	if dir == "" {
		return fail("%s has no free folder", tests)
	}
	cache := filepath.Join(item, "out", "gocache")
	for _, d := range []string{cache, filepath.Join(cache, "tmp")} {
		if fi, err := os.Lstat(d); err == nil && !fi.IsDir() {
			return fail("%s is not a folder", d)
		}
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fail("%v", err)
		}
	}

	return runLimited(limitedRun{
		label:   "test",
		dir:     dir,
		workDir: cwd,
		argv:    append([]string{goBin}, argv[1:]...),
		env:     testEnv(dir, cache, mod),
		comms:   []string{"go"},
		limit:   limit,
		tail:    true,
		over: func() string {
			if dirSize(dir) > spikeMaxSize {
				return fmt.Sprintf("the size limit of %d bytes in the test folder", spikeMaxSize)
			}
			if dirSize(cache) > testCacheMax {
				return fmt.Sprintf("the size limit of %d bytes in the Go cache", testCacheMax)
			}
			return ""
		},
	})
}

// testEnv is the whole environment of a test call. It is not the run's environment: the
// run's HOME, credentials, and Go settings stay out, and so does the report socket.
func testEnv(dir, cache, modCache string) []string {
	return []string{
		"HOME=" + filepath.Join(dir, "home"),
		"TMPDIR=" + filepath.Join(dir, "tmp"),
		"PATH=" + os.Getenv("PATH"),
		"GOCACHE=" + cache,
		"GOTMPDIR=" + filepath.Join(cache, "tmp"),
		"GOMODCACHE=" + modCache,
		"CGO_ENABLED=0",
		"GOFLAGS=-mod=readonly",
		"GOPROXY=off",
		// auto lets go use the toolchain that go.mod names when the module cache has it.
		"GOTOOLCHAIN=auto",
		// A go.env file or a go.work file in the checkout cannot add a flag.
		"GOENV=off",
		"GOWORK=off",
		"CUE_TEST_SANDBOX=1",
	}
}
