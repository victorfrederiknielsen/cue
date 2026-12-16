#!/bin/sh
# Prints an installation token of a GitHub App, valid for one hour. The token works only
# on the one repository and has only the permissions of one permission set:
#   jobs    (the default) what the dev-cue jobs need: contents and pull requests write,
#           checks and actions read
#   review  what a review App needs: pull requests write, metadata read (CUE-17.2)
#
# Usage: app-token.sh <app id> <owner/repo> [<keychain service> [jobs|review]]
#
# The app's private key is base64 in the Keychain, as the keychain service (default
# cue-dev-app). The key never goes to a file or into an argument. The Keychain read
# works only on macOS. On other platforms, set CUE_APP_KEY_FILE to a key file. Tests set
# CUE_APP_KEY_FILE to a key file and GITHUB_API to a local server instead.
#
# cue runs this as a secret command:
#   secrets: { CUE_DEV_TOKEN: { command: [<home>/.local/share/cue-dev/app-token.sh, <app id>, <owner/repo>], cache: 50m } }
set -eu
fail() { echo "app-token: $*" >&2; exit 1; }

[ $# -ge 2 ] && [ $# -le 4 ] || fail "usage: app-token.sh <app id> <owner/repo> [<keychain service> [jobs|review]]"
app=$1
repo=$2
service=${3:-cue-dev-app}
case ${4:-jobs} in
  jobs) perms='{"contents":"write","pull_requests":"write","checks":"read","actions":"read","metadata":"read"}' ;;
  review) perms='{"pull_requests":"write","metadata":"read"}' ;;
  *) fail "the permission set must be jobs or review: $4" ;;
esac
case $app in *[!0-9]*|'') fail "the app id must be a number: $app" ;; esac
# Only the characters GitHub allows in an owner and a repository name, so the name is
# safe in a URL and in JSON.
case $repo in
  */*/*|/*|*/|*..*|./*|*/.) fail "the repository must be <owner>/<name>: $repo" ;;
  */*) case $repo in *[!A-Za-z0-9._/-]*) fail "the repository must be <owner>/<name>: $repo" ;; esac ;;
  *) fail "the repository must be <owner>/<name>: $repo" ;;
esac
api=${GITHUB_API:-https://api.github.com}

if [ -n "${CUE_APP_KEY_FILE:-}" ]; then
  key=$(cat "$CUE_APP_KEY_FILE") || fail "cannot read $CUE_APP_KEY_FILE"
else
  key=$(/usr/bin/security find-generic-password -s "$service" -w 2>/dev/null | /usr/bin/base64 -d) ||
    fail "the private key is not in the keychain as $service"
fi
case $key in *"PRIVATE KEY-----"*) ;; *) fail "the keychain value is not a base64 private key" ;; esac

b64url() { /usr/bin/openssl base64 -A | tr '+/' '-_' | tr -d '='; }

# The JWT starts 60 seconds in the past against clock drift, and lasts 9 minutes; GitHub
# refuses more than 10.
now=$(date +%s)
head=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
body=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 540)) "$app" | b64url)
# The key reaches openssl through a pipe on fd 4. A here-document would put it in a
# temporary file.
sig=$(printf '%s\n' "$key" | {
  exec 4<&0
  printf '%s' "$head.$body" | /usr/bin/openssl dgst -sha256 -sign /dev/fd/4 2>/dev/null | b64url
}) || fail "cannot sign with the private key"
[ -n "$sig" ] || fail "cannot sign with the private key"
jwt=$head.$body.$sig

# jget KEY: prints one top-level field of the JSON on stdin. It uses plutil where it
# exists (macOS), and python3 otherwise. On a Mac without the Command Line Tools,
# /usr/bin/python3 is a stub that opens an install dialog, so macOS keeps plutil.
jget() {
  if [ -x /usr/bin/plutil ]; then
    /usr/bin/plutil -extract "$1" raw -o - -
  else
    /usr/bin/python3 -c 'import json, sys
v = json.load(sys.stdin)[sys.argv[1]]
if isinstance(v, (dict, list)):
    sys.exit(1)
sys.stdout.write(v if isinstance(v, str) else json.dumps(v))' "$1"
  fi
}

# call METHOD PATH [BODY]: prints the response body, or fails with GitHub's message.
# The JWT reaches curl as a config line on stdin, so it is not in curl's argument list.
# printf is a shell builtin, so it starts no process.
call() {
  out=$(printf 'header = "Authorization: Bearer %s"\n' "$jwt" | /usr/bin/curl -sS --config - --max-time 4 -X "$1" -w '\n%{http_code}' \
    -H 'Accept: application/vnd.github+json' \
    -H 'X-GitHub-Api-Version: 2022-11-28' ${3:+-d "$3"} "$api$2") || fail "$1 $2: no answer from GitHub"
  code=${out##*
}
  out=${out%
*}
  case $code in 2??) printf '%s' "$out" ;; *)
    msg=$(printf '%s' "$out" | jget message 2>/dev/null) || msg=$out
    fail "$1 $2: HTTP $code: $msg" ;;
  esac
}
field() { jget "$1" 2>/dev/null || fail "no $1 in GitHub's answer"; }

r=$(call GET "/repos/$repo/installation")
id=$(printf '%s' "$r" | field id)
case $id in *[!0-9]*|'') fail "the installation id is not a number" ;; esac
r=$(call POST "/app/installations/$id/access_tokens" "{\"repositories\":[\"${repo#*/}\"],\"permissions\":$perms}")
token=$(printf '%s' "$r" | field token)
printf '%s\n' "$token"
