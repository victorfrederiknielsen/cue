---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-33: Item counters and steps without a run

## Why this size
- **state**: Counters add a field to the store schema. Actions add a new kind of work to the item state machine and the transition table in `docs/design.md`. Old stores must upgrade.
- **reach**: not a reason. The task states that an action runs with the gate's secrets and outside the guard, like every hook. It adds no new access.
- **platform**, **journey**, **product**: none applies. The task names the users and the goal. The TUI and inbox change is a display of an item, not a journey across screens.

## engineering
- Personas: go-engineer, maintainer, operator, security
- Focus:
  - Is an action a new hook, or a run of kind "gate" in the `runs` table? Which choice keeps the state machine simplest?
  - How does an item reach done through an action, and what does the transition table in `docs/design.md` look like?
  - How does the store keep counters, and how does an existing store upgrade with no step for the user?
  - What may an action do? What stops an action from becoming a second place where `check` does hidden work?
  - How does the result, the log, and the retry of an action show in the TUI and the inbox?
- Scores:
  - upgrade: an existing store and existing job files keep working. 10: no manual step, and old items finish as before.
  - state-machine: the transition table stays small and complete. 10: every transition of an action is in the table, and no state is unreachable.
  - visibility: a person can see what an action did. 10: each action has a result, a log, and a retry count in the TUI and the inbox.
  - gate-migration: `build.gate.ts` and `auto-merge.gate.ts` can move their work out of `check`. 10: `check` only lists items, and a dry check needs no special flag.
  - blast-radius: an action cannot do more than a hook can do today. 10: the secrets and the guard stay as they are, and the design says so.

## spec
The spec must cover the counter API in the kit, the action hook contract, the store migration, the transition table, and the TUI and inbox display. Split into two slices: (1) counters, with `build.gate.ts` using them in place of commit titles; (2) actions, with `auto-merge` moved onto them. Slice 1 has no dependency on slice 2.
