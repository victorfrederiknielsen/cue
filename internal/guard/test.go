package guard

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// decideTest decides a call whose first two words are go test. It allows only one command
// that is a prefix of policy.test.commands and package patterns, in the out folder of an
// item of the run, while the run has not used its test calls. The decision rewrites the call
// to cue exec --test, which runs go with limits. cmd is the whole call, as the model typed it.
func decideTest(cmd string, segs []Segment, ctx *Context) Decision {
	rule := ctx.Policy.Test
	if rule == nil {
		return deny("test", "this job has no policy.test")
	}
	if len(segs) != 1 {
		return deny("test", "a test call is one command and nothing else")
	}
	s := segs[0]
	// A trailing & ends no segment, but it is more than the command.
	if len(s.Redirects) != 0 || strings.TrimSpace(cmd) != s.Raw {
		return deny("test", "a test call is the prefix and package patterns, with no redirect, no &, and nothing else")
	}
	if r := job.CheckTestCall(s.Words, rule.Commands); r != "" {
		return deny("test", "%s", r)
	}
	item := testItem(ctx)
	if item == "" {
		return deny("test", "the working folder %s is not in the out folder of an item of this run", ctx.Cwd)
	}
	// The wrapper finds the item from the working folder alone. Both must name the same one.
	if TestItem(canon(ctx.Cwd)) != item {
		return deny("test", "the working folder %s does not show which item it belongs to", ctx.Cwd)
	}
	if n := countTests(ctx); n >= rule.Max {
		return deny("test", "the run used its %d test calls", rule.Max)
	}
	d := allow("test")
	bin := ctx.CueBin
	if bin == "" {
		bin = "cue"
	}
	timeout := rule.Timeout.D()
	// The call limit of the Bash tool is the time limit plus the time to stop the tree.
	ms := int(timeout.Milliseconds()) + 15000
	if ms > spikeBashTimeoutMS {
		ms = spikeBashTimeoutMS
	}
	quoted := make([]string, len(s.Words))
	for i, w := range s.Words {
		quoted[i] = shellQuote(w)
	}
	d.Rewrite = map[string]any{
		"command": shellQuote(bin) + " exec --test " + timeout.String() + " -- " + strings.Join(quoted, " "),
		"timeout": ms,
	}
	return d
}

// testItem returns the item folder of the run that holds the working folder, as a canonical
// path, or "". The working folder must be inside <item>/out and not a link out of it.
func testItem(ctx *Context) string {
	cwd := canon(ctx.Cwd)
	for _, d := range ctx.ItemDirs {
		out := filepath.Join(canon(d), "out")
		if cwd == out || strings.HasPrefix(cwd, out+string(filepath.Separator)) {
			return canon(d)
		}
	}
	return ""
}

// countTests counts the test calls that have started in the items of the run: a call has
// started when its folder out/tests/<n> holds a pid file. The count reads the files, so a
// restart of the run does not reset it.
func countTests(ctx *Context) int {
	n := 0
	for _, d := range ctx.ItemDirs {
		dirs, err := os.ReadDir(filepath.Join(canon(d), "out", "tests"))
		if err != nil {
			continue
		}
		for _, e := range dirs {
			if !spikeNumber.MatchString(e.Name()) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(canon(d), "out", "tests", e.Name(), "pid")); err == nil {
				n++
			}
		}
	}
	return n
}

// TestItem returns the item folder of a working folder: the folder above the first
// out component of the path. The wrapper (cue exec --test) uses it, and it has no job file.
// It returns "" when the path has no out folder. The first component counts, so an out
// folder that the run makes below its checkout does not move the item.
func TestItem(cwd string) string {
	parts := strings.Split(cwd, string(filepath.Separator))
	for i := 1; i < len(parts); i++ {
		if parts[i] == "out" {
			return strings.Join(parts[:i], string(filepath.Separator))
		}
	}
	return ""
}
