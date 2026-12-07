#!/bin/bash
# Checks that a tag can start a release: the tag has the form v<major>.<minor>.<patch>
# (with an optional suffix), and the notes file <folder>/<tag>.md exists and has content.
# Usage: test/release-check.sh <tag> [folder]    (folder defaults to docs/releases)
# The script runs in bash 3.2 (macOS) and in bash 5 (Linux).
set -eu
tag=${1:?usage: test/release-check.sh <tag> [folder]}
folder=${2:-docs/releases}
re='^v[0-9]+\.[0-9]+\.[0-9]+'
if ! [[ $tag =~ $re ]]; then
  echo "tag $tag is not v<major>.<minor>.<patch>"
  exit 1
fi
if [ ! -s "$folder/$tag.md" ]; then
  echo "the notes file $folder/$tag.md is missing or empty"
  exit 1
fi
echo "release check passed for $tag"
