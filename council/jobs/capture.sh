#!/bin/zsh
# Captures the Jobs view cases against the Jobs fixture: council/jobs/capture.sh <round> [flows]
# Start the fixture first: test/jobs-fixture.sh. A round's flows are council/jobs/flows-<round>.txt
# unless a file is given.
set -eu
cd ${0:A:h}/../..
export CUE_HOME=/tmp/cue-jobs/s CUE_CONFIG=/tmp/cue-jobs/c
F=${2:-council/jobs/flows-$1.txt}
rm -rf council/jobs/shots/round-$1
CUE_DRIVE_SCRIPT=$PWD/$F CUE_DRIVE_OUT=$PWD/council/jobs/shots/round-$1 \
  go test ./internal/tui -run TestDrive -count=1 >/dev/null
ls council/jobs/shots/round-$1 | grep -c '\.txt$'
