package job

// tlsNotes gives a note when policy.system_tls is set: on Linux the sandbox needs no trust
// service, so the setting has no effect.
func tlsNotes(pol Policy) []string {
	if !pol.SystemTLS {
		return nil
	}
	return []string{"policy.system_tls has no effect on Linux: the sandbox needs no trust service"}
}
