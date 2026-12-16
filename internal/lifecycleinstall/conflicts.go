package lifecycleinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// CheckInstalled checks the plan against what the jobs folder already holds, and writes
// nothing. It refuses a job that another lifecycle lists, a job file that a job source
// (<job>.job.ts) renders, and a gate or a skill folder that another installed lifecycle wrote
// and that the install would change. It returns every problem in one error.
func (p *Plan) CheckInstalled(dest Dest) error {
	var probs []string
	lcs := job.LoadLifecycles(dest.JobsDir)
	for _, n := range p.Jobs {
		for _, other := range KnownIn(dest.JobsDir) {
			if other != p.Name && slices.Contains(lcs.Listed[other], n) {
				probs = append(probs, fmt.Sprintf("job:%s is in lifecycle:%s; a job is in one lifecycle, so remove it from lifecycle:%s first", n, other, other))
			}
		}
		if _, err := os.Lstat(filepath.Join(dest.JobsDir, n+".job.ts")); err == nil {
			probs = append(probs, fmt.Sprintf("job:%s has a job source, %s.job.ts, in the jobs folder; the install would replace the job file that it renders", n, n))
		}
	}
	if dest.InstallsDir != "" {
		owner := map[string]string{} // a destination -> the lifecycle that wrote it
		for _, other := range KnownIn(dest.JobsDir) {
			if other == p.Name {
				continue
			}
			src, err := ReadSource(dest.InstallsDir, other)
			if err != nil {
				continue
			}
			for _, f := range src.Files {
				owner[f.Dst] = other
			}
		}
		for _, e := range p.Entries {
			if e.Kind != KindGate && e.Kind != KindSkill || e.Status != StatusChanged {
				continue
			}
			if other, ok := owner[e.Dst]; ok {
				probs = append(probs, fmt.Sprintf("%s:%s: lifecycle:%s installed %s, and this install would change it", e.Kind, e.Label, other, e.Dst))
			}
		}
	}
	if len(probs) > 0 {
		return fmt.Errorf("not installed: %s", strings.Join(probs, "; "))
	}
	return nil
}
