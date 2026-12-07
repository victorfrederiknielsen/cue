#!/bin/bash
# The upgrade check. It starts a new cue binary on state that the last release wrote, and
# checks that the jobs and the items are unchanged.
# Usage: test/upgrade-check.sh <new cue binary>
# Environment:
#   UPGRADE_FROM  the path of the old binary. It skips the download.
#   GH_REPO       the repository that holds the releases (default: GITHUB_REPOSITORY).
#   GH_TOKEN      the token that gh uses to read the releases.
# The script calls no model and adds no Go dependency. It needs python3, tar, and for the
# download gh. It runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu
new=${1:?usage: test/upgrade-check.sh <new cue binary>}
case $new in /*) ;; *) new=$PWD/$new ;; esac
[ -x "$new" ] || { echo "no cue binary at $new"; exit 1; }

# A short path: the daemon socket has a length limit (104 bytes on macOS).
T=/tmp/cue-upgrade-$$
rm -rf "$T"
mkdir -p "$T/c/jobs" "$T/w" "$T/dl"
PIDS=""
cleanup() {
  for p in $PIDS; do kill "$p" 2>/dev/null || true; done
  sleep 0.5
  rm -rf "$T"
}
trap cleanup EXIT

wait_for() { # $1 seconds, $2 condition
  for i in $(seq 1 $(( $1 * 5 ))); do eval "$2" && return 0; sleep 0.2; done
  return 1
}

# --- 1. Find the old binary.
old=${UPGRADE_FROM:-}
from=""
if [ -z "$old" ]; then
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  case $os in darwin | linux) ;; *) echo "unsupported os $os"; exit 1 ;; esac
  arch=$(uname -m)
  case $arch in
    aarch64 | arm64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) echo "unsupported architecture $arch"; exit 1 ;;
  esac
  repo=${GH_REPO:-${GITHUB_REPOSITORY:-}}
  [ -n "$repo" ] || { echo "set GH_REPO or GITHUB_REPOSITORY, or set UPGRADE_FROM"; exit 1; }
  tags=$(gh release list --repo "$repo" --limit 20 --json tagName,isDraft --jq '.[] | select(.isDraft | not) | .tagName') || { echo "gh release list failed"; exit 1; }
  for tag in $tags; do
    d=$T/dl/$tag
    mkdir -p "$d"
    if ! gh release download "$tag" --repo "$repo" --pattern "cue-*-$os-$arch.tar.gz" --pattern SHA256SUMS --dir "$d" > "$T/dl.out" 2>&1; then
      if grep -q 'no assets match' "$T/dl.out"; then continue; fi
      cat "$T/dl.out"
      echo "gh release download $tag failed"
      exit 1
    fi
    if ls "$d"/cue-*-"$os"-"$arch".tar.gz >/dev/null 2>&1; then
      from=$tag
      break
    fi
  done
  if [ -z "$from" ]; then
    echo "upgrade check skipped: no earlier release has a $os-$arch archive"
    exit 0
  fi
  archive=$(cd "$d" && ls cue-*-"$os"-"$arch".tar.gz | head -1)
  # Check the download against SHA256SUMS before the script runs it.
  (
    cd "$d"
    grep "  $archive\$" SHA256SUMS > check.txt || { echo "SHA256SUMS has no line for $archive"; exit 1; }
    if command -v shasum >/dev/null 2>&1; then shasum -a 256 -c check.txt; else sha256sum -c check.txt; fi
  ) || { echo "the checksum of $archive does not match SHA256SUMS"; exit 1; }
  tar -xzf "$d/$archive" -C "$d"
  old=$d/${archive%.tar.gz}/cue
  [ -x "$old" ] || { echo "the archive $archive has no cue binary"; exit 1; }
  echo "old binary: $from"
else
  from=$old
  case $old in /*) ;; *) old=$PWD/$old ;; esac
  [ -x "$old" ] || { echo "no cue binary at $old"; exit 1; }
fi
# gh and its token are not needed any more, and the daemons do not see them.
unset GH_TOKEN GITHUB_TOKEN 2>/dev/null || true

# --- 2. Write state with the old binary.
export CUE_HOME=$T/s CUE_CONFIG=$T/c CUE_NO_NOTIFY=1

# A gate that reports two items.
cat > "$T/w/gate.sh" <<'EOF'
#!/bin/sh
cat >/dev/null
printf '{"version":1,"items":[{"id":"a1","title":"A"},{"id":"ask1","title":"Ask"},{"id":"fly1","title":"Fly"}],"gone":[],"cursor":{"n":1},"summary":"test"}\n'
EOF
# A skill stand-in: reports the first item done and the second one needs-input. The third
# item stays in flight: the run waits for the file go, which the script writes after the
# upgrade, and then reports the item done.
cat > "$T/w/skill.sh" <<EOF
#!/bin/sh
cue report probe >/dev/null
for ref in \$(python3 -c 'import json,os; [print(i["ref"]+" "+i["source"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]' | tr ' ' '|'); do
  r=\${ref%%|*}; s=\${ref#*|}
  case "\$s" in
    ask*) cue report started \$r; cue report needs-input \$r "what now?" ;;
    fly*) cue report started \$r
          for i in \$(seq 1 300); do [ -e $T/w/go ] && break; sleep 0.2; done
          cue report done \$r ;;
    *)    cue report started \$r; cue report done \$r ;;
  esac
done
cue report summary "handled \$CUE_MODE"
EOF
chmod +x "$T/w/gate.sh" "$T/w/skill.sh"
cat > "$T/c/jobs/t.yaml" <<EOF
version: 1
harness: exec
command: [/bin/sh, $T/w/skill.sh]
cwd: $T/w
trigger: { every: 30s }
gate:
  command: [$T/w/gate.sh]
  timeout: 10s
limit:
  max_attempts: 2
  timeout: 120s
EOF

# start_daemon <binary> <log file>: sets DPID.
start_daemon() {
  PATH=$(dirname "$1"):$PATH "$1" daemon > "$2" 2>&1 &
  DPID=$!
  PIDS="$PIDS $DPID"
}
# stop_daemon <pid>: ends the daemon and waits until it has exited.
stop_daemon() {
  kill "$1" 2>/dev/null || true
  for i in $(seq 1 50); do kill -0 "$1" 2>/dev/null || break; sleep 0.2; done
}
# item_status <binary> <source id>
item_status() {
  "$1" items --json | python3 -I -c 'import json,sys; print({i["source_id"]: i["status"] for i in json.load(sys.stdin) or []}.get(sys.argv[1]))' "$2"
}

start_daemon "$old" "$T/old.log"
old_pid=$DPID
wait_for 10 '"$old" jobs >/dev/null 2>&1' || { echo "the old daemon does not answer"; cat "$T/old.log"; exit 1; }
"$old" resume job:t >/dev/null
wait_for 30 '[ "$(item_status "$old" a1)" = done ] && [ "$(item_status "$old" ask1)" = waiting ] && [ "$(item_status "$old" fly1)" = started ]' || {
  echo "the old binary did not reach the expected state (a1 done, ask1 waiting, fly1 started)"
  "$old" items --json || true
  cat "$T/old.log"
  exit 1
}
"$old" jobs --json > "$T/jobs.old"
"$old" items --json > "$T/items.old"
# Install a lifecycle with the old binary. An old install has no source file. A release that
# has no install command, or no install record, skips the doctor check in step 4.
installed_old=no
mkdir -p "$T/src"
cat > "$T/src/flow.lifecycle.yaml" <<EOF
version: 1
name: flow
stages:
  - {job: u, approve: none}
EOF
cat > "$T/src/u.yaml" <<EOF
version: 1
harness: exec
command: [/bin/true]
cwd: $T/w
trigger: { every: 24h }
EOF
if "$old" install lifecycle:flow --from "$T/src" > "$T/install.old" 2>&1 && [ -f "$T/c/installs/flow.yaml" ]; then
  installed_old=yes
else
  echo "note: the old binary writes no install record; the source-commit check is skipped"
fi
"$old" jobs --json > "$T/jobs.old"
stop_daemon "$old_pid"

# --- 3. Start the new binary on the same state.
start_daemon "$new" "$T/new.log"
new_pid=$DPID
wait_for 10 '"$new" jobs >/dev/null 2>&1' || { echo "the new daemon does not answer"; cat "$T/new.log"; exit 1; }

# --- 4. Compare, without the fields that change with time.
"$new" jobs --json > "$T/jobs.new"
"$new" items --json > "$T/items.new"
if ! python3 -I - "$T/jobs.old" "$T/items.old" "$T/jobs.new" "$T/items.new" <<'PY'
import json, sys

old_jobs, old_items, new_jobs, new_items = [json.load(open(p)) or [] for p in sys.argv[1:5]]
ITEM = ["id", "job", "source_id", "key", "title", "status", "attempts", "requeues",
        "question", "answer", "gone", "run_id"]

def items(rows):
    keep = [{k: i.get(k) for k in ITEM} for i in rows]
    return sorted(keep, key=lambda i: (i["job"], i["source_id"]))

def jobs(rows):
    keep = [{"name": j["name"],
             "paused": (j.get("state") or {}).get("paused"),
             "holds": (j.get("state") or {}).get("holds") or {}} for j in rows]
    return sorted(keep, key=lambda j: j["name"])

a = {"jobs": jobs(old_jobs), "items": items(old_items)}
b = {"jobs": jobs(new_jobs), "items": items(new_items)}
if a != b:
    print("the lists differ after the upgrade")
    print("--- old binary"); print(json.dumps(a, indent=2, sort_keys=True))
    print("--- new binary"); print(json.dumps(b, indent=2, sort_keys=True))
    sys.exit(1)
PY
then
  echo "upgrade check failed"
  exit 1
fi

# --- 4b. The new binary reads an old install: the source commit is unknown, and that is not drift.
if [ "$installed_old" = yes ]; then
  "$new" doctor > "$T/doctor.out" 2>&1 || true
  if ! grep -q 'lifecycle:flow.*source commit unknown' "$T/doctor.out" ||
    ! grep -q 'drift: none' "$T/doctor.out" ||
    grep -q 'differ from the source folder' "$T/doctor.out"; then
    echo "cue doctor does not say 'source commit unknown' and 'drift: none' for an old install"
    cat "$T/doctor.out"
    echo "upgrade check failed"
    exit 1
  fi
fi

# --- 5. The run that was in flight during the upgrade ends as before: the new daemon
# follows the old shim, and the item that the run held reaches done.
touch "$T/w/go"
wait_for 30 '[ "$(item_status "$new" fly1)" = done ]' || {
  echo "the run in flight during the upgrade did not end (fly1 is not done)"
  "$new" items --json || true
  cat "$T/new.log"
  exit 1
}

# --- 6. The trap stops the new daemon and removes the folder.
stop_daemon "$new_pid"
echo "upgrade check passed: $from -> $new"
