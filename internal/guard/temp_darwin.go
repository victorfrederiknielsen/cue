package guard

import "os"

// sharedTempAllowed returns the shared temp folders that a run may write. On macOS
// os.TempDir is a folder for one user.
func sharedTempAllowed() []string { return []string{os.TempDir()} }
