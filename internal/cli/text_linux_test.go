package cli

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// TestLinuxTextHasNoMacWords renders the texts that a Linux user sees and checks that none
// names a macOS mechanism.
func TestLinuxTextHasNoMacWords(t *testing.T) {
	setupHome(t)
	f := newFakeCmds(t)
	f.out[keyLinger()] = "Linger=no\n"
	texts := map[string]string{}
	texts["install"] = captureStdout(t, func() {
		serviceInstall("/home/a/cue", map[string]string{"PATH": "/usr/bin", "HOME": "/home/a"})
	})
	texts["uninstall"] = uninstallText()
	_, _, _, texts["status"] = serviceState()
	f.out[keyShow] = "LoadState=loaded\nActiveState=failed\nSubState=failed\n"
	_, _, _, texts["status failed"] = serviceState()
	_, texts["watchdog"] = watchdogState()
	texts["log hint"] = serviceLogHint()
	texts["restart hint"] = serviceRestartHint()
	texts["not supported"] = errNoManager.Error()
	var doctor []string
	// Every check fails here, so that every failure text is rendered.
	f.out[keyShow] = "LoadState=not-found\n"
	f.out[keyJournal1] = ""
	platformChecks(func(ok bool, what, detail string) { doctor = append(doctor, what+" "+detail) })
	texts["doctor"] = strings.Join(doctor, "\n")
	texts["no source"] = config.CheckSource("GH_TOKEN", config.SecretSource{}).Error()
	texts["keychain source"] = config.CheckSource("GH_TOKEN", config.SecretSource{Ref: "keychain:cue/GH_TOKEN"}).Error()
	var secret []string
	platformSecretCheck(func(ok bool, what, detail string) { secret = append(secret, what+" "+detail) }, "GH_TOKEN", config.SecretSource{Ref: "env:GH_TOKEN"})
	texts["env source"] = strings.Join(secret, "\n")
	texts["init hint"] = secretsHint
	for name, text := range texts {
		if text == "" {
			t.Errorf("%s: no text", name)
		}
		for _, w := range []string{"launchd", "launchctl", "Keychain", "Full Disk Access", "~/Documents", "codesign", "security", "daemon.log"} {
			if strings.Contains(text, w) {
				t.Errorf("%s: the text names %q:\n%s", name, w, text)
			}
		}
	}
}
