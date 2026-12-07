#!/bin/zsh
# Captures the council flows against the sample daemon: council/capture.sh <round>
set -eu
cd ${0:A:h}/..
export CUE_HOME=/tmp/cue-council/s CUE_CONFIG=/tmp/cue-council/c
CUE_DRIVE_SCRIPT=$PWD/council/flows.txt CUE_DRIVE_OUT=$PWD/council/shots/round-$1 \
  go test ./internal/tui -run TestDrive -count=1 >/dev/null
ls council/shots/round-$1 | grep -c '\.txt$'
