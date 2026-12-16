#!/bin/zsh
# Starts an isolated cue daemon whose runs have real event streams and guard decisions, for
# the Run view council. A scripted fake claude (test/runview-fake-claude.py) plays each run.
# Prints the CUE_HOME and CUE_CONFIG to export. Stop it with: kill $(cat $E/daemon.pid)
set -u
ROOT=${0:A:h}/..
CUE=${CUE:-$ROOT/bin/cue}
E=${E:-/tmp/cue-runview}
. $ROOT/test/sample-lib.sh
sample_folder $E || exit 1
if [ -f $E/daemon.pid ]; then
  # Cancel the runs of the last fixture first: their shims outlive the daemon.
  CUE_HOME=$E/s CUE_CONFIG=$E/c $CUE runs 2>/dev/null | awk '/running/ {print $1}' | while read r; do
    CUE_HOME=$E/s CUE_CONFIG=$E/c $CUE cancel $r >/dev/null 2>&1; done
  stop_sample $E
fi
rm -rf $E; mkdir -p $E/c/jobs $E/w
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
PATH=$(dirname $CUE):$PATH
wait_for() { for i in {1..$(( $1 * 5 ))}; do eval "$2" && return 0; sleep 0.2; done; return 1 }

cp $ROOT/test/runview-fake-claude.py $E/w/fake-claude; chmod +x $E/w/fake-claude
cat > $E/w/gate.sh <<'EOF'
#!/bin/sh
cat >/dev/null
printf '{"version":1,"items":[{"id":"%s","title":"%s"}],"summary":"1 item"}\n' "$1" "$2"
EOF
chmod +x $E/w/gate.sh
cat > $E/c/config.yaml <<EOF
harnesses:
  claude-code: { binary: $E/w/fake-claude }
EOF

job() { # name item-id title [skill]
cat > $E/c/jobs/$1.yaml <<EOF
version: 1
skill: ${4:-$1}
cwd: $E/w
trigger: { every: 1h }
gate:
  command: [$E/w/gate.sh, "$2", "$3"]
  timeout: 10s
harness: claude-code
model: sonnet
policy:
  read: ["$E/w/**"]
  # go test is not a command: the fake run's go test call shows as a refusal.
  commands: [ls, cat, "git log", "git diff", "go vet", "./bin/board new"]
  mcp:
    - mcp__playwright__browser_navigate
    - mcp__playwright__browser_snapshot
    - mcp__playwright__browser_click
    - mcp__playwright__browser_resize
    - mcp__playwright__browser_take_screenshot
    - mcp__playwright__browser_close
  skills: [${4:-$1}]
limit:
  max_attempts: 1
  timeout: 40m
  max_cost: 2.00
EOF
}
job qa-long "deploy:55b2849a8870" "QA deploy-5: 0008"
job qa-stream "deploy:9c1e07d2aa41" "QA deploy-7: 0010, 0011"
job guarded "pr:acme/web#1219" "Fix the login redirect loop"
job ask "deploy:b38facf95040" "QA deploy-6: 0009"
job broken "card:0010@ready#1" "Show the move count on the card page"
job ask-open "deploy:d41f0a9b7c22" "QA deploy-8: 0011" ask

$CUE daemon > $E/daemon.out 2>&1 &
print $! > $E/daemon.pid
wait_for 5 "$CUE jobs >/dev/null 2>&1" || { cat $E/daemon.out; exit 1 }
for j in qa-long guarded ask broken; do $CUE resume job:$j >/dev/null; done
wait_for 20 "$CUE inbox 2>/dev/null | grep -q needs_you" || echo "the ask run did not ask"
# The reply resumes the ask run's session as a new run of kind reply.
ASK=$($CUE inbox | awk '/needs_you/ {print $2}' | head -1)
wait_for 20 "! $CUE runs | grep -q \"$ASK .*running\""
ITEM=$($CUE items job:ask | awk '/item:/ {print $1}' | head -1)
$CUE reply $ASK --answer "$ITEM=Yes, copy bin/board from the deployed commit. It is there now; retest the moves." >/dev/null
wait_for 20 "$CUE runs | grep -q 'reply .*done'"
# A second question that stays open.
$CUE resume job:ask-open >/dev/null
wait_for 20 "$CUE inbox 2>/dev/null | grep -q needs_you"
# The streaming run paces itself and keeps running for the captures.
$CUE resume job:qa-stream >/dev/null
sleep 12
print "export CUE_HOME=$E/s CUE_CONFIG=$E/c"
