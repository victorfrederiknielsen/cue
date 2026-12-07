#!/bin/zsh
# Captures the stats flows and the stats CLI against the sample daemon: council/stats/capture.sh <round>
# Start the sample daemon first: council/stats/sample.sh
set -eu
cd ${0:A:h}/../..
export CUE_HOME=/tmp/cue-stats-sample/s CUE_CONFIG=/tmp/cue-stats-sample/c
O=$PWD/council/stats/shots/round-$1
rm -rf $O; mkdir -p $O
CUE_DRIVE_SCRIPT=$PWD/council/stats/flows.txt CUE_DRIVE_OUT=$O go test ./internal/tui -run TestDrive -count=1 >/dev/null
go build -o bin/cue ./cmd/cue
cli() { local name=$1; shift; { print -r -- "\$ cue stats $*"; bin/cue stats "$@" } > $O/cli-$name.txt 2>&1 }
cli 1-summary
cli 2-by-run --by run
cli 3-by-run-wide --by run --wide --since 7d
cli 4-by-item job:board-build --by item
cli 5-by-day --by day --since 14d
cli 6-item item:card:0002 --by run
cli 7-json --by item --json
cli 8-csv --by job --csv
for f in $O/cli-*.txt; do head -40 $f > $f.tmp && mv $f.tmp $f; done
ls $O | grep -c '\.txt$'
