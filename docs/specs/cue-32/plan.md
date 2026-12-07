---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-32: Revisions as a feature of cue

## Why this size
- **state**: the task adds a transition to the item state machine, stores the revision count and used requests, and moves the markers in open PRs to the store. This is one reason.
- **reach** does not apply: the guard, sandbox, secrets, and egress stay as they are. The trust rules in `requestFrom` stay in force. The security persona still sits on the council, because request text is third-party input.
- **platform**, **journey**, and **product** do not apply: no new platform, the TUI and `cue show` change by one field, and the task answers who it is for and what is in scope.
- One reason gives size medium with the `engineering` stage. Round 2 is needed because the personas will likely disagree on where the trust rules live (daemon or gate).

## engineering
- Personas: go-engineer, security, operator, maintainer
- Focus:
  - What are the store schema change and the transition "done item, new request → next generation"? How does recovery treat a run that dies mid-revision?
  - What is the contract between the gate and the daemon: which requests are new, from whom, and how the gate marks one used?
  - Where do the `requestFrom` trust rules live, and how does request text stay out of arguments and environment variables?
  - How do the existing markers in open PRs move to the store, and what is the upgrade path for a running daemon?
  - How does `max_revisions` work as a job setting, and what changes in `docs/design.md`?
- Scores:
  - state-safety: the revision count and used requests survive a crash and a restart. 10: no request runs twice or gets lost.
  - trust: a third party cannot start a revision or inject text into a command. 10: the rules of `requestFrom` hold and a test proves each rule.
  - upgrade: open PRs with markers keep working. 10: the migration needs no manual step and is safe to run twice.
  - gate-size: the gates shed the revision code. 10: each gate only answers "which requests are new, and from whom".
  - visibility: the user sees the revision number and its cause. 10: the TUI and `cue show` both show them.

## spec
The spec covers the store schema and migration, the transition table, the gate-to-daemon contract, the kit's GitHub version of the answer, `max_revisions`, and the TUI and `cue show` output. It also covers the `docs/design.md` changes.

Split into slices, in this order:
1. Store and transition (daemon only, with tests).
2. The gate contract and the kit's GitHub answer, with the marker migration.
3. Move the five gates to the new contract and delete the `lib.ts` revision code.
4. TUI and `cue show`.
