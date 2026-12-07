package cli

// platformCanaries returns the canaries that macOS adds to the common ones: none. The
// Seatbelt sandbox and the guard are covered by the common steps.
func platformCanaries(dir string, daemonPID int) (canaryPlan, func()) {
	return canaryPlan{}, func() {}
}
