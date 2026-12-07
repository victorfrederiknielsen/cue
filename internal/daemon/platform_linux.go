package daemon

import (
	"log"
	"os"
)

// alertPrefix starts the log line of an alert. systemd reads <4> as the priority warning.
const alertPrefix = "<4>"

// cwdHint is the end of the condition text for a cwd that the daemon cannot read.
const cwdHint = ""

// sockPathMax is the size of sun_path on Linux, with its terminating NUL byte.
const sockPathMax = 108

// platformName names the platform in the socket path error.
const platformName = "Linux"

// AlertPrefix returns the text that starts the log line of an alert.
func AlertPrefix() string { return alertPrefix }

// LogTarget says where the daemon writes its log.
func LogTarget() string { return "stderr" }

// openLog returns a logger on stderr. systemd puts stderr in the journal, which adds the
// time, so the line has no time prefix and a <4> prefix is its first bytes.
func openLog() (*log.Logger, error) {
	return log.New(os.Stderr, "", 0), nil
}
