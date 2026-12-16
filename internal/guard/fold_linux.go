package guard

// foldPath returns the form of a path that the deny lists compare. Linux file systems
// compare names byte by byte, so the path stays as it is.
func foldPath(p string) string { return p }
