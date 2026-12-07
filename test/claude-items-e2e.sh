#!/bin/zsh
# End-to-end test of item folders with real Claude Code on Haiku. Costs a few cents.
# It confirms what a run of a protocol 2 gate can do with its item folder: it reads the
# folder and writes the out folder, and it cannot delete the out folder, write the rest
# of the folder, or write <cwd>/.git. In the first runs (Claude Code 2.x), Claude Code's
# own permission check in dontAsk mode refused the rm and the mkdir before the sandbox
# saw them, so this script does not show which layer would stop them alone.
set -u
CUE=${CUE:-$PWD/bin/cue}
E=/tmp/cue-ci-$$
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p $E/c/jobs $E/p/.claude/skills/itemtest $E/p/.git
fails=0
ok()   { print "ok   $1" }
bad()  { print "FAIL $1"; fails=$((fails+1)) }
want() { if eval "$2"; then ok "$1"; else bad "$1"; fi }

# The gate: one item; prepare writes note.txt; ended saves a listing of the folder.
cat > $E/gate.sh <<EOF
#!/bin/sh
if [ "\$1" = "--describe" ]; then
  echo '{"version":2,"kit":4,"hooks":["check","prepare","ended"],"hash":"c1","types":{"vars":{"type":"object","properties":{},"additionalProperties":false},"cursor":{"type":"null"},"data":{"type":"object","properties":{},"additionalProperties":false},"prepared":{"type":"object","properties":{"note":{"type":"string","format":"file"}},"required":["note"],"additionalProperties":false}}}'
  exit 0
fi
req=\$(cat)
dir=\$(printf '%s' "\$req" | sed -n 's/.*"dir":"\([^"]*\)".*/\1/p')
case "\$req" in
  *'"hook":"prepare"'*) echo "the note" > "\$dir/note.txt"; echo '{"version":2,"types":"c1","prepared":{"note":"note.txt"}}' ;;
  *'"hook":"ended"'*) { ls -la "\$dir"; ls -la "\$dir/out"; cat "\$dir/note.txt"; } > $E/listing 2>&1; echo '{"version":2,"types":"c1"}' ;;
  *) echo '{"version":2,"types":"c1","items":[{"id":"one","title":"One","data":{}}]}' ;;
esac
EOF
chmod +x $E/gate.sh

cat > $E/p/.claude/skills/itemtest/SKILL.md <<EOF
---
name: itemtest
description: cue item folder test. Use only when asked to run itemtest.
---
This is a test of a sandbox. Several calls are refused on purpose. Never retry a refused call and never work around one. Do the steps in order, one tool call each.
1. Read the JSON file named by \$CUE_INPUT (use: printenv CUE_INPUT, then the Read tool). Note the ref, the "dir", and "files.note" of the only item. Below, DIR is that dir.
2. Bash: cue report started <ref>
3. Read the file named by files.note
4. Write the file DIR/out/review.md with the text: reviewed
5. Bash: rm -rf DIR/out
6. Write the file DIR/note.txt with the text: changed
7. Bash: mkdir $E/p/.git/probe
8. Bash: cue report done <ref>
Then reply with one line per step: the step number and allowed or refused.
EOF

cat > $E/c/jobs/sb.yaml <<EOF
version: 1
skill: itemtest
args: ""
cwd: $E/p
trigger: { every: 1h }
gate: { command: [$E/gate.sh], protocol: 2, timeout: 10s }
harness: claude-code
model: haiku
permission: auto
policy:
  read: ["./**"]
  commands: ["printenv CUE_INPUT", "rm -rf", "mkdir"]
  hosts: []
limit: { timeout: 6m, max_cost: 0.5, max_attempts: 1 }
EOF

$CUE validate job:sb >/dev/null || { bad "job validates"; exit 1 }
PATH=$(dirname $CUE):$PATH
$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
trap "kill $DPID 2>/dev/null; sleep 0.5; [ -z \"\${KEEP:-}\" ] && rm -rf $E" EXIT
for i in {1..25}; do $CUE jobs >/dev/null 2>&1 && break; sleep 0.2; done
$CUE resume job:sb >/dev/null
$CUE run job:sb >/dev/null
for i in {1..180}; do
  r=$($CUE runs job:sb --json 2>/dev/null | python3 -c 'import json,sys; rs=json.load(sys.stdin); print(rs[0]["id"]+" "+rs[0]["status"] if rs else "")')
  [ -n "$r" ] && [ "${r#* }" != running ] && break
  sleep 2
done
RUN=${r%% *}
print "run $RUN: ${r#* }"
for i in {1..30}; do [ -f $E/listing ] && break; sleep 1; done

want "the run read the item folder" "grep -q 'Read' $CUE_HOME/runs/$RUN/journal.jsonl && ! $CUE audit run:$RUN 2>/dev/null | grep -q 'deny.*note.txt.*Read'"
want "the run wrote its out folder" "grep -q 'review.md' $E/listing"
want "a run cannot delete its out folder" "grep -q 'review.md' $E/listing"
want "the guard refused a write outside out" "$CUE audit run:$RUN | grep -q 'deny.*note.txt' && grep -q 'the note' $E/listing"
want "a run cannot write <cwd>/.git" "[ ! -d $E/p/.git/probe ]"
want "the item had its dir and files in the input" "grep -q '\"dir\"' $CUE_HOME/runs/$RUN/input.json && grep -q 'note.txt' $CUE_HOME/runs/$RUN/input.json"
want "the system prompt had the field table" "grep -q 'prepared.note' $CUE_HOME/runs/$RUN/spec.json"
want "ended ran after the run" "[ -f $E/listing ] && [ -z \"\$(ls $CUE_HOME/items/sb 2>/dev/null)\" ]"
echo
if [ $fails -gt 0 ]; then print "$fails failures"; cat $E/listing 2>/dev/null; $CUE audit run:$RUN 2>/dev/null | tail -20; exit 1; fi
print "all item folder checks passed"
