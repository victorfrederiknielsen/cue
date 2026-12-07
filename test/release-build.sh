#!/bin/bash
# Builds the release archives for a version, and SHA256SUMS. It runs on Linux and on macOS.
# Without targets, it builds the four that a release ships: darwin and linux, each for
# arm64 and amd64. With targets, such as linux-amd64 darwin-arm64, it builds only those.
# Usage: test/release-build.sh v0.1.0 dist [<os>-<arch> ...]
# Run it from the repository root. The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu
usage="usage: test/release-build.sh <version> <dir> [<os>-<arch> ...]"
version=${1:?$usage}
out=${2:?$usage}
shift 2
targets="$*"
[ -n "$targets" ] || targets="darwin-arm64 darwin-amd64 linux-arm64 linux-amd64"
re='^v[0-9]+\.[0-9]+\.[0-9]+'
if ! [[ $version =~ $re ]]; then
  echo "version $version is not v<major>.<minor>.<patch>"
  exit 1
fi
here=$(cd "$(dirname "$0")" && pwd)

rm -rf "$out"
mkdir -p "$out"
for target in $targets; do
  case $target in
    darwin-arm64|darwin-amd64|linux-arm64|linux-amd64) ;;
    *) echo "target $target is not one of darwin-arm64 darwin-amd64 linux-arm64 linux-amd64"; exit 1 ;;
  esac
  os=${target%-*}
  arch=${target#*-}
  name=cue-$version-$target
  mkdir -p "$out/$name"
  GOOS=$os GOARCH=$arch bash "$here/build.sh" "$out/$name/cue" "$version"
  cp README.md LICENSE "$out/$name/"
  # The font atlas inside the binary needs the license of the font (LICENSES/gofont.txt).
  mkdir -p "$out/$name/LICENSES"
  cp LICENSES/gofont.txt "$out/$name/LICENSES/"
  tar -C "$out" -czf "$out/$name.tar.gz" "$name"
  rm -rf "${out:?}/$name"
done
# Each line of SHA256SUMS has the file name with no path.
cd "$out"
if command -v shasum >/dev/null 2>&1; then
  shasum -a 256 *.tar.gz > SHA256SUMS
else
  sha256sum *.tar.gz > SHA256SUMS
fi
echo "built:"
ls -1
