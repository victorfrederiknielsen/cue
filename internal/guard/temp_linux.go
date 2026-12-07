package guard

// sharedTempAllowed returns the shared temp folders that a run may write. On Linux the
// shared /tmp is open to other users, so a run writes only to <run dir>/tmp.
func sharedTempAllowed() []string { return nil }
