---
id: CUE-38.3
title: 'The Settings rows for the merge rule'
status: Idea
assignee: []
created_date: '2026-11-10 00:00'
labels: []
dependencies: [CUE-38.2]
---

## Description

Slice 3 of CUE-38: Choose which kinds of PR merge automatically. The approved documents are `docs/specs/cue-38/` and `docs/specs/cue-38.md`. Build on the code of the slices before this one, as it landed on main.

Slice 3 of CUE-38. It builds on slices 1 and 2: the `vars.merge` setting and the cursor with the
reason of each open PR. Read their code as it is on main.

Scope: show the six merge rows in the Settings screen (CUE-20). Follow
`docs/specs/cue-38/engineering.md`, section "Settings screen (CUE-20)", and
`docs/specs/cue-38/ux.md`, decisions 2, 3, 10, 11, 12, and the screens 1 and 2.

- **Rows.** `internal/settings/table.go:226` marks `vars` as "not a setting". Add `Job` and `Values`
  fields to `Row`, with an entry in the drift test. A row with a `Job` shows only for that job
  (today every job row shows for every job: `table.go:178-186`). Add six rows for
  `vars.merge.<kind>` under the group **Merge without a person**, above **Widens a run**, on the Job
  tab of `auto-merge`. The default of `build` is `approved`; the other five are `never`.
- **Values.** The screen refuses a value outside `Values` before it writes, so a bad value never
  reaches `gate.CheckVars` (`internal/daemon/gate2.go:40`), which would back the job off after 5
  failures. It writes the fixed form `vars:` / `merge:` / `<kind>: <value>`, which `install.sh` detects.
- **Widen confirm.** A change from `never` to `checks` or `approved`, or from `approved` to `checks`,
  needs the typed name `auto-merge` (CUE-20 decision 8). A change that merges less needs none.
- **Detail block.** It shows the rule of the value, the document checks line on a document row, the
  person-step line on `spec` and `build`, the `writes auto-merge.yaml` line, and
  `auto-merge is paused: nothing merges` when the job is paused.
- **Effect list.** The pick form lists each open PR of that kind with its cursor reason. The reason
  under the new value needs the verdict in Go (open question 3 of the engineering document:
  suggestion: show the current reason and the new rule). With no open PR it says `no open spec PR
  now; new ones follow this rule`. For `spec` on `checks`, it adds that each build PR then waits
  for a writer's approval.
- **Tests.** `internal/settings`: the rows show only for `auto-merge`; a value outside `Values` is
  refused; the confirm asks for the name on a widen only; the drift test. Add a screen capture to
  `TestDrive` (`internal/tui/drive_test.go`) at 80x24.
