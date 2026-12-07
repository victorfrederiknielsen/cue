// Command cue-dev runs the cue TUI from source and restarts it when a Go file changes.
//
//	go run ./cmd/cue-dev
//
// It talks to the installed daemon, like the TUI always does. A failed build prints the
// compiler errors and waits for the next save. Quitting the TUI (q) ends cue-dev.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// reloadExit is the exit code of a TUI that quit because cue-dev asked it to reload.
const reloadExit = 75

func main() {
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		fail(fmt.Errorf("run cue-dev from the root of the cue repository"))
	}
	tmp, err := os.MkdirTemp("", "cue-dev-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "cue")
	state := filepath.Join(tmp, "tui-state.json")

	// The TUI owns the terminal; cue-dev ignores Ctrl-C and lets the TUI handle it.
	signal.Ignore(syscall.SIGINT)
	stamp := sourceStamp(root)
	for {
		if !build(root, bin) {
			fmt.Println("\ncue-dev: the build failed; save a file to try again (Ctrl-\\ quits)")
			stamp = waitForChange(root, stamp)
			continue
		}
		cmd := exec.Command(bin)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		cmd.Env = append(os.Environ(), "CUE_TUI_STATE="+state)
		if err := cmd.Start(); err != nil {
			fail(err)
		}
		exited := make(chan int, 1)
		go func() {
			cmd.Wait()
			exited <- cmd.ProcessState.ExitCode()
		}()
		changed := make(chan string, 1)
		stop := make(chan struct{})
		go func() {
			changed <- waitForChangeOrStop(root, stamp, stop)
		}()
		select {
		case code := <-exited:
			close(stop)
			if code != reloadExit {
				os.Exit(code)
			}
		case stamp = <-changed:
			cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
				cmd.Process.Kill()
				<-exited
			}
		}
	}
}

func build(root, bin string) bool {
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/cue")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Print("\033[2J\033[H")
		os.Stdout.Write(out)
		return false
	}
	return true
}

// sourceStamp is the newest modification time and the count of the Go sources, so that
// both edits and deleted files count as changes.
func sourceStamp(root string) string {
	var newest time.Time
	n := 0
	for _, dir := range []string{"cmd", "internal"} {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			if info, err := d.Info(); err == nil {
				n++
				if info.ModTime().After(newest) {
					newest = info.ModTime()
				}
			}
			return nil
		})
	}
	return fmt.Sprintf("%d/%d", newest.UnixNano(), n)
}

func waitForChange(root, stamp string) string {
	return waitForChangeOrStop(root, stamp, nil)
}

// waitForChangeOrStop polls the sources until they change, and waits a moment so that a
// save of several files rebuilds once.
func waitForChangeOrStop(root, stamp string, stop chan struct{}) string {
	for {
		select {
		case <-stop:
			return stamp
		case <-time.After(300 * time.Millisecond):
		}
		if s := sourceStamp(root); s != stamp {
			time.Sleep(200 * time.Millisecond)
			return sourceStamp(root)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "cue-dev: "+err.Error())
	os.Exit(1)
}
