package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/initaudit"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// isRepoArg reports whether the argument of cue init is a folder, which makes it an audit.
func isRepoArg(a string) bool {
	st, err := os.Stat(a)
	return err == nil && st.IsDir()
}

// cmdInitRepo audits a repository: it takes the snapshot and the inventory, starts the
// audit run on the daemon, follows its findings, and checks them.
func cmdInitRepo(args []string, asJSON bool) int {
	repo, yes, force, action := "", false, false, ""
	var keys []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--yes", "-y":
			yes = true
		case "--force":
			force = true
		case "--json":
			asJSON = true
		case "--reset":
			action = "reset"
		case "--show", "--select", "--decline", "--tracker":
			if i+1 >= len(args) {
				if a == "--tracker" {
					fmt.Fprintln(os.Stderr, "usage: cue init <folder> --tracker github|none")
				} else {
					fmt.Fprintf(os.Stderr, "usage: cue init <folder> %s <recipe>:<unit>[,…]\n", a)
				}
				return 2
			}
			action = strings.TrimPrefix(a, "--")
			keys = append(keys, strings.Split(args[i+1], ",")...)
			i++
		default:
			if repo == "" {
				repo = a
			}
		}
	}
	if action == "reset" {
		return cmdInitReset(repo, yes, force)
	}
	if action != "" {
		return cmdInitChoose(repo, action, keys)
	}
	w, err := initaudit.Prepare(repo, paths.InitDir())
	if err != nil {
		return fail(err)
	}
	if !asJSON {
		fmt.Printf("%s @ %s (%s). %d commits and %d merges in 30 days.\n", w.Slug, w.Snap.Head[:7], w.Snap.Branch, w.Inv.Commits30d, w.Inv.Merges30d)
		if !w.Inv.FetchedAt.IsZero() {
			fmt.Printf("Last fetch: %s ago. cue does not fetch.\n", ago(w.Inv.FetchedAt.Unix()))
		}
		fmt.Printf("Snapshot: %d of %d tracked files.", len(w.Snap.Files), len(w.Snap.Files)+len(w.Snap.Removed))
		if len(w.Snap.Removed) > 0 {
			fmt.Print(" Removed:")
		}
		fmt.Println()
		for _, r := range w.Snap.Removed {
			fmt.Printf("  %s (%s)\n", r.Path, r.Reason)
		}
		fmt.Println("Audit: one run, no network, no secrets, at most 1.50 USD.")
		if repo := w.Facts.GitHubRepo(); repo != "" {
			fmt.Printf("Before it starts, cue asks GitHub once about %s, read only, with your gh login:\n  are issues on, and how many merged PRs closed an issue in 30 days.\n", repo)
		}
	}
	if !yes {
		fmt.Print("Start? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Nothing started. The snapshot is in " + w.Dir)
			return 1
		}
	}
	if w.Facts.GitHubRepo() != "" {
		err := w.AskGitHub(context.Background(), initaudit.GhRunner)
		switch {
		case asJSON:
		case err != nil:
			fmt.Printf("cue could not ask GitHub (%v). The tracker stays unseen; you answer the tracker question after the audit.\n", err)
		default:
			fmt.Println(w.Facts.GitHubLine())
		}
	}
	// Tests give canned findings in CUE_INIT_FINDINGS and start no run.
	if canned := os.Getenv("CUE_INIT_FINDINGS"); canned != "" {
		if err := w.UseCanned(canned); err != nil {
			return fail(err)
		}
		fs, err := w.Result()
		if err != nil {
			return fail(err)
		}
		choices, _ := initaudit.LoadChoices(initaudit.RepoDir(paths.ShareDir(), w.Slug))
		printAudit(fs, choices, w.Facts, repo)
		return 0
	}
	if err := initaudit.InstallAuditJob(paths.InitDir(), paths.JobsDir()); err != nil {
		return fail(err)
	}
	c, err := client.New()
	if err != nil {
		return fail(err)
	}
	run, err := initaudit.StartAudit(c, w)
	if err != nil {
		return fail(err)
	}
	if !asJSON {
		fmt.Printf("Run %s started. Findings so far:\n", run)
	}
	var d runDetail
	last := ""
	for deadline := time.Now().Add(30 * time.Minute); time.Now().Before(deadline); {
		if !asJSON {
			if p := progress(w); p != last {
				fmt.Println("  " + p)
				last = p
			}
		}
		if err := c.Get("/runs/"+run, &d); err == nil && d.Run.Status != store.RunRunning && d.Run.Status != "" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	fs, ferr := w.Result()
	if asJSON {
		out := map[string]any{"workspace": w.Dir, "run": run, "status": d.Run.Status, "cost": d.Run.Cost}
		if ferr != nil {
			out["error"] = ferr.Error()
		} else {
			out["findings"] = fs
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return boolExit(ferr == nil && d.Run.Status == store.RunDone)
	}
	fmt.Printf("Run %s %s, %.2f USD.\n", run, d.Run.Status, d.Run.Cost)
	if ferr != nil {
		return fail(ferr)
	}
	choices, _ := initaudit.LoadChoices(initaudit.RepoDir(paths.ShareDir(), w.Slug))
	printAudit(fs, choices, w.Facts, repo)
	if len(fs.Of("suggestion")) > 0 {
		fmt.Printf("\nNext: cue init %s --show <suggestion>, then --select or --decline it.\n", repo)
	}
	fmt.Println("The checked findings are in " + w.Audit())
	return boolExit(d.Run.Status == store.RunDone)
}

// progress checks the findings so far and counts the accepted records by kind.
func progress(w *initaudit.Workspace) string {
	parts := initaudit.FindingParts(w.Out())
	if len(parts) == 0 {
		return "none yet"
	}
	c := w.Checker()
	if c.ReadParts(parts) != nil {
		return "none yet"
	}
	n := map[string]int{}
	for _, r := range c.F.Records {
		n[r.Kind]++
	}
	return fmt.Sprintf("%d units · %d steps · %d suggestions · %d ideas · %d rejected",
		n["unit"], n["step"], n["suggestion"], n["idea"], len(c.F.Rejected))
}

var stateGlyph = map[string]string{
	"automated": "●", "assisted": "◐", "partial": "◑", "manual": "○", "missing": "✗", "unseen": "·",
}

// printAudit prints each unit as a row of its steps from idea to production, then the
// suggestions, the ideas, and what cue rejected.
func printAudit(fs *initaudit.Findings, choices initaudit.Choices, facts *initaudit.Facts, repo string) {
	board := initaudit.NewBoard(fs, choices, facts)
	fmt.Println()
	if facts.GitHubRepo() != "" {
		fmt.Println("  " + facts.GitHubLine())
	}
	for _, u := range board.Units {
		var b strings.Builder
		for _, s := range initaudit.Steps {
			g := stateGlyph[board.Cells[u][s]]
			switch {
			case !initaudit.OnRow(u, s):
				g = "–" // the repo row never carries this step
			case g == "":
				g = " "
			}
			fmt.Fprintf(&b, "%s %s  ", s, g)
		}
		fmt.Printf("  %-12s %s\n", u, strings.TrimSpace(b.String()))
	}
	fmt.Println("  ● automated ◐ assisted ◑ partial ○ manual ✗ missing · unseen – not on this row")
	if len(board.Rows) > 0 {
		fmt.Println("\nSuggestions:")
		declined, untracked := 0, 0
		for _, row := range board.Rows {
			state := row.State
			switch {
			case state == "declined":
				declined++
				continue
			case state == "untracked":
				untracked++
				continue
			case row.Before:
				state = "declined before; the recipe changed"
			case state == "edited":
				state = "written, edited by you"
			case state == "waits":
				state = "waits for the tracker answer"
			}
			r := row.Record
			fmt.Printf("  %-28s %s → %s  [%s]  (%s:%d)\n", row.Key, r.Handoff.From, r.Handoff.To, state, r.Evidence[0].Path, r.Evidence[0].Line)
			fmt.Printf("    %s\n", row.Recipe.Does)
		}
		if declined > 0 {
			fmt.Printf("  (%d declined before, hidden)\n", declined)
		}
		if untracked > 0 {
			fmt.Printf("  (%d tracker recipes hidden: you answered that the repository has no tracker)\n", untracked)
		}
		if board.Ask {
			fmt.Printf("\nWhich tracker? cue did not ask GitHub, so %s wait for your answer.\n", strings.Join(board.Waiting(), " and "))
			fmt.Printf("  cue init %s --tracker github   the gates read %s on GitHub with the GH_READ secret\n", repo, facts.GitHubRepo())
			fmt.Printf("  cue init %s --tracker none     cue suggests no tracker recipe\n", repo)
		}
	}
	if ideas := fs.Of("idea"); len(ideas) > 0 {
		fmt.Println("\nIdeas (no recipe covers them):")
		for _, r := range ideas {
			e := r.Evidence[0]
			fmt.Printf("  %s:%d  %q\n", e.Path, e.Line, e.Quote)
		}
	}
	if len(fs.Rejected) > 0 {
		fmt.Printf("\nRejected by cue: %d\n", len(fs.Rejected))
		for _, r := range fs.Rejected {
			fmt.Printf("  line %d: %s\n", r.Line, r.Reason)
		}
	}
}

func boolExit(ok bool) int {
	if ok {
		return 0
	}
	return 1
}
