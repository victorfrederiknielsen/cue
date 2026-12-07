// Package kit holds the TypeScript gate kit that `cue gate init` writes next to a gate.
package kit

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
)

// Version is the kit version that this cue writes. MinVersion is the oldest kit whose
// gates this cue runs.
const (
	Version    = 12
	MinVersion = 4
)

//go:embed gate.ts github.ts output.ts run.ts template.ts
var files embed.FS

// Files returns the kit files that go to <gate dir>/.cue/.
func Files() map[string][]byte {
	out := map[string][]byte{}
	for _, n := range []string{"gate.ts", "github.ts", "output.ts", "run.ts"} {
		b, _ := files.ReadFile(n)
		out[n] = b
	}
	return out
}

// Template is the gate file that `cue gate init` writes when the file does not exist.
func Template() []byte {
	b, _ := files.ReadFile("template.ts")
	return b
}

// Sum returns the hex SHA-256 of b.
func Sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
