#!/bin/bash
# Builds the cue binary the way the release builds it. CI and the release both call it.
# Usage: test/build.sh <output file> [version]
# Run it from the repository root. GOOS and GOARCH in the environment select the target.
# The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu
out=${1:?usage: test/build.sh <output file> [version]}
version=${2:-}
flags="-s -w"
if [ -n "$version" ]; then
  flags="$flags -X github.com/victorfrederiknielsen/cue/internal/version.Version=$version"
fi
CGO_ENABLED=0 go build -trimpath -ldflags "$flags" -o "$out" ./cmd/cue
