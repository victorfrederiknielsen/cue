#!/bin/bash
# End-to-end test of the Linux service: install, doctor, reinstall with a run in
# progress, a kill, a failed service, and uninstall. No model calls.
#
# It changes the real user's systemd units and lingering, so it stops unless
# CUE_SERVICE_E2E=1 is set. Run it on a CI runner or a throwaway machine.
# Needs a built bin/cue (or set CUE), sudo, python3, and systemd with user services.
set -u
if [ "${CUE_SERVICE_E2E:-}" != 1 ]; then
  echo "This test changes your systemd user units. Set CUE_SERVICE_E2E=1 to run it."
  exit 2
fi
CUE=${CUE:-$PWD/bin/cue}
UID_N=$(id -u)
UNITS=$HOME/.config/systemd/user
INSTALLED=$HOME/.local/share/cue/bin/cue
fails=0
ok()   { echo "ok   $1"; }
bad()  { echo "FAIL $1"; fails=$((fails+1)); }
want() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }
wait_for() { # $1 seconds, $2 condition
  local i
  for i in $(seq 1 $(( $1 * 5 ))); do eval "$2" && return 0; sleep 0.2; done
  return 1
}

E=$(mktemp -d)
BEFORE=$E/before
installed_by_test=0
cleanup() {
  if [ "$installed_by_test" = 1 ]; then
    "$CUE" daemon uninstall >/dev/null 2>&1
  fi
  rm -rf "$E"
}
trap cleanup EXIT

export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
mkdir -p "$E/c/jobs" "$E/w"
PATH=$(dirname "$CUE"):$PATH
export PATH

# 1. No user manager: install stops before it copies the binary.
had_binary=0
[ -e "$INSTALLED" ] && had_binary=1
if systemctl --user show-environment >/dev/null 2>&1; then
  ok "no user manager (skipped: the user manager already runs)"
else
  out=$("$CUE" daemon install 2>&1); code=$?
  want "install with no user manager exits 1" "[ $code = 1 ]"
  want "install says the manager does not answer" "echo \"\$out\" | grep -q 'systemd user service manager does not answer'"
  want "install left no unit file" "[ -z \"\$(ls -A '$UNITS' 2>/dev/null)\" ]"
  if [ "$had_binary" = 0 ]; then
    want "install did not copy the binary" "[ ! -e '$INSTALLED' ]"
  fi
fi

# 2. Start the user manager. Do not wait for is-system-running: it exits non-zero for
# degraded, which is common on hosted runners.
sudo loginctl enable-linger "$(id -un)"
export XDG_RUNTIME_DIR=/run/user/$UID_N
export DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$UID_N/bus
wait_for 30 "[ -e /run/user/$UID_N/systemd/private ]" || { bad "the user manager starts"; exit 1; }
ok "the user manager starts"

# 3. The fixture job: a run that sleeps 40 seconds.
cat > "$E/c/jobs/slow.yaml" <<EOF
version: 1
harness: exec
command: [/bin/sh, -c, "cue report probe; sleep 40; for r in \$(python3 -c 'import json,os; [print(i[\"ref\"]) for i in json.load(open(os.environ[\"CUE_INPUT\"]))[\"items\"]]'); do cue report started \$r; cue report done \$r; done"]
cwd: $E/w
params: { n: { required: true } }
item_id: "slow:{n}"
limit: { timeout: 120s }
EOF

# 4. The files before the install.
find "$HOME/.config" "$HOME/.local" 2>/dev/null | sort > "$BEFORE"

# 5. Install and doctor.
installed_by_test=1
"$CUE" daemon install; code=$?
want "install exits 0" "[ $code = 0 ]"
want "the daemon answers" "wait_for 10 \"'$CUE' jobs >/dev/null 2>&1\""
doc=$("$CUE" doctor 2>&1)
echo "$doc"
for c in service linger watchdog "socket path" journal; do
  want "doctor: $c passes" "echo \"\$doc\" | grep -q '^✓ $c '"
done
# These checks may fail on a runner. The test asserts only that doctor prints them.
for c in "journal disk" notifier; do
  want "doctor prints $c" "echo \"\$doc\" | grep -q '^[✓✗] $c '"
done

# 6. Reinstall with a run in progress.
"$CUE" resume job:slow >/dev/null
"$CUE" run job:slow --param n=1 >/dev/null
sleep 2
RUN=$("$CUE" runs job:slow --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
PID=$("$CUE" show run:"$RUN" --json | python3 -c '
import json,sys
ps = json.load(sys.stdin)["processes"] or []
sh = [p for p in ps if "shim" in p["cmd"]] or ps
print(sh[0]["pid"] if sh else 0)')
want "the run has a process" "[ '$PID' != 0 ]"
"$CUE" daemon install; code=$?
want "second install exits 0" "[ $code = 0 ]"
want "the run process survived the reinstall" "kill -0 $PID 2>/dev/null"
want "the run is still running" "[ \"\$('$CUE' show run:$RUN --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[\"run\"][\"status\"])')\" = running ]"
wait_for 90 "'$CUE' items job:slow --json | grep -q '\"done\"'" && ok "the run ends done" || bad "the run ends done"
want "the journal says re-adopted" "journalctl --user -u cue-daemon.service --no-pager | grep -q 're-adopted'"

# 6b. cue update with a run in progress. The origin is a local bare clone of this repository;
# the checkout holds a minimal lifecycle in contrib/up. No network.
REPO=$(git -C "$(dirname "$CUE")/.." rev-parse --show-toplevel)
GITC="git -c user.name=e2e -c user.email=e2e@example.com"
git clone -q --bare "$REPO" "$E/origin.git"
git --git-dir="$E/origin.git" update-ref refs/heads/main "$(git -C "$REPO" rev-parse HEAD)"
git clone -q -b main "$E/origin.git" "$E/up"
mkdir -p "$E/up/contrib/up/skills/s1"
cat > "$E/up/contrib/up/up.lifecycle.yaml" <<EOF
version: 1
name: up
cwd: $E/w
stages:
  - {job: upjob, approve: none}
EOF
cat > "$E/up/contrib/up/upjob.yaml" <<EOF
version: 1
skill: s1
trigger: {every: 5m}
policy: {commands: [ls]}
EOF
echo "skill" > "$E/up/contrib/up/skills/s1/SKILL.md"
$GITC -C "$E/up" add contrib/up
$GITC -C "$E/up" commit -q -m "add the fixture lifecycle"
$GITC -C "$E/up" push -q origin main
"$CUE" install lifecycle:up --from "$E/up/contrib/up" --yes >/dev/null; code=$?
want "install of the fixture lifecycle exits 0" "[ $code = 0 ]"
"$CUE" run job:slow --param n=2 >/dev/null
sleep 2
RUN=$("$CUE" runs job:slow --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[0]["id"])')
PID=$("$CUE" show run:"$RUN" --json | python3 -c '
import json,sys
ps = json.load(sys.stdin)["processes"] or []
sh = [p for p in ps if "shim" in p["cmd"]] or ps
print(sh[0]["pid"] if sh else 0)')
want "the second run has a process" "[ '$PID' != 0 ]"
(cd "$E/up" && "$CUE" update); code=$?
want "cue update exits 0 with a run in progress" "[ $code = 0 ]"
want "the run process survived cue update" "kill -0 $PID 2>/dev/null"
want "the record still names the checkout" "grep -q '^from: $E/up/contrib/up\$' '$E/c/installs/up.yaml'"
want "the source file names the built commit" "grep -q \"$(git -C "$E/up" rev-parse HEAD)\" '$E/c/installs/source/up.yaml'"
want "no worktree stays" "[ \"\$(git -C '$E/up' worktree list | wc -l | tr -d ' ')\" = 1 ]"
wait_for 90 "[ \"\$('$CUE' show run:$RUN --json | python3 -c 'import json,sys; print(json.load(sys.stdin)[\"run\"][\"status\"])')\" = done ]" \
  && ok "the run ends done after cue update" || bad "the run ends done after cue update"
# A checkout one commit behind origin/main is refused.
git -C "$E/up" reset -q --hard HEAD~1
out=$(cd "$E/up" && "$CUE" update 2>&1); code=$?
want "cue update from a stale checkout exits 1" "[ $code = 1 ]"
want "cue update names the way out" "echo \"\$out\" | grep -q 'Run git pull, or give --commit'"

# 7. A kill: systemd starts the daemon again within 60 seconds.
MAINPID=$(systemctl --user show -p MainPID --value cue-daemon.service)
kill -9 "$MAINPID"
wait_for 60 "'$CUE' jobs >/dev/null 2>&1 && [ \"\$(systemctl --user show -p MainPID --value cue-daemon.service)\" != '$MAINPID' ]" \
  && ok "the daemon answers again after a kill" || bad "the daemon answers again after a kill"

# 8. A failed service: kill the daemon until systemd trips the start limit.
for i in 1 2 3 4 5 6 7 8; do
  [ "$(systemctl --user show -p ActiveState --value cue-daemon.service)" = failed ] && break
  wait_for 20 "[ \"\$(systemctl --user show -p MainPID --value cue-daemon.service)\" != 0 ] || [ \"\$(systemctl --user show -p ActiveState --value cue-daemon.service)\" = failed ]"
  P=$(systemctl --user show -p MainPID --value cue-daemon.service)
  [ "$P" != 0 ] && kill -9 "$P"
  sleep 1
done
wait_for 30 "[ \"\$(systemctl --user show -p ActiveState --value cue-daemon.service)\" = failed ]" \
  && ok "the unit is failed after the start limit" || bad "the unit is failed after the start limit"
# journald reads the <4> prefix as the priority warning and removes it from the text, so
# look for the text at priority warning or higher.
if wait_for 60 "journalctl --user -u cue-watchdog.service -p warning --no-pager -o cat | grep -q 'failed and systemd stopped'"; then
  ok "the watchdog alerts at priority warning"
else
  bad "the watchdog alerts at priority warning"
  echo "     the journal of cue-watchdog.service, with each line's priority:"
  journalctl --user -u cue-watchdog.service --no-pager -o json --output-fields=PRIORITY,MESSAGE 2>&1 | tail -10 | sed 's/^/     /'
fi
"$CUE" daemon install >/dev/null; code=$?
want "install recovers a failed service" "[ $code = 0 ]"
want "the daemon answers after the recovery" "wait_for 10 \"'$CUE' jobs >/dev/null 2>&1\""

# 9. Uninstall.
"$CUE" daemon uninstall; code=$?
want "uninstall exits 0" "[ $code = 0 ]"
installed_by_test=0
for f in cue-daemon.service cue-watchdog.service cue-watchdog.timer; do
  want "$f is removed" "[ ! -e '$UNITS/$f' ]"
done
want "the daemon unit is not enabled" "! systemctl --user is-enabled cue-daemon.service >/dev/null 2>&1"
"$CUE" daemon uninstall >/dev/null; code=$?
want "a second uninstall exits 0" "[ $code = 0 ]"

# 10. What stays behind: the binary and its folders, and the unit folders. State is under
# the temporary CUE_HOME and stays. Go's telemetry folder (~/.config/go/telemetry) is not
# cue's: the go command writes a new counter file there each day, also during this test.
want "the store file is still there" "[ -e '$CUE_HOME/cue.db' ]"
find "$HOME/.config" "$HOME/.local" 2>/dev/null | sort > "$E/after"
extra=$(comm -13 "$BEFORE" "$E/after")
unexpected=""
while IFS= read -r p; do
  [ -z "$p" ] && continue
  case "$p" in
    "$HOME/.config" | "$HOME/.config/systemd" | "$UNITS" | "$UNITS/default.target.wants" | "$UNITS/timers.target.wants") ;;
    "$HOME/.local" | "$HOME/.local/share" | "$HOME/.local/share/cue" | "$HOME/.local/share/cue/bin" | "$INSTALLED") ;;
    "$HOME/.config/go" | "$HOME/.config/go/telemetry" | "$HOME/.config/go/telemetry/"*) ;;
    *) unexpected="$unexpected $p" ;;
  esac
done <<EOF
$extra
EOF
want "uninstall left only the expected paths (unexpected:${unexpected:- none})" "[ -z '$unexpected' ]"

echo
if [ "$fails" -gt 0 ]; then
  echo "$fails failed"
  exit 1
fi
echo "all passed"
