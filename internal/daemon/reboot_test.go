package daemon

import (
	"database/sql"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func TestRebooted(t *testing.T) {
	cases := []struct {
		prev, now string
		want      bool
	}{
		{"", "id", false},
		{"id", "id", false},
		{"id", "other", true},
		{"id", "", false},
	}
	for _, c := range cases {
		if got := rebooted(c.prev, c.now); got != c.want {
			t.Errorf("rebooted(%q, %q) = %v, want %v", c.prev, c.now, got, c.want)
		}
	}
}

func TestCheckReboot(t *testing.T) {
	t.Setenv("CUE_HOME", t.TempDir())
	t.Setenv("CUE_NO_NOTIFY", "1")
	for _, c := range []struct {
		name, stored string
		lost         bool
	}{
		{"same boot", "boot-a", false},
		{"other boot", "boot-b", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			old := bootID
			bootID = func() string { return "boot-a" }
			t.Cleanup(func() { bootID = old })
			d := testDaemon(t, config.Config{})
			if err := d.Store.Tx(func(tx *sql.Tx) error {
				return store.InsertRun(tx, store.Run{ID: "r1", Job: "j", Key: "k", Kind: store.KindRun})
			}); err != nil {
				t.Fatal(err)
			}
			d.Store.SetMeta("boot_time", c.stored)
			d.checkReboot()
			r, err := d.Store.Run("r1")
			if err != nil {
				t.Fatal(err)
			}
			if c.lost {
				if r.Status != store.RunCanceled || r.Reason != "the machine rebooted" {
					t.Fatalf("run = %s %q, want canceled with the reboot reason", r.Status, r.Reason)
				}
			} else if r.Status != store.RunRunning {
				t.Fatalf("run = %s %q, want running", r.Status, r.Reason)
			}
			if got := d.Store.GetMeta("boot_time"); got != "boot-a" {
				t.Fatalf("boot_time = %q, want boot-a", got)
			}
		})
	}
}
