package daemon

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// counting is a secret command that prints tok-<n>, where n counts its runs.
func counting(t *testing.T, cache time.Duration) (config.SecretSource, func() int) {
	f := filepath.Join(t.TempDir(), "n")
	src := config.SecretSource{Command: []string{"/bin/sh", "-c",
		`echo x >> "$0"; printf 'tok-%s' "$(wc -l < "$0" | tr -d ' ')"`, f}, Cache: job.Duration(cache)}
	return src, func() int {
		b, _ := os.ReadFile(f)
		return strings.Count(string(b), "x")
	}
}

func TestSecretCommandRunsAtEveryCallWithoutCache(t *testing.T) {
	src, runs := counting(t, 0)
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"T": src}})
	d.Env = []string{"PATH=/usr/bin:/bin"}
	a, _ := d.Secret("T")
	b, err := d.Secret("T")
	if err != nil || a != "tok-1" || b != "tok-2" || runs() != 2 {
		t.Fatalf("values %q %q, runs %d, err %v", a, b, runs(), err)
	}
}

func TestSecretCommandGetsBusVariables(t *testing.T) {
	src := config.SecretSource{Command: []string{"/bin/sh", "-c", `printf '%s' "$DBUS_SESSION_BUS_ADDRESS"`}}
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"T": src}})
	d.Env = []string{"PATH=/usr/bin:/bin", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1/bus"}
	v, err := d.Secret("T")
	if err != nil || v != "unix:path=/run/user/1/bus" {
		t.Fatalf("value %q, err %v", v, err)
	}
}

func TestSecretCommandCache(t *testing.T) {
	src, runs := counting(t, time.Hour)
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"T": src}})
	d.Env = []string{"PATH=/usr/bin:/bin"}
	a, _ := d.Secret("T")
	b, _ := d.Secret("T")
	if a != "tok-1" || b != "tok-1" || runs() != 1 {
		t.Fatalf("values %q %q, runs %d", a, b, runs())
	}
	// The expiry has no monotonic reading, so time asleep counts: on macOS the monotonic
	// clock stops during sleep. Time.String shows a monotonic reading as "m=".
	d.secretMu.Lock()
	until := d.secretCache["T"].until
	d.secretMu.Unlock()
	if strings.Contains(until.String(), "m=") {
		t.Fatalf("the expiry %s has a monotonic reading", until)
	}
	// A changed source does not reuse the cached value.
	src.Command = append(src.Command, "extra")
	d.mutateCfg(func(c *config.Config) { c.Secrets["T"] = src })
	if c, _ := d.Secret("T"); c != "tok-2" {
		t.Fatalf("after a config change: %q", c)
	}
	// An expired value runs the command again.
	d.secretMu.Lock()
	e := d.secretCache["T"]
	e.until = time.Now().Add(-time.Second)
	d.secretCache["T"] = e
	d.secretMu.Unlock()
	if c, _ := d.Secret("T"); c != "tok-3" {
		t.Fatalf("after expiry: %q", c)
	}
}

func TestSecretCommandFailureIsNotCached(t *testing.T) {
	f := filepath.Join(t.TempDir(), "ok")
	src := config.SecretSource{Command: []string{"/bin/sh", "-c", `test -f "$0" && echo tok`, f}, Cache: job.Duration(time.Hour)}
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"T": src}})
	d.Env = []string{"PATH=/usr/bin:/bin"}
	if _, err := d.Secret("T"); err == nil {
		t.Fatal("a failed command gave a value")
	}
	os.WriteFile(f, nil, 0o600)
	if v, err := d.Secret("T"); err != nil || v != "tok" {
		t.Fatalf("value %q, err %v", v, err)
	}
}

func TestSecretCommandOutputIsNotLogged(t *testing.T) {
	buf := &syncBuffer{}
	ok := config.SecretSource{Command: []string{"/bin/sh", "-c", `printf 'MARKER-OUT'; echo MARKER-ERR >&2`}}
	bad := config.SecretSource{Command: []string{"/bin/sh", "-c", `printf 'MARKER-OUT'; echo MARKER-ERR >&2; exit 1`}}
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"OK": ok, "BAD": bad}})
	d.Log = log.New(buf, "", 0)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	if v, err := d.Secret("OK"); err != nil || v != "MARKER-OUT" {
		t.Fatalf("value %q, err %v", v, err)
	}
	d.Secret("BAD")
	if strings.Contains(buf.String(), "MARKER") {
		t.Fatalf("a secret reached the log: %q", buf.String())
	}
}

func TestSecretsForOneName(t *testing.T) {
	t.Setenv("CUE_TEST_A", "value-a")
	t.Setenv("CUE_TEST_B", "value-b")
	j := testJob("j", 1, 50, "normal")
	j.Policy.Env = []string{"A", "B"}
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{
		"A": {Ref: "env:CUE_TEST_A"}, "B": {Ref: "env:CUE_TEST_B"}, "C": {Ref: "env:CUE_TEST_A"}}}, j)
	if err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "r1", Job: "j", Key: "k", Kind: store.KindRun})
	}); err != nil {
		t.Fatal(err)
	}
	get := func(name string) (int, map[string]string) {
		w := httptest.NewRecorder()
		d.secretsFor(w, "r1", name)
		var out map[string]string
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, out := get(""); code != 200 || len(out) != 2 || out["A"] != "value-a" || out["B"] != "value-b" {
		t.Fatalf("all: %d %v", code, out)
	}
	if code, out := get("B"); code != 200 || len(out) != 1 || out["B"] != "value-b" {
		t.Fatalf("one: %d %v", code, out)
	}
	// C exists in the config, but the job does not name it.
	if code, out := get("C"); code != 400 || out["C"] != "" {
		t.Fatalf("a secret the job does not name: %d %v", code, out)
	}
}

// A grant's error reaches the agent: it does not hold the stderr of the secret command,
// which goes to the daemon log.
func TestSecretsForAGrantKeepsStderrInTheLog(t *testing.T) {
	buf := &syncBuffer{}
	j := testJob("j", 1, 50, "normal")
	j.Policy.Env = []string{"BAD"}
	bad := config.SecretSource{Command: []string{"/bin/sh", "-c", `echo MARKER-ERR >&2; exit 1`}}
	d := testDaemon(t, config.Config{Secrets: map[string]config.SecretSource{"BAD": bad}}, j)
	d.Log = log.New(buf, "", 0)
	d.Env = []string{"PATH=/usr/bin:/bin"}
	if err := d.Store.Tx(func(tx *sql.Tx) error {
		return store.InsertRun(tx, store.Run{ID: "r1", Job: "j", Key: "k", Kind: store.KindRun})
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	d.secretsFor(w, "r1", "BAD")
	if w.Code != 400 || strings.Contains(w.Body.String(), "MARKER") || !strings.Contains(w.Body.String(), "daemon log") {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(buf.String(), "MARKER-ERR") {
		t.Fatalf("the daemon log lacks the error: %q", buf.String())
	}
}
