---
size: medium
stages: engineering
rounds: 1
---

# Plan for CUE-43: Run analytics: where runs spend turns, tokens, and errors

## Why this size
One reason applies: **state**. The task asks whether the daemon keeps per-run records in the store when a run ends. That choice changes the store schema and the upgrade path for old runs, and it sets what is kept from transcripts and for how long.
**reach** does not apply: the guard, the sandbox, and the files that a run may change stay the same. **product** does not apply: the task names the users, the metrics, and the success test (the numbers from the hand analysis). **journey** does not apply: the TUI view is one screen beside the `cue stats` command. **platform** does not apply.
One round is enough: the open questions have a few clear options, and the personas are likely to agree on a direction.

## engineering
- Personas: go-engineer, security, operator
- Focus:
  - Store the records at run end, or read the journals and transcripts on demand? Weigh cost, size (315 MB for 213 runs), and old runs.
  - What does the harness-neutral record contain, and where is the line between the adapter and the core?
  - What is kept from a transcript, what is dropped (file contents, secrets), and for how long?
  - How do old runs get records (backfill), and what does the schema change do on upgrade?
  - Can a job read the stats and propose skill changes? Decide whether that belongs in this task or a later one.
- Scores:
  - secrets-safety: a transcript secret never reaches the store or the output. 10: the stored records hold only counts, names, and shapes, and a test proves it.
  - harness-neutrality: another harness gives the same numbers. 10: the record type names no Claude Code field, and a second adapter needs no core change.
  - upgrade: an existing install loses nothing. 10: old runs show in `cue stats` with no manual step.
  - cost-of-reading: `cue stats` stays fast as runs grow. 10: it never parses a transcript when asked.
  - metric-fit: the output answers the questions of the hand analysis. 10: each bullet of the task is one query.

## spec
The spec must cover the record type and its adapter, the store table and migration, the retention rule, the `cue stats` flags and output, and the TUI view. Split into slices: (1) adapter and record type, (2) store and backfill, (3) `cue stats` command, (4) TUI view. The job that proposes skill changes is out of scope for the first spec unless the council says otherwise.
