# CUE-38 UX: Choose which kinds of PR merge automatically

This document says how a person chooses which kinds of PR merge without a person, and how
they see why a PR waits. There is no PRD stage. Each journey step traces to the task, marked
**[T: …]**, or to the plan's ux focus, marked **[P: …]**.

## Summary

- Each open PR shows **one waiting reason with the time of its check**, in
  `cue show job:auto-merge` and in the PR as a commit status. The reason names the next
  action. Every path of the gate has a line, so no PR waits without a reason.
- The Settings screen (CUE-20) shows six rows on the Job tab of `auto-merge`, under the
  heading **Merge without a person**: `plan`, `prd`, `ux`, `engineering`, `spec`, `build`.
- Each row has one of three values: `never`, `checks`, or `approved`.
- The default is today's behaviour: `build` is `approved`, the other five are `never`.
- **One person step for each task.** A person approves or merges the spec PR. When cue merged
  the spec with no writer's approval, the build PR waits for a writer instead. A PR with an
  open decision always waits for a person.

## What the code does today

These facts shape the design. The engineering stage owns the fixes.

- The gate writes the reason for a wait only to its log. A PR that waits for an approval or
  for CI gets no comment (`contrib/dev-cue/auto-merge.gate.ts:401`, `:437`). Only a Jev
  decision posts a comment (`:455`).
- The gate returns no items (`auto-merge.gate.ts:477`). `cue show job:auto-merge` shows only
  the check summary, cut to 100 characters (`internal/cli/cli.go:751`).
- CI skips `backlog/` and `docs/specs/` (`.github/workflows/ci.yml:23`). With no check run,
  `greenStrict` returns `running` for ever (`auto-merge.gate.ts:171`). So a plan, stage, or
  spec PR that a writer approved still waits for ever, and its log says "waits for CI". This
  is the likely cause of the questions of 2026-11-08 and 2026-11-09.
- The review bot's approval counts only on a build branch (`auto-merge.gate.ts:403`,
  `lib.ts:673`) and on no steering path (`:410`).
- The gate stops after the first merge (`auto-merge.gate.ts:469`) and when the call budget
  is used (`:473`). The PRs after that point are not checked in that run.
- A paused job runs no check. So the gate cannot write "paused" to a PR.
- The Settings screen has no row for job `vars` (`internal/settings/table.go:226`).

## Decisions

1. **The waiting reason comes first.** **[T: auto-merge says why]** It answers the question
   that the user asked, and it helps with no new setting. It is slice 1 of the UX. The six
   rows are slice 2.
2. **Six rows on the Job tab of `auto-merge`.** **[T: a setting for each kind; P: six kinds]**
   They sit under the heading **Merge without a person**, above **Widens a run**, in
   lifecycle order. The rows belong to the job that merges, so they are not on the Lifecycle
   tab: `auto-merge` is outside the dev-cue lifecycle. The row names are the words in the
   branch names: `plan`, `prd`, `ux`, `engineering`, `spec`, `build`. The document says
   "kind of PR" in prose; no row or message uses "kind".
3. **Three values, one word each.** **[T: never, checks, approved]**
   - `never`: cue never merges it. You merge it in GitHub. A writer's approval alone does not
     merge it.
   - `checks`: cue merges it when its checks pass and it has no open decision. No approval
     is needed.
   - `approved`: cue merges it when its checks pass, it has no open decision, and a writer
     approved the head. For `build` only, the review bot's approval counts too.
   The detail block gives the rule of the selected value in one line, and on a document row
   a second line that names the document checks (decision 4).
4. **"Checks pass" has one meaning for each kind, and the row names it.** For `build`, it is
   today's rules: green CI, the deny list, the base branch, and Jev. For a document kind, CI
   does not run, so the **document checks** are: cue made every commit, the PR changes only
   the task's own files under `backlog/` and `docs/specs/`, no path is on the deny list, and
   Jev passes. The five document rows show this list as
   `document checks: cue's commits, own files only, deny list, Jev`. The reason line never
   says "waits for CI" on a PR that CI skips. Engineering confirms the list.
5. **One person step for each task, keyed on how the spec merged.** **[P: approval place]**
   A merged spec is the approval to build (`contrib/dev-cue/README.md:4`). The current
   `spec` row does not decide the build's step, because it can change after the spec merged.
   - A person merged the spec PR, or cue merged it after a writer approved its head: that was
     the person step. The build PR follows the `build` row.
   - cue merged the spec PR with no writer's approval of its head (the `checks` value): the
     build PR waits for a writer's approval, whatever the `build` row says. The review bot's
     approval does not count.
   - The gate reads how the spec merged from its trusted `cue:automerge` marker
     (`auto-merge.gate.ts:443`). A missing or unreadable marker counts as "merged without
     you", so the build waits.
   - The detail block of the `spec` and `build` rows names the step in one line.
   With every combination of settings, one named PR exists where a person approves or stops
   the build. A person never approves twice for one task.
6. **An open decision always waits for a person.** **[T: the PR says what the person
   decides]** Merging accepts the council's suggestions. A PR whose summary has an item under
   "Decisions for you" waits for a person, whatever its row says. The rule line says so
   ("no open decision"). The reason line says how many decisions are open, and the commit
   status links to that section, which is the decision page of CUE-35.
7. **The reason shows in two places, from one function.** **[T: in `cue show` and in the PR]**
   - `cue show job:auto-merge` gets an **open PRs** section: one line for each open PR onto
     the branch, with the time of the check that wrote it.
   - Each open PR gets one commit status, `cue/auto-merge`, on its head. Its description is
     the same line with the check time, at most 140 characters. A status updates in place,
     so the PR gets no comment for each check. The Jev decision comment stays as it is.
8. **Every gate path has a reason line, and an old line looks old.**
   - Each hold and wait path of the gate maps to exactly one reason line (see Words). A test
     fails when a path has no line. An unknown path shows `waits: <the gate's log text>`,
     never a blank.
   - A PR that the last check did not reach shows `not checked at <time>: <cause>`, such as
     `#141 merged first` or `the call budget is used`.
   - A PR with no status yet shows `no check yet on this head`.
   - `cue show` reads the paused state from the job, not from the gate.
   - `cue pause job:auto-merge` and `cue resume job:auto-merge` write the commit status of
     each open PR at once. Engineering confirms how (open question 5).
9. **Colour follows the TUI rules.** Amber: waits for you (`never`, no approval, an open
   decision, a deny-list path, Jev). Blue: waits for CI, or not checked yet. Green: merges at
   the next check. Red: broken (CI failed, GitHub refused a read or the merge). Dim: the job
   is paused, or the PR is not one of the six kinds.
10. **A change that merges more needs a typed name.** It removes a person from a step, so it
    uses the widen confirm of CUE-20 decision 8: the user types `auto-merge`. A move from
    `never` to `checks` or `approved`, and from `approved` to `checks`, merges more. A change
    that merges less needs no confirm.
11. **The effect shows before the save.** **[P: setting clarity]** The pick form lists every
    open PR of that kind with its reason line under the new value: green when it merges at
    the next check, amber when it still waits for you, with the cause. With no open PR of
    that kind, it says `no open spec PR now; new ones follow this rule`. For `spec` on
    `checks`, it also says that each build PR then waits for a writer's approval.
12. **A paused job says so on every row.** When `auto-merge` is paused, the detail block of
    each row says `auto-merge is paused: nothing merges`. Values do not change.
13. **The size from triage sets no default.** **[T: open question 2]** A model sets the size,
    so a default that changes with each task is hard to explain, and it can merge more than
    today. The council suggests a review after one week of use.
14. **Undo.** `z` undoes the last change of the row, as on any Settings row. Undo does not
    reverse a merge: `git revert -m 1 <sha>` does. `cue pause job:auto-merge` stops all
    merges.

## Journeys

The user runs the dev-cue lifecycle alone. Their PRs wait while they are away.

### J1. Find out why a PR does not merge (user)

1. Run `cue show job:auto-merge`. **[T: in `cue show`]**
2. The **open PRs** section has one line for each PR, with its check time:
   `#139  spec  CUE-35  14:02  waits for you: spec is never; merge it in GitHub`.
3. Or open PR #139 on GitHub. Its checks list shows `cue/auto-merge — waits for you: spec is
   never; merge it in GitHub (checked 14:02 UTC)`. **[T: in the PR]**

Failure paths:
- The job is paused: the section starts with `auto-merge is paused since 14:05: nothing
  merges. cue resume job:auto-merge turns it on.` Each line is dim. Each commit status says
  `paused: nothing merges (14:05 UTC)`.
- The last check failed: the section says `the last check failed at 14:02: <reason>. The
  lines are from 13:57.` The lines stay, with their time.
- The check stopped after a merge: the later PRs say `not checked at 14:02: #138 merged
  first`. The next check reaches them.
- No check ran since the daemon started: `no check yet; run cue check job:auto-merge`.
- A PR is not one of the six kinds: `#120 - - not merged by cue: not a cue branch`, dim.

### J2. Let spec PRs merge after an approval (user)

1. On the Jobs tab, select `auto-merge`. Press `,`. Settings opens on the Job tab.
   **[T: the Settings screen shows it]**
2. Select `spec` under **Merge without a person**. It shows `never`, FROM `default`.
3. Press `⏎`. The pick form lists the three values, each with its rule.
4. Move to `approved` with `↓`. The form lists each open spec PR with its new line:
   `#139 CUE-35 merges at the next check after you approve it` and `#144 CUE-37 still waits:
   1 open decision`.
5. Press `⏎`. This merges more, so the widen confirm opens. Type `auto-merge`, press `⏎`.
6. The flash says `spec never → approved in auto-merge.yaml · applies at the next check`.
7. Approve #139 in GitHub. At the next check, #139 merges. That approval was the person step,
   so the build PR of CUE-35 follows the `build` row.

Failure paths:
- A wrong name keeps the confirm open with `✗ the name does not match`.
- The file is read-only, or changed on disk: as CUE-20 (`not saved: …`).
- The PR has an open decision: the line says `waits for you: 2 open decisions; read
  "Decisions for you", then approve or merge`.

### J3. Let spec PRs merge on checks alone (user)

1. The user sets `spec` to `checks`. The pick form adds `then each build PR waits for a
   writer's approval`. The user types `auto-merge` to confirm.
2. Spec PR #150 has no open decision and passes the document checks. cue merges it.
3. The build PR of that task says `waits for you: the spec merged without you; approve this
   build PR`, whatever the `build` row says.
4. Later the user sets `spec` back to `never`. The build PR still waits for a writer: the
   rule reads how the spec merged, not the row.

### J4. See why a doc PR on `checks` waits (user)

1. The user set `prd` to `checks`. PR #146 still waits.
2. `cue show job:auto-merge` says `#146 prd CUE-41 14:02 waits for you: README.md is outside
   its task`. The line names the first such file.
3. The user merges it in GitHub, or closes it.

### J5. Stop all automatic merges (user)

1. Run `cue pause job:auto-merge`, or press `p` on the job.
2. Every row and every line says `auto-merge is paused: nothing merges`.
3. The pause writes `paused: nothing merges` to the commit status of each open PR at once.

## Commands

No command is new. One output changes.

`cue show job:auto-merge` adds a section after the gate log:

```
open PRs (last check 14:02, every 5m)
  #146  prd    CUE-41  14:02  waits for you: README.md is outside its task
  #144  spec   CUE-37  14:02  waits for you: 1 open decision
  #141  build  CUE-38  14:02  waits for CI on the head
  #139  spec   CUE-35  14:02  waits for you: spec is never; merge it in GitHub
  #137  build  CUE-30  14:02  waits for you: go.mod is on the deny list
  #133  build  CUE-29  14:02  broken: CI failed on the head
  #120  -      -       14:02  not merged by cue: not a cue branch
```

The lines are sorted by number, newest first. `--json` gives each line as an object with
`number`, `kind`, `task`, `checked` (a time), `state` (`merge`, `wait-you`, `wait-ci`,
`not-checked`, `broken`, `off`), and `reason`.

## Screens

### Settings, Job tab of auto-merge (80x24)

```
cue  9 jobs                                                       inbox 1
──────────────────────────────────────────────────────────────────────────────
 auto-merge › settings         [Job]   Lifecycle   Global

   SETTING              VALUE                 FROM
   limit.max_runs       1                     job
   trigger.every        5m                    job
   Merge without a person
   plan                 never                 default
   prd                  never                 default
   ux                   never                 default
   engineering          never                 default
▌  spec                 never                 default
   build                approved              default
   Widens a run
   gate.env             2 names               job
 spec · never: cue never merges a spec PR; you merge it in GitHub
 document checks: cue's commits, own files only, deny list, Jev
 you approve each build at its spec PR
 writes auto-merge.yaml
──────────────────────────────────────────────────────────────────────────────
[⏎] change  [e] open file                    tab level  esc back  ? keys
```

![Settings, Job tab of auto-merge](screens/1.png)

At 100x30 the layout is the same. The detail block has room for the open spec PRs.

### The pick form, with its effect (bottom block, 80 columns)

```
 Change spec of job:auto-merge
   never      cue never merges it; you merge it in GitHub
 › approved   merges after a writer approves; checks pass; no open decision
   checks     merges when checks pass and no decision is open; no approval
 effect: #144 CUE-37 still waits: 1 open decision
         #139 CUE-35 merges at the next check after you approve it
 writes auto-merge.yaml
──────────────────────────────────────────────────────────────────────────────
[↑↓] pick  [⏎] save  [esc] cancel
```

![The pick form](screens/2.png)

The `#139` line is green, the `#144` line amber. On `checks`, a line adds `then each build
PR waits for a writer's approval`. The values are in the order "fewer merges first". The
widen confirm that follows is the one of CUE-20, with `+ spec: never → approved` and
`Spec PRs can now merge without you.`

### `cue show job:auto-merge` (80x24)

See Commands. It is screen 3 of the images.

![cue show job:auto-merge](screens/3.png)

### The commit status in the PR

```
cue/auto-merge   waits for you: 2 open decisions (checked 14:02 UTC)   Details
```

`Details` links to the "Decisions for you" section of the PR's summary.

## Words

| Term | Meaning |
|---|---|
| kind of PR | `plan`, `prd`, `ux`, `engineering`, `spec`, or `build`; the branch name says it |
| `never` | cue never merges it; you merge it in GitHub |
| `checks` | cue merges it when its checks pass and no decision is open |
| `approved` | as `checks`, and a writer approved the head |
| checks | for `build`, CI and today's rules; for a document, the document checks |
| document checks | cue made every commit, own files only, no deny-list path, Jev passes |
| waits for you | a person must approve, merge, or decide |
| open decision | an item under "Decisions for you" in the PR summary |

Reason lines. Each gate path has one. The time comes from the check.

- `merges at the next check`
- `waits for you: <row> is never; merge it in GitHub`
- `waits for you: no writer approved the head; approve it in GitHub`
- `waits for you: the approval names <sha12>, the head is <sha12>; approve the head`
- `waits for you: only the review bot approved; a writer approves the head`
- `waits for you: <n> open decisions; read "Decisions for you", then approve or merge`
- `waits for you: the spec merged without you; approve this build PR`
- `waits for you: <path> is on the deny list`
- `waits for you: <path> is outside its task`
- `waits for you: only the review bot approved a steering path (<path>)`
- `waits for you: Jev marked it risky; merge it in GitHub`
- `waits for you: the label cue-stop is on`
- `waits for you: the author is not a writer`
- `waits for you: a conflict fix has no review pass for this head`
- `waits for CI on the head`
- `waits: the base branch changed code; the build job merges it first`
- `not checked at <time>: <cause>`
- `no check yet on this head`
- `broken: CI failed on the head`
- `broken: GitHub refused the merge; push a new head or merge it in GitHub`
- `broken: GitHub refused a read; the next check tries again`
- `not merged by cue: a draft, or not onto <branch>`
- `not merged by cue: not a cue branch`
- `paused: nothing merges`
- `waits: <the gate's log text>` (any path without its own line)

## Rules check

- **One meaning per key.** No key is new. `,` opens Settings, `⏎` changes, `↑↓` picks in a
  form, `esc` cancels, `z` undoes, as in CUE-20.
- **Only valid keys in the key bar.** On the six rows, `⌫` shows only when the job file
  sets the row. `⌫` then goes back to the default, and FROM shows `default`.
- **Detail block at the bottom.** The rule, the document checks, the approval step, and the
  `writes` line sit above the key bar.
- **One meaning per colour.** Amber waits for you, blue waits for CI or a check, green
  merges next, red is broken, dim is paused or not cue's. No new colour. In the pick form, a
  PR that merges is green, not amber.
- **No line wider than the screen.** Mock-ups are 78 columns. A reason line cuts the path
  first.

## Prototype

The prototype adds the six rows to the Settings screen with mock data, the effect list in
the pick form, and a mock `open PRs` section with check times. Start it with
`go run ./cmd/cue-dev -mock`. See `proto-run.md` for what to try. It writes no file, talks
to no daemon, and calls no GitHub API. It leaves out the commit status, the gate's rules,
and the build's wait for a writer.

## Open questions

1. **Values: `never` or `person`.** The product persona suggested `person`, `checks`,
   `review` in round 1, named by who decides. The council keeps the task's words, and makes
   `never` true: a writer's approval alone does not merge a `never` PR. The reviewer
   confirms.
2. **An open decision blocks every document kind.** Most council summaries have an item
   under "Decisions for you". Then `prd`, `ux`, and `engineering` rarely merge without a
   person. The pick form shows how often. The council suggests the rule for all kinds,
   because a merge accepts the suggestions. The reviewer confirms, or limits the rule to
   `spec`.
3. **The document checks.** Decision 4 lists them. Engineering confirms that the gate can
   tell "the task's own files" and "cue made every commit".
4. **Where the six values are stored.** The council suggests `vars.merge` in
   `auto-merge.yaml`, as rows from the gate's vars schema. `install.sh` copies job files
   into the jobs folder; engineering says how a reinstall keeps the values.
5. **Commit status: who writes it, and when.** The council suggests a commit status: it
   updates in place. Engineering confirms that the App token may write statuses, that a
   pending status does not block other merges, and how `cue pause` and `cue resume` write
   the status of each open PR when no check runs.
6. **How the spec merged.** Decision 5 reads it from the `cue:automerge` marker. Engineering
   confirms that the marker records whether a writer approved the merged head.
7. **Measure.** The product persona suggests a count of merge orders and hand merges for
   one week before and after. The reviewer decides if that is worth a `cue stats` line.
