package runrec

import "testing"

func TestCallHead(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"   ":                    "",
		"curl https://x":         "curl",
		"git commit -m x":        "git commit",
		"git -C dir status":      "git",
		"go build ./...":         "go build",
		"gh pr view 3":           "gh pr",
		"/usr/bin/env FOO=1 cmd": "/usr/bin/env",
		"ls":                     "ls",
	} {
		if got := CallHead(in); got != want {
			t.Errorf("CallHead(%q) = %q, want %q", in, got, want)
		}
	}
}
