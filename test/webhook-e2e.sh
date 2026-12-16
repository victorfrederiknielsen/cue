#!/bin/zsh
# Checks webhook triggers end to end on an isolated daemon in a new folder
# /tmp/cue-hook.XXXXXX: signed GitHub-style requests with curl, and cue fire. It never
# touches your own daemon. Keep the daemon and the folder for a look in the TUI with KEEP=1;
# the script prints the folder and the command that stops the daemon.
set -u
cd ${0:A:h}/..
PORT=${PORT:-7461}
CUE=$PWD/bin/cue
go build -o $CUE ./cmd/cue || exit 1
# The folder is short: the daemon's socket path has a limit of 104 bytes on macOS.
E=$(mktemp -d /tmp/cue-hook.XXXXXX) || exit 1
DPID=
cleanup() {
  if [ -n "${KEEP:-}" ]; then
    print "kept $E; stop the daemon with: kill $DPID"
  else
    [ -n "$DPID" ] && { kill $DPID 2>/dev/null; sleep 0.5 }
    rm -rf $E
  fi
}
trap cleanup EXIT
mkdir -p $E/c/jobs $E/w
export CUE_HOME=$E/s CUE_CONFIG=$E/c CUE_NO_NOTIFY=1 CUE_HOOK_SECRET=s3cret
PATH=$(dirname $CUE):$PATH
wait_for() { for i in {1..$(( $1 * 5 ))}; do eval "$2" && return 0; sleep 0.2; done; return 1 }
fails=0
ok() { print "✓ $1" }
bad() { print "✗ $1"; fails=$((fails+1)) }

# The skill writes what it got from $CUE_INPUT and reports each item done.
cat > $E/w/skill.sh <<'EOF'
#!/bin/sh
cue report probe >/dev/null
python3 - >> "$PWD/ran.txt" <<'PY'
import json, os
for i in json.load(open(os.environ["CUE_INPUT"]))["items"]:
    print(i["source"], json.dumps(i.get("data", {}).get("webhook", {}).get("payload")))
PY
for r in $(python3 -c 'import json,os; [print(i["ref"]) for i in json.load(open(os.environ["CUE_INPUT"]))["items"]]'); do
  cue report started $r; cue report done $r
done
EOF
# The gate saves its input and makes one item per push delivery.
cat > $E/w/gate.sh <<'EOF'
#!/bin/sh
python3 -c '
import json, sys
inp = json.load(sys.stdin)
open("gate-input.json", "a").write(json.dumps(inp["trigger"]) + "\n")
evs = inp["trigger"].get("events", [])
items = [{"id": "push:" + e["payload"]["after"], "title": "push " + e["payload"]["after"]} for e in evs]
print(json.dumps({"version": 1, "items": items, "summary": "%d deliveries" % len(evs)}))'
EOF
chmod +x $E/w/skill.sh $E/w/gate.sh
cat > $E/w/fake-claude <<'EOF'
#!/bin/sh
[ "$1" = "--version" ] && { echo "2.1.318 (Claude Code)"; exit 0; }
exit 1
EOF
chmod +x $E/w/fake-claude
cat > $E/c/config.yaml <<EOF
harnesses:
  claude-code: { binary: $E/w/fake-claude }
secrets:
  github-hook: env:CUE_HOOK_SECRET
webhooks:
  listen: 127.0.0.1:$PORT
EOF
cat > $E/c/jobs/pr-review.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger:
  webhook:
    secret: github-hook
    signature: github
    events: [pull_request]
    when:
      action: [opened, synchronize]
      pull_request.draft: [false]
    params:
      pr: pull_request.number
      repo: repository.full_name
params:
  pr: { required: true, pattern: '^[0-9]+\$' }
  repo: { required: true, pattern: '^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+\$' }
item_id: "pr:{repo}#{pr}"
limit: { key: "pr:{repo}#{pr}" }
EOF
cat > $E/c/jobs/on-push.yaml <<EOF
version: 1
harness: exec
command: [/bin/sh, $E/w/skill.sh]
cwd: $E/w
trigger:
  webhook: { secret: github-hook, signature: hmac, events: [push] }
gate:
  command: [$E/w/gate.sh]
  timeout: 10s
EOF

$CUE validate | sed 's/^/  /'
$CUE daemon > $E/daemon.out 2>&1 &
DPID=$!
wait_for 5 "$CUE jobs >/dev/null 2>&1" || { cat $E/daemon.out; exit 1 }
for j in pr-review on-push; do $CUE resume job:$j >/dev/null; done
wait_for 5 "curl -s -o /dev/null http://127.0.0.1:$PORT/" || { bad "listener is not up"; cat $E/s/daemon.log; exit 1 }

# send <job> <event> <delivery> <body> [signature header] — prints "CODE BODY".
send() {
  print -rn -- "$4" > $E/body
  local sig=$(openssl dgst -sha256 -hmac "${6:-s3cret}" < $E/body | awk '{print $NF}')
  curl -s -w ' %{http_code}' -X POST "http://127.0.0.1:$PORT/hooks/$1" \
    -H "X-GitHub-Event: $2" -H "X-GitHub-Delivery: $3" -H "${5:-X-Hub-Signature-256}: sha256=$sig" \
    -H 'Content-Type: application/json' --data-binary @$E/body
}
expect() { # name want-code output
  local code=${3##* }
  if [ "$code" = "$2" ]; then ok "$1 → $code ${3% *}"; else bad "$1: want $2, got $3"; fi
}

PR='{"action":"opened","pull_request":{"number":12,"draft":false},"repository":{"full_name":"acme/web"}}'
print "\n== pr-review: a job without a gate"
expect "signed pull_request" 202 "$(send pr-review pull_request d-1 $PR)"
expect "same delivery again" 202 "$(send pr-review pull_request d-1 $PR)"
expect "same body, new delivery ID" 202 "$(send pr-review pull_request d-1b $PR)"
expect "new delivery, same PR" 200 "$(send pr-review pull_request d-2 ${PR/opened/synchronize})"
expect "draft PR" 200 "$(send pr-review pull_request d-3 ${PR/false/true})"
expect "ping event" 200 "$(send pr-review ping d-4 '{"zen":"hi"}')"
expect "bad signature" 404 "$(send pr-review pull_request d-5 $PR X-Hub-Signature-256 wrong)"
expect "unknown job" 404 "$(send nope pull_request d-6 $PR)"
code=$(curl -s -o /dev/null -w '%{http_code}' --path-as-is -X POST "http://127.0.0.1:$PORT/hooks/../jobs/pr-review/pause")
[ "$code" = 404 ] && ok "a path with .. → 404" || bad "a path with ..: want 404, got $code"
long=$(printf "x%.0s" {1..201})
expect "delivery ID over 200 bytes" 400 "$(send pr-review pull_request $long $PR)"
expect "param fails its pattern" 422 "$(send pr-review pull_request d-7 ${PR/12/\"12;rm\"})"
big=$(python3 -c 'print("{\"x\":\"" + "a"*1100000 + "\"}")')
expect "body over 1 MB" 413 "$(send pr-review pull_request d-8 $big)"
wait_for 10 "grep -q 'pr:acme/web#12' $E/w/ran.txt 2>/dev/null" && ok "the run read the payload: $(grep 'pr:acme' $E/w/ran.txt | cut -c1-80)" || bad "no run for pr:acme/web#12"

print "\n== cue fire"
$CUE fire job:pr-review --event pull_request --delivery f-1 --data '{"action":"synchronize","pull_request":{"number":13,"draft":false},"repository":{"full_name":"acme/web"}}' && ok "cue fire made an item" || bad "cue fire"
wait_for 10 "grep -q 'pr:acme/web#13' $E/w/ran.txt 2>/dev/null" && ok "the fired item ran" || bad "no run for pr:acme/web#13"

print "\n== on-push: a job with a gate, three deliveries in one check"
for n in 1 2 3; do
  expect "push $n" 202 "$(send on-push push p-$n "{\"after\":\"sha$n\"}" X-Cue-Signature)"
done
wait_for 10 "[ \$(grep -c 'push:sha' $E/w/ran.txt 2>/dev/null) -ge 3 ]" && ok "three pushes ran" || bad "pushes did not run"
gate_log() {
  python3 -c 'import json,sys
for l in open(sys.argv[1]):
    t = json.loads(l)
    print("    kind %s · %s" % (t["kind"], ", ".join(e["delivery"] for e in t.get("events", [])) or "none"))' $E/w/gate-input.json
}
print "  gate checks and the deliveries each one got:"; gate_log
# Deliveries that arrive while the gate runs wait for the next check, together.
print '#!/bin/sh\nsleep 2\nexec '$E'/w/gate.sh' > $E/w/slow-gate.sh
chmod +x $E/w/slow-gate.sh
sed "s|$E/w/gate.sh|$E/w/slow-gate.sh|" $E/c/jobs/on-push.yaml > $E/c/jobs/on-push.yaml.tmp && mv $E/c/jobs/on-push.yaml.tmp $E/c/jobs/on-push.yaml
sleep 1.5
: > $E/w/gate-input.json
for n in 4 5 6 7; do send on-push push p-$n "{\"after\":\"sha$n\"}" X-Cue-Signature >/dev/null; sleep 0.3; done
# A job gets one webhook check a minute (webhookCheckGap), so the second check can wait up
# to a minute after the first. The resync after the start can come sooner.
wait_for 75 "[ \$(grep -c 'push:sha' $E/w/ran.txt 2>/dev/null) -ge 7 ]" && ok "four more pushes ran" || bad "pushes 4-7 did not run"
print "  with a 2s gate:"; gate_log
[ $(wc -l < $E/w/gate-input.json) -lt 4 ] && ok "four deliveries took fewer than four gate checks" || bad "no batching"

print "\n== cue items, cue runs"
$CUE items | sed 's/^/  /'
$CUE runs | sed 's/^/  /' | head -8

# The trap stops the daemon and removes the folder, unless KEEP is set.
print
[ $fails = 0 ] && print "all webhook checks passed" || { print "$fails failed"; exit 1 }
