---
size: medium
stages: engineering
---

# Plan for CUE-5: Give the ended hook the run's ID and cost

## Why this size
The product goal is clear: the task names the data and gives the PR footer format. The open
question is technical: what shape the run data takes in the gate protocol, and whether the
cost is known when `ended` runs. Today cue records a run's usage in `run_usage`, and
`backfillUsage` fills in missing records later. So the cost can be absent when the hook
fires. The change also crosses the store, the daemon, the gate kit (`kit/gate.ts`, the
`types` hash), and the dev-cue gates. One engineering stage can settle this.

## engineering
- Personas: go-engineer, maintainer, operator, gate author (one-off: a person who writes a
  `.gate.ts` against the kit and reads `EndedCtx`)
- Rounds: at most 2
- Focus:
  - The shape of the new field in `EndedCtx` and `EndedIn`: one "last run" object plus a
    total, or a list of the item's runs. The shape must leave room for a later per-subagent
    cost breakdown without a breaking change.
  - Which run is "the last run" when an item has retries, a reopen, or a stale generation
    (`stale: true`). What the hook gets when no run started, such as when prepare used up
    its attempts.
  - The order of events: make sure the usage record exists before `ended` runs, or define
    what the hook gets when the cost is unknown (null versus 0, and `source: "none"`).
  - Whether the total counts subagent runs (`Parent != ""`) once, given that a council
    run's cost already includes its subagents.
  - Gate kit compatibility: the effect on the kit version, the `types` hash, and gates that
    do not use the new field.
  - The dev-cue footer format and where `lib.ts` builds it, such as `run:rat36 · $1.87`.

## spec
The spec must cover the store query for an item's runs and their cost, the daemon change
that passes the data to `ended`, the kit types and `run()` input, the dev-cue gates that
write the footer, and the tests (`hooks_test.go`, `kit.test.ts`, the dev-cue gate tests).
One slice is enough. If the engineering stage decides that the usage record must be written
before `ended`, that ordering change belongs in the same slice.
