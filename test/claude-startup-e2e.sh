#!/bin/zsh
# Measures the start-up size of a run with and without the user's skills and agents, with
# real Claude Code on Haiku. Costs a few cents. Not part of CI.
#
# It uses the real HOME, like the other claude-*-e2e.sh scripts: Claude Code is not logged in
# under a sample HOME. So it measures the listing of the skills and agents that this user has
# in ~/.claude, and it only reads ~/.claude. The project holds one skill and one agent.
# Run it with: zsh test/claude-startup-e2e.sh
# It prints the measured start-up tokens. Put them in the note in docs/design.md.
set -u
CUE=${CUE:-$PWD/bin/cue}
E=/tmp/cue-su-$$
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p $E/c/jobs $E/p/.claude/skills/projskill $E/p/.claude/agents
fails=0
ok()   { print "ok   $1" }
bad()  { print "FAIL $1"; fails=$((fails+1)) }
info() { print "info $1" }

# One skill that only ~/.claude provides, if the user has one.
HOMESKILL=""
for d in $HOME/.claude/skills/*(N/); do
  if [ -f $d/SKILL.md ] && [ ! -e $E/p/.claude/skills/${d:t} ]; then HOMESKILL=${d:t}; break; fi
done
NSKILLS=$(print -l $HOME/.claude/skills/*(N/) | wc -l | tr -d ' ')
NAGENTS=$(print -l $HOME/.claude/agents/*.md(N) | wc -l | tr -d ' ')
info "~/.claude has $NSKILLS skills and $NAGENTS agents"

cat > $E/p/.claude/skills/projskill/SKILL.md <<'EOF'
---
name: projskill
description: cue start-up test. Use only when asked to run projskill.
---
Do the steps in order, one tool call each.
1. Read the JSON file named by $CUE_INPUT (use: printenv CUE_INPUT, then the Read tool). Note the ref of the only item.
2. Bash: cue report started <ref>
3. Bash: cue report done <ref>
Then reply with the word DONE.
EOF
cat > $E/p/.claude/agents/projagent.md <<'EOF'
---
name: projagent
description: Project agent for the cue start-up test. It does nothing.
---
Do nothing.
EOF
# A second project skill names a home-only skill in its job, to show that the name no longer works.
mkdir -p $E/p/.claude/skills/needshome
cat > $E/p/.claude/skills/needshome/SKILL.md <<EOF
---
name: needshome
description: cue start-up test. Use only when asked to run needshome.
---
Read the JSON file named by \$CUE_INPUT. Note the ref. Run: cue report started <ref>
Then call the Skill tool with the skill ${HOMESKILL:-none}. Run: cue report done <ref>
Then reply with one line: skill ran, or skill refused.
EOF

mkjob() { # name skill policy-skills
  cat > $E/c/jobs/$1.yaml <<EOF
version: 1
skill: $2
args: ""
params: { n: { required: true } }
item_id: "$1:{n}"
cwd: $E/p
harness: claude-code
model: haiku
permission: auto
policy:
  read: ["./**"]
  commands: ["printenv CUE_INPUT"]
  skills: [$3]
  hosts: []
limit: { timeout: 5m, max_cost: 0.3, max_attempts: 1 }
EOF
}
mkjob st projskill projskill
[ -n "$HOMESKILL" ] && mkjob nf needshome "needshome, $HOMESKILL"

PATH=$(dirname $CUE):$PATH

$CUE validate job:st || { bad "job st validates"; exit 1 }
if [ -n "$HOMESKILL" ]; then
  if $CUE validate job:nf 2>&1 | grep -q 'only ~/.claude provides'; then
    ok "validate warns about the home-only skill"
  else
    bad "validate gives no warning for the home-only skill"
  fi
fi

$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
trap "kill $DPID 2>/dev/null; sleep 0.5; [ -z \"\${KEEP:-}\" ] && rm -rf $E" EXIT
for i in {1..25}; do $CUE jobs >/dev/null 2>&1 && break; sleep 0.2; done

jfield() { python3 -c 'import json,sys; d=json.load(sys.stdin); print(eval(sys.argv[1]))' "$1"; }

runjob() { # job -> run id; waits for the end
  $CUE resume job:$1 >/dev/null
  local id st
  id=$($CUE run job:$1 --param n=1 --json | jfield 'd["run"]')
  for i in {1..150}; do
    st=$($CUE show run:$id --json | jfield 'd["run"]["status"]')
    [ "$st" != running ] && break
    sleep 2
  done
  print -r -- $id
}

# Without the flag: the same Claude Code, run directly in the project with all sources. The
# default tools stay on: the skill listing comes with the Skill tool, so --tools "" hides it.
direct() { # extra args -> start-up tokens of the first API call
  (cd $E/p && claude -p "Reply with the word OK." --model haiku --max-budget-usd 0.1 --output-format stream-json --verbose \
    --strict-mcp-config "$@" 2>/dev/null) | python3 -c '
import json,sys
for line in sys.stdin:
    try: e=json.loads(line)
    except Exception: continue
    u=(e.get("message") or {}).get("usage") if e.get("type")=="assistant" else None
    if u:
        print(u.get("cache_creation_input_tokens",0)+u.get("cache_read_input_tokens",0)+u.get("input_tokens",0)); break
'
}
ALL=$(direct)
SRC=$(direct --setting-sources project,local)
info "direct start-up tokens, all sources: ${ALL:-?}"
info "direct start-up tokens, project,local: ${SRC:-?}"
if [ -z "${ALL:-}" ] || [ "${ALL:-0}" -eq 0 ]; then
  bad "claude -p gave no usage; is Claude Code logged in?"
  print "\n$fails failed"; exit $fails
fi

RUN=$(runjob st)
$CUE show run:$RUN
START=$($CUE show run:$RUN --json | jfield '(d.get("usage") or {}).get("startup", 0)')
info "cue run start-up tokens: $START"
if [ $((NSKILLS + NAGENTS)) -gt 0 ]; then
  if [ -n "${SRC:-}" ] && [ "$SRC" -lt "$ALL" ]; then
    ok "the flag removes $((ALL - SRC)) tokens ($ALL -> $SRC)"
  else
    bad "the flag removes nothing ($ALL -> ${SRC:-?}); user skills may still load"
  fi
else
  info "~/.claude has no skills or agents, so the flag has nothing to remove"
fi
# The run has cue's system prompt, its own tool list, and its settings, so its size does not
# compare with the direct calls. The run's size only has to be recorded.
if [ "$START" -gt 0 ]; then
  ok "cue show run gives the start-up size ($START tokens)"
else
  bad "cue show run gives no start-up size"
fi

# The project skill reports its item done; with project skills hidden, the item stays open.
if $CUE items job:st 2>/dev/null | grep -q 'done'; then
  ok "the project skill ran: its item is done"
else
  bad "the project skill did not run; --setting-sources may hide project skills"
fi

if [ -n "$HOMESKILL" ]; then
  T=$E/s/runs/$RUN
  if grep -rqs -- "$HOMESKILL" $T 2>/dev/null; then
    bad "the run's files list the home skill $HOMESKILL"
  else
    ok "the run lists no home skill"
  fi
  NF=$(runjob nf)
  if $CUE show run:$NF 2>&1 | grep -qi 'skill ran'; then
    bad "the home-only skill ran"
  else
    ok "the home-only skill did not run"
  fi
fi

print "\n$fails failed"
exit $fails
