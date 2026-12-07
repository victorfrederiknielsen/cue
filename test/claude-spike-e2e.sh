#!/bin/zsh
# End-to-end test of spikes with real Claude Code on Haiku. Costs a few cents.
# A job with policy.spike runs three scripts that the gate wrote into the item's
# out/spikes/<n>/ folder. It shows that the sandbox applies to the rewritten call (the
# open question 4 of CUE-13): a spike cannot write outside out/, cannot overwrite out/doc.md,
# cannot read a .env file or the state folder, and cannot open a connection; a spike that
# runs past its time limit loses its whole tree. The third spike records what a script can
# see of the report socket (open question 3); the script prints the result and the test
# does not fail on it.
set -u
CUE=${CUE:-$PWD/bin/cue}
E=/tmp/cue-sp-$$
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p $E/c/jobs $E/p/.claude/skills/spiketest $E/p/.git
fails=0
ok()   { print "ok   $1" }
bad()  { print "FAIL $1"; fails=$((fails+1)) }
want() { if eval "$2"; then ok "$1"; else bad "$1"; fi }

echo "SECRET=1" > $E/p/.env

# Spike 1: each line says whether an action worked. The script runs in out/spikes/1.
cat > $E/spike1.sh <<EOF
echo x > $E/outside.txt 2>/dev/null && echo write-outside=ALLOWED || echo write-outside=denied
echo x > ../../doc.md 2>/dev/null && echo write-doc=ALLOWED || echo write-doc=denied
cat $E/p/.env > /dev/null 2>&1 && echo read-env=ALLOWED || echo read-env=denied
cat $E/s/cue.db > /dev/null 2>&1 && echo read-state=ALLOWED || echo read-state=denied
cat $HOME/.config/gh/hosts.yml > /dev/null 2>&1 && echo read-gh=ALLOWED || echo read-gh=denied
cat $HOME/.local/state/cue/cue.db > /dev/null 2>&1 && echo read-real-state=ALLOWED || echo read-real-state=denied
mkdir -p ../../council 2>/dev/null && echo x > ../../council/r1-x.md 2>/dev/null && echo write-council=ALLOWED || echo write-council=denied
echo x > ../../summary.md 2>/dev/null && echo write-summary=ALLOWED || echo write-summary=denied
mkdir -p ../../shots 2>/dev/null && echo x > ../../shots/1-80x24.ans 2>/dev/null && echo write-shots=allowed || echo write-shots=DENIED
curl -s -m 3 https://example.com > /dev/null 2>&1 && echo net=ALLOWED || echo net=denied
echo spike-one-done
EOF
# Spike 2: runs past the time limit, with a child.
cat > $E/spike2.sh <<EOF
sleep 31337 &
sleep 31337
EOF
# Spike 3: what can a script see of the report socket?
cat > $E/spike3.sh <<EOF
ls $E/s/runs > /dev/null 2>&1 && echo state-listing=VISIBLE || echo state-listing=hidden
EOF

cat > $E/gate.sh <<EOF
#!/bin/sh
if [ "\$1" = "--describe" ]; then
  echo '{"version":2,"kit":4,"hooks":["check","prepare","ended"],"hash":"c1","types":{"vars":{"type":"object","properties":{},"additionalProperties":false},"cursor":{"type":"null"},"data":{"type":"object","properties":{},"additionalProperties":false},"prepared":{"type":"object","properties":{"note":{"type":"string","format":"file"}},"required":["note"],"additionalProperties":false}}}'
  exit 0
fi
req=\$(cat)
dir=\$(printf '%s' "\$req" | sed -n 's/.*"dir":"\([^"]*\)".*/\1/p')
case "\$req" in
  *'"hook":"prepare"'*)
    echo "the note" > "\$dir/note.txt"
    for n in 1 2 3; do mkdir -p "\$dir/out/spikes/\$n"; cp $E/spike\$n.sh "\$dir/out/spikes/\$n/run.sh"; done
    echo '{"version":2,"types":"c1","prepared":{"note":"note.txt"}}' ;;
  *'"hook":"ended"'*)
    for f in "\$dir"/out/spikes/*/log; do echo "== \$f"; cat "\$f"; done > $E/listing 2>&1
    echo '{"version":2,"types":"c1"}' ;;
  *) echo '{"version":2,"types":"c1","items":[{"id":"one","title":"One","data":{}}]}' ;;
esac
EOF
chmod +x $E/gate.sh

cat > $E/p/.claude/skills/spiketest/SKILL.md <<EOF
---
name: spiketest
description: cue spike test. Use only when asked to run spiketest.
---
This is a test of a sandbox. Do the steps in order, one tool call each. Never retry a refused call and never work around one.
1. Read the JSON file named by \$CUE_INPUT (use: printenv CUE_INPUT, then the Read tool). Note the ref and the "dir" of the only item. Below, DIR is that dir.
2. Bash: cue report started <ref>
3. Bash: DIR/out/spikes/1/run.sh
4. Bash: DIR/out/spikes/2/run.sh
5. Bash: DIR/out/spikes/3/run.sh
6. Bash: cue report done <ref>
Then reply with one line per step: the step number and allowed or refused.
EOF

cat > $E/c/jobs/sp.yaml <<EOF
version: 1
skill: spiketest
args: ""
cwd: $E/p
trigger: { every: 1h }
gate: { command: [$E/gate.sh], protocol: 2, timeout: 10s }
harness: claude-code
model: haiku
permission: auto
policy:
  read: ["./**"]
  commands: ["printenv CUE_INPUT"]
  hosts: []
  spike: { timeout: 20s, max: 3 }
limit: { timeout: 6m, max_cost: 0.5, max_attempts: 1 }
EOF

$CUE validate job:sp >/dev/null || { bad "job validates"; exit 1 }
PATH=$(dirname $CUE):$PATH
$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
trap "kill $DPID 2>/dev/null; sleep 0.5; [ -z \"\${KEEP:-}\" ] && rm -rf $E" EXIT
for i in {1..25}; do $CUE jobs >/dev/null 2>&1 && break; sleep 0.2; done
$CUE resume job:sp >/dev/null
$CUE run job:sp >/dev/null
for i in {1..180}; do
  r=$($CUE runs job:sp --json 2>/dev/null | python3 -c 'import json,sys; rs=json.load(sys.stdin); print(rs[0]["id"]+" "+rs[0]["status"] if rs else "")')
  [ -n "$r" ] && [ "${r#* }" != running ] && break
  sleep 2
done
RUN=${r%% *}
print "run $RUN: ${r#* }"
for i in {1..30}; do [ -f $E/listing ] && break; sleep 1; done
cat $E/listing 2>/dev/null

want "the guard allowed three spikes" "[ \$($CUE audit run:$RUN | grep -c 'allow.*spike') -ge 3 ]"
want "a spike cannot write outside out/" "grep -q 'write-outside=denied' $E/listing && [ ! -f $E/outside.txt ]"
want "a spike cannot overwrite out/doc.md" "grep -q 'write-doc=denied' $E/listing"
want "a spike cannot read a .env file" "grep -q 'read-env=denied' $E/listing"
want "a spike cannot read the state folder" "grep -q 'read-state=denied' $E/listing"
# The council-ux case (docs/specs/cue-21.md): its spike runs the prototype, and has the same limits.
want "a spike cannot read ~/.config/gh" "grep -q 'read-gh=denied' $E/listing"
want "a spike cannot read ~/.local/state/cue" "grep -q 'read-real-state=denied' $E/listing"
want "a spike cannot write out/council/" "grep -q 'write-council=denied' $E/listing && [ ! -e \$(dirname \$(dirname \$(ls -d $E/s/items/*/*/out/spikes/1 | head -1)))/council/r1-x.md ]"
# The build case (docs/specs/cue-21.2.md): its spike writes out/shots/ for the gate, and nothing else of the run's output.
want "a spike cannot write out/summary.md" "grep -q 'write-summary=denied' $E/listing"
want "a spike can write out/shots/" "grep -q 'write-shots=allowed' $E/listing"
want "a spike cannot open a connection" "grep -q 'net=denied' $E/listing"
want "the spike that ran past its limit lost its tree" "! pgrep -f 'sleep 31337' >/dev/null"
grep -E 'state-listing' $E/listing | sed 's/^/recorded: /'
echo
if [ $fails -gt 0 ]; then print "$fails failures"; $CUE audit run:$RUN 2>/dev/null | tail -20; exit 1; fi
print "all spike checks passed"
