package daemon

import (
	"fmt"
	"os"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// CheckSocketPaths checks the longest Unix socket paths that cue creates: the report and
// guard sockets of a run, and the control socket. A path of sockPathMax bytes or more does
// not fit in sun_path, which holds a terminating NUL byte.
func CheckSocketPaths() error {
	run := paths.RunDir("rzzzzz")
	for _, p := range []string{protocol.ReportSock(run), protocol.GuardSock(run), paths.ControlSocket()} {
		if len(p) >= sockPathMax {
			return fmt.Errorf("The longest socket path is %d bytes: %s. The limit on %s is %d bytes. "+
				"Set CUE_HOME to a shorter folder and run cue daemon install again.",
				len(p), p, platformName, sockPathMax)
		}
	}
	return nil
}

// removeGuardSock removes the guard socket of a run, which is next to the run folder. The
// shim removes it when it exits; a shim that was killed leaves it.
func removeGuardSock(runDir string) { os.Remove(protocol.GuardSock(runDir)) }
