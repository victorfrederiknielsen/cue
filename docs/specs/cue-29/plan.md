---
size: simple
stages: []
---

# Plan for CUE-29: Commit a run's output safely, in the gate kit

## Why this size
No reason for a council applies. The task moves existing code from `contrib/dev-cue/lib.ts` into the kit. The checks, the allowed paths, and the refusals keep their current behavior, so the task does not change what a run can reach. It changes no stored state beyond the kit version, which follows the rules that CUE-28 already uses. It adds no platform and no user journey. No product question is open: the users are gate authors, and the task states the goal. The two open questions (the secret marker, and which checks a gate can turn off) are design choices that the spec can answer. The work is large, but size alone is not a reason.

## spec
The spec must cover:

- The primitive: its inputs (the run tree, the base, the allowed paths, the size limits), its result, and where it lives in the kit. Build on the CUE-28 module.
- The refusal shape: file, line, rule, and what the run must change. Show how a run that gets a refusal fixes it without a person. Also show how the inbox item for the ended hook names the rule in plain words.
- The checks and their defaults: secrets, remote images, Markdown code ranges, `cleanText`. Say which are always on. Recommend whether a gate can turn one off. If it can, say how the secret check stays on for a gate that does not name it.
- The secret-like test text: compare a marker with secrets built at run time in the test. Recommend one and give the reason.
- The move of the tests and attack inputs of `walk`, `diffTrees`, `refuse`, `commitRunTree`, and the checks. Keep every attack input.
- The users: `contrib/dev-cue/lib.ts` and its gates, and `internal/initaudit/assets/gates/init-lib.ts` for `cleanText`. Say how the Go side, `internal/initaudit/text.go`, keeps the same rules.
- The upgrade path: the KIT number, and what happens to gates that import the old kit.

Split the work into slices:

1. The run tree walk, the diff, and `refuse` with the fixed refusal shape, and `commitRunTree`, with `lib.ts` as the first user.
2. The output checks (secrets, remote images, Markdown code ranges, `cleanText`), with `init-lib.ts` as the second user.
