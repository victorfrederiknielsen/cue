package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// updateGit runs git in dir and returns its trimmed output. On failure, the error holds the
// first line of the git message. Tests use a real repository, so they do not replace it.
var updateGit = func(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	text := strings.TrimSpace(string(out))
	if err != nil {
		msg := oneLine(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return text, errors.New(msg)
	}
	return text, nil
}

// updateRun runs a command in dir. The output of the command goes to the output of cue update.
// Tests replace it, so that no test builds cue or restarts a daemon.
var updateRun = func(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// updateClient makes the client for step 8: the daemon restarted, so the old client is stale.
// Tests replace it.
var updateClient = client.New

// updateBin is the binary that installs the lifecycles. Tests replace it.
var updateBin = installedBin

// cmdUpdate runs `cue update [--commit <sha>]`: it builds one commit of origin/main in a
// temporary worktree, installs the daemon, and installs each lifecycle that this checkout
// installed. The first failure stops the command. The update applies to the next run; it does
// not wait for a run in flight.
func cmdUpdate(c *client.Client, o *out, args []string) error {
	commit := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--commit":
			if i+1 >= len(args) {
				return errors.New("--commit needs a commit")
			}
			commit = args[i+1]
			i++
		case strings.HasPrefix(a, "--commit="):
			commit = strings.TrimPrefix(a, "--commit=")
			if commit == "" {
				return errors.New("--commit needs a commit")
			}
		default:
			return errors.New("usage: cue update [--commit <sha>]")
		}
	}
	if strings.HasPrefix(commit, "-") {
		return fmt.Errorf("%q is not a commit", commit)
	}
	stop := func(format string, a ...any) error {
		fmt.Printf("▲ "+format+"\n", a...)
		return errReported
	}

	// 1. The daemon. With the daemon down, or for a caller inside a run, the command stops here.
	var lcs []daemon.LifecycleView
	if err := c.Get("/lifecycles", &lcs); err != nil {
		return err
	}
	fmt.Printf("daemon answers · %d lifecycles\n", len(lcs))

	// 2. The repository.
	top, err := updateGit(".", "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return stop("cue update needs a checkout of cue. An archive install updates from a release.")
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return stop("%v", err)
	}

	// 3. Fetch. A failed fetch refuses, also with --commit: it never says "up to date" unchecked.
	if _, err := updateGit(top, "fetch", "origin", "main"); err != nil {
		return stop("git fetch origin main failed: %v", err)
	}
	origin, err := updateGit(top, "rev-parse", "origin/main")
	if err != nil {
		return stop("origin/main: %v", err)
	}

	// 4. Pick the commit.
	sha := ""
	if commit == "" {
		head, err := updateGit(top, "rev-parse", "HEAD")
		if err != nil {
			return stop("HEAD: %v", err)
		}
		if head != origin {
			return stop("this checkout is at %s, and origin/main is at %s. Run git pull, or give --commit <sha>.",
				head, origin)
		}
		sha = head
	} else {
		sha, err = updateGit(top, "rev-parse", "--verify", commit+"^{commit}")
		if err != nil {
			return stop("%s is not a commit: %v", commit, err)
		}
		if _, err := updateGit(top, "merge-base", "--is-ancestor", sha, origin); err != nil {
			return stop("commit %s is not on origin/main (%s)", sha, origin)
		}
	}
	fmt.Printf("commit %s of origin/main\n", shortSHA(sha))

	// 5. Worktree.
	if st, _ := updateGit(top, "status", "--porcelain"); st != "" {
		fmt.Println("note: uncommitted changes in your checkout are not installed.")
	}
	tmp, err := os.MkdirTemp("", "cue-update-wt-")
	if err != nil {
		return stop("%v", err)
	}
	if _, err := updateGit(top, "worktree", "add", "--detach", tmp, sha); err != nil {
		os.RemoveAll(tmp)
		return stop("git worktree add failed: %v", err)
	}
	tmpBin, err := os.MkdirTemp("", "cue-update-bin-")
	if err != nil {
		updateGit(top, "worktree", "remove", "--force", tmp)
		os.RemoveAll(tmp)
		return stop("%v", err)
	}
	// 9. Cleanup, on every path after the worktree exists. A failure is a note.
	defer func() {
		if _, err := updateGit(top, "worktree", "remove", "--force", tmp); err != nil {
			fmt.Printf("note: the worktree %s is not removed: %v\n", tmp, err)
			os.RemoveAll(tmp)
			updateGit(top, "worktree", "prune")
		}
		if err := os.RemoveAll(tmpBin); err != nil {
			fmt.Printf("note: %s is not removed: %v\n", tmpBin, err)
		}
	}()
	fmt.Printf("worktree %s\n", tmp)

	// 6. Build.
	newBin := filepath.Join(tmpBin, "cue")
	if err := updateRun(tmp, "go", "build", "-o", newBin, "./cmd/cue"); err != nil {
		return stop("go build failed: %v", err)
	}
	fmt.Println("built cue")

	// 7. Daemon install. The new binary copies itself to the installed place.
	fmt.Println("daemon install")
	if err := updateRun(tmp, newBin, "daemon", "install"); err != nil {
		return stop("cue daemon install failed: %v", err)
	}

	// 8. Lifecycle install, with a new client.
	c2, err := updateClient()
	if err != nil {
		return stop("%v", err)
	}
	installed := map[string]bool{}
	for _, lc := range lcs {
		rec, err := lifecycleinstall.ReadRecord(paths.InstallsDir(), lc.Name)
		if errors.Is(err, lifecycleinstall.ErrNoRecord) || errors.Is(err, lifecycleinstall.ErrSourceGone) {
			fmt.Printf("skipped lifecycle:%s: %s\n", lc.Name, skipReason(err))
			continue
		}
		if err != nil {
			return stop("lifecycle:%s: %v", lc.Name, err)
		}
		realRec, err := filepath.EvalSymlinks(rec)
		if err != nil || (realRec != realTop && !strings.HasPrefix(realRec, realTop+string(filepath.Separator))) {
			fmt.Printf("skipped lifecycle:%s: installed from %s, outside this checkout\n", lc.Name, rec)
			continue
		}
		rel, err := filepath.Rel(realTop, realRec)
		if err != nil {
			return stop("lifecycle:%s: %v", lc.Name, err)
		}
		fmt.Printf("install lifecycle:%s\n", lc.Name)
		// cue update is the confirm: it installs the commit that the user asked for.
		if err := updateRun(tmp, updateBin(), "install", "lifecycle:"+lc.Name,
			"--from", filepath.Join(tmp, rel), "--record-from", rec, "--yes"); err != nil {
			return stop("cue install lifecycle:%s failed: %v", lc.Name, err)
		}
		installed[lc.Name] = true
	}

	// 10. Holds, read after the reload.
	if len(installed) == 0 {
		return nil
	}
	var after []daemon.LifecycleView
	if err := c2.Get("/lifecycles", &after); err != nil {
		return stop("%v", err)
	}
	holds := 0
	for _, lc := range after {
		if !installed[lc.Name] {
			continue
		}
		for _, n := range lc.Jobs {
			var v daemon.JobView
			if err := c2.Get("/jobs/"+n, &v); err != nil {
				return stop("%v", err)
			}
			if why := v.State.Conditions["invalid"]; why != "" {
				fmt.Printf("▲ job:%s holds: %s\n", n, oneLine(why))
				holds++
			}
		}
	}
	if holds > 0 {
		return errReported
	}
	fmt.Println("updated. The next run uses the new jobs, gates, and skills.")
	return nil
}

// shortSHA returns the first 12 characters of a commit.
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// skipReason is the text of a lifecycle that cue update does not install.
func skipReason(err error) string {
	if errors.Is(err, lifecycleinstall.ErrNoRecord) {
		return "no install record. Run cue install once from the checkout."
	}
	return "the install folder is gone"
}
