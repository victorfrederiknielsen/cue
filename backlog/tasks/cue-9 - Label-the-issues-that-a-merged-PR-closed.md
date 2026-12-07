---
id: CUE-9
title: 'Label the issues that a merged PR closed'
status: Cancelled
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

`cue init` suggests jobs from a catalogue of recipes. All eight recipes that are built are
read-only. The init council approved one more, `ship-label`, as slice 2 of the catalogue
(`council/init-catalog/reports/i3-result.md`). It is the first recipe that writes to
GitHub.

`ship-label` adds the label `cue/shipped` to each issue that a merged PR closed:

- The gate takes the issue number only from GitHub's same-repo closing references of a
  merged PR. No model is in the write path.
- The run's command is `gh issue edit <n> -R <origin> --add-label cue/shipped`.
- Each write waits in the inbox for your `y`. Until you answer, cue starts no run and
  sets no `GH_WRITE`. The inbox shows the issue's title and number.
- `GH_WRITE` has Issues write on one repository, and only `ship-label` gets it.
- On the Init screen, `w` on `ship-label` asks you to type the repository name.

The design is in `council/init-catalog/drafts/v2.md` (point 5, "Writing", and point 6,
"Tokens") and in `docs/design.md`, "cue init".

## Open questions

- **The approval state.** cue has no item state that waits for a person's approval
  before a run. `ship-label` needs one, and the grant path (`cue exec --grant`) must check
  it. This changes stored state and what a run can reach.
- **The guard rules.** The guard must allow the exact command and nothing else: `<n>`
  equals the item key, one flag, one value, and `gh api` refused. Today `checkRepo` binds
  only the repository (`internal/guard/bash.go`).
- **The limit.** At most 5 approval items per PR.
- **The tests.** A hostile issue title cannot start the run, and a run that skips the
  question cannot write. The e2e tests cover both.
