# Kenji, round 2

Files in `council/gates/authored/round-2/`. Tests: listen 24 pass, linear 10 pass. tsc clean on
the first try for both gates. A planted `"rereveiw"` gives one line with "Did you mean". I did
not edit the kit.

**Lines** (code, no blanks or comments): listen gate 219 to 221, tests 194 to 228 (five new
tests). The union and `migrate` add about 10; `home()`, the hoist, the summary cut, and the
git `spawnSync` reply went away. Linear: gate 96, tests 105.

## SCORE: 8

Both gates passed on the first run. Left: one kit bug, the protocol 1 edge, and dedup.

## Changes, and my round 1 findings

- Inference, `item()` (my 3): kept, fixed. `const items = []` with `item()` needs no hoist.
- `sh` guards, typed `run()`: kept. `fake.sh` `real` (my 6): fixed.
- `t.union` (my 1), `t.record` (my 2): fixed, but see finding 1.
- `migrate` (my 2): the Python cursor passes as is. Still wrong: finding 4.
- Stale items: kept for protocol 2. Wrong for protocol 1: finding 2.
- `ended` on `stuck` (my 5): fixed; `prepared: null` works. I accept the rejected `hint`.
- `ItemDirs` (my 4), vars lists, `~/`: kept, fixed.

## FINDINGS

1. **high, §7 kit: `.doc()` on a union variant breaks it.** `.doc()` drops `shape`, so the
   union test runs without the tag skip: `check: items[0].data.kind: not declared`. Fix: the
   `Type` constructor carries `shape`, and `optional`, `nullable`, and `doc` copy it.

2. **high, §5 old types: protocol 1 items fail the check.** The Python gate's items have no
   `types` hash, and their data has `clone`, `dir`, and `worktree`. The kit validates an item
   without `types`, so the first v2 check fails. Fix: cue sends `"types": ""` for an item
   with no hash, and the kit treats a missing or different hash as stale.

3. **med, §3 dedup: a gate cannot see done items.** A Linear issue that stays labelled
   after its run is ignored for 30 days, then comes back as new. `open` has no terminal
   items, so the gate needs its own `seen` cursor to decide `reopen`. Fix: the 30 days count
   from the last check that reported the ID. State what `reopen` does for an unknown or open ID.

4. **med, §9 and §7: seed in `migrate(null)` is not possible.** `migrate(old)` is sync and
   gets no `vars`, `now`, or `sh`, so it cannot read `vars.seed`. I seed in `check` when
   `cursor` is null. Fix: `migrate(old, { vars, now, sh })`, async; or change §9 to say
   "seed in `check`".

5. **med, §6: hooks get no secrets, so each gate improvises.** The Linear gate reads its
   key with `security find-generic-password -s ${vars.keychain} -w`. `cue validate` cannot
   check that. Fix: `gate.secrets: [linear]` in the job; cue resolves them as for runs and
   puts them in the hook's environment, never in the request.

6. **low, §7 tests: no `fake.fetch`.** I wrote 15 lines for one. Fix:
   `fake.fetch({ "POST https://api.linear.app/graphql": (body) => data })`, with `calls`.

## Where I hesitated or guessed

- How cue marks a protocol 1 item. My test uses `types: "v1"`.
- Linear's filter names (`labels.some.name.eqIgnoreCase`, `state.type.nin`): from memory,
  not tested on the network.
- Linear: I made an unassigned issue gone too. The task names only closed and unlabelled.
- Whether launchd can read the login keychain without a prompt.
- Where a union variant's meaning goes ("review: a new PR"). `.doc()` hit finding 1.
- The union field table (my guess in `skill-excerpt.md`). Shared fields repeat per variant.
- Whether `claude` is on the hook's PATH, and whether `prepared` can be `null` in a run.
