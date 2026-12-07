package harness

// runTemp is the private temp folder of a run. On macOS the system gives each user a
// private temp folder, so a run has none of its own.
func runTemp(runDir string) string { return "" }
