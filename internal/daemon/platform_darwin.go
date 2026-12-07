package daemon

import (
	"log"
	"os"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// alertPrefix starts the log line of an alert. macOS has no priority prefix.
const alertPrefix = ""

// cwdHint is the end of the condition text for a cwd that the daemon cannot read.
const cwdHint = " (launchd agents cannot read ~/Documents; move the cwd or give cue Full Disk Access)"

// sockPathMax is the size of sun_path on macOS, with its terminating NUL byte.
const sockPathMax = 104

// platformName names the platform in the socket path error.
const platformName = "macOS"

// AlertPrefix returns the text that starts the log line of an alert.
func AlertPrefix() string { return alertPrefix }

// LogTarget says where the daemon writes its log.
func LogTarget() string { return paths.DaemonLog() }

// openLog opens daemon.log and returns a logger that appends to it.
func openLog() (*log.Logger, error) {
	lf, err := os.OpenFile(paths.DaemonLog(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return log.New(lf, "", log.LstdFlags), nil
}
