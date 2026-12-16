#!/bin/zsh
# Checks the forwarder end to end on an isolated daemon in a new folder /tmp/cue-fwd.XXXXXX:
# the daemon runs a fake `gh` that posts signed deliveries to POST /hooks, and a gate check
# must start within 2 seconds of a post. It never touches your own daemon, and it needs no
# network and no real gh. KEEP=1 keeps the daemon and the folder; the script prints the
# folder and the command that stops the daemon.
set -u
cd ${0:A:h}/..
PORT=${PORT:-7462}
CUE=$PWD/bin/cue
go build -o $CUE ./cmd/cue || exit 1
# The folder is short: the daemon's socket path has a limit of 104 bytes on macOS.
E=$(mktemp -d /tmp/cue-fwd.XXXXXX) || exit 1
DPID=
cleanup() {
  if [ -n "${KEEP:-}" ]; then
    print "kept $E; stop the daemon with: kill $DPID"
  else
    [ -n "$DPID" ] && { kill $DPID 2>/dev/null; sleep 1 }
    [ -f $E/w/gh.pid ] && kill $(cat $E/w/gh.pid) 2>/dev/null
    rm -rf $E
  fi
}
trap cleanup EXIT
mkdir -p $E/c/jobs $E/w/bin
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1
PATH=$(dirname $CUE):$PATH
wait_for() { for i in {1..$(( $1 * 10 ))}; do eval "$2" && return 0; sleep 0.1; done; return 1 }
fails=0
ok() { print "✓ $1" }
bad() { print "✗ $1"; fails=$((fails+1)) }
now() { python3 -c 'import time; print(time.time())' }

# The fake gh posts a ping, then a signed push for each post-*.json file in its folder.
cat > $E/w/bin/gh <<EOF
#!/bin/sh
D=$E/w
echo \$\$ > \$D/gh.pid
echo "\$@" > \$D/gh.args
for a in "\$@"; do
  case "\$a" in --url=*) url=\${a#--url=};; --secret=*) secret=\${a#--secret=};; esac
done
post() {
  sig=\$(printf %s "\$3" | openssl dgst -sha256 -hmac "\$secret" | awk '{print \$NF}')
  curl -s -o /dev/null -X POST "\$url" -H "X-GitHub-Event: \$1" -H "X-GitHub-Delivery: \$2" \\
    -H "X-Hub-Signature-256: sha256=\$sig" -H 'Content-Type: application/json' --data-binary "\$3"
}
post ping ping-\$\$ '{"zen":"hi","repository":{"full_name":"acme/web"}}'
while true; do
  for f in \$D/post-*.json; do
    [ -f "\$f" ] || continue
    post push "\$(basename \$f .json)" "\$(cat \$f)"
    rm -f "\$f"
  done
  sleep 0.1
done
EOF
chmod +x $E/w/bin/gh
# The gate saves the trigger kind of each check and makes one item for each pushed commit.
cat > $E/w/gate.sh <<'EOF'
#!/bin/sh
python3 -c '
import json, sys
inp = json.load(sys.stdin)
t = inp["trigger"]
open("gate-input.json", "a").write(json.dumps({"kind": t["kind"], "events": len(t.get("events", []))}) + "\n")
items = [{"id": "push:" + e["payload"]["after"], "title": "push"} for e in t.get("events", [])]
print(json.dumps({"version": 1, "items": items, "summary": "%d deliveries" % len(items)}))'
EOF
cat > $E/w/skill.sh <<'EOF'
#!/bin/sh
cue report probe >/dev/null
for r in $(python3 -c 'import json,os; [print(i["ref"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]'); do
  cue report started $r; cue report done $r
done
EOF
cat > $E/w/fake-claude <<'EOF'
#!/bin/sh
[ "$1" = "--version" ] && { echo "2.1.318 (Claude Code)"; exit 0; }
exit 1
EOF
chmod +x $E/w/gate.sh $E/w/skill.sh $E/w/fake-claude
cat > $E/c/config.yaml <<EOF
path: $E/w/bin:/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin
harnesses:
  claude-code: { binary: $E/w/fake-claude }
webhooks:
  listen: 127.0.0.1:$PORT
  forward:
    - repo: acme/web
      events: [push]
EOF
cat > $E/c/jobs/on-push.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger:
  every: 30m
  webhook: { secret: github-hook, signature: github, events: [push] }
gate:
  command: [$E/w/gate.sh]
  timeout: 10s
EOF

$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1" || { cat $E/daemon.out; exit 1 }
$CUE resume job:on-push >/dev/null

print "== the forwarder starts"
wait_for 10 "$CUE webhook forward status 2>&1 | grep -q 'acme/web  up'" && ok "status: $($CUE webhook forward status)" || { bad "the forwarder is not up: $($CUE webhook forward status 2>&1)"; cat $E/daemon.out; }
# "up" means the child started; the fake gh writes its arguments a moment later.
wait_for 5 "[ -s $E/w/gh.args ]"
grep -q -- '--repo=acme/web --events=push --url=http://127.0.0.1:'$PORT'/hooks --secret=' $E/w/gh.args && ok "gh got the fixed argument list" || bad "gh arguments: $(cut -d= -f1-3 $E/w/gh.args)"
[ "$(stat -f %Lp $E/s/forward.secret 2>/dev/null || stat -c %a $E/s/forward.secret)" = 600 ] && ok "forward.secret has mode 0600" || bad "forward.secret mode"

print "\n== a signed push starts a check within 2 seconds"
wait_for 35 "[ -s $E/w/gate-input.json ]" && ok "the resync after the start ran: $(head -1 $E/w/gate-input.json)" || bad "no resync check after the start"
: > $E/w/gate-input.json
t0=$(now)
print -rn '{"after":"sha1","repository":{"full_name":"acme/web"}}' > $E/w/post-1.json.tmp && mv $E/w/post-1.json.tmp $E/w/post-1.json
if wait_for 2 "grep -q webhook $E/w/gate-input.json 2>/dev/null"; then
  ok "a check started $(python3 -c "print(round($(now) - $t0, 1))") s after the post: $(head -1 $E/w/gate-input.json)"
else
  bad "no check within 2 seconds"
fi
wait_for 10 "$CUE items 2>/dev/null | grep -q 'push:sha1'" && ok "the push became an item" || bad "no item for the push"
$CUE webhook forward status | grep -q 'last delivery [0-9]*s ago' && ok "status shows the last delivery" || bad "no last delivery in the status"

print "\n== the forwarder restarts, and a resync follows"
: > $E/w/gate-input.json
kill $(cat $E/w/gh.pid)
wait_for 10 "$CUE webhook forward status | grep -q 'restarts 1'" && ok "the supervisor restarted gh: $($CUE webhook forward status)" || bad "no restart: $($CUE webhook forward status)"
# The resync of the start was under 5 minutes ago, so this restart makes no second one.
sleep 1
[ ! -s $E/w/gate-input.json ] && ok "no second resync within 5 minutes" || bad "a resync ran again: $(cat $E/w/gate-input.json)"

print "\n== a forged delivery"
body='{"after":"evil"}'
sig=$(printf %s "$body" | openssl dgst -sha256 -hmac wrong | awk '{print $NF}')
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:$PORT/hooks -H 'X-GitHub-Event: push' -H 'X-GitHub-Delivery: forged-1' -H "X-Hub-Signature-256: sha256=$sig" --data-binary "$body")
[ "$code" = 404 ] && ok "a bad signature gets 404" || bad "a bad signature got $code"

print "\n== cue stats"
$CUE stats --since 1d | grep -A3 'on-push' | sed 's/^/  /'
$CUE stats --since 1d | grep -q 'missed events' && ok "stats shows the missed events" || bad "no missed events line"

# The trap stops the daemon and the fake gh, and removes the folder, unless KEEP is set.
print
[ $fails = 0 ] && print "all forwarder checks passed" || { print "$fails failed"; exit 1 }
