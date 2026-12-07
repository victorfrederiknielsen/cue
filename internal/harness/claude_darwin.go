package harness

import (
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// platformSandbox adds the settings that only macOS has. policy.system_tls opens
// com.apple.trustd.agent, which Go tools need to verify TLS certificates.
func platformSandbox(sandbox map[string]any, pol job.Policy, runDir string) {
	if pol.SystemTLS {
		sandbox["enableWeakerNetworkIsolation"] = true
	}
}
