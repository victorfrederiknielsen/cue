---
id: CUE-37
title: 'One command to update the daemon and the jobs'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

cue develops itself, so a merge to `main` often changes the daemon, the kit, or the
dev-cue jobs. The installed copies then differ from `main` until a person installs again.
In five days the user ran `bin/cue daemon install` by hand 12 times and asked for a
reinstall of the jobs about 12 times. On 2026-11-06: "Whats a way for me to easily
reinstall jobs (cmd)".

Stale installs caused two incidents:

- 2026-11-08: an install from a stale checkout put old gates back.
- 2026-11-09: the installed `auto-merge` gate lacked a rule that was already merged, and
  the user asked why PRs did not merge.

Add:

- **One update command.** It builds from a named commit of `main`, installs the daemon,
  and installs the lifecycle (`cue install lifecycle:`, CUE-16.3), in that order. It
  refuses a checkout that is behind `origin/main` unless the user names the commit.
- **A drift warning.** `cue doctor`, `cue show lifecycle:x`, and the TUI say when an
  installed job, gate, or the kit differs from its source, and from which commit the
  install came.
- The install records the source commit for each installed file.

## Open questions

- Does the update wait for runs in flight, or does it apply to the next run?
- On macOS the install signs the binary, and only the user starts it. The command stays a
  command of the user; no job runs it.
- Is "source" a git remote and branch in the lifecycle file, so drift can be checked
  without a local checkout?

## Source

The user's sessions, 2026-11-05 to 2026-11-09.
