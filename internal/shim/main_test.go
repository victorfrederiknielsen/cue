package shim

import (
	"os"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for other processes: with CUE_SHIM_TEST_SLEEP it
// sleeps (a stand-in for cue exec or cue hook), and with CUE_SHIM_TEST_RUN it is the shim
// of the run folder that the variable names.
func TestMain(m *testing.M) {
	if os.Getenv("CUE_SHIM_TEST_SLEEP") != "" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	if dir := os.Getenv("CUE_SHIM_TEST_RUN"); dir != "" {
		if g := os.Getenv("CUE_SHIM_TEST_REAP_GRACE"); g != "" {
			reapGrace, _ = time.ParseDuration(g)
		}
		os.Exit(Run(dir, nil))
	}
	os.Exit(m.Run())
}
