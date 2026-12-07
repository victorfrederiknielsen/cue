#!/bin/sh
# Installs the dev-cue jobs: the gates, lib.ts, and the skills go to ~/.local/share/cue-dev,
# the job files to $CUE_CONFIG/jobs (default ~/.config/cue/jobs), and a clone of the
# repository to ~/.local/share/cue-dev/cue. Every new job starts paused.
# Pass the job names to install only some, such as: install.sh triage council-prd
set -eu
here=$(cd "$(dirname "$0")" && pwd)
home=$HOME/.local/share/cue-dev
jobs=${CUE_CONFIG:-$HOME/.config/cue}/jobs
cue=${CUE:-cue}
repo=${REPO:-https://github.com/victorfrederiknielsen/cue.git}
all="triage council-prd council-ux council-engineering spec-draft build review auto-merge"
[ $# -gt 0 ] || set -- $all

mkdir -p "$home" "$jobs"
if [ ! -d "$home/cue/.git" ]; then
  git clone --quiet "$repo" "$home/cue"
fi
cp "$here/lib.ts" "$home/lib.ts"
# Copy again each gate that is already installed, so that the gates and lib.ts always match.
for gate in triage.gate.ts council.gate.ts plain.gate.ts spec.gate.ts build.gate.ts review.gate.ts auto-merge.gate.ts; do
  if [ -f "$home/$gate" ]; then cp "$here/$gate" "$home/$gate"; fi
done
# The lifecycle file gives each job its repo, clone, branch, and cwd, so a partial install
# copies it too.
cp "$here/dev-cue.lifecycle.yaml" "$jobs/dev-cue.lifecycle.yaml"
cp "$here/app-token.sh" "$home/app-token.sh"
chmod 755 "$home/app-token.sh"
for name in "$@"; do
  case $name in
    triage) gate=triage.gate.ts skill=triage ;;
    council-prd|council-ux|council-engineering) gate=council.gate.ts skill=dev-council ;;
    council-plain) gate=plain.gate.ts skill=plain-engineering ;;
    spec-draft) gate=spec.gate.ts skill=spec-draft ;;
    build) gate=build.gate.ts skill=build ;;
    review) gate=review.gate.ts skill=review ;;
    auto-merge) gate=auto-merge.gate.ts skill= ;;
    *) echo "unknown job $name; expected one of: $all council-plain" >&2; exit 1 ;;
  esac
  cp "$here/$gate" "$home/$gate"
  "$cue" gate init "$home/$gate" >/dev/null
  cp "$here/$name.yaml" "$jobs/$name.yaml"
  # A job with no skill (auto-merge) has only a gate and a job file.
  if [ -z "$skill" ]; then
    echo "installed: $home/$gate, $jobs/$name.yaml"
    continue
  fi
  # The whole skill folder: dev-council also has its stage guides.
  rm -rf "$home/.claude/skills/$skill"
  mkdir -p "$home/.claude/skills"
  cp -R "$here/skills/$skill" "$home/.claude/skills/$skill"
  echo "installed: $home/$gate, $home/.claude/skills/$skill, $jobs/$name.yaml"
done
echo "shared: $home/lib.ts, $home/app-token.sh, the gate kit in $home/.cue/, and the clone in $home/cue"
