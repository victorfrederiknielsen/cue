#!/bin/bash
# Checks the GitHub workflows:
#   - each action is pinned to a full commit SHA, with its version in a comment
#     (uses: owner/repo@<40 hex> # vX.Y.Z);
#   - the only write permission is contents in the publish job of release.yml;
#   - a job with a write permission checks out no code of the repository;
#   - release.yml runs test/release-check.sh on the tag.
# Usage: test/workflow-check.sh [folder]    (folder defaults to .github/workflows)
# The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu
dir=${1:-.github/workflows}
fails=0
bad() { echo "workflow-check: $*"; fails=$((fails + 1)); }

allowed="release.yml publish contents"

for f in "$dir"/*.yml; do
  [ -f "$f" ] || { echo "workflow-check: no workflows in $dir"; exit 1; }
  name=$(basename "$f")
  # Every uses: line that is not a comment.
  grep -nE '^[[:space:]]*(-[[:space:]]+)?uses:' "$f" | while IFS= read -r l; do
    if ! printf '%s\n' "$l" | grep -qE 'uses:[[:space:]]+[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}[[:space:]]+#[[:space:]]+v[0-9]+\.[0-9]+\.[0-9]+[[:space:]]*$'; then
      echo "workflow-check: $name:${l%%:*}: an action is not pinned to a commit SHA with a # vX.Y.Z comment: ${l#*:}"
      exit 1
    fi
  done || fails=$((fails + 1))

  # Each write permission as "<file> <job> <permission>". The job is "(workflow)" for the
  # permissions of the whole workflow. Comments do not count.
  writes=$(awk -v name="$name" '
    { sub(/[[:space:]]+#.*$/, "") }
    /^[[:space:]]*#/ { next }
    /^[^[:space:]]/ { injobs = ($0 ~ /^jobs:/); job = "(workflow)"; }
    injobs && /^  [A-Za-z0-9_-]+:[[:space:]]*$/ { job = $1; sub(/:$/, "", job) }
    {
      s = $0
      while (match(s, /[a-z-]+:[[:space:]]*write(-all)?/)) {
        m = substr(s, RSTART, RLENGTH)
        k = m; sub(/:.*/, "", k)
        print name " " job " " k
        s = substr(s, RSTART + RLENGTH)
      }
    }' "$f")
  if [ -n "$writes" ]; then
    printf '%s\n' "$writes" | while IFS= read -r w; do
      if ! printf '%s\n' "$allowed" | grep -qxF "$w"; then
        echo "workflow-check: $name: a write permission that no rule allows: $w"
        exit 1
      fi
    done || fails=$((fails + 1))
    # A job with a write permission runs no code of the repository.
    for job in $(printf '%s\n' "$writes" | awk '{print $2}' | sort -u); do
      [ "$job" != "(workflow)" ] || continue
      if awk -v job="$job" '
          /^  [A-Za-z0-9_-]+:[[:space:]]*$/ { cur = $1; sub(/:$/, "", cur) }
          cur == job && /uses:[[:space:]]+actions\/checkout@/ { found = 1 }
          END { exit !found }' "$f"; then
        bad "$name: the job $job has a write permission and checks out the repository"
      fi
    done
  fi
done

if [ -f "$dir/release.yml" ]; then
  grep -qE '^[[:space:]]+run:[[:space:]]+test/release-check\.sh "\$GITHUB_REF_NAME"[[:space:]]*$' "$dir/release.yml" ||
    bad "release.yml does not run test/release-check.sh \"\$GITHUB_REF_NAME\""
else
  bad "no release.yml in $dir"
fi

[ "$fails" -eq 0 ] || exit 1
echo "workflow check passed"
