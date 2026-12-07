package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/initaudit"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// cmdInitReset removes what cue init wrote for a repository: its jobs (through the daemon,
// as cue rm does), the files that nobody changed, and cue's folders for the repository.
// A file that you changed stays unless force is set. The shared cue-init job stays.
func cmdInitReset(repo string, yes, force bool) int {
	p, err := initaudit.PlanReset(repo, paths.ShareDir(), paths.InitDir(), paths.JobsDir())
	if err != nil {
		return fail(err)
	}
	if p.Empty() {
		fmt.Printf("cue init wrote nothing for %s.\n", p.Repo)
		return 0
	}
	// A kept file would lose the gate, skill, or mirror it needs, so a reset is all or nothing.
	if len(p.Edited) > 0 && !force {
		fmt.Printf("You changed files that cue init wrote for %s:\n", p.Repo)
		for _, f := range p.Edited {
			fmt.Printf("  %s\n", f)
		}
		fmt.Println("Nothing changed. Add --force to delete them too, or remove those jobs first with cue rm.")
		return 1
	}
	files := append(p.Files, p.Edited...)
	jobFile := func(name string) string { return filepath.Join(paths.JobsDir(), name+".yaml") }
	var jobs []string
	for _, j := range p.Jobs {
		if slices.Contains(files, jobFile(j)) {
			jobs = append(jobs, j)
		}
	}

	fmt.Printf("Reset cue init for %s:\n", p.Repo)
	for _, j := range jobs {
		fmt.Printf("  remove job:%s (cancel its runs, dismiss its items)\n", j)
	}
	for _, f := range files {
		if !strings.HasSuffix(f, ".yaml") || filepath.Dir(f) != paths.JobsDir() {
			fmt.Printf("  delete %s\n", f)
		}
	}
	for _, d := range p.Dirs {
		what := "the mirror, deploy marks, decisions, and the jobs' folder"
		if strings.HasPrefix(d, paths.InitDir()) {
			what = "the audits' snapshots"
		}
		fmt.Printf("  delete %s/ (%s)\n", d, what)
	}
	for _, f := range p.Edited {
		fmt.Printf("  delete %s (you changed it; --force)\n", f)
	}
	if !yes {
		fmt.Print("Reset? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Nothing changed.")
			return 1
		}
	}

	bad := 0
	if len(jobs) > 0 {
		c, cerr := client.New()
		for _, j := range jobs {
			var res map[string]any
			if cerr == nil {
				cerr = c.Post("/jobs/"+j+"/remove", nil, &res)
			}
			if cerr != nil {
				// No daemon: delete the file. The daemon drops the job when it next reads the folder.
				fmt.Printf("  the daemon did not remove job:%s (%v); deleting its file\n", j, cerr)
				cerr = nil
			}
			if err := os.Remove(jobFile(j)); err != nil && !os.IsNotExist(err) {
				fmt.Printf("✗ %s: %v\n", jobFile(j), err)
				bad++
			}
		}
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			fmt.Printf("✗ %s: %v\n", f, err)
			bad++
		}
	}
	for _, d := range p.Dirs {
		if err := os.RemoveAll(d); err != nil {
			fmt.Printf("✗ %s: %v\n", d, err)
			bad++
		}
	}
	if bad == 0 {
		fmt.Println("Done. cue init starts from scratch for this repository.")
	}
	return boolExit(bad == 0)
}
