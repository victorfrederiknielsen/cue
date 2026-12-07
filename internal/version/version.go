// Package version names the build of the cue binary.
package version

import "runtime/debug"

// Version is set at build time with -ldflags "-X .../internal/version.Version=v0.1.0".
// A build without it is "dev".
var Version = "dev"

// String returns the version, and for a dev build the commit it was built from,
// such as "dev (063b25a6e1f0, modified)".
func String() string {
	if Version != "dev" {
		return Version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	return dev(info.Settings)
}

func dev(settings []debug.BuildSetting) string {
	rev, modified := "", false
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if modified {
		return "dev (" + rev + ", modified)"
	}
	return "dev (" + rev + ")"
}

// Same reports whether a daemon that reports version d runs the same build as this binary.
// An empty d is a daemon from before versions, so it is not the same.
func Same(d string) bool { return d == String() }
