package cli

import (
	"strings"
	"testing"
)

func TestSystemdUnits(t *testing.T) {
	env := map[string]string{
		"CUE_CONFIG": `/c "q"`,
		"PATH":       "/usr/bin:/a%b",
		"HOME":       `/home/a b`,
		"CUE_HOME":   `/h\x$y`,
	}
	d, w, tm, err := systemdUnits(`/home/a b/%$"\cue`, env, "/home/a b/%c/daemon.env")
	if err != nil {
		t.Fatal(err)
	}
	envLine := `Environment="PATH=/usr/bin:/a%%b" "HOME=/home/a b" "CUE_HOME=/h\\x$y" "CUE_CONFIG=/c \"q\""` + "\n" +
		"EnvironmentFile=-/home/a b/%%c/daemon.env\n"
	wantD := "[Unit]\n" +
		"Description=cue daemon\n" +
		"StartLimitIntervalSec=300\n" +
		"StartLimitBurst=5\n" +
		"OnFailure=cue-watchdog.service\n" +
		"\n[Service]\n" +
		`ExecStart="/home/a b/%%$$\"\\cue" daemon` + "\n" +
		"Restart=always\n" +
		"RestartSec=5\n" +
		"KillMode=process\n" +
		envLine +
		"\n[Install]\n" +
		"WantedBy=default.target\n"
	wantW := "[Unit]\n" +
		"Description=cue watchdog\n" +
		"\n[Service]\n" +
		"Type=oneshot\n" +
		`ExecStart="/home/a b/%%$$\"\\cue" watchdog` + "\n" +
		"SuccessExitStatus=1\n" +
		envLine
	wantT := "[Unit]\n" +
		"Description=cue watchdog timer\n" +
		"\n[Timer]\n" +
		"OnBootSec=5min\n" +
		"OnUnitActiveSec=5min\n" +
		"\n[Install]\n" +
		"WantedBy=timers.target\n"
	if d != wantD {
		t.Errorf("daemon unit:\n%s\nwant:\n%s", d, wantD)
	}
	if w != wantW {
		t.Errorf("watchdog service:\n%s\nwant:\n%s", w, wantW)
	}
	if tm != wantT {
		t.Errorf("watchdog timer:\n%s\nwant:\n%s", tm, wantT)
	}
	for _, want := range []string{"KillMode=process", "OnFailure=cue-watchdog.service", "EnvironmentFile=-"} {
		if !strings.Contains(d, want) {
			t.Errorf("daemon unit has no %q", want)
		}
	}
	if !strings.Contains(w, "SuccessExitStatus=1") {
		t.Error("watchdog service has no SuccessExitStatus=1")
	}
}

func TestSystemdUnitsWithoutCueVariables(t *testing.T) {
	d, _, _, err := systemdUnits("/bin/cue", map[string]string{"PATH": "/usr/bin", "HOME": "/home/a"}, "/home/a/.config/cue/daemon.env")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d, `Environment="PATH=/usr/bin" "HOME=/home/a"`+"\n") {
		t.Errorf("environment line:\n%s", d)
	}
	if strings.Contains(d, "CUE_HOME") || strings.Contains(d, "CUE_CONFIG") {
		t.Errorf("the unit names a variable that was not set:\n%s", d)
	}
}

func TestSystemdUnitsRefusesControlCharacters(t *testing.T) {
	for _, bad := range []string{"a\nb", "a\rb", "a\x00b"} {
		if _, _, _, err := systemdUnits("/bin/cue", map[string]string{"HOME": bad}, "/e"); err == nil {
			t.Errorf("env value %q was accepted", bad)
		}
		if _, _, _, err := systemdUnits(bad, map[string]string{"HOME": "/h"}, "/e"); err == nil {
			t.Errorf("binary %q was accepted", bad)
		}
		if _, _, _, err := systemdUnits("/bin/cue", map[string]string{"HOME": "/h"}, bad); err == nil {
			t.Errorf("env file %q was accepted", bad)
		}
	}
}

// TestLaunchdPlists checks the rendered plists against the text that cue daemon install
// wrote before the service code moved behind build tags.
func TestLaunchdPlists(t *testing.T) {
	env := map[string]string{
		"CUE_CONFIG": "/tmp/c>fg",
		"PATH":       "/usr/bin:/a&b",
		"HOME":       "/Users/a b",
		"CUE_HOME":   "/tmp/h<me",
	}
	d, w := launchdPlists("/Users/a b/&cue", "/tmp/s&t/launchd.log", env)
	envXML := "<key>PATH</key><string>/usr/bin:/a&amp;b</string>" +
		"<key>HOME</key><string>/Users/a b</string>" +
		"<key>CUE_HOME</key><string>/tmp/h&lt;me</string>" +
		"<key>CUE_CONFIG</key><string>/tmp/c&gt;fg</string>"
	wantD := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.cue.daemon</string>
  <key>ProgramArguments</key><array><string>/Users/a b/&amp;cue</string><string>daemon</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>AbandonProcessGroup</key><true/>
  <key>EnvironmentVariables</key><dict>` + envXML + `</dict>
  <key>StandardOutPath</key><string>/tmp/s&amp;t/launchd.log</string>
  <key>StandardErrorPath</key><string>/tmp/s&amp;t/launchd.log</string>
</dict></plist>
`
	wantW := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.cue.watchdog</string>
  <key>ProgramArguments</key><array><string>/Users/a b/&amp;cue</string><string>watchdog</string></array>
  <key>StartInterval</key><integer>300</integer>
  <key>EnvironmentVariables</key><dict>` + envXML + `</dict>
</dict></plist>
`
	if d != wantD {
		t.Errorf("daemon plist:\n%s\nwant:\n%s", d, wantD)
	}
	if w != wantW {
		t.Errorf("watchdog plist:\n%s\nwant:\n%s", w, wantW)
	}
}

func TestSortedEnv(t *testing.T) {
	got := sortedEnv(map[string]string{"Z": "1", "HOME": "h", "A": "2", "PATH": "p"})
	want := []string{"PATH", "HOME", "A", "Z"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
