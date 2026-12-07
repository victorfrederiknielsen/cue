# Kenji, round 3

Files: `council/gates/authored/round-3/`. `node --test *.test.ts`: 45 pass. tsc clean. Kit not edited.

**Ports** (code lines, no blanks or comments):

| File | Round 2 | Round 3 | Tests |
|---|---|---|---|
| listen gate / test | 221 / 228 | 231 / 242 | 25 pass (was 24) |
| Linear gate / test | 96 / 105 | 94 / 98 | 9 pass (was 10) |

Listen grew by five `t.file()` fields, two variant docs, and a loose stale `ended`. Seeding moved into `migrate`. Linear lost `keychain`, `isOpen`, and its own fake fetch.

**New gate** `pulls.gate.ts`: 68 lines, test 100. tsc clean on try 1. Tests 10 of 11 on try 1; the failure was an argv index in the test. Try 2: 11 of 11. The gate did not change.

## SCORE: 9

Three gates pass, and the new one was right first time. Left: test ergonomics and three unstated webhook rules.

## My round 2 findings

1. `.doc()` on a variant: fixed.
2. Protocol 1 items: fixed (`types: ""`).
3. Dedup: fixed; Linear drops its open check.
4. `migrate` with `vars`: fixed (see 6).
5. Secrets: fixed by `gate.env` (see 1).
6. `fake.fetch`: fixed (see 4).

## FINDINGS

1. **med, §1/§7: secrets reach hooks only as `process.env`.** Tests must change global state. Fix: `env: Record<string, string>` in `Tools`, holding only the `gate.env` names, fakeable in `run(..., { env })`.
2. **med, §5/§7: `run()` does not check `t.file()`.** I wrote cue's regular-file check by hand in three tests. Fix: when `dir` is given, `run("prepare")` runs the same check.
3. **med, §4: three webhook rules are missing.** Can an `interval` check carry `events`? Is `gone` on an unknown or terminal ID ignored? Can a `webhook` check have no events? Fix: state that events can come with any kind, and a `gone` ID that is not open is ignored.
4. **low, kit `fake.fetch`:** `FetchReply` is `unknown | …`, which is `unknown`, so `({ body, headers })` is implicit `any`; `calls` has no headers. Fix: list the reply types, and record `headers`.
5. **low, §8 field table:** it shows `prepared.diff` but not `diff.patch`; a folder (`worktree`) has no type; `<dir>/out/` is in no table. Fix: `$CUE_INPUT` items get `files: { diff: "/abs/…/diff.patch" }`, and cue creates `<dir>/out/` before the run.
6. **low, §7:** a missing `.hooks(` gives `'check' does not exist in type` plus 12 implicit-any errors. Fix: a hint key as for `NoPrepared`. Also type `cursor` as `C` when `migrate` exists; my null check is dead code.

## Verdict

Ready to build. Before build step 5 (the embedded kit), add findings 1 and 2 to the kit, and finding 3 to §4. The rest can wait for the contrib port.

## Where I hesitated or guessed

- v3 has no trigger syntax; I took `every:` and `webhook:` from the README.
- The sweep is "any kind but webhook".
- `event` is the `X-GitHub-Event` value.
- `gone` only for IDs in `open` or `stale` (finding 3).
- Reopen only on `labeled needs-agent` and `reopened`.
- `head_sha` is in `prepared`, because `data` does not change while an item is open.
- The stale `ended` union makes me read `prepared.clone` untyped.
- "Shared fields" when two variants give a field different docs.
- Who creates `<dir>/out/`.
- Whether `git` in `<dir>/wt` can read the clone under the narrower run access.
