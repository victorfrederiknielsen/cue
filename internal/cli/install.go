package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/gitsafe"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/settings"
)

// InstallResult is the JSON output of `cue install lifecycle:<name>`.
type InstallResult struct {
	Lifecycle string                   `json:"lifecycle"`
	Entries   []lifecycleinstall.Entry `json:"entries"`
	Jobs      int                      `json:"jobs"`
	// Widens lists what the install adds to what a run may do, one line for each item, such
	// as "job:a + policy.commands: rm".
	Widens  []string `json:"widens,omitempty"`
	Loaded  bool     `json:"loaded"`
	Problem string   `json:"problem,omitempty"`
}

const installUsage = "usage: cue install lifecycle:<name> [--from <dir>] [--yes]"

// writeInstallPlan writes the header and one line for each entry of an install: its name, its
// status, and, for an entry that changes, the path that the install writes.
func writeInstallPlan(dst io.Writer, p *lifecycleinstall.Plan) {
	fmt.Fprintf(dst, "install lifecycle:%s · %d lifecycle, %d jobs, %d gates, %d skills\n", p.Name,
		p.Count(lifecycleinstall.KindLifecycle), p.Count(lifecycleinstall.KindJob),
		p.Count(lifecycleinstall.KindGate), p.Count(lifecycleinstall.KindSkill))
	nameW, statusW := 0, 0
	for _, e := range p.Entries {
		nameW = max(nameW, utf8.RuneCountInString(e.Kind+":"+e.Label))
		statusW = max(statusW, len(e.Status))
	}
	// The record has a line, and the summary line does not count it.
	for _, e := range p.Entries {
		if e.Status == lifecycleinstall.StatusSame {
			fmt.Fprintf(dst, "  %s  %s\n", padRight(e.Kind+":"+e.Label, nameW), e.Status)
			continue
		}
		fmt.Fprintf(dst, "  %s  %s  %s\n", padRight(e.Kind+":"+e.Label, nameW), padRight(e.Status, statusW), e.Dst)
	}
}

// installWidens returns what the install adds to what a run may do: for each job of the plan
// that is installed now, the items of settings.Widens between the installed job and the job
// of the source folder. An installed job that does not load gives one line that says so.
func installWidens(p *lifecycleinstall.Plan, jobsDir string) []string {
	var out []string
	for _, n := range p.Jobs {
		e := p.Find(lifecycleinstall.KindJob, n)
		if e == nil || e.Status == lifecycleinstall.StatusNew {
			continue
		}
		oldJob, err := job.LoadNamed(jobsDir, n)
		if err != nil {
			out = append(out, "job:"+n+" ~ the installed job does not load, so cue cannot compare it")
			continue
		}
		for _, it := range settings.Widens(oldJob, p.Job(n)) {
			out = append(out, "job:"+n+" "+it.Text)
		}
	}
	return out
}

// confirmInstall asks the user to confirm an install. An install that widens a run needs the
// lifecycle name; another needs y. Without a terminal it refuses.
func confirmInstall(name string, widens bool) error {
	if !stdinIsTerminal() {
		return errors.New("not installed: run it in a terminal to confirm, or pass --yes")
	}
	r := bufio.NewReader(os.Stdin)
	if widens {
		fmt.Printf("This install widens a run. Type %s to confirm: ", name)
		line, _ := r.ReadString('\n')
		if strings.TrimSpace(line) != name {
			return errors.New("not installed")
		}
		return nil
	}
	fmt.Print("Install? [y/N] ")
	line, _ := r.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("not installed")
	}
	return nil
}

// cmdInstall runs `cue install lifecycle:<name> [--from <dir>] [--yes]`. It shows the plan,
// asks to confirm unless --yes is given, writes the lifecycle file, its jobs, their gates, and
// their skills, all or none, and asks the daemon to reload.
func cmdInstall(c *client.Client, o *out, args []string) error {
	from, target, recordFrom := ".", "", ""
	yes := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--yes":
			yes = true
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
			return errors.New(installUsage)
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
	dest := lifecycleinstall.Dest{JobsDir: paths.JobsDir(), Home: home,
		InstallsDir: paths.InstallsDir(), Commit: commit, Modified: modified, RecordFrom: recordFrom}
	plan, err := lifecycleinstall.PlanFor(from, name, dest)
	if err != nil {
		return err
	}
	if err := plan.CheckInstalled(dest); err != nil {
		return err
	}
	widens := installWidens(plan, dest.JobsDir)
	changes := false
	for _, e := range plan.Entries {
		changes = changes || e.Status != lifecycleinstall.StatusSame
	}
	if !o.json {
		writeInstallPlan(os.Stdout, plan)
		if len(widens) > 0 {
			fmt.Println("widens a run:")
			for _, w := range widens {
				fmt.Println("  " + w)
			}
		}
	}
	if changes && !yes {
		if o.json {
			return errors.New("not installed: --json needs --yes")
		}
		if err := confirmInstall(name, len(widens) > 0); err != nil {
			return err
		}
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
	res := InstallResult{Lifecycle: name, Entries: plan.Entries, Jobs: len(plan.Jobs), Widens: widens}
	if err := c.Post("/reload", map[string]any{"lifecycle": name, "mark": mark}, nil); err != nil {
		return err
	}
	res.Problem = loadProblem(c, name)
	res.Loaded = res.Problem == ""
	o.print(res, func() {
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
// empty: the install still works. git runs no program that the folder's config names.
func sourceCommit(dir string) (commit string, modified bool) {
	out, err := gitsafe.Command(dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", false
	}
	commit = strings.TrimSpace(string(out))
	if len(commit) < 40 {
		return "", false
	}
	st, err := gitsafe.Command(dir, "status", "--porcelain", "--ignore-submodules=all", "--", ".").Output()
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
