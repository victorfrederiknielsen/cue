#!/bin/bash
# The checks that CI runs on every pull request and every push to main. No model calls.
# Run it from the repository root. It stops at the first check that fails.
# The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu

step() { printf '\n== %s\n' "$1"; }

# The gate tests skip without node. CI must run them, so a missing node is a failure.
command -v node >/dev/null || { echo "node is not in PATH; the gate tests need node 22.6 or later"; exit 1; }

step "gofmt"
unformatted=$(gofmt -l .)
[ -z "$unformatted" ] || { printf 'these files need gofmt:\n%s\n' "$unformatted"; exit 1; }

step "go vet"
go vet ./...
GOOS=darwin go vet ./...

step "build"
# The same command and flags that the release uses (test/build.sh).
bash test/build.sh bin/cue
bin/cue version

step "go test -race"
go test -race ./...

step "shot font atlas"
# internal/shot/font.bin must equal the output of its generator (internal/shot/gen, its own
# module, so go vet skips it). The generator needs golang.org/x/image, so this step needs the
# network. A person generates font.bin first (internal/shot/font.bin.md); without it, say so.
if [ -f internal/shot/font.bin ]; then
  (cd internal/shot/gen && go mod tidy && go run . -check -out ../font.bin)
else
  echo "SKIP: internal/shot/font.bin is not generated yet (see internal/shot/font.bin.md)"
fi

step "release scripts"
R=$(mktemp -d)
trap 'rm -rf "$R"' EXIT
# sumcheck <folder>: checks SHA256SUMS in the folder with the tool that the machine has.
sumcheck() {
  if command -v shasum >/dev/null 2>&1; then
    (cd "$1" && shasum -a 256 -c SHA256SUMS)
  else
    (cd "$1" && sha256sum -c SHA256SUMS)
  fi
}
# release-check: a missing notes file fails, a notes file passes, a bad tag fails.
mkdir -p "$R/notes"
if bash test/release-check.sh v0.0.0 "$R/notes" >/dev/null 2>&1; then
  echo "release-check passed with no notes file"; exit 1
fi
echo "notes" > "$R/notes/v0.0.0.md"
bash test/release-check.sh v0.0.0 "$R/notes"
if bash test/release-check.sh 0.0.0"$R/notes" >/dev/null 2>&1; then
  echo "release-check passed with a tag that has no v"; exit 1
fi
# release-build: the archive for this machine, and one for the other OS, so that the code
# of both OSes compiles. The release builds all four archives (release.yml).
host_os=$(uname -s | tr '[:upper:]' '[:lower:]')
host_arch=$(uname -m)
case $host_arch in aarch64) host_arch=arm64 ;; x86_64) host_arch=amd64 ;; esac
case $host_os in darwin) other=linux-amd64 ;; *) other=darwin-arm64 ;; esac
bash test/release-build.sh v0.0.0 "$R/dist" "$host_os-$host_arch" "$other"
for t in "$host_os-$host_arch" "$other"; do
  [ -f "$R/dist/cue-v0.0.0-$t.tar.gz" ] || { echo "the archive for $t is missing"; exit 1; }
done
[ "$(ls "$R/dist"/*.tar.gz | wc -l | tr -d ' ')" -eq 2 ] || { echo "release-build made more or fewer than two archives"; exit 1; }
if bash test/release-build.sh v0.0.0 "$R/bad" windows-amd64 >/dev/null 2>&1; then
  echo "release-build accepted the target windows-amd64"; exit 1
fi
sumcheck "$R/dist"
tar -xzf "$R/dist/cue-v0.0.0-$host_os-$host_arch.tar.gz" -C "$R"
"$R/cue-v0.0.0-$host_os-$host_arch/cue" version | grep -q 'v0.0.0' || { echo "the host archive does not print v0.0.0"; exit 1; }
[ -f "$R/cue-v0.0.0-$host_os-$host_arch/LICENSES/gofont.txt" ] || { echo "the host archive has no LICENSES/gofont.txt"; exit 1; }
[ -f "$R/cue-v0.0.0-$host_os-$host_arch/LICENSE" ] || { echo "the host archive has no LICENSE"; exit 1; }
# upgrade-check: the old binary is the new binary, so the lists match, with no network.
UPGRADE_FROM=bin/cue bash test/upgrade-check.sh bin/cue
# upgrade-check, the negative case: an old binary that keeps its state in another store
# leaves the new binary with a different state, so the compare must fail.
mkdir -p "$R/fake"
printf '#!/bin/sh\nexec env CUE_HOME=%s/other-store %s/bin/cue "$@"\n' "$R" "$PWD" > "$R/fake/cue"
chmod +x "$R/fake/cue"
if UPGRADE_FROM="$R/fake/cue" bash test/upgrade-check.sh bin/cue > "$R/neg.out" 2>&1; then
  echo "upgrade-check passed with an old binary that has other state"; cat "$R/neg.out"; exit 1
fi
grep -q 'the lists differ' "$R/neg.out" || { echo "upgrade-check failed for another reason:"; cat "$R/neg.out"; exit 1; }
echo "upgrade-check refused the other state, as it must"

step "validate --render (contrib job sources)"
# Every job source in contrib/ renders to the job file that sits beside it. No secret and
# no daemon. The step passes when contrib/ has no *.job.ts. The sources in a testdata
# folder have no job file beside them; a Go test renders those.
find contrib -maxdepth 2 -name '*.job.ts' | sort | while read -r f; do
  bin/cue validate --render "$f"
done

step "e2e (QUICK)"
QUICK=1 test/e2e.sh

step "init e2e"
test/init-e2e.sh

printf '\nall CI checks passed\n'
