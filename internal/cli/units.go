package cli

import (
	"fmt"
	"sort"
	"strings"
)

// The launchd labels of the daemon and the watchdog.
const (
	daemonLabel   = "com.cue.daemon"
	watchdogLabel = "com.cue.watchdog"
)

func xmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// envOrder is the order of the known service variables; other variables follow by name.
var envOrder = []string{"PATH", "HOME", "CUE_HOME", "CUE_CONFIG"}

// sortedEnv returns the keys of env in envOrder, then the other keys by name.
func sortedEnv(env map[string]string) []string {
	var keys, rest []string
	known := map[string]bool{}
	for _, k := range envOrder {
		known[k] = true
		if _, ok := env[k]; ok {
			keys = append(keys, k)
		}
	}
	for k := range env {
		if !known[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

// unitQuote wraps s in double quotes and escapes it for a systemd unit line. A backslash, a
// double quote, and % are escaped. In ExecStart=, $ is escaped too, because systemd
// expands $VAR there.
func unitQuote(s string, exec bool) string {
	pairs := []string{`\`, `\\`, `"`, `\"`, "%", "%%"}
	if exec {
		pairs = append(pairs, "$", "$$")
	}
	return `"` + strings.NewReplacer(pairs...).Replace(s) + `"`
}

// unitSafe returns an error for a value that cannot go in a unit line.
func unitSafe(what, s string) error {
	if strings.ContainsAny(s, "\n\r\x00") {
		return fmt.Errorf("%s holds a newline, a carriage return, or a NUL byte, and cannot go in a systemd unit file: %q", what, s)
	}
	return nil
}

// systemdUnits renders the three systemd user unit files: the daemon service, the
// watchdog service, and the watchdog timer. bin is the installed binary and envFile the
// optional file of extra variables.
func systemdUnits(bin string, env map[string]string, envFile string) (daemon, watchdogService, watchdogTimer string, err error) {
	if err = unitSafe("the binary path", bin); err != nil {
		return
	}
	if err = unitSafe("the environment file path", envFile); err != nil {
		return
	}
	var words []string
	for _, k := range sortedEnv(env) {
		if err = unitSafe("the value of "+k, env[k]); err != nil {
			return
		}
		words = append(words, unitQuote(k+"="+env[k], false))
	}
	envLine := ""
	if len(words) > 0 {
		envLine = "Environment=" + strings.Join(words, " ") + "\n"
	}
	envFileLine := "EnvironmentFile=-" + strings.ReplaceAll(envFile, "%", "%%") + "\n"
	daemon = "[Unit]\n" +
		"Description=cue daemon\n" +
		"StartLimitIntervalSec=300\n" +
		"StartLimitBurst=5\n" +
		"OnFailure=cue-watchdog.service\n" +
		"\n[Service]\n" +
		"ExecStart=" + unitQuote(bin, true) + " daemon\n" +
		"Restart=always\n" +
		"RestartSec=5\n" +
		"KillMode=process\n" +
		envLine + envFileLine +
		"\n[Install]\n" +
		"WantedBy=default.target\n"
	watchdogService = "[Unit]\n" +
		"Description=cue watchdog\n" +
		"\n[Service]\n" +
		"Type=oneshot\n" +
		"ExecStart=" + unitQuote(bin, true) + " watchdog\n" +
		"SuccessExitStatus=1\n" +
		envLine + envFileLine
	watchdogTimer = "[Unit]\n" +
		"Description=cue watchdog timer\n" +
		"\n[Timer]\n" +
		"OnBootSec=5min\n" +
		"OnUnitActiveSec=5min\n" +
		"\n[Install]\n" +
		"WantedBy=timers.target\n"
	return daemon, watchdogService, watchdogTimer, nil
}

// launchdPlists renders the launchd agent files of the daemon and the watchdog. bin is the
// installed binary, logPath the file for the daemon's stdout and stderr.
func launchdPlists(bin, logPath string, env map[string]string) (daemonPlist, watchdogPlist string) {
	envXML := ""
	for _, k := range sortedEnv(env) {
		envXML += fmt.Sprintf("<key>%s</key><string>%s</string>", k, xmlEsc(env[k]))
	}
	daemonPlist = fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>daemon</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>AbandonProcessGroup</key><true/>
  <key>EnvironmentVariables</key><dict>%s</dict>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, daemonLabel, xmlEsc(bin), envXML, xmlEsc(logPath), xmlEsc(logPath))
	watchdogPlist = fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>watchdog</string></array>
  <key>StartInterval</key><integer>300</integer>
  <key>EnvironmentVariables</key><dict>%s</dict>
</dict></plist>
`, watchdogLabel, xmlEsc(bin), envXML)
	return daemonPlist, watchdogPlist
}
