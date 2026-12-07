---
id: CUE-30.2
title: 'CUE-30 slice 2: Remove the progress wiring from the dev-cue gates'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-30]
---

## Description

Slice 2 of CUE-30: A default progress hook in the gate kit. The approved documents are `docs/specs/cue-30/` and `docs/specs/cue-30.md`. Build on the code of the slices before this one, as it landed on main.

This is slice 2 of 2 of CUE-30. It follows slice 1 (`docs/specs/cue-30.md`), which added
`internal/gate/kit/progress.ts` and left `progressHook`, `endDraft`, and `closeDraft` in
`contrib/dev-cue/lib.ts` as thin wrappers.

The slice makes the gates call the kit directly and deletes the wrappers. The PR output of every
dev-cue job stays byte for byte the same.

- `council.gate.ts` (`progress` at line 224, `ended` at line 241) and `build.gate.ts` (`progress` at
  line 492, `ended` at line 507) set `progress: prProgress(ctx => …)`. The spec function returns
  `null` for a revise item, a stale item, and a build item that is not a first build. It passes the
  branch, the base, the title, the placeholder, and `closedCauses` for `no-doc` and `no-change`.
  The council gate passes `after` for the ux stage, and `after` calls `postScreens`. The build
  placeholder's task status becomes an `edit` helper in `lib.ts`.
- Each `ended` hook calls `endProgress` and `closeProgress`.
- `lib.ts` loses `progressHook`, `endDraft`, `closeDraft`, `ProgressHookIn`, and `EndDraftIn`. It
  keeps the dev-cue texts that a gate replaces, if any, and the screens code. The re-exports that no
  file imports any more go too.
- The tests: `plan.test.ts` and `build.test.ts` pass unchanged. That shows the output did not
  change. `lib.test.ts` loses the tests of the removed wrappers.
- Docs: `contrib/dev-cue/README.md` (the line for `lib.ts`) and `docs/design.md` (the draft PR
  paragraph) name the kit's `prProgress` as the wiring.

The documents' sections that it covers: "Goal" items 4 and 5, and "What `lib.ts` keeps" in
`docs/specs/cue-30.md`.
