package harness

import "path/filepath"

// runTemp is the private temp folder of a run. On Linux the shared /tmp is open to other
// users, so each run gets <run dir>/tmp.
func runTemp(runDir string) string { return filepath.Join(runDir, "tmp") }
