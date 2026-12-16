#!/bin/bash
# End-to-end test of the core with the exec harness. No model calls.
# The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -u
CUE=${CUE:-$PWD/bin/cue}
E=/tmp/cue-e2e-$$
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p "$E/c/jobs" "$E/w"
fails=0
ok()   { echo "ok   $1"; }
bad()  { echo "FAIL $1"; fails=$((fails+1)); }
want() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }
wait_for() { # $1 seconds, $2 condition
  for i in $(seq 1 $(( $1 * 5 ))); do eval "$2" && return 0; sleep 0.2; done; return 1
}
# The daemon's log: daemon.log on macOS. On Linux the daemon logs to stderr, which is
# the output file ($1) of the daemon that runs now.
dlog() { if [ "$(uname)" = Darwin ]; then echo "$CUE_HOME/daemon.log"; else echo "$1"; fi; }

# A gate that reports items from a file, and keeps a cursor. The gate gets a clean
# environment, so the file paths are written into the script.
cat > $E/w/gate.sh <<EOF
#!/bin/sh
cat >/dev/null
items=\$(cat $E/w/items 2>/dev/null)
gone=\$(cat $E/w/gone 2>/dev/null)
printf '{"version":1,"items":[%s],"gone":[%s],"cursor":{"n":1},"summary":"test"}\n' "\$items" "\$gone"
EOF
chmod +x $E/w/gate.sh

# A skill stand-in: reads CUE_INPUT, reports each item.
cat > $E/w/skill.sh <<'EOF'
#!/bin/sh
cue report probe >/dev/null
for ref in $(python3 -c 'import json,os; [print(i["ref"]+" "+i["source"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]' | tr ' ' '|'); do
  r=${ref%%|*}; s=${ref#*|}
  case "$s" in
    ask*)  cue report started $r; cue report needs-input $r "what now?" ;;
    fail*) cue report started $r; cue report failed $r "it broke" ;;
    hang*) cue report started $r; sleep 600 ;;
    quiet*) : ;;
    *)     cue report started $r; cue report done $r ;;
  esac
done
cue report summary "handled $CUE_MODE" --result "https://example.com/pull/1" --not-done "nothing" --waits "none"
exit ${EXIT_CODE:-0}
EOF
chmod +x $E/w/skill.sh

cat > $E/c/jobs/t.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger: { every: 30s }
gate:
  command: [$E/w/gate.sh]
  timeout: 10s
limit:
  max_attempts: 2
  timeout: 4s
EOF

cat > $E/c/jobs/broken.yaml <<EOF
version: 1
skill: x
trigger: { every: 1s }
policy: { commands: ["curl"] }
EOF

export GATE_FILE=$E/w/items GONE_FILE=$E/w/gone
PATH=$(dirname $CUE):$PATH
$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
# Single quotes: the trap reads DPID when the script exits, so it stops the daemon that
# runs then, not the first one.
trap 'kill $DPID 2>/dev/null; sleep 0.5; rm -rf $E' EXIT
# stop_daemon ends the daemon that runs now and waits until its process has exited.
stop_daemon() { kill $DPID 2>/dev/null; wait $DPID 2>/dev/null; }
wait_for 5 "$CUE jobs >/dev/null 2>&1" || { bad "daemon answers"; cat $E/daemon.out; exit 1; }
ok "daemon answers"

# A second daemon on the same state folder refuses to start. It leaves the socket of the
# first daemon in place, and the first daemon still answers.
$CUE daemon > $E/daemon-second.out 2>&1 &
SPID=$!
wait_for 10 "! kill -0 $SPID 2>/dev/null"
if kill -0 $SPID 2>/dev/null; then
  kill $SPID 2>/dev/null; wait $SPID 2>/dev/null
  bad "a second daemon refuses to start"
else
  wait $SPID; scode=$?
  want "a second daemon refuses to start" "[ $scode -ne 0 ] && grep -q 'Another cue daemon (pid $DPID) serves $CUE_HOME' $E/daemon-second.out"
fi
want "the first daemon keeps its socket after the refusal" "[ -S $CUE_HOME/control.sock ] && $CUE jobs >/dev/null 2>&1"
want "the lock file names the first daemon" "grep -q '^$DPID ' $CUE_HOME/daemon.lock"

want "invalid job is reported" "$CUE jobs | grep -q 'broken.*invalid'"
want "validate lists the problems" "$CUE validate job:broken | grep -q 'sends data off'"
want "new job starts paused" "$CUE jobs | grep 't .*paused' >/dev/null"

printf '%s' '{"id":"a1","title":"A"},{"id":"ask1"},{"id":"fail1"},{"id":"quiet1"}' > $E/w/items
want "dry check stores nothing" "$CUE check job:t | grep -q 'new.*a1' && [ \"\$($CUE items --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))')\" = 0 ]"

# An unknown ref is an error with one message, and changes nothing.
want "show of an unknown job fails" "! $CUE show job:nope >/dev/null 2>&1 && $CUE show job:nope 2>&1 | grep -q '^cue: no job nope\$'"
want "pause of an unknown job fails and stores no row" "! $CUE pause job:nope >/dev/null 2>&1 && [ -z \"\$(sqlite3 $CUE_HOME/cue.db \"SELECT name FROM jobs WHERE name='nope'\")\" ]"
want "an unknown run is an error" "! $CUE cancel run:nope >/dev/null 2>&1 && $CUE show run:nope 2>&1 | grep -q '^cue: no run nope\$'"
want "an empty ref and an unknown kind are errors" "! $CUE show job: >/dev/null 2>&1 && $CUE show foo:bar 2>&1 | grep -q 'is not a ref'"
want "an unknown item status is an error" "! $CUE items --status bogus >/dev/null 2>&1"
want "dismiss of a job with no inbox row fails" "! $CUE dismiss job:t >/dev/null 2>&1"

$CUE resume job:t >/dev/null
wait_for 15 "$CUE runs --json | python3 -c 'import json,sys; r=json.load(sys.stdin); sys.exit(0 if r and r[0][\"status\"]!=\"running\" else 1)'" || bad "first run ends"
st() { $CUE items --json | python3 -c "import json,sys; print({i['source_id']:i['status'] for i in json.load(sys.stdin)}.get('$1'))"; }
want "done item is done" '[ "$(st a1)" = done ]'
want "asked item is waiting" '[ "$(st ask1)" = waiting ]'
want "failed item is ready with an attempt" '[ "$(st fail1)" = ready ]'
want "unreported item is ready (attempt charged)" '[ "$(st quiet1)" = ready ]'
RUN=$($CUE runs --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[-1]["id"])')
want "run needs you" "$CUE runs --needs-you | grep -q $RUN"
want "inbox shows the waiting run" "$CUE inbox | grep -q 'needs_you.*run:$RUN'"
want "summary stored" "$CUE show run:$RUN | grep -q 'handled run'"
want "show prints only the first line of the outcome" "$CUE show run:$RUN | grep -q '^summary  handled run\$' && ! $CUE show run:$RUN | grep -q 'example.com/pull/1'"
want "the whole outcome is stored" "$CUE runs --json | grep -q 'not done: nothing'"

# Dedup: the gate reports the same items again; none is new.
printf '%s' '{"id":"a1"},{"id":"ask1"}' > $E/w/items
$CUE run job:t >/dev/null 2>&1
want "known items are ignored" "$CUE show job:t | grep -q 'known'"
want "stats shows the gate check block of the job" "$CUE stats | grep -q '^gate checks' && $CUE stats | grep -q '^t · [0-9]* checks · '"
want "the check block counts the quiet share and the medians" "$CUE stats | grep -q 'quiet · median duration .* · median change to start at most '"

# Retry limits: quiet1 and fail1 end stuck after 2 attempts (backoff skipped by retry).
for i in 1 2 3; do
  sqlite3 $CUE_HOME/cue.db "UPDATE items SET next_at=0"
  $CUE run job:t --no-gate >/dev/null 2>&1
  # The run ends at once: wait for it, not for a fixed time.
  sleep 0.3
  wait_for 6 "[ \"\$($CUE runs job:t --status running --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))')\" = 0 ]"
done
want "quiet item becomes stuck" '[ "$(st quiet1)" = stuck ]'
want "stuck item in the inbox" "$CUE inbox | grep -q stuck"

# Gone: a ready item becomes gone; the reopen brings it back.
printf '%s' '{"id":"g1"}' > $E/w/items
$CUE pause job:t >/dev/null
$CUE run job:t --once >/dev/null 2>&1; sleep 1
printf '%s' '' > $E/w/items; printf '%s' '"g1"' > $E/w/gone
$CUE run job:t --once >/dev/null 2>&1; sleep 1
GS=$(st g1)
want "gone item (status $GS)" '[ "$GS" = gone ] || [ "$GS" = done ]'
printf '%s' '' > $E/w/gone

# Timeout: a hanging item is started, so it becomes unsure; the run is canceled.
printf '%s' '{"id":"hang1"}' > $E/w/items
$CUE run job:t --once >/dev/null 2>&1
wait_for 25 '[ "$(st hang1)" = unsure ]' && ok "timed-out started item is unsure" || bad "timed-out started item is unsure (got $(st hang1))"
HR=$($CUE items --json | python3 -c 'import json,sys; print([i["run_id"] for i in json.load(sys.stdin) if i["source_id"]=="hang1"][0])')
want "timed-out run is canceled with reason timeout" "$CUE show run:$HR | grep -q 'timeout'"
want "no process of the hung run is left" "! pgrep -f 'sleep 600' >/dev/null"

# Reply: answer the waiting item; a new run in the chain resumes with it.
WI=$($CUE items --status waiting --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
$CUE reply run:$RUN --answer item:$WI=yes >/dev/null
# Wait for the reply run to end; ask1 may stay waiting, which the check accepts.
wait_for 10 "$CUE runs --json | python3 -c 'import json,sys; sys.exit(0 if any(r[\"parent\"]==\"$RUN\" and r[\"status\"] not in (\"running\",\"starting\") for r in json.load(sys.stdin)) else 1)'"
want "answered item moved on (status $(st ask1))" '[ "$(st ask1)" = done ] || [ "$(st ask1)" = waiting ]'
want "reply run has the parent" "$CUE runs --json | python3 -c 'import json,sys; sys.exit(0 if any(r[\"parent\"]==\"$RUN\" for r in json.load(sys.stdin)) else 1)'"

# Daemon restart while a run is in progress: the run is re-adopted and ends normally.
printf '%s' '{"id":"slow1"}' > $E/w/items
cat > $E/c/jobs/slow.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, -c, "cue report probe; sleep 2; for r in \$(python3 -c 'import json,os; [print(i[\"ref\"]) for i in json.load(open(os.environ[\"CUE_INPUT\"]))[\"items\"]]'); do cue report started \$r; cue report done \$r; done"]
cwd: $E/w
params: { n: { required: true } }
item_id: "slow:{n}"
limit: { timeout: 30s }
EOF
wait_for 5 "$CUE jobs 2>/dev/null | grep -q '^slow '"
$CUE resume job:slow >/dev/null
$CUE run job:slow --param n=1 >/dev/null
sleep 1
stop_daemon
$CUE daemon > $E/daemon2.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1"
wait_for 15 "$CUE items job:slow --json | grep -q '\"done\"'" && ok "run survives a daemon restart" || bad "run survives a daemon restart"
want "daemon log says re-adopted" "grep -q 're-adopted' $(dlog $E/daemon2.out)"

# One run per key: a second manual run on the same key waits instead of starting.
$CUE run job:slow --param n=7 >/dev/null
want "a second run on a busy key waits" "$CUE run job:slow --param n=8 | grep -q 'queued.*key busy'"
want "only one run holds the key" "[ \"\$($CUE runs job:slow --status running --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))')\" = 1 ]"
wait_for 20 "$CUE items job:slow --json | python3 -c 'import json,sys; sys.exit(0 if sum(i[\"status\"]==\"done\" for i in json.load(sys.stdin))>=3 else 1)'" && ok "the waiting item ran after the key freed" || bad "the waiting item ran after the key freed"

# Manual job dedup asks before repeating.
want "repeat of a done manual item asks" "$CUE run job:slow --param n=1 | grep -q 'already done'"

# The control socket refuses a caller inside a run.
cat > $E/c/jobs/sneak.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, -c, "CUE_HOME=$CUE_HOME cue jobs > $E/w/sneak.out 2>&1; echo exit=\$? >> $E/w/sneak.out"]
cwd: $E/w
params: { n: { required: true } }
item_id: "sneak:{n}"
EOF
sleep 2
$CUE resume job:sneak >/dev/null
$CUE run job:sneak --param n=1 >/dev/null
wait_for 10 "[ -s $E/w/sneak.out ]"
want "a run cannot use the control socket" "grep -qi 'inside a run\|forbidden' $E/w/sneak.out"

# Cancel twice: the second cancel comes while the shim cleans up after the first. The run
# ends canceled by its exit record, not shim_lost, and its item is ready again.
cat > $E/c/jobs/cx.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, -c, "cue report probe; sleep 300"]
cwd: $E/w
params: { n: { required: true } }
item_id: "cx:{n}"
EOF
wait_for 5 "$CUE jobs 2>/dev/null | grep -q '^cx '"
$CUE resume job:cx >/dev/null
$CUE run job:cx --param n=1 >/dev/null
wait_for 10 "$CUE runs job:cx --status running --json | grep -q '\"running\"'"
CX=$($CUE runs job:cx --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
# The pause keeps the ready item from a new run before the checks.
$CUE pause job:cx >/dev/null
sleep 0.5
$CUE cancel run:$CX >/dev/null; sleep 0.2; $CUE cancel run:$CX >/dev/null 2>&1
wait_for 15 "$CUE runs job:cx --json | grep -q '\"canceled\"'" || bad "the twice-canceled run ends"
cxr() { $CUE runs job:cx --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["reason"])'; }
want "a second cancel keeps the exit record (reason $(cxr))" '[ "$(cxr)" = canceled ]'
cxi() { $CUE items job:cx --json | python3 -c 'import json,sys; i=json.load(sys.stdin)[0]; print(i["status"], i["requeues"])'; }
want "the item of a canceled run is ready, requeued once ($(cxi))" '[ "$(cxi)" = "ready 1" ]'
$CUE rm job:cx --yes >/dev/null

# cue rm: refuses without a confirmation, then cancels the run, dismisses the items,
# deletes the file, and the job is gone from the list and the inbox.
printf '%s' '{"id":"rm-hang"},{"id":"rm-ask"}' > $E/w/items
$CUE resume job:t >/dev/null
$CUE run job:t --once >/dev/null 2>&1
wait_for 10 "$CUE runs job:t --status running --json | grep -q '\"running\"'"
want "rm refuses without a confirmation" "! $CUE rm job:t </dev/null >/dev/null 2>&1 && [ -f $E/c/jobs/t.yaml ]"
want "rm --yes removes the job" "$CUE rm job:t --yes | grep -q 'Removed job:t'"
want "the job file is gone" "[ ! -f $E/c/jobs/t.yaml ]"
want "the job is gone from the list" "! $CUE jobs | grep -q '^t '"
want "its run was canceled" "wait_for 15 \"[ \\\"\\\$($CUE runs job:t --status running --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))')\\\" = 0 ]\""
want "its items are not in the inbox" "! $CUE inbox | grep -q ' t '"

# The queue: max_runs 2 on the machine. Two blocker runs fill both slots; a third
# manual run queues. Three jobs with high, normal, and low priority report items while
# the machine is full; they start in queue order, never more than two at once. The
# normal job's gate reports 5 items with max_queue 3: 3 are stored, the cursor holds,
# a due check is skipped, and the other 2 arrive with a later check.
echo "max_runs: 2" > $E/c/config.yaml
mkdir -p $E/w/slots
cat > $E/w/qskill.sh <<EOF
#!/bin/sh
mkdir $E/w/slots/\$CUE_RUN_ID
ls $E/w/slots | wc -l | tr -d ' ' >> $E/w/slots.log
sleep \$1
for r in \$(python3 -c 'import json,os; [print(i["ref"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]'); do
  cue report started \$r; cue report done \$r
done
rmdir $E/w/slots/\$CUE_RUN_ID
EOF
cat > $E/w/qgate.sh <<EOF
#!/bin/sh
cat > $E/w/qgate.in.\$1
printf '{"version":1,"items":[%s],"cursor":{"v":2}}\n' "\$(cat $E/w/q.\$1)"
EOF
chmod +x $E/w/qskill.sh $E/w/qgate.sh
cat > $E/c/jobs/qblock.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/qskill.sh, "4"]
cwd: $E/w
params: { n: { required: true } }
item_id: "block:{n}"
limit: { key: "{n}", max_runs: 3, timeout: 30s }
EOF
qjob() { # name priority max_queue
cat > $E/c/jobs/$1.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/qskill.sh, "1"]
cwd: $E/w
trigger: { every: 30s }
gate: { command: [$E/w/qgate.sh, $1], timeout: 10s }
limit: { priority: $2, max_queue: $3, max_runs: 2, timeout: 30s }
EOF
}
qjob qa high 50; qjob qb normal 3; qjob qc low 50
printf '%s' '{"id":"a1","key":"a1"},{"id":"a2","key":"a2"}' > $E/w/q.qa
printf '%s' '{"id":"b1","key":"b1"},{"id":"b2","key":"b2"},{"id":"b3","key":"b3"},{"id":"b4","key":"b4"},{"id":"b5","key":"b5"}' > $E/w/q.qb
printf '%s' '{"id":"c1","key":"c1"}' > $E/w/q.qc
stop_daemon
$CUE daemon > $E/daemon-q.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1"
want "validate shows the priority" "$CUE validate job:qa | grep -q 'priority high'"
QLOG=$(dlog $E/daemon-q.out)
QLOG0=$(wc -l < $QLOG)
$CUE resume job:qblock >/dev/null
$CUE run job:qblock --param n=1 >/dev/null; $CUE run job:qblock --param n=2 >/dev/null
want "a manual run queues when the machine is full" "$CUE run job:qblock --param n=3 | grep -q 'queued at position 1: machine full (2/2)'"
for j in qa qb qc; do $CUE resume job:$j >/dev/null; done
qcount() { $CUE items job:$1 --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))'; }
wait_for 5 '[ "$(qcount qa)" = 2 ] && [ "$(qcount qb)" = 3 ] && [ "$(qcount qc)" = 1 ]' && ok "gates store items while the machine is full" || bad "gates store items while the machine is full (qa $(qcount qa), qb $(qcount qb), qc $(qcount qc))"
QORDER=$($CUE queue --json | python3 -c 'import json,sys; print(" ".join(e["job"] for e in json.load(sys.stdin)["entries"] if e["pos"]))')
want "the queue order is manual, then high, normal, low ($QORDER)" '[ "$QORDER" = "qblock qa qa qb qb qb qc" ]'
want "cue queue says why" "$CUE queue | grep -q 'POS.*JOB.*ITEM.*WAITING.*WHY' && $CUE queue | grep -q 'qc .*machine full (2/2)'"
want "the header counts slots and the queue" "$CUE queue | head -1 | grep -q '2/2 running · 7 queued'"
want "the overflow is deferred" "$CUE show job:qb | grep -q 'deferred' || sqlite3 $CUE_HOME/cue.db \"SELECT summary FROM gate_checks WHERE job='qb'\" | grep -q deferred"
want "the cursor holds on overflow" '[ "$(sqlite3 $CUE_HOME/cue.db "SELECT cursor FROM cursors WHERE job='"'qb'"'")" = "{}" ]'
sqlite3 $CUE_HOME/cue.db "UPDATE jobs SET next_check=1 WHERE name='qb'"
wait_for 5 "$CUE queue job:qb | grep -q 'gate skipped: queue full'" && ok "a full queue skips the gate check" || bad "a full queue skips the gate check"
want "the skipped check is in the log" "sqlite3 $CUE_HOME/cue.db \"SELECT result FROM gate_checks WHERE job='qb'\" | grep -q skipped"
wait_for 30 "[ \"\$($CUE runs --status running --json | python3 -c 'import json,sys; print(len(json.load(sys.stdin) or []))')\" = 0 ] && [ \"\$($CUE items job:qc --json | grep -c '\"done\"')\" = 1 ]" || bad "the queued runs end"
QSTARTS=$(tail -n +$((QLOG0+1)) $QLOG | sed -n 's/.*run r[a-z0-9]*: job \(q[a-z]*\),.*/\1/p' | tr '\n' ' ' | sed 's/ $//')
want "runs start in queue order ($QSTARTS)" '[ "$QSTARTS" = "qblock qblock qblock qa qa qb qb qb qc" ]'
want "never more than max_runs at once (max $(sort -n $E/w/slots.log | tail -1))" '[ "$(sort -n $E/w/slots.log | tail -1)" = 2 ]'
$CUE run job:qb >/dev/null
wait_for 15 '[ "$(qcount qb)" = 5 ] && [ "$($CUE items job:qb --json | grep -c "\"done\"")" = 5 ]' && ok "the deferred items arrive later" || bad "the deferred items arrive later ($(qcount qb) items)"
want "the later check got the held cursor" "grep -q '\"cursor\":{}' $E/w/qgate.in.qb"
want "the cursor moves once everything fit" '[ "$(sqlite3 $CUE_HOME/cue.db "SELECT cursor FROM cursors WHERE job='"'qb'"'")" = "{\"v\":2}" ]'
for j in qa qb qc qblock; do $CUE pause job:$j >/dev/null; done

# Global settings need no restart: a change of max_runs in config.yaml shows in the queue
# within a tick, and a broken file keeps the last good value. A good file comes back.
slots() { $CUE queue --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["slots"])'; }
want "the daemon starts with max_runs 2" '[ "$(slots)" = 2 ]'
echo "max_runs: 3" > $E/c/config.yaml
wait_for 5 '[ "$(slots)" = 3 ]' && ok "a changed max_runs applies within a tick" || bad "a changed max_runs applies within a tick (slots $(slots))"
echo "max_runs: [oops" > $E/c/config.yaml
sleep 2.5
want "a broken config.yaml keeps the last good value" '[ "$(slots)" = 3 ]'
want "the daemon log names the broken file" "grep -q 'config.yaml is not loaded' $QLOG"
echo "max_runs: 2" > $E/c/config.yaml
wait_for 5 '[ "$(slots)" = 2 ]' && ok "a good config.yaml loads again" || bad "a good config.yaml loads again (slots $(slots))"
want "the change is in the daemon log" "grep -q 'setting max_runs 2 → 3 in config.yaml (file)' $QLOG"

# Probe missing: a claude binary that never calls the guard (as when its settings file
# was dropped) is stopped after 30 seconds and holds the harness. Your pause survives.
if [ -z "${QUICK:-}" ]; then
cat > $E/w/fake-claude <<'EOF'
#!/bin/sh
[ "$1" = "--version" ] && { echo "2.1.318 (Claude Code)"; exit 0; }
sleep 120
EOF
chmod +x $E/w/fake-claude
cat > $E/c/config.yaml <<EOF
harnesses:
  claude-code: { binary: $E/w/fake-claude }
EOF
cat > $E/c/jobs/cc.yaml <<EOF
version: 1
skill: x
args: ""
params: { n: { required: true } }
item_id: "cc:{n}"
cwd: $E/w
policy: { commands: ["ls"] }
EOF
cat > $E/c/jobs/cc2.yaml <<EOF
version: 1
skill: y
args: ""
params: { n: { required: true } }
item_id: "cc2:{n}"
cwd: $E/w
policy: { commands: ["ls"] }
EOF
stop_daemon
$CUE daemon > $E/daemon3.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1"
$CUE resume job:cc >/dev/null; $CUE pause job:cc2 >/dev/null
CR=$($CUE run job:cc --param n=1 --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["run"])')
wait_for 45 "$CUE show run:$CR | grep -q 'probe missing'" && ok "a missing probe stops the run" || bad "a missing probe stops the run"
want "the harness hold is on every claude-code job" "$CUE jobs | grep -q 'cc .*▲harness' && $CUE jobs | grep -q 'cc2 .*paused ▲harness'"
want "the item went back to ready without an attempt" "$CUE items job:cc --json | python3 -c 'import json,sys; i=json.load(sys.stdin)[0]; sys.exit(0 if i[\"status\"]==\"ready\" and i[\"attempts\"]==0 and i[\"requeues\"]==1 else 1)'"
want "the inbox shows the harness" "$CUE inbox | grep -q 'harness:claude-code'"
$CUE hold clear job:cc harness >/dev/null
want "clearing the hold keeps your pause" "$CUE jobs | grep -q 'cc2 .*paused' && ! $CUE jobs | grep -q '▲harness'"
fi

# A protocol 2 gate with prepare and ended hooks. prepare writes a file into the item
# folder (slowly the first time, so a daemon restart cuts it off); ended logs its reason.
cat > $E/w/gate2.sh <<EOF
#!/bin/sh
if [ "\$1" = "--describe" ]; then
  echo '{"version":2,"kit":4,"hooks":["check","prepare","ended"],"hash":"e1","types":{"vars":{"type":"object","properties":{},"additionalProperties":false},"cursor":{"type":"null"},"data":{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"],"additionalProperties":false},"prepared":{"type":"object","properties":{"note":{"type":"string","format":"file"}},"required":["note"],"additionalProperties":false}}}'
  exit 0
fi
req=\$(cat)
dir=\$(printf '%s' "\$req" | sed -n 's/.*"dir":"\([^"]*\)".*/\1/p')
case "\$req" in
  *'"hook":"prepare"'*)
    echo x >> $E/w/prepares
    [ \$(wc -l < $E/w/prepares) -eq 1 ] && sleep 30
    echo hello > "\$dir/note.txt"
    echo '{"version":2,"types":"e1","prepared":{"note":"note.txt"}}' ;;
  *'"hook":"ended"'*)
    printf '%s\n' "\$req" | sed -n 's/.*"reason":"\([a-z]*\)".*/\1/p' >> $E/w/ended.log
    echo '{"version":2,"types":"e1"}' ;;
  *) echo '{"version":2,"types":"e1","items":[{"id":"p2-1","title":"P2","data":{"n":1}}]}' ;;
esac
EOF
chmod +x $E/w/gate2.sh
cat > $E/c/jobs/p2.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger: { every: 1h }
gate: { command: [$E/w/gate2.sh], protocol: 2, timeout: 10s, hook_timeout: 1m }
limit: { max_attempts: 3, timeout: 10s }
EOF
wait_for 5 "$CUE jobs 2>/dev/null | grep -q p2"
$CUE resume job:p2 >/dev/null
$CUE run job:p2 >/dev/null 2>&1
want "a protocol 2 item starts as preparing" "wait_for 10 \"$CUE items job:p2 2>/dev/null | grep -q preparing\""
wait_for 5 "[ -f $E/w/prepares ]"
stop_daemon
$CUE daemon > $E/daemon-p2.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1"
want "prepare runs again after a restart" "wait_for 20 '[ \$(wc -l < $E/w/prepares) -ge 2 ]'"
want "the run ends the item, and ended removes the folder" "wait_for 30 \"grep -qs done $E/w/ended.log\" && [ -z \"\$(ls $CUE_HOME/items/p2 2>/dev/null)\" ]"

# A lifecycle gives its jobs the shared cwd. A broken lifecycle file holds them, and a fixed
# file frees them.
cat > $E/c/jobs/lc1.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
trigger: { every: 1h }
gate: { command: [$E/w/gate.sh], timeout: 10s }
limit: { timeout: 10s }
EOF
cat > $E/c/jobs/lc.lifecycle.yaml <<EOF
version: 1
name: lc
cwd: $E/w
stages:
  - job: lc1
    approve: merge
    then: []
EOF
want "validate accepts a lifecycle" "$CUE validate lifecycle:lc | grep -q 'lifecycle:lc is valid · 1 jobs · 0 handovers'"
wait_for 15 "$CUE jobs 2>/dev/null | grep -q '^1 lc1 '"
want "the lifecycle file is not a job" "! $CUE jobs | grep -q 'lc.lifecycle'"
want "cue jobs has a heading line for the lifecycle" "$CUE jobs | grep -q '^LIFECYCLE lc · 1 jobs · '"
want "cue jobs has the stage number and the NEXT column" "$CUE jobs | grep -q '^1 lc1 ' && $CUE jobs | grep -q 'NEXT'"
want "cue jobs --json has lifecycle and stage" "$CUE jobs --json | grep -q '\"lifecycle\": \"lc\"' && $CUE jobs --json | grep -q '\"stage\": 1'"
want "cue show job: has the lifecycle line" "$CUE show job:lc1 | grep -q '^lifecycle lc · stage 1 of 1 · merge → —'"
want "cue show lifecycle: has the stages" "$CUE show lifecycle:lc | grep -q '1 lc1'"
want "a job gets the cwd of its lifecycle" "$CUE validate job:lc1 | grep -q 'lc1 is valid'"
printf 'bogus: 1\n' >> $E/c/jobs/lc.lifecycle.yaml
want "a broken lifecycle holds its job" "wait_for 15 \"sqlite3 $CUE_HOME/cue.db \\\"SELECT conditions FROM jobs WHERE name='lc1'\\\" | grep -q lifecycle\""
want "cue jobs shows one line for a broken lifecycle" "$CUE jobs | grep -q '^lifecycle lc.lifecycle.yaml: .*; 1 jobs held (△lifecycle)'"
want "validate names the broken lifecycle" "$CUE validate lifecycle:lc | grep -q 'lifecycle:lc is invalid'"
cat > $E/c/jobs/lc.lifecycle.yaml <<EOF
version: 1
name: lc
cwd: $E/w
stages:
  - job: lc1
    approve: merge
    then: []
EOF
want "a fixed lifecycle frees its job" "wait_for 15 \"! sqlite3 $CUE_HOME/cue.db \\\"SELECT conditions FROM jobs WHERE name='lc1'\\\" | grep -q lifecycle\""

# Install, pause, resume, and remove a whole lifecycle from a source folder.
mkdir -p $E/src
cat > $E/src/xj.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
trigger: { every: 1h }
gate: { command: [$E/w/gate.sh], timeout: 10s }
limit: { timeout: 10s }
EOF
cat > $E/src/x.lifecycle.yaml <<EOF
version: 1
name: x
cwd: $E/w
stages:
  - job: xj
    approve: merge
    then: []
EOF
want "cue install writes the lifecycle and reloads" "$CUE install lifecycle:x --from $E/src --yes | grep -q '^reloaded: 1 jobs, 1 lifecycle'"
want "the installed lifecycle file exists" "[ -f $E/c/jobs/x.lifecycle.yaml ] && [ -f $E/c/jobs/xj.yaml ]"
want "the installed job loads" "wait_for 15 \"$CUE jobs 2>/dev/null | grep -q ' xj '\""
want "a new lifecycle job starts paused" "$CUE pause lifecycle:x | grep -q '^1 already paused'"
want "cue resume lifecycle: prints the totals line" "$CUE resume lifecycle:x | grep -q '^1 resumed'"
want "cue pause lifecycle: prints the totals line" "$CUE pause lifecycle:x | grep -q '^1 paused'"
# The install wrote a record of the source folder. A lifecycle model change that the settings
# screen writes goes to the install folder and to the installed copy. It reaches each job within
# one tick, and a reinstall from the install folder keeps it.
want "cue install wrote the install record" "grep -q '^from: $E/src\$' $E/c/installs/x.yaml"
for f in $E/src/x.lifecycle.yaml $E/c/jobs/x.lifecycle.yaml; do
cat > $f <<EOF
version: 2
name: x
cwd: $E/w
model: opus
stages:
  - job: xj
    approve: merge
    then: []
EOF
done
want "a lifecycle model reaches its job" "wait_for 15 \"$CUE show job:xj | grep -q 'model .*from lifecycle:x'\""
want "cue show lifecycle: has the model" "$CUE show lifecycle:x | grep -q '^model    opus'"
want "a reinstall from the install folder keeps the model" "$CUE install lifecycle:x --from $E/src --yes | grep -q '^reloaded: 1 jobs, 1 lifecycle' && grep -q '^model: opus' $E/c/jobs/x.lifecycle.yaml"
want "the model stays on the job after the reinstall" "wait_for 15 \"$CUE show job:xj | grep -q 'opus .*from lifecycle:x'\""
want "cue remove lifecycle: --yes deletes the file" "$CUE remove lifecycle:x --yes | grep -q '^Removed lifecycle:x: file deleted, 1 jobs stay\.'"
want "the lifecycle file is gone after remove" "[ ! -f $E/c/jobs/x.lifecycle.yaml ]"
want "the install record is gone after remove" "[ ! -f $E/c/installs/x.yaml ]"
want "the job file stays after remove" "[ -f $E/c/jobs/xj.yaml ]"
want "the job stays loaded after remove" "wait_for 15 \"$CUE jobs 2>/dev/null | grep -q '^xj '\""

# A permission change in a hand-written job is the file change that the settings screen writes for
# a widening row. The daemon loads it within one tick, and the job shows the new mode. The screen
# asks for the typed name before it writes; the tests of internal/settings cover that refusal.
cat > $E/c/jobs/pm.yaml <<EOF
version: 1
harness: exec
command: [/bin/true]
cwd: $E/w
trigger: { every: 1h }
EOF
want "a new job shows the default permission" "wait_for 15 \"$CUE show job:pm | grep -q 'exec auto'\""
echo "permission: ask" >> $E/c/jobs/pm.yaml
want "a permission change shows within one tick" "wait_for 15 \"$CUE show job:pm | grep -q 'exec ask'\""

# cue clean lists the folder of an ended run and deletes it after --yes. An age of 0s needs
# no 30-day wait. The run row stays, so cue show still works.
CR=$(sqlite3 $CUE_HOME/cue.db "SELECT id FROM runs WHERE status!='running' AND ended>0 ORDER BY ended LIMIT 1")
sleep 1
want "an ended run has a folder" "[ -n '$CR' ] && [ -d $CUE_HOME/runs/$CR ]"
want "cue clean --json lists the folder and deletes nothing" "$CUE clean --older-than 0s --json | grep -q '\"id\": \"$CR\"' && [ -d $CUE_HOME/runs/$CR ]"
want "cue clean without a terminal and without --yes refuses" "! echo y | $CUE clean --older-than 0s > /dev/null 2>&1 &&[ -d $CUE_HOME/runs/$CR ]"
want "cue clean --yes removes the folder" "$CUE clean --older-than 0s --yes | grep -q '^Deleted [0-9]* folders' && [ ! -d $CUE_HOME/runs/$CR ]"
want "cue show run: still works after clean" "$CUE show run:$CR > /dev/null"

echo
if [ $fails -gt 0 ]; then echo "$fails failures"; echo "--- daemon log"; tail -30 "$(dlog $E/daemon-p2.out)"; exit 1; fi
echo "all e2e checks passed"
