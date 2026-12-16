package daemon

import (
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// Finding J5: the condition lifecycle stops a job, also for cue run. The job keeps no item.
func TestRunNowRefusesAJobStoppedByItsLifecycle(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	t.Setenv("CUE_HOME", t.TempDir())
	d := testDaemon(t, config.Config{MaxRuns: 4, MaxGates: 2}, testJob("a", 1, 50, "normal"))
	if err := d.Store.SetPaused("a", false); err != nil {
		t.Fatal(err)
	}
	if err := d.Store.SetCondition("a", "lifecycle", "lifecycle:flow is broken"); err != nil {
		t.Fatal(err)
	}
	for _, once := range []bool{false, true} {
		_, err := d.RunNow("a", nil, true, false, once)
		if err == nil || !strings.Contains(err.Error(), "job a is stopped by its lifecycle: lifecycle:flow is broken") {
			t.Fatalf("once=%v: err = %v", once, err)
		}
	}
	items, err := d.Store.Items("a", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("%d items", len(items))
	}
}
