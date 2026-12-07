#!/bin/zsh
# Starts an isolated cue daemon with sample jobs in several states, for TUI reviews.
# Prints the CUE_HOME and CUE_CONFIG to export. Stop it with: kill $(cat $E/daemon.pid)
set -u
CUE=${CUE:-$PWD/bin/cue}
E=${E:-/tmp/cue-council}
[ -f $E/daemon.pid ] && kill $(cat $E/daemon.pid) 2>/dev/null; sleep 0.5
rm -rf $E; mkdir -p $E/c/jobs $E/w
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
PATH=$(dirname $CUE):$PATH
wait_for() { for i in {1..$(( $1 * 5 ))}; do eval "$2" && return 0; sleep 0.2; done; return 1 }

cat > $E/w/gate.sh <<EOF
#!/bin/sh
cat >/dev/null
printf '{"version":1,"items":[%s],"cursor":{"n":1},"summary":"%s"}\n' "\$(cat $E/w/items.\$1 2>/dev/null)" "\$(cat $E/w/summary.\$1 2>/dev/null || echo quiet)"
EOF
chmod +x $E/w/gate.sh
cat > $E/w/skill.sh <<'EOF'
#!/bin/sh
cue report probe >/dev/null
for ref in $(python3 -c 'import json,os; [print(i["ref"]+"|"+i["source"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]'); do
  r=${ref%%|*}; s=${ref#*|}
  case "$s" in
    *1210*ask*) cue report started $r; cue report needs-input $r "The billing change has no migration test. Merge it anyway?" ;;
    *1211*ask*) cue report started $r; cue report needs-input $r "Three teams still link to the legacy login page. Drop it now, or after the next release?" ;;
    *ask*)  cue report started $r; cue report needs-input $r "Approve with the open nit on line 42?" ;;
    *fail*) cue report started $r; cue report failed $r "the PR is a draft" ;;
    *quiet*) : ;;
    *slow*) cue report started $r; sleep 1500; cue report done $r ;;
    *)     cue report started $r; sleep 1; cue report done $r ;;
  esac
done
cue report summary "Reviewed the new pull requests"
EOF
chmod +x $E/w/skill.sh
cat > $E/w/fake-claude <<'EOF'
#!/bin/sh
[ "$1" = "--version" ] && { echo "2.1.318 (Claude Code)"; exit 0; }
exit 1
EOF
chmod +x $E/w/fake-claude
cat > $E/c/config.yaml <<EOF
harnesses:
  claude-code: { binary: $E/w/fake-claude }
EOF

job() { # name gate-arg trigger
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
  max_attempts: 1
  timeout: 20s
EOF
}
job review-prs prs 10m
job triage-issues issues 15m
job sync-docs docs 1h
cat > $E/c/jobs/nightly-digest.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, -c, "cue report probe; sleep 1"]
cwd: $E/w
trigger: { cron: "0 7 * * 1-5" }
EOF
cat > $E/c/jobs/ask-claude.yaml <<EOF
version: 1
skill: dev:review
args: "{pr}"
params: { pr: { required: true } }
item_id: "pr:{pr}"
cwd: $E/w
policy: { commands: ["gh pr view"], repos: ["acme/web"] }
EOF
cat > $E/c/jobs/broken.yaml <<EOF
version: 1
skill: x
trigger: { every: 1s }
policy: { commands: ["curl"] }
EOF

print -n '{"id":"pr:acme/web#1201:opened","title":"Add dark mode toggle"},{"id":"pr:acme/web#1202:opened-ask","title":"Refactor auth middleware"},{"id":"pr:acme/api#88:opened-fail","title":"WIP: rate limits"},{"id":"pr:acme/api#90:opened","title":"Bump Go to 1.26"}' > $E/w/items.prs
print -n '4 new pull requests' > $E/w/summary.prs
print -n '{"id":"issue:acme/web#77-quiet","title":"Login button misaligned"},{"id":"issue:acme/web#78","title":"Typo on pricing page"}' > $E/w/items.issues
print -n '2 new issues' > $E/w/summary.issues

$CUE daemon > $E/daemon.out 2>&1 &
print $! > $E/daemon.pid
wait_for 5 "$CUE jobs >/dev/null 2>&1" || { cat $E/daemon.out; exit 1 }
for j in review-prs triage-issues sync-docs ask-claude; do $CUE resume job:$j >/dev/null; done
sleep 8
# A second check of review-prs finds nothing new, so the gate log has a quiet row.
print -n '' > $E/w/items.prs; print -n '0 new' > $E/w/summary.prs
$CUE run job:review-prs >/dev/null 2>&1
# The fake claude exits at once, so ask-claude gets a harness hold.
$CUE run job:ask-claude --param pr=https://github.com/acme/web/pull/1203 >/dev/null 2>&1
sleep 4
$CUE pause job:sync-docs >/dev/null
print "export CUE_HOME=$E/s CUE_CONFIG=$E/c"
