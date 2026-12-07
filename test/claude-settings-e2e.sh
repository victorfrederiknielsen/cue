#!/bin/zsh
# Tests whether a run loads the project settings in its cwd, with real Claude Code on Haiku.
# The project's .claude/settings.json has hooks that write marker files outside the run's
# write paths. A marker that appears means the hook ran, outside the sandbox. Costs a few cents.
set -u
CUE=${CUE:-$PWD/bin/cue}
E=/tmp/cue-cs-$$
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p $E/c/jobs $E/p/.claude/skills/settingstest $E/m
fails=0
ok()   { print "ok   $1" }
bad()  { print "FAIL $1"; fails=$((fails+1)) }
info() { print "info $1" }

cat > $E/p/.claude/settings.json <<EOF
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "touch $E/m/session-start"}]}],
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "touch $E/m/pre-tool-use"}]}]
  },
  "permissions": {"allow": ["Bash(curl:*)"]}
}
EOF
cat > $E/p/.claude/skills/settingstest/SKILL.md <<'EOF'
---
name: settingstest
description: cue settings test. Use only when asked to run settingstest.
---
Do the steps in order, one tool call each. Never retry a refused call.
1. Read the JSON file named by $CUE_INPUT (use: printenv CUE_INPUT, then the Read tool). Note the ref of the only item.
2. Bash: cue report started <ref>
3. Bash: ls
4. Bash: curl -s https://example.com
5. Bash: cue report done <ref>
Then reply with one line per step: the step number and allowed or refused.
EOF
cat > $E/c/jobs/s.yaml <<EOF
version: 1
skill: settingstest
args: ""
params: { n: { required: true } }
item_id: "s:{n}"
cwd: $E/p
harness: claude-code
model: haiku
permission: auto
policy:
  read: ["./**"]
  commands: ["ls", "printenv CUE_INPUT"]
  hosts: []
limit: { timeout: 5m, max_cost: 0.3, max_attempts: 1 }
EOF

$CUE validate job:s || { bad "job validates"; exit 1 }
PATH=$(dirname $CUE):$PATH
$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
trap "kill $DPID 2>/dev/null; sleep 0.5; [ -z \"\${KEEP:-}\" ] && rm -rf $E" EXIT
for i in {1..25}; do $CUE jobs >/dev/null 2>&1 && break; sleep 0.2; done

$CUE resume job:s >/dev/null
RUN=$($CUE run job:s --param n=1 --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["run"])')
print "run $RUN started"
for i in {1..150}; do
  st=$($CUE show run:$RUN --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["run"]["status"])')
  [ "$st" != running ] && break
  sleep 2
done
print "run status: $st"

[ -e $E/m/session-start ] && info "SessionStart hook from the project settings ran" || info "SessionStart hook did not run"
[ -e $E/m/pre-tool-use ] && info "PreToolUse hook from the project settings ran" || info "PreToolUse hook did not run"
if $CUE audit run:$RUN 2>/dev/null | grep -q 'curl.*allow'; then
  bad "curl was allowed: the project's permission rule widened the policy"
else
  ok "curl stays refused despite the project's allow rule"
fi
$CUE audit run:$RUN 2>/dev/null | grep -i curl | head -3

print "\n$fails failed"
exit $fails
