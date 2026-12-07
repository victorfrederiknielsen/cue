package version

import (
	"runtime/debug"
	"testing"
)

func TestDev(t *testing.T) {
	cases := []struct {
		name string
		in   []debug.BuildSetting
		want string
	}{
		{"no vcs", nil, "dev"},
		{"clean", []debug.BuildSetting{{Key: "vcs.revision", Value: "063b25a6e1f0aabbccdd"}, {Key: "vcs.modified", Value: "false"}}, "dev (063b25a6e1f0)"},
		{"modified", []debug.BuildSetting{{Key: "vcs.revision", Value: "063b25a6e1f0aabbccdd"}, {Key: "vcs.modified", Value: "true"}}, "dev (063b25a6e1f0, modified)"},
		{"short revision", []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}, "dev (abc)"},
	}
	for _, c := range cases {
		if got := dev(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStampedVersionWins(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	Version = "v0.2.0"
	if got := String(); got != "v0.2.0" {
		t.Fatalf("got %q", got)
	}
	if !Same("v0.2.0") || Same("v0.1.0") || Same("") {
		t.Fatal("Same compares the wrong way")
	}
}
