#!/bin/zsh
# Opens the TUI on a sample daemon with jobs, runs and items in every state, to browse.
# The sample daemon keeps running after you quit; "test/demo.sh stop" stops it.
# It never touches your own daemon: it uses its own CUE_HOME and CUE_CONFIG.
set -u
cd ${0:A:h}/..
E=/tmp/cue-demo
. test/sample-lib.sh
sample_folder $E || exit 1
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
if [ "${1:-}" = stop ]; then
  stop_sample $E
  pkill -f "$E/w/skill.sh" 2>/dev/null
  print "stopped the sample daemon"; exit 0
fi
CUE=$PWD/bin/cue
[ -x $CUE ] || go build -o bin/cue ./cmd/cue
if [ "${1:-}" != open ] || ! $CUE jobs >/dev/null 2>&1; then
  pkill -f "$E/w/skill.sh" 2>/dev/null
  print "starting the sample daemon in $E …"
  E=$E CUE=$CUE test/council-fixture.sh >/dev/null || exit 1
  PATH=$(dirname $CUE):$PATH
  job() { # name gate-arg trigger timeout
  cat > $E/c/jobs/$1.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger: { every: $3 }
gate:
  command: [$E/w/gate.sh, $2]
  timeout: 10s
limit:
  max_attempts: 2
  timeout: $4
EOF
  }
  # A job that is running now, and one whose run timed out after it started an item.
  job watch-deploys deploys 30m 30m
  job nightly-backfill backfill 1h 6s
  print -n '{"id":"deploy:web@v2.41.0-slow","title":"Roll out web v2.41.0"}' > $E/w/items.deploys
  print -n '1 new deploy' > $E/w/summary.deploys
  print -n '{"id":"backfill:2026-11-03-slow","title":"Backfill usage for 3 Nov"}' > $E/w/items.backfill
  print -n '1 day to backfill' > $E/w/summary.backfill
  # More pull requests: a run with two questions, and done work to scroll through.
  print -n '{"id":"pr:acme/web#1210:opened-ask","title":"Move billing to the new API"},{"id":"pr:acme/web#1211:opened-ask","title":"Drop the legacy login page"},{"id":"pr:acme/web#1204:opened","title":"Fix flaky checkout test"},{"id":"pr:acme/web#1205:opened","title":"Upgrade React to 19"},{"id":"pr:acme/api#91:opened","title":"Add request IDs to logs"},{"id":"pr:acme/api#92:opened","title":"Cache the pricing table"},{"id":"pr:acme/api#93:opened-fail","title":"WIP: new rate limiter"}' > $E/w/items.prs
  print -n '7 new pull requests' > $E/w/summary.prs
  sleep 1
  for j in watch-deploys nightly-backfill; do $CUE resume job:$j >/dev/null; done
  $CUE run job:review-prs >/dev/null 2>&1
  print "waiting for the runs to settle …"
  sleep 14
fi
exec $CUE
