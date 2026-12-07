package job

// goTLSTools verify TLS certificates through the macOS trust service, which the sandbox
// blocks unless policy.system_tls is set.
var goTLSTools = []string{"gh", "terraform", "kubectl", "helm"}

// tlsNotes names the commands that fail in the sandbox because policy.system_tls is not
// set.
func tlsNotes(pol Policy) []string {
	if pol.SystemTLS {
		return nil
	}
	return goTLSNotes(pol, goTLSTools, "%s verifies TLS through the macOS trust service, which the sandbox blocks: "+
		"its network calls fail with an x509 error unless policy.system_tls is true")
}
