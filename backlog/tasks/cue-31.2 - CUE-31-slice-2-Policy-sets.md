---
id: CUE-31.2
title: 'CUE-31 slice 2: Policy sets'
status: Ready
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-31]
---

## Description

Slice 2 of CUE-31: Share policy, triggers, and skill text across the jobs of a lifecycle. The approved documents are `docs/specs/cue-31/` and `docs/specs/cue-31.md`. Build on the code of the slices before this one, as it landed on main.

Add `version: 3` lifecycles with named policy sets, and let a job opt in with `policy.use`. The design is in `docs/specs/CUE-31/engineering.md`, sections "Design" (`internal/job`, the display, the stored set lines and the hold), "Security", "Data and state", and "Rollout".

The slice covers:

- `policy_sets` in `Lifecycle` and its `Validate` rules: version 3 only, `read` and `commands` only, absolute or `~` paths, the refused-command check, and no `policy` key in a lifecycle.
- `Use []string` in the job's policy struct (`json:"use,omitempty"`), the load checks for `use`, the merge in `Job.merge` with `Origin["policy.commands.<line>"]` and `Origin["policy.read.<line>"]`, and `SetLines`.
- The `cue show job:x` policy lines with their sources, and `cue show lifecycle:x` with the sets.
- The stored set lines in the `meta` table, the `policy` hold condition, the log lines, and `cue resume` that lifts the hold.
- The `cue install lifecycle:x` plan with the confirm on a gain, and the `cue validate` check in `install.sh`.
- The attack tests under "Security" (items 1 to 9), and the edits to `README.md` and `docs/design.md`.
- Then the dev-cue jobs move to `version: 3` with the `readonly` set and `use: [readonly]`. `build` keeps its extra commands as job lines. The golden file from slice 1 must not change.

The open questions of the design apply: `review` and `auto-merge` keep their copy of the command list, and `skills` stays job-only in a set.
