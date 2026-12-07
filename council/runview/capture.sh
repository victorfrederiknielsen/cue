#!/bin/zsh
# Captures the Run view cases against the Run view fixture: council/runview/capture.sh <round>
# Start the fixture first: test/runview-fixture.sh
set -eu
cd ${0:A:h}/../..
export CUE_HOME=/tmp/cue-runview/s CUE_CONFIG=/tmp/cue-runview/c
newest() { bin/cue runs | awk -v j="$1" -v k="$2" '$2 == j && $3 == k {print substr($1, 5); exit}' }
F=$(mktemp)
cat > $F <<FLOW
size 110 32
run $(newest qa-long run)
shot 01-long-message-110x32
size 80 24
shot 02-long-message-80x24
key j
key j
key j
key j
key j
shot 02b-long-message-80x24-scrolled
size 160 44
run $(newest qa-long run)
shot 03-long-message-160x44
size 110 32
run $(newest qa-long run)
key tab
shot 03b-tools-110x32
key j
key j
shot 03c-tools-second-refusal
run $(newest qa-stream run)
shot 04-streaming
wait 5000
shot 05-streaming-5s-later
key tab
shot 05b-streaming-tools
key k
key k
key k
wait 5000
shot 05c-streaming-tools-held
key /
type refused
key enter
shot 05d-streaming-tools-filter-refused
run $(newest guarded run)
shot 06-guard-refusals
key tab
shot 06b-guard-refusals-tools
run $(newest ask-open run)
shot 07-needs-you
run $(newest broken run)
shot 08-failed
run $(newest ask reply)
shot 09-reply
size 80 24
run $(newest qa-stream run)
shot 10-streaming-80x24
key tab
shot 10b-tools-80x24
FLOW
cp $F council/runview/flows-round-$1.txt
CUE_DRIVE_SCRIPT=$F CUE_DRIVE_OUT=$PWD/council/runview/shots/round-$1 \
  go test ./internal/tui -run TestDrive -count=1 >/dev/null
rm -f $F
ls council/runview/shots/round-$1 | grep -c '\.txt$'
