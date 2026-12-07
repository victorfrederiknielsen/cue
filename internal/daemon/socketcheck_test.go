package daemon

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

func TestCheckSocketPathsShortHomePasses(t *testing.T) {
	t.Setenv("CUE_HOME", "/tmp/cue-h")
	if err := CheckSocketPaths(); err != nil {
		t.Fatal(err)
	}
}

// homeWithSockLen returns a CUE_HOME that makes the longest socket path n bytes long.
func homeWithSockLen(t *testing.T, n int) string {
	t.Helper()
	t.Setenv("CUE_HOME", "/tmp/x")
	base := len(protocol.ReportSock(paths.RunDir("rzzzzz")))
	pad := n - base
	if pad < 0 {
		t.Fatalf("the base path is already %d bytes", base)
	}
	return "/tmp/x" + strings.Repeat("y", pad)
}

func TestCheckSocketPathsLimit(t *testing.T) {
	// A path one byte under the limit passes.
	t.Setenv("CUE_HOME", homeWithSockLen(t, sockPathMax-1))
	if got := len(protocol.ReportSock(paths.RunDir("rzzzzz"))); got != sockPathMax-1 {
		t.Fatalf("path length = %d", got)
	}
	if err := CheckSocketPaths(); err != nil {
		t.Fatalf("one byte under the limit: %v", err)
	}
	// A path at the limit fails, and the error names the limit, the length, and CUE_HOME.
	t.Setenv("CUE_HOME", homeWithSockLen(t, sockPathMax))
	err := CheckSocketPaths()
	if err == nil {
		t.Fatal("a path at the limit passed")
	}
	for _, w := range []string{strconv.Itoa(sockPathMax), "CUE_HOME", platformName, "report.sock"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not hold %q", err, w)
		}
	}
	if !strings.Contains(err.Error(), filepath.Join("runs", "rzzzzz")) {
		t.Errorf("error %q does not hold the path", err)
	}
}
