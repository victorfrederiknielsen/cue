package daemon

import (
	"fmt"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// CheckSocketPaths checks the longest Unix socket path that cue creates: the report
// socket of a run, and the control socket. A path of sockPathMax bytes or more does not
// fit in sun_path, which holds a terminating NUL byte.
func CheckSocketPaths() error {
	for _, p := range []string{protocol.ReportSock(paths.RunDir("rzzzzz")), paths.ControlSocket()} {
		if len(p) >= sockPathMax {
			return fmt.Errorf("The longest socket path is %d bytes: %s. The limit on %s is %d bytes. "+
				"Set CUE_HOME to a shorter folder and run cue daemon install again.",
				len(p), p, platformName, sockPathMax)
		}
	}
	return nil
}
