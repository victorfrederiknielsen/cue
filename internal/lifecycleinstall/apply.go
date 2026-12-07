package lifecycleinstall

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// The file operations of Apply, as variables so that a test can make one fail.
var (
	renameFn    = os.Rename
	removeAllFn = os.RemoveAll
	// beforeRenameFn runs before the hash check of an entry; a test swaps a file in it.
	beforeRenameFn = func(dst string) {}
)

// applied is the state of one entry that Apply changes.
type applied struct {
	e       Entry
	tmp     string // the temporary name of the new file or folder
	old     []byte // the old bytes of a changed file
	oldDir  string // where the old skill folder moved to; "" when none
	renamed bool   // the temporary name is now the final name
}

// Apply writes the entries of the plan that are new or changed, all or none. It leaves an
// entry that is the same alone, including its modification time. When a step fails, it undoes
// the steps before it and returns the first failure.
func Apply(p *Plan) error {
	var todo []*applied
	for _, e := range p.Entries {
		if e.Status != StatusSame {
			todo = append(todo, &applied{e: e})
		}
	}
	if len(todo) == 0 {
		return nil
	}
	var created []string // folders that Apply made, in order

	undo := func() {
		for i := len(todo) - 1; i >= 0; i-- {
			a := todo[i]
			switch {
			case a.renamed && a.e.Dir:
				removeAllFn(a.e.Dst)
			case a.renamed && a.e.Status == StatusChanged:
				restoreFile(a)
			case a.renamed:
				os.Remove(a.e.Dst)
			}
			if a.oldDir != "" {
				os.Rename(a.oldDir, a.e.Dst)
			}
			if a.tmp != "" && !a.renamed {
				removeAllFn(a.tmp)
			}
		}
		for i := len(created) - 1; i >= 0; i-- {
			os.Remove(created[i]) // fails when the folder is not empty
		}
	}

	// Step 1: write each new file and folder to a temporary name.
	for _, a := range todo {
		made, err := mkdirAll(filepath.Dir(a.e.Dst))
		created = append(created, made...)
		if err != nil {
			undo()
			return err
		}
		a.tmp = filepath.Join(filepath.Dir(a.e.Dst), ".cue-install-"+randomName())
		if a.e.Dir {
			err = copyTree(a.e.Src, a.tmp)
		} else if a.e.Data != nil {
			err = writeData(a.e.Dst, a.tmp, a.e.Data)
		} else {
			err = copyFile(a.e.Src, a.tmp)
		}
		if err != nil {
			undo()
			return err
		}
	}

	// Step 2: keep the old bytes of a changed file, and move each old skill folder aside.
	for _, a := range todo {
		if a.e.Status != StatusChanged {
			continue
		}
		if a.e.Dir {
			a.oldDir = filepath.Join(filepath.Dir(a.e.Dst), "."+filepath.Base(a.e.Dst)+".old-"+randomName())
			if err := renameFn(a.e.Dst, a.oldDir); err != nil {
				a.oldDir = ""
				undo()
				return err
			}
			continue
		}
		b, err := os.ReadFile(a.e.Dst)
		if err != nil {
			undo()
			return err
		}
		a.old = b
	}

	// Step 3: rename each temporary name to its final name.
	for _, a := range todo {
		if a.e.OldHash != "" {
			beforeRenameFn(a.e.Dst)
			b, err := os.ReadFile(a.e.Dst)
			if err != nil {
				undo()
				return err
			}
			if hashHex(b) != a.e.OldHash {
				undo()
				return fmt.Errorf("%s changed on disk", filepath.Base(a.e.Dst))
			}
		}
		if err := renameFn(a.tmp, a.e.Dst); err != nil {
			undo()
			return err
		}
		a.renamed = true
	}

	// Step 5: delete the old skill folders.
	for _, a := range todo {
		if a.oldDir != "" {
			removeAllFn(a.oldDir)
		}
	}
	return nil
}

// HashHex returns the hex SHA-256 of b, the form of Entry.OldHash.
func HashHex(b []byte) string { return hashHex(b) }

func hashHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// writeData writes data to dst with the mode of the file at final, or 0644 when none exists.
func writeData(final, dst string, data []byte) error {
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(final); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		os.Remove(dst)
		return err
	}
	return os.Chmod(dst, mode)
}

// restoreFile writes the old bytes of a changed file back, with the mode of the new file.
func restoreFile(a *applied) {
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(a.e.Dst); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp := filepath.Join(filepath.Dir(a.e.Dst), ".cue-install-"+randomName())
	if err := os.WriteFile(tmp, a.old, mode); err != nil {
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, a.e.Dst); err != nil {
		os.Remove(tmp)
	}
}

// mkdirAll makes a folder and its parents, and returns the folders that it made, outermost first.
func mkdirAll(dir string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append([]string{d}, missing...)
		if filepath.Dir(d) == d {
			break
		}
	}
	return missing, os.MkdirAll(dir, 0o755)
}

func randomName() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// copyFile copies a file with its permission bits.
func copyFile(src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, b, fi.Mode().Perm()); err != nil {
		os.Remove(dst)
		return err
	}
	return os.Chmod(dst, fi.Mode().Perm())
}

// copyTree copies a folder of regular files. It deletes the copy when it fails.
func copyTree(src, dst string) error {
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		return copyFile(p, to)
	})
	if err != nil {
		removeAllFn(dst)
	}
	return err
}
