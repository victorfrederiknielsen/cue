---
id: CUE-28
title: 'A GitHub and git module in the gate kit'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

`contrib/dev-cue/lib.ts` has 2,885 lines. About 2,500 of them apply to any job that works
with GitHub PRs and git branches, not only to the development of cue (an estimate from the
section headers). The kit (`internal/gate/kit/gate.ts`, 846 lines) gives `gate()`,
`job()`, the `t` types, `sh`, `fetch`, `env`, `log`, `readOut`, `jev()`, and `fake`. It
has no helper for GitHub, a PR, a clone, or a commit. So each set of jobs writes these
again: `internal/initaudit/assets/gates/init-lib.ts` (142 lines) has its own `github()`
and `cleanText()`.

This task moves the base into the kit, about 500 lines of `lib.ts`:

| Part of `lib.ts` | Lines |
|---|---|
| git and GitHub base: `fetchBranch`, `github`, `commitAndOpenPr`, `openPr` | about 105 |
| Draft PR and push: `openDraft`, `pushOver`, `markReady`, `closePr`, `mergePr`, `upsertComment` | about 190 |
| Merge of main into a PR: `mergeState`, `mergeMain`, conflicts | about 300 (a later slice) |

Lessons that `lib.ts` already paid for, and that the module must keep:

- Several gates fetch into one clone at the same time. 197 gate checks failed with "cannot
  lock ref" from 2026-11-06 to 2026-11-08, until `fetchBranch` got a retry (commit
  1ca284c).
- The GitHub client has a page guard and a call budget (`BudgetError`).
- The token reaches git through a credential helper in the command, never in a file or a
  URL.

After the move, `lib.ts` and `init-lib.ts` import the module, and the tests of these
functions move with them into `internal/gate/kit/testdata`.

## Open questions

- One module in the kit, or a second embedded file that a gate imports only when it needs
  GitHub?
- How does a gate test get a fake GitHub (today `draft-fake.ts` and `merge-fake.ts` in
  dev-cue)?
- The kit version (KIT 8) changes. What happens to gates on the old kit?

## Source

Audit of `contrib/dev-cue` and `internal/gate/kit`, and the `gate_checks` table,
2026-11-09. CUE-29 and CUE-30 build on this module.
