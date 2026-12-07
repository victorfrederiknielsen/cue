//go:build darwin

package harness

import (
	"reflect"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func TestSystemTLSIsOffByDefault(t *testing.T) {
	sb := sandboxOf(t, job.Policy{Hosts: []string{"api.github.com"}})
	if _, ok := sb["enableWeakerNetworkIsolation"]; ok {
		t.Fatalf("the trust service is open without policy.system_tls: %v", sb)
	}
}

// policy.system_tls opens only the trust service: the sandbox stays on, the network
// allowlist and the filesystem and credential rules are the same as without it.
func TestSystemTLSOpensOnlyTheTrustService(t *testing.T) {
	pol := job.Policy{Hosts: []string{"api.github.com"}, Write: []string{"/tmp/w/**"}, Env: []string{"GH_TOKEN"}}
	off := sandboxOf(t, pol)
	pol.SystemTLS = true
	on := sandboxOf(t, pol)
	if on["enableWeakerNetworkIsolation"] != true {
		t.Fatalf("sandbox = %v", on)
	}
	for _, k := range []string{"enabled", "failIfUnavailable", "autoAllowBashIfSandboxed", "allowUnsandboxedCommands"} {
		if on[k] != off[k] {
			t.Fatalf("%s changed: %v to %v", k, off[k], on[k])
		}
	}
	if on["allowUnsandboxedCommands"] != false || on["enabled"] != true {
		t.Fatalf("the sandbox is weaker than it should be: %v", on)
	}
	onNet, offNet := on["network"].(map[string]any), off["network"].(map[string]any)
	if !reflect.DeepEqual(onNet["allowedDomains"], []string{"api.github.com"}) || !reflect.DeepEqual(onNet, offNet) {
		t.Fatalf("network changed: %v to %v", offNet, onNet)
	}
	if _, ok := onNet["allowMachLookup"]; ok {
		t.Fatalf("other services are open: %v", onNet)
	}
	if !reflect.DeepEqual(on["filesystem"], off["filesystem"]) || !reflect.DeepEqual(on["credentials"], off["credentials"]) {
		t.Fatal("the filesystem or credential rules changed")
	}
}
