package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"github.com/victorfrederiknielsen/cue/internal/version"
)

func cmdVersion(asJSON bool) int {
	if asJSON {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
			"version": version.String(), "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH})
		return 0
	}
	fmt.Printf("cue %s (%s, %s/%s)\n", version.String(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return 0
}

// daemonVersion compares the version that the daemon reports in /status with this binary.
// A daemon that runs another build needs cue daemon install, or a restart.
func daemonVersion(status map[string]any) (bool, string, string) {
	d, _ := status["version"].(string)
	if version.Same(d) {
		return true, "version", d
	}
	if d == "" {
		d = "unknown"
	}
	return false, "version", fmt.Sprintf("the daemon runs %s and this binary is %s; run cue daemon install", d, version.String())
}
