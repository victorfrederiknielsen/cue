package guard

import (
	"os"
	"path/filepath"
	"regexp"
)

// spikeNumber matches the folder name of a spike: a number from 1 up.
var spikeNumber = regexp.MustCompile(`^[1-9][0-9]*$`)

// SpikeScript reports whether p ends in spikes/<n>/run.sh, with n a number from 1 up. The
// guard and the wrapper (cue exec --spike) both use it.
func SpikeScript(p string) bool {
	return filepath.Base(p) == "run.sh" &&
		spikeNumber.MatchString(filepath.Base(filepath.Dir(p))) &&
		filepath.Base(filepath.Dir(filepath.Dir(p))) == "spikes" &&
		filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(p)))) == "out"
}

// SpikeItem returns the item folder of a spike script: the folder above out/spikes/<n>/run.sh.
func SpikeItem(p string) string {
	return filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(p))))
}

// spikeBashTimeoutMS is the longest call limit that the Bash tool takes, in milliseconds.
const spikeBashTimeoutMS = 600000

// decideSpike decides a call whose first word is a run.sh. It allows only one command with
// one word: the path of out/spikes/<n>/run.sh in the out folder of one item of the run, as a
// regular file with one link, while the run has not used its spikes. The decision rewrites
// the call to cue exec --spike, which runs the script with limits.
func decideSpike(segs []Segment, ctx *Context) Decision {
	rule := ctx.Policy.Spike
	if rule == nil {
		return deny("spike", "this job has no policy.spike")
	}
	if len(segs) != 1 {
		return deny("spike", "a spike call is one command and nothing else")
	}
	s := segs[0]
	if len(s.Words) != 1 || len(s.Redirects) != 0 {
		return deny("spike", "a spike call is the path of run.sh, with no argument and no redirect")
	}
	word := s.Words[0]
	abs := canon(resolve(word, ctx.Cwd, ctx.Home))
	if !SpikeScript(abs) {
		return deny("spike", "%s is not out/spikes/<n>/run.sh", word)
	}
	inItem := false
	for _, d := range ctx.ItemDirs {
		// canon(item folder)+"/out" is the rule that decideCueHome uses: a symlink is judged
		// by its target, so an out or spikes folder that is a link does not match. The item
		// folder must be the one right above out/spikes/<n>: a nested
		// out/spikes/1/out/spikes/2/run.sh is in no spike count.
		if SpikeItem(abs) == canon(d) {
			inItem = true
			break
		}
	}
	if !inItem {
		return deny("spike", "%s is not in the out/spikes folder of an item of this run", word)
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return deny("spike", "%s is not a regular file", word)
	}
	if linkCount(st) > 1 {
		return deny("spike", "%s has more than one link", word)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(abs), "pid")); err == nil {
		return deny("spike", "spike %s has run; write the next one in a new folder", filepath.Base(filepath.Dir(abs)))
	}
	if n := countSpikes(ctx); n >= rule.Max {
		return deny("spike", "the run used its %d spikes", rule.Max)
	}
	d := allow("spike")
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
	d.Rewrite = map[string]any{
		"command": shellQuote(bin) + " exec --spike " + timeout.String() + " -- " + shellQuote(abs),
		"timeout": ms,
	}
	return d
}

// countSpikes counts the spikes that have started in the items of the run: a spike has
// started when its folder holds a pid file. The count reads the files, so a restart of the
// run does not reset it.
func countSpikes(ctx *Context) int {
	n := 0
	for _, d := range ctx.ItemDirs {
		dirs, err := os.ReadDir(filepath.Join(canon(d), "out", "spikes"))
		if err != nil {
			continue
		}
		for _, e := range dirs {
			if !spikeNumber.MatchString(e.Name()) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(canon(d), "out", "spikes", e.Name(), "pid")); err == nil {
				n++
			}
		}
	}
	return n
}
