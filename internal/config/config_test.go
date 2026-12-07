package config

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// webhooks.forward loads with its repo and events. A config without it loads with no entry.
func TestWebhooksForward(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CUE_CONFIG", dir)
	file := filepath.Join(dir, "config.yaml")
	os.WriteFile(file, []byte(`webhooks:
  listen: 127.0.0.1:7460
  forward:
    - repo: owner/name
      events: [push, pull_request, pull_request_review, check_suite]
    - repo: o/other
`), 0o600)
	c := Load()
	w := c.Webhooks
	if w.Listen != "127.0.0.1:7460" || len(w.Forward) != 2 {
		t.Fatalf("webhooks = %+v", w)
	}
	if f := w.Forward[0]; f.Repo != "owner/name" || len(f.Events) != 4 || f.Events[3] != "check_suite" {
		t.Errorf("first entry = %+v", f)
	}
	if f := w.Forward[1]; f.Repo != "o/other" || len(f.Events) != 0 {
		t.Errorf("second entry = %+v", f)
	}

	// An old config has no forward key and loads with no forwarder.
	os.WriteFile(file, []byte("webhooks:\n  listen: 127.0.0.1:7460\n"), 0o600)
	if c := Load(); c.Webhooks.Listen == "" || len(c.Webhooks.Forward) != 0 {
		t.Errorf("old config: %+v", c.Webhooks)
	}
	os.Remove(file)
	if c := Load(); len(c.Webhooks.Forward) != 0 {
		t.Errorf("no config: %+v", c.Webhooks)
	}
}

// An old daemon decodes into a Config without Forward. The key must not make the decode
// fail, because config.Load does not decode strictly.
func TestForwardKeyIsIgnoredByAnOldConfig(t *testing.T) {
	type oldWebhooks struct {
		Listen string `yaml:"listen"`
	}
	var old struct {
		Webhooks oldWebhooks `yaml:"webhooks"`
	}
	err := yaml.Unmarshal([]byte("webhooks:\n  listen: 127.0.0.1:7460\n  forward:\n    - repo: o/r\n"), &old)
	if err != nil || old.Webhooks.Listen != "127.0.0.1:7460" {
		t.Fatalf("old decode: %+v %v", old, err)
	}
}
