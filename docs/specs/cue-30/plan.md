---
size: simple
stages: []
---

# Plan for CUE-30: A default progress hook in the gate kit

## Why this size
No reason for a council applies.
- reach: the gate already writes to the PR today. Moving the code into the kit gives a run no new access.
- state: the kit reads the existing `progress` table. The task adds no schema, protocol, or job file change.
- platform: no platform, install path, or service manager is added.
- journey: a reviewer sees the same PR body and comments as today.
- product: the two open questions (the PR-only target, and which texts are fixed) are API design choices. The code in `contrib/dev-cue/lib.ts` shows the current design, and the spec can answer them.

## spec
The spec must answer the two open questions and state the answers.
- Target: recommend a small writer interface with a GitHub PR writer as the default. A job can then show progress elsewhere without a kit change.
- Texts: the kit owns the structure (draft body, one comment per step, end state). A gate can replace each text and add parts, such as the council screens.

The spec must also cover these points.
- The kit API: one line in a gate wires the default when the gate names a PR for its item.
- Behaviour kept: the dev-cue gates (`council.gate.ts`, `build.gate.ts`, and others) keep their texts and lose their wiring. Their PR output does not change.
- Tests: the output of the kit default matches the output of `progressHook` today for the same progress records.
- Docs: update `contrib/dev-cue/README.md` and the kit docs.
- Dependency: CUE-28 must land first. The spec names what it needs from CUE-28.

Split into two slices.
1. Move the code into the kit behind the default, with the existing texts as defaults. Keep the dev-cue output byte-identical.
2. Remove the hand wiring from the dev-cue gates, and keep their own texts and council screens as overrides.
