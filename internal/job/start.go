package job

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// StartProblems checks the files that a run of the job needs on this machine: cwd is a
// folder, and the command of harness exec, when it is an absolute path, is a file that can
// run. It reads the file system, so Validate does not call it: a folder can appear later. A
// run that cannot start for one of these causes holds only its own job.
func (j *Job) StartProblems() []string {
	var p []string
	if j.Cwd != "" {
		fi, err := os.Stat(j.Cwd)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			p = append(p, fmt.Sprintf("cwd %s does not exist", j.Cwd))
		case err != nil:
			p = append(p, fmt.Sprintf("cwd %s cannot be used: %v", j.Cwd, errors.Unwrap(err)))
		case !fi.IsDir():
			p = append(p, fmt.Sprintf("cwd %s is not a folder", j.Cwd))
		}
	}
	if j.Harness == "exec" && len(j.Command) > 0 && filepath.IsAbs(j.Command[0]) {
		name := j.Command[0]
		fi, err := os.Stat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			p = append(p, fmt.Sprintf("command %s does not exist", name))
		case err != nil:
			p = append(p, fmt.Sprintf("command %s cannot be used: %v", name, errors.Unwrap(err)))
		case !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0:
			p = append(p, fmt.Sprintf("command %s is not a program that can run", name))
		}
	}
	return p
}
