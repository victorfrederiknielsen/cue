#!/bin/zsh
# Starts the Run view fixture in /tmp/cue-jobs and adds more runs across its jobs, for the
# Jobs view council: done, failed, guarded, needs-you, reply, attach, and a running run.
# Prints the CUE_HOME and CUE_CONFIG to export. Stop it with: kill $(cat /tmp/cue-jobs/daemon.pid)
set -u
ROOT=${0:A:h}/..
export E=${E:-/tmp/cue-jobs}
zsh $ROOT/test/runview-fixture.sh >/dev/null
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
CUE=${CUE:-$ROOT/bin/cue}
# Each extra run comes from a new gate item with a real title: the gate hands out the
# next line of the job's list on every check.
cat > $E/w/gate-many.sh <<'GATE'
#!/bin/sh
cat >/dev/null
f=$1; n=$(cat $f.n 2>/dev/null || echo 0); n=$((n + 1)); echo $n > $f.n
t=$(sed -n "${n}p" $f)
[ -z "$t" ] && { printf '{"version":1,"items":[],"summary":"0 items"}\n'; exit 0; }
printf '{"version":1,"items":[{"id":"%s-%d","title":"%s"}],"summary":"1 item"}\n' "$(basename $f .txt)" $n "$t"
GATE
chmod +x $E/w/gate-many.sh
print -l "QA deploy-9: 0012" "QA deploy-10: 0013, 0014" "QA deploy-11: 0015" > $E/w/qa-long.txt
print -l "Add a move counter to the card page" "Move a card left with the h key" > $E/w/broken.txt
print -l "Bump lodash in web to 4.17.21" "Rate-limit the signup endpoint" > $E/w/guarded.txt
for j in qa-long broken guarded; do
  sed "s|command: \[$E/w/gate.sh, .*\]|command: [$E/w/gate-many.sh, $E/w/$j.txt]|" $E/c/jobs/$j.yaml > $E/c/jobs/$j.yaml.tmp && mv $E/c/jobs/$j.yaml.tmp $E/c/jobs/$j.yaml
done
sleep 2 # the daemon reloads the changed job files
for j in qa-long broken guarded qa-long broken qa-long guarded; do
  $CUE run job:$j >/dev/null 2>&1
  sleep 1.5
done
# An attach: a person who opened a finished run's session. It stays running.
DONE=$($CUE runs | awk '$2 == "qa-long" && $4 == "done" {print $1; exit}')
(script -q /dev/null $CUE attach $DONE </dev/null >$E/attach.out 2>&1 &)
sleep 2
# The streaming run again, so the list has a run in progress for the captures.
$CUE run job:qa-stream --no-gate --force >/dev/null 2>&1
sleep 3

# The dev-cue lifecycle of the UX document (screens 2 to 6): six jobs and one lifecycle file.
# Each job file is a copy of a fixture job. It has a gate and an every trigger, so each
# handover fits. council-prd streams a run, council-ux asks a question, and spec-draft stays
# paused, as every new job does. cue has no command that sets a budget hold, so build shows
# the green dot and not the red triangle of screen 2: only that row and the heading differ.
for n in triage council-engineering build spec-draft; do
  cp $E/c/jobs/qa-long.yaml $E/c/jobs/$n.yaml
done
cp $E/c/jobs/qa-stream.yaml $E/c/jobs/council-prd.yaml
cp $E/c/jobs/ask.yaml $E/c/jobs/council-ux.yaml
# The shared secrets and clone of the real file name values that this fixture does not have.
grep -v -e '^secrets:' -e '^  clone:' -e 'A clone outside' $ROOT/contrib/dev-cue/dev-cue.lifecycle.yaml | sed "s|^cwd: .*|cwd: $E/w|" > $E/c/jobs/dev-cue.lifecycle.yaml
sleep 2 # the daemon reloads the new files
$CUE validate lifecycle:dev-cue
for j in triage council-prd council-ux council-engineering build; do
  $CUE resume job:$j >/dev/null 2>&1
done
sleep 8 # council-prd runs and council-ux asks its question
$CUE jobs
print "break the lifecycle file (screen 6):  echo 'stages: [' >> $E/c/jobs/dev-cue.lifecycle.yaml"
print "restore it:                           grep -v '^stages: \\[\$' $E/c/jobs/dev-cue.lifecycle.yaml > $E/c/jobs/dev-cue.lifecycle.yaml.tmp && mv $E/c/jobs/dev-cue.lifecycle.yaml.tmp $E/c/jobs/dev-cue.lifecycle.yaml"
print "capture the screens:                  CUE_DRIVE_SCRIPT=test/drive/lifecycle.txt CUE_DRIVE_OUT=/tmp/cue-jobs/shots go test ./internal/tui -run TestDrive"
print "export CUE_HOME=$E/s CUE_CONFIG=$E/c"
