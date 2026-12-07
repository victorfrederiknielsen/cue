package cli

import (
	"strings"
	"testing"
)

// TestDarwinSecretsHint checks that the init template keeps the keychain text on macOS.
func TestDarwinSecretsHint(t *testing.T) {
	want := "secrets, from the keychain: security add-generic-password -s cue/GH_TOKEN -a cue -w"
	if secretsHint != want {
		t.Errorf("secretsHint = %q, want %q", secretsHint, want)
	}
}

// TestDarwinTextHasNoLinuxWords checks that the texts that a macOS user sees name no
// Linux mechanism.
func TestDarwinTextHasNoLinuxWords(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	texts := map[string]string{
		"uninstall":    uninstallText(),
		"log hint":     serviceLogHint(),
		"restart hint": serviceRestartHint(),
	}
	_, _, _, texts["status"] = serviceState()
	_, texts["watchdog"] = watchdogState()
	for name, text := range texts {
		for _, w := range []string{"systemd", "journalctl", "loginctl", "systemctl"} {
			if strings.Contains(text, w) {
				t.Errorf("%s: the text names %q: %s", name, w, text)
			}
		}
	}
}

func TestLaunchdPID(t *testing.T) {
	out := "gui/501/com.cue.daemon = {\n\tactive count = 1\n\tstate = running\n\tpid = 99728\n\timmediate reason = speculative\n}\n"
	if got := launchdPID(out); got != 99728 {
		t.Errorf("launchdPID = %d, want 99728", got)
	}
	if got := launchdPID("state = not running\n"); got != 0 {
		t.Errorf("launchdPID of a stopped agent = %d, want 0", got)
	}
}
