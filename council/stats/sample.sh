#!/bin/zsh
# Starts a sample daemon for the stats council: a copy of your cue database and run folders,
# plus six weeks of sample history, with every job paused and no trigger.
#   council/stats/sample.sh         build cue, make the sample, start its daemon
#   council/stats/sample.sh restart start the same sample on a new build
#   council/stats/sample.sh stop    stop the sample daemon
# Your own daemon, database, and jobs are not touched.
set -eu
cd ${0:A:h}/../..
E=/tmp/cue-stats-sample
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
stop() {
  if [ -f $E/daemon.pid ]; then
    kill $(cat $E/daemon.pid) 2>/dev/null || true
    for i in {1..25}; do kill -0 $(cat $E/daemon.pid) 2>/dev/null || break; sleep 0.2; done
    rm -f $E/daemon.pid
  fi
}
start() {
  bin/cue daemon >> $E/daemon.out 2>&1 &
  print $! > $E/daemon.pid
  for i in {1..50}; do bin/cue jobs >/dev/null 2>&1 && break; sleep 0.2; done
}
if [ "${1:-}" = stop ]; then stop; print "stopped the sample daemon"; exit 0; fi
# restart: the same sample on a new build of cue.
if [ "${1:-}" = restart ]; then
  go build -o bin/cue ./cmd/cue; stop; start
  print "sample daemon pid $(cat $E/daemon.pid)"; exit 0
fi

go build -o bin/cue ./cmd/cue
stop
rm -rf $E; mkdir -p $E/s $E/c/jobs $E/w
sqlite3 ~/.local/state/cue/cue.db ".backup $E/s/cue.db"
rsync -a --exclude '*.sock' ~/.local/state/cue/runs/ $E/s/runs/
# A run that is running in your own daemon ends in the copy, so the sample daemon never
# follows its processes.
sqlite3 $E/s/cue.db "UPDATE jobs SET paused=1, next_check=0; DELETE FROM pending_replies; DELETE FROM processes;
  UPDATE runs SET status='canceled', failure='sample', reason='running when the sample was copied', shim_pid=0, ended=started WHERE status='running';"
# Paused copies of the jobs, with a trigger that never fires (31 February), and a harness
# that cannot start Claude Code.
for f in ~/.config/cue/jobs/*.yaml; do
  sed 's/^trigger:.*/trigger: { cron: "0 0 31 2 *" }/' $f > $E/c/jobs/${f:t}
done
print '#!/bin/sh\n[ "$1" = "--version" ] && { echo "2.1.318 (Claude Code)"; exit 0; }\nexit 1' > $E/w/no-claude
chmod +x $E/w/no-claude
print "harnesses:\n  claude-code: { binary: $E/w/no-claude }" > $E/c/config.yaml

# The first start creates the usage table and reads the real runs' usage.
start
for j in $(sqlite3 $E/s/cue.db "SELECT name FROM jobs"); do bin/cue pause job:$j >/dev/null 2>&1 || true; done
sleep 2
stop
python3 council/stats/synth.py $E/s/cue.db
start
for j in $(sqlite3 $E/s/cue.db "SELECT name FROM jobs"); do bin/cue pause job:$j >/dev/null 2>&1 || true; done
print "sample daemon pid $(cat $E/daemon.pid)"
print "export CUE_HOME=$CUE_HOME CUE_CONFIG=$CUE_CONFIG"
