---
id: CUE-33.2
title: 'Actions: steps without a run'
status: Ready
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-33]
---

## Description

Slice 2 of CUE-33: Item counters and steps without a run. The approved documents are `docs/specs/cue-33/` and `docs/specs/cue-33.md`. Build on the code of the slices before this one, as it landed on main.

Slice 2 of CUE-33. It waits for slice 1 (counters). The design is in
`docs/specs/cue-33/engineering.md`. Read its sections "Design" (`internal/store`,
`internal/gate`, `internal/daemon`, `internal/tui` and the inbox), "Data and state", "Security",
"Tests", "Rollout", "Alternatives", and open question 4.

Add the **action** hook. An action is a gate hook, next to `prepare`, `ended`, and `progress`.
cue runs it as the gate, with the gate's secrets and outside the guard, like every hook. It is
not a row in `runs`. An action item never gets a Claude Code run. The scope covers:

- the `action` bit in `gateHooks`; the columns `items.action`, `items.hook_started_at`,
  `items.hook_cutoffs`, and `items.result`; the status `acting`; `ActionDone` and
  `ActionFailed`; `NextHook` with the pause and hold rule and the key check;
- the eight places that read `items.action`, each with a test (`commitGate`, the queue count,
  `PrepareDone`, `EndedDone`, `retryHooked`, `DismissItem`, `CleanItem`, `sweepItemFolders`);
- the `case "action"` in `runHook`, the start-up scan of cut-off actions (resume once, then
  `unsure`), and the rule that a running action is not cancelled;
- the `action: true` item field and the action reply in `CheckReply`, with the refusals;
  kit 11 with `action(ctx)` and `ctx.resumed`;
- the transition table rows and the `acting` status in `docs/design.md`;
- the TUI and inbox display: status, attempts, result, error, cut-off count, `next_at`, and
  the label "action (gate, not sandboxed)"; `cue logs` and `cue show`;
- the move of `auto-merge.gate.ts` onto actions (`check` lists and writes nothing; the action
  re-reads the PR at the pinned head and merges with the expected SHA), and the move of the
  clean merge of main in `build.gate.ts` into an action item, `<task>:mainmerge@<sha12>`.
  The `c.dry` branches of both gates go.

Slice 1 raises the kit to 10. This slice raises it to 11, because the design text says
"kit 9" and slice 1 already uses that number.

Slice 2 does not change the counters of slice 1. The kit keeps `c.dry` for gates that write in
`check`.
