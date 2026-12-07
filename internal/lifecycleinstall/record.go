package lifecycleinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrNoRecord means that cue has no install record for the lifecycle: it was installed before
// cue recorded the folder, or it was never installed.
var ErrNoRecord = errors.New("no install record")

// ErrSourceGone means that the install record names a folder that does not exist.
var ErrSourceGone = errors.New("the source folder is gone")

// record is the content of an install record file.
type record struct {
	From string `yaml:"from"`
}

// recordBytes returns the bytes of the record for the folder src, an absolute path.
func recordBytes(src string) ([]byte, error) {
	return yaml.Marshal(record{From: src})
}

// RecordFile returns the path of the record of a lifecycle in installsDir.
func RecordFile(installsDir, name string) string {
	return filepath.Join(installsDir, name+".yaml")
}

// ReadRecord returns the install folder that the record of a lifecycle names. It returns
// ErrNoRecord when the record file is missing. It refuses a record file that is a symlink, a
// relative path, a path with "..", and a folder that does not exist.
func ReadRecord(installsDir, name string) (from string, err error) {
	if err := PlainName(name); err != nil {
		return "", fmt.Errorf("lifecycle name %w", err)
	}
	path := RecordFile(installsDir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNoRecord
		}
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("the install record of %s is not a regular file", name)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var r record
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil {
		return "", fmt.Errorf("the install record of %s does not load: %w", name, err)
	}
	if r.From == "" || !filepath.IsAbs(r.From) {
		return "", fmt.Errorf("the install record of %s names %q, which is not an absolute path", name, r.From)
	}
	for _, part := range strings.Split(r.From, string(filepath.Separator)) {
		if part == ".." {
			return "", fmt.Errorf("the install record of %s names a path with ..", name)
		}
	}
	if filepath.Clean(r.From) != r.From {
		return "", fmt.Errorf("the install record of %s names %q, which is not a clean path", name, r.From)
	}
	st, err := os.Stat(r.From)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("the install record of %s names %s, which is not a folder: %w", name, r.From, ErrSourceGone)
	}
	return r.From, nil
}
