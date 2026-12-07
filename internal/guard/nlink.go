package guard

import (
	"os"
	"syscall"
)

// linkCount returns the number of hard links of a file, or 1 when it is not known.
func linkCount(st os.FileInfo) uint64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Nlink)
	}
	return 1
}
