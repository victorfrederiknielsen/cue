package gate

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// CheckPrepared checks a prepare result before cue stores it: the prepared type and its
// size, each file field (a regular file in the item folder, with one link and no
// symlink on the way), and every .git file in the folder, which must point inside it.
// A run can write the folder's out folder only, but hooks run git there without the
// sandbox, so cue refuses git metadata that leads outside.
func CheckPrepared(p json.RawMessage, t *Types, dir string) error {
	if len(p) == 0 || string(p) == "null" {
		return errors.New("prepare: the reply has no prepared object")
	}
	if len(p) > MaxItemBytes {
		return errors.New("prepare: result: larger than 16 KiB")
	}
	if t.Prepared == nil {
		return errors.New("prepare: the gate declares no prepared type")
	}
	if err := t.Prepared.Validate(p, "prepare: result"); err != nil {
		return err
	}
	for field, f := range t.Prepared.Files(p) {
		if err := checkFile(dir, f); err != nil {
			return fmt.Errorf("prepare: result.%s: %v", field, err)
		}
	}
	return checkGitPointers(dir)
}

// CheckFile checks one file of an item folder: a regular file with one link and no symlink
// on the way. rel is the path inside the folder. The shim repeats it when it reads a context
// file, because a run or a hook can change the folder after CheckPrepared.
func CheckFile(dir, rel string) error { return checkFile(dir, rel) }

func checkFile(dir, rel string) error {
	cur := dir
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if err != nil {
			return fmt.Errorf("%s does not exist in the item folder", rel)
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s goes through a symlink", rel)
		}
	}
	st, _ := os.Lstat(cur)
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", rel)
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok && s.Nlink > 1 {
		return fmt.Errorf("%s has %d links", rel, s.Nlink)
	}
	return nil
}

// checkGitPointers looks at .git entries up to three levels below dir. A .git file holds
// "gitdir: <path>"; that path must stay inside dir. A .git symlink is refused.
func checkGitPointers(dir string) error {
	root := filepath.Clean(dir)
	return filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		depth := strings.Count(strings.TrimPrefix(p, root), string(filepath.Separator))
		if e.IsDir() && (e.Name() == ".git" || e.Name() == "node_modules" || depth >= 3) && p != root {
			return fs.SkipDir
		}
		if e.Name() != ".git" {
			return nil
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("prepare: %s is a symlink; a .git in the item folder must be a folder or a file inside it", p)
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		line, _ := bufio.NewReader(f).ReadString('\n')
		target, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
		if !ok {
			return nil
		}
		target = strings.TrimSpace(target)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		target = filepath.Clean(target)
		if target != root && !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return fmt.Errorf("prepare: %s points to %s, outside the item folder; make the clone with git clone --reference, not git worktree add", p, target)
		}
		return nil
	})
}
