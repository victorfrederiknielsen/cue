# Kenji, round 1

Files in `council/gates/authored/round-1/`: `listen.gate.ts`, `listen.test.ts` (19 tests
pass), `skill-excerpt.md`. I did not edit the kit. I used `gate`, `t`, `run`, `fake`,
`result`, and the types `Infer`, `NewItem`, `Sh`.

**tsc**: clean on the final files. The first try failed with a 30-line error:
`const items = []` widens `kind: "review"` to `string`. I hoisted `data` to `const Data`
and typed `items: NewItem<Data>[]`. A tsconfig without `include` also checked Sam's files.

**Lines** (code, no blanks or comments): gate 321 to 219, tests 221 to 194. I did not port
the token Slack reader (35 lines), because hooks get no cue secrets. About 45 of the 219
lines are type declarations with `.doc()`.

- Gone: argparse; the page decoder (`--slurp`); `item_dir`, the `item.json` cache,
  `prep_error`; `clean` and its 24h scan; the open-ID regex (now `o.data.url`).
- Stayed: the `claude -p` prompt and parse (25), clone discovery (12), seed, summary.
  Worktree removal now runs in `prepare` (idempotency) and `ended`.

## SCORE: 7

The hooks removed the worst plumbing; the port passed on the first run. The types cannot
express two item kinds or a map.

## FINDINGS

1. **high, §6 types: no union.** `review` and `rereview` have different fields, so `data`
   is one object with 7 optional fields. Neither the skill nor tsc knows that a review item
   has `slack_ts`. Fix: add `t.union("kind", { review: t.object({...}), rereview: t.object({...}) })`,
   which emits `oneOf` with a `const` on the tag. Add `oneOf` and `const` to the §4 subset.

2. **high, §4 cursor and migration.** There is no `t.record`, so `pending` changed from
   `{ts: url}` to `[{ts, url}]`. When I fed the Python gate's cursor to the new gate, the
   check failed with `cursor.pending: expected an array, got {}`. The draft gives no path
   from a v1 cursor. Fix: add `t.record(of)` (`additionalProperties: <schema>`) and an
   optional `migrate(old: unknown) => C` hook. cue calls it when the stored cursor fails
   the types. This also settles open question 3: a `null` cursor goes to `migrate`.

3. **med, §6 kit: the item type has no name inside `check`.** The widening trap above is
   the first thing an agent hits. Fix: give the context an `item()` helper that returns
   `NewItem<D>` (`items.push(item({ id, title, data }))`), or export `DataOf<typeof g>`.
   Put the hoist pattern in the draft.

4. **med, §2 and §7: policy for `dir`.** `dir` is under `<CUE_HOME>/items/<job>/`. The
   job's `policy.write` (`~/.local/share/cue-listen/work/**`) no longer covers it. Fix: say
   that cue grants the run read and write on its `dir`, and read on the paths in `prepared`.

5. **med, §2 failed prepare.** When prepare fails `max_attempts` times, the item is
   `stuck`, and its partial worktree stays in the clone until a dismiss. `prepare` also
   fetches the comments again (a race with `check`). Fix: run `ended` with status `stuck`
   after the last failed prepare. Let `check` attach a `hint` that only `prepare` gets.

6. **low, §6 tests: no passthrough in `fake.sh`.** For real git next to fake gh, I wrote a
   `spawnSync` reply with `result()`. Fix: `fake.sh(replies, { real: ["git"] })`.

## Where I hesitated or guessed

- Whether cue expands `~` in vars. I expand it myself.
- `repos` is now a list, so the job YAML must change from the comma string.
- Summary limit: not stated. I cut at 200.
- Whether `claude` is on the hook's clean `PATH`.
- Whether `prepared` can be `null` in a run. I assumed not.
- The format of the generated field table (my guess is in `skill-excerpt.md`). The list
  of files in `dir` is in no type, so the skill still writes it by hand.
