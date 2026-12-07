---
id: CUE-13
title: 'Let the engineering council run spikes'
status: Done
assignee: []
created_date: '2026-11-07 00:00'
labels: []
dependencies: []
---

## Description

A spike is a small experiment on real infrastructure that answers a question the design
depends on. It belongs before the design is final, in the engineering council: its
findings go into the engineering document, the spec is written from them, and the build
never waits for a spike.

Today the spikes come too late. Two approved specs ask the build to wait for one, and on
2026-11-07 both builds stopped and asked a person:

- **CUE-7.4** needs 8 checks on Ubuntu 24.04, with the pinned Claude Code and bubblewrap,
  written up in `docs/specs/cue-7.4/spike.md` (spec Design 1).
- **CUE-11.2** needs a real run of `gh webhook forward` on a test repository, to record
  its rights, flags, reconnect behaviour, and the `check_suite` payload (spec step 0).

The engineering council cannot run a spike today. Its run may only read and search the
repository: it has no build commands, no network, and runs no code.

Let the engineering council run spikes locally:

- When a design depends on a fact that only an experiment can show, the council writes a
  spike: a short script with the question it answers.
- The spike runs on this Mac, inside the sandbox, with only the access that it needs.
- The engineering document records each spike: the question, the command, the output,
  and the answer. The council decides the design from the answers.
- spec-draft writes the spec from those answers. A spec no longer asks the build to wait
  for a spike.

## Open questions

- **Who decides that a spike is needed.** The triage plan, which already names the
  stages and their reasons, or the council chair during the stage.
- **What a spike may run.** Today the guard lets a council run read only. A spike needs to
  run code, such as `go run` or a shell script, in the sandbox. Decide the commands, the
  time limit, and that a spike writes only to the item's `out/` folder.
- **Linux on a Mac.** The CUE-7.4 spike needs Linux. Options: a local VM or container,
  such as Lima or OrbStack, that the sandbox may start; or a GitHub-hosted runner as a
  fallback. A runner needs one workflow written by hand, because a job may not change
  `.github/`.
- **Services and secrets.** The CUE-11.2 spike needs network, a token with webhook rights,
  and a test repository. The guard can grant one command with a secret through
  `policy.egress`. Decide which grants a spike may get, and how a test repository and its
  webhooks are cleaned up.
- **A model key.** The CUE-7.4 spike runs a real Claude Code. Decide whether a spike may
  start one, and with what budget.
- **Where the evidence goes.** In the engineering document, or in
  `docs/specs/<task>/spike.md`, which the council's PR adds next to it.
- **CUE-7.4.** A person ran the CUE-11.2 spike by hand on 2026-11-07; its notes are in
  `docs/specs/cue-11.2.md` and show the format that a spike's evidence can take. CUE-7.4's
  spike still waits. Decide whether it waits for this task, or a person runs it in a
  local Linux container now.
