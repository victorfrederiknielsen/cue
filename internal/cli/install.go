package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// InstallResult is the JSON output of `cue install lifecycle:<name>`.
type InstallResult struct {
	Lifecycle string                   `json:"lifecycle"`
	Entries   []lifecycleinstall.Entry `json:"entries"`
	Jobs      int                      `json:"jobs"`
	Loaded    bool                     `json:"loaded"`
	Problem   string                   `json:"problem,omitempty"`
}

// writeInstallPlan writes the header and one line for each entry of an install.
func writeInstallPlan(dst io.Writer, p *lifecycleinstall.Plan) {
	fmt.Fprintf(dst, "install lifecycle:%s · %d lifecycle, %d jobs, %d gates, %d skills\n", p.Name,
		p.Count(lifecycleinstall.KindLifecycle), p.Count(lifecycleinstall.KindJob),
		p.Count(lifecycleinstall.KindGate), p.Count(lifecycleinstall.KindSkill))
	nameW := 0
	for _, e := range p.Entries {
		nameW = max(nameW, utf8.RuneCountInString(e.Kind+":"+e.Label))
	}
	// The record has a line, and the summary line does not count it.
	for _, e := range p.Entries {
		fmt.Fprintf(dst, "  %s  %s\n", padRight(e.Kind+":"+e.Label, nameW), e.Status)
	}
}

// cmdInstall runs `cue install lifecycle:<name> [--from <dir>]`. It writes the lifecycle file,
// its jobs, their gates, and their skills, all or none, and asks the daemon to reload.
func cmdInstall(c *client.Client, o *out, args []string) error {
	from, target, recordFrom := ".", "", ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--from":
			if i+1 >= len(args) {
				return errors.New("--from needs a folder")
			}
			from = args[i+1]
			i++
		case strings.HasPrefix(a, "--from="):
			from = strings.TrimPrefix(a, "--from=")
		// --record-from is hidden: only cue update uses it (see update.go).
		case a == "--record-from":
			if i+1 >= len(args) {
				return errors.New("--record-from needs a folder")
			}
			recordFrom = args[i+1]
			i++
		case strings.HasPrefix(a, "--record-from="):
			recordFrom = strings.TrimPrefix(a, "--record-from=")
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s", a)
		case target == "":
			target = a
		default:
			return errors.New("usage: cue install lifecycle:<name> [--from <dir>]")
		}
	}
	if target == "" {
		return errors.New("give lifecycle:<name>")
	}
	kind, name := ref(target, "")
	if kind != "lifecycle" {
		return errors.New("give lifecycle:<name>")
	}
	if err := plainLifecycleName(name); err != nil {
		return err
	}
	// The daemon check comes first: with the daemon down, or for a caller inside a run, the
	// install stops before it reads a file.
	var lcs []daemon.LifecycleView
	if err := c.Get("/lifecycles", &lcs); err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	commit, modified := sourceCommit(from)
	plan, err := lifecycleinstall.PlanFor(from, name, lifecycleinstall.Dest{JobsDir: paths.JobsDir(), Home: home,
		InstallsDir: paths.InstallsDir(), Commit: commit, Modified: modified, RecordFrom: recordFrom})
	if err != nil {
		return err
	}
	// The kit comes before any write: a kit that was changed by hand stops the install.
	if err := installKits(plan); err != nil {
		return err
	}
	if err := lifecycleinstall.Apply(plan); err != nil {
		return fmt.Errorf("not installed: %w", err)
	}
	var mark []string
	for _, e := range plan.Entries {
		if e.Kind == lifecycleinstall.KindJob && e.Status == lifecycleinstall.StatusNew {
			mark = append(mark, e.Label)
		}
	}
	firstInstall := plan.Entries[0].Status == lifecycleinstall.StatusNew
	res := InstallResult{Lifecycle: name, Entries: plan.Entries, Jobs: len(plan.Jobs)}
	if err := c.Post("/reload", map[string]any{"lifecycle": name, "mark": mark}, nil); err != nil {
		return err
	}
	res.Problem = loadProblem(c, name)
	res.Loaded = res.Problem == ""
	o.print(res, func() {
		writeInstallPlan(os.Stdout, plan)
		if res.Loaded {
			fmt.Printf("reloaded: %d jobs, 1 lifecycle\n", len(plan.Jobs))
			if firstInstall {
				fmt.Println("Next: cue validate")
			}
		} else {
			fmt.Printf("▲ lifecycle:%s does not load: %s\n", name, res.Problem)
		}
	})
	if !res.Loaded {
		return errReported
	}
	return nil
}

// sourceCommit returns the commit of the git checkout that holds the folder dir, and whether
// the folder has uncommitted changes. Without git, or outside a repository, the commit is
// empty: the install still works.
func sourceCommit(dir string) (commit string, modified bool) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", false
	}
	commit = strings.TrimSpace(string(out))
	if len(commit) < 40 {
		return "", false
	}
	st, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--", ".").Output()
	return commit, err == nil && len(strings.TrimSpace(string(st))) > 0
}

// installKits writes the gate kit to the folder of each gate of the plan, as cue gate init
// does. It stops at the first failure, such as a kit that was changed by hand. The kit files are
// cue's own, so a failed install does not undo them.
func installKits(plan *lifecycleinstall.Plan) error {
	done := map[string]bool{}
	for _, e := range plan.Entries {
		if e.Kind != lifecycleinstall.KindGate || !e.Gate || done[filepath.Dir(e.Dst)] {
			continue
		}
		done[filepath.Dir(e.Dst)] = true
		if _, err := gateKit(e.Dst, false); err != nil {
			return err
		}
	}
	return nil
}

// loadProblem returns why a lifecycle or one of its jobs does not load, or "".
func loadProblem(c *client.Client, name string) string {
	var lcs []daemon.LifecycleView
	if err := c.Get("/lifecycles", &lcs); err != nil {
		return err.Error()
	}
	lc, err := findLifecycle(lcs, name)
	if err != nil {
		return "the daemon does not list it"
	}
	if lc.Error != "" {
		return oneLine(lifecycleReason(lc))
	}
	for _, n := range lc.Jobs {
		var v daemon.JobView
		if err := c.Get("/jobs/"+n, &v); err != nil {
			return err.Error()
		}
		if !v.Loaded {
			return fmt.Sprintf("job:%s: %s", n, oneLine(v.Error))
		}
	}
	return ""
}
