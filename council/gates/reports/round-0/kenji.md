# Kenji, round 0

I wrote the CI gate in idea 2 (`authored/round-0/idea2-ci.ts`, 17 guesses marked H1-H17)
and idea 3 (`idea3-ci.go`, 12 guesses marked G1-G12), plus a skill excerpt
(`ci-fix-skill-excerpt.md`, S1-S4). The check logic came out the same in both and took
about 25 lines. Every guess was about the contract around that logic.

## SCORE

- Idea 1, protocol first: 6. It is the honest wire contract, but I write types in a YAML
  shorthand that no compiler checks against my code.
- Idea 2, TypeScript: 8. It was the fastest to write. `open[i].data` typed meant no
  re-parsing of IDs to find the repo and workflow. The context object is underspecified.
- Idea 3, Go gatekit: 6. The types are real, but I guessed more API surface (`Key`,
  `Gone`, `Vars`, how prepare changes the data), and it has the most ceremony.
- Idea 4, Starlark: 4. `gh run view --log-failed` needs a builtin that does not exist, and
  I write Starlark less reliably.
- Idea 5, sources and CEL: 3. "Gone when a later run passes" needs state across runs, so
  this gate falls back to `command` at once.

Choice: idea 2, with idea 1's JSON contract underneath. `--describe` emits the schema,
and a Python gate can still speak the wire format.

## FINDINGS

1. **high, the core (gone and the hook context).** The sketch returns only
   `{items, cursor}`. I guessed that `gone` and `summary` exist and that open items are
   `{id, data}` (H9, H11, G8). Fix: write the full return type and context type for each
   hook in the draft, for example
   `check(ctx: {cursor, open: {id, key, status, data}[], vars, sh}) => {items, gone?, reopen?, cursor?, summary?}`.
   Also say that a missing `cursor` keeps the old one.

2. **high, the `prepare` and `ended` contract.** I did not know if cue creates `dir`, if
   prepare can run twice for one item after a crash, what a thrown error does, or if cue
   deletes `dir` itself (H12, H15, H16, G10-G12). Fix: cue creates
   `<state>/items/<job>/<id-hash>/` before prepare and deletes it after `ended`. Prepare
   must be idempotent. A throw sets a typed `prep_error` that the skill sees. `ended` gets
   `{item, status, dir}`, so that the task "ended removes the folder" needs no code.

3. **med, declared types (descriptions).** The schema has types but no meanings. My skill
   still carries a hand-written field table (S2), which is the problem from the brief.
   Fix: `t.string().doc("the failed-jobs log file")`, emitted as the JSON Schema
   `description`. cue then writes the table into the skill input, the TUI, and
   `cue check`.

4. **med, idea 2 (`sh` and I/O).** I guessed that `sh` returns stdout as a string. I also
   guessed whether `node:fs` is allowed and whether hooks get the job's network and
   `GH_TOKEN` (H5, H6, H13). Fix: give `sh` the type
   `` sh`...`: Promise<{stdout, stderr, code}> `` and add `.json<T>()`. State that hooks
   run in the job sandbox with `policy.env` and `hosts`, and that prepare can also write
   outside it.

5. **med, vars and params typing.** The core promises declared params, but neither sketch
   shows them, so `vars.repos` was an untyped string that I split by hand (H1, G5). Fix:
   add a `vars: t.object({repos: t.array(t.string())})` declaration and validate it
   against the job file at `cue validate`.

6. **low, schema shape.** I did not know whether integer and optional exist (H3, H4, G3),
   or whether data that prepare adds can be required after prepare. Fix: provide
   `t.integer()`. Split the item data into `data` (from check) and `prepared` (from
   prepare), so that the skill sees `item.prepared.log` as present when prepare
   succeeded.
