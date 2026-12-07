package job

import (
	"strings"
	"testing"
)

// A file of a newer format says so, in place of a yaml error about its first unknown key.
func TestLifecycleVersionAboveTwoNeedsANewerCue(t *testing.T) {
	const stages = "stages:\n  - {job: a, approve: merge}\n"
	cases := []struct {
		name, body, want string
		yamlError        bool
	}{
		{"version 3 with an unknown key", "version: 3\nname: flow\nfuture: 1\n" + stages, "version 3 needs a newer cue (this cue reads 1 and 2)", false},
		{"version 3 with no unknown key", "version: 3\nname: flow\n" + stages, "version must be 1 or 2", false},
		{"version 1 with an unknown key", "version: 1\nname: flow\nfuture: 1\n" + stages, "field future not found", true},
	}
	for _, c := range cases {
		_, err := LoadLifecycleBytes("flow.lifecycle.yaml", []byte(c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.want)
			continue
		}
		if !c.yamlError && strings.Contains(err.Error(), "not found") {
			t.Errorf("%s: the yaml error stays: %v", c.name, err)
		}
	}
}
