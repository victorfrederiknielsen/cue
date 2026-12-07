package harness

// SandboxProbe checks that the sandbox can start. On macOS the sandbox (Seatbelt) is part
// of the system, so there is nothing to probe.
func SandboxProbe() error { return nil }
