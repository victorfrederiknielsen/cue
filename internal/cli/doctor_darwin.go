package cli

import (
	"os/exec"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// secretsHint is the comment on the env line of the cue init template.
const secretsHint = "secrets, from the keychain: security add-generic-password -s cue/GH_TOKEN -a cue -w"

// platformChecks adds no check on macOS: the shared checks cover the launchd agents.
func platformChecks(check checkFunc) {}

// platformSecretCheck checks that a Keychain item exists for a secret without a command.
func platformSecretCheck(check checkFunc, name string, src config.SecretSource) {
	svc := src.Keychain(name)
	if svc == "" {
		return
	}
	err := exec.Command("security", "find-generic-password", "-s", svc).Run()
	check(err == nil, "secret", name+" in the keychain as "+svc)
}
