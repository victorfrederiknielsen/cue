---
id: CUE-29.2
title: 'CUE-29 slice 2: Output text checks in the gate kit'
status: Ready
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-29]
---

## Description

Slice 2 of CUE-29: Commit a run's output safely, in the gate kit. The approved documents are `docs/specs/cue-29/` and `docs/specs/cue-29.md`. Build on the code of the slices before this one, as it landed on main.

This is slice 2 of CUE-29. Slice 1 (`docs/specs/cue-29.md`) added `internal/gate/kit/output.ts`
with the run tree code, the secret scan, and the `Refusal` shape. This slice moves the text
checks of `contrib/dev-cue/lib.ts` (about 260 lines) into the same file. The plan is
`docs/specs/cue-29/plan.md`.

## Scope

Move to `output.ts`: `decodeRefs`, `imageAllowed`, `imageRefs`, `imageUrls`, `codeRanges` and
its helpers (`spanRanges`, `tagEnd`), `checkOutput`, `checkMarkdown`, and `isMarkdown`
(`lib.ts:1589-1795`), with `IMAGE_HOSTS` (line 611) as a policy option that defaults to the
GitHub hosts. Every check returns a `Refusal` with the rules `remote-image` and `secret`, so
that a text check and a file check have one shape, and the message names the file, the line, and
the change. A check of a file folds into `checkRunTree`, so that the revision loop at
`build.gate.ts:759-764` goes away. Keep every attack input of the tests (`lib.test.ts:490-575`
and the code range tests), and move the tests with the code.

Decide here, with the reasons in the spec:

- Which checks are on by default, and whether a gate can turn one off. The rule from slice 1
  holds: the secret scan has no off switch. The suggestion is that the image check is on by
  default and a gate may set `checks: { images: false }`. Today only the revision path checks
  files for images, so the first build and the merge pass `images: false` to keep their
  behavior. State this in the spec and ask the reviewer whether the first build should turn
  it on.
- Whether `safeText` (`lib.ts:2181`), which uses `SECRETS` and `cleanText`, moves. It also
  serves the progress and screen code, which stays in dev-cue. The suggestion is that only the
  secret scan moves, as a function that both use.

Document the two copies of `cleanText`. The task says `internal/initaudit/assets/gates/init-lib.ts`
"uses the same `cleanText`", but the copies differ on purpose (CUE-28 spec, "init-lib.ts"):
`lib.ts:285` trims and cuts with no mark, and `init-lib.ts:96` mirrors the Go `CleanText` in
`internal/initaudit/text.go`, collapses white space, and ends a cut with "…". The spec picks
one of: the kit holds the Go-compatible function and `lib.ts` wraps it; the kit holds both under
two names; or each stays where it is. State what each choice does to the text of a ticket and of
a PR, and suggest one. `init-lib.ts` becomes the second user of `output.ts` (its `.cue/` folder
gets the file through `cue init`, `internal/initaudit/render.go`). Go keeps `CleanText` and
`testdata/clean.json`, and a test shows that the kit function passes the same cases.

The kit version goes up by one again, and `docs/design.md`, `AGENTS.md`, and the kit tests
follow. The spec has a Security section: the checks decide what reaches a PR, so it names the
attack inputs for the image and code range tests (and says whether any belongs in
`internal/guard/attacks_test.go`).
