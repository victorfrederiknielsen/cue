# CUE-4.2: Revisions on triage, council, and spec PRs

This spec is slice 2 of CUE-4. It builds section 8, slice 2, of the approved engineering
design (`docs/specs/cue-4/engineering.md`) and open question 11 of the slice 1 spec
(`docs/specs/cue-4.md`). It uses the shared revision code that slice 1 merged into
`contrib/dev-cue/lib.ts:559-1008`. It does not reopen the decisions of the PRD, the
engineering design, or the slice 1 spec.

It uses the same terms as `docs/specs/cue-4.md`: **revision**, **request**, **writer**,
**the App**, and **marker**. A **document job** is one of triage, council-`<stage>`, and
spec-draft. Its **document** is the one file that it commits: the plan
(`docs/specs/<task>/plan.md`), the stage document (`docs/specs/<task>/<stage>.md`), or the
spec (`docs/specs/<task>.md`).

## Problem

Slice 1 gave build PRs a third answer: a writer requests changes, and the job runs again
with the comments (`build.gate.ts:9-10`, `README.md:116-147`). The PRs of the document jobs
still have two answers: merge or close (`SUMMARY.md:3-5`). A reviewer who wants a change
in a plan, a PRD, or a spec must edit the document by hand
(`triage.gate.ts:123`, `council.gate.ts:162`), or close the PR and run `cue retry`. A
council run costs up to `max_cost: 150.00` (`council-prd.yaml:60`), so a retry from
nothing is the most costly answer of all jobs.

The document gates also have no secret check and no image check. Today only the build
gate's revisions use `checkOutput` (`build.gate.ts:514-522`). Engineering section 4.4
asks for `checkOutput` on the first runs of the document jobs too.

Evidence: the task CUE-4.2, engineering sections 2 and 8, and `docs/specs/cue-4.md` open
question 11.

## Goal

When this slice is done, these statements are true for the PRs of the triage, council,
and spec-draft jobs. A test or a person can check each one.

1. A document job with `vars.app_id` posts the "revisions on" marker on each PR that it
   opens, once, also when `ended` runs again.
2. A writer submits a request on an open document PR with that marker. Within one job
   interval, that job reports one item `<task>:revise@<review id>`. Only the job that
   opened the PR reports it: council-prd never takes a request on a UX PR.
3. The check finds the request also when `main` did not change since the last check.
4. The revision pushes exactly one commit on top of the PR head that `prepare` saw. The
   commit changes only the job's document. It never changes the task file, so a
   revision never moves the task.
5. A plain comment, a "commented" review, an approval, and a request from a non-writer,
   a bot, or the App start nothing.
6. Each PR has at most `vars.max_revisions` revisions: 1 for each council job, and 2 for
   triage and spec-draft, as set in the job files.
7. After a revision, the PR body has "Changes since the last revision", a link to the
   commit, and `Revision <n> of <max>`. The App posts one outcome comment from
   `REVISION_TEXT` (`lib.ts:582-593`).
8. A council revision is one chair pass on the current document, then one review by every
   persona of the plan's stage section, then the final `doc.md`.
9. The first run and a revision of each document job refuse a document, a summary, or a
   PR body that holds a line that looks like a secret or an image from a remote host.
10. A job file without `vars.app_id` makes no GitHub call in `check`, reports no `revise`
    item, and works as today, apart from the output check of goal 9.
11. All tests in `build.test.ts` pass with no change to their assertions after the shared
    code moves.

## Not in scope

- Changes to the revision rules of slice 1: who counts, the markers, the call budget,
  the stop label, the limit, and the outcome texts.
- A revision of a council prototype. A revise item of `council-ux` gets no
  `prepared.prototype`, and `ended` pushes no `cue/<task>-<stage>-proto` branch.
- A revision of the slice tasks that a spec PR adds (`spec.gate.ts:179-191`). A spec
  revision commits only `docs/specs/<task>.md`. See Open question 2.
- A change to the image check of `commitRunTree` (`lib.ts:147-186`) for prototypes.
- Changes to cue's Go code, the guard, the policies, or `app-token.sh`.
- PRs that the document jobs opened before the upgrade. They have no marker, so their
  requests start nothing (engineering section 2.2).

## Design

All changes are in `contrib/dev-cue`. No new dependency.

### 1. Shared code: what moves to `lib.ts`, and why

Engineering section 8 says that slice 2 does not change the shared code of slice 1 unless
it must, and that the PR says why. Slice 1 put three pieces in `build.gate.ts` that are
not about builds. The three document gates need them unchanged. Copying them three times
would make four copies of security code. So they move to the `// ---- revisions` section
of `lib.ts`, and `build.gate.ts` imports them:

| Export | From | Change |
|---|---|---|
| `revisionsOn(vars, env)` | `revisions` at `build.gate.ts:54-62` | Renamed. Same checks: `max_revisions` 0 to 10, `app_id` digits only, then off for no token, no `app_id`, or a limit of 0. |
| `revCtx(vars, env, fetch, appId)` | `build.gate.ts:347-348` | None. |
| `startRevision(o)` | `build.gate.ts:367-455` | Takes `branch` and `pattern` in place of the build branch and `BRANCH_RE`. Takes `number`, `review`, and `task` in place of `ReviseData`. Returns `{ head, text, n }`. The steps and their order do not change (`docs/specs/cue-4.md` section 6). |
| `reviseAnswer` | `build.gate.ts:70` | The line "Request changes to start a revision. Only people with write access can start one. Add the label `cue-stop` to stop revisions." as a constant. |

`endRevision` (`build.gate.ts:463-575`) stays in `build.gate.ts`: its `done` path is
about a build tree. Its first part, the outcome for `stuck`, `gone`, and `dismissed`
(`build.gate.ts:468-488`), is the same for every job. It moves to `lib.ts` as
`endedOutcome(o)`, which returns the `mine` marker and `n` for the `done` path, or
`null` after it posted the outcome. `endRevision` calls it.

Two new exports:

**`commitRevision(o)`** (engineering section 2.1). Arguments: `sh`, `vars`, `env`,
`dir`, `head` (the lease), `branch`, `path` (the document), `text`, and `title`. It:

1. Removes and makes the clone `<dir>/commit`, with `git clone --quiet --shared
   --no-checkout` and `checkout --quiet -B <branch> <head>`, as `commitAndOpenPr` does
   (`lib.ts:335-338`).
2. Writes `text` to `path`, with a final newline, as `lib.ts:347-350` does.
3. Runs `git add -- <path>`. When `git diff --cached --quiet` exits 0, returns
   `{ status: "no-change" }`.
4. Commits as user `cue`, email `cue@localhost`, with no signing (`lib.ts:353`).
5. Calls `pushLease` (`lib.ts:922-944`) with the lease `head` and the title. Returns its
   `{ status, sha }`.
6. Removes the clone on every path, in a `finally`.

It writes only `path`. It never writes the task file (PRD R15).

**`reviseDocument(o)`**: the `ended` path of a document revision, so that the three
gates share one order of steps. Arguments: the `ended` context, the item, `branch`,
`path`, `title`, `max` (the limit for the PR body), the document text that the gate read
(or null), `validate(text)` (the gate's own check, which returns a refusal or null), and
`body(extra)` (the gate's PR body, with `extra` lines). For `reopened` it returns at once.
Otherwise it calls `endedOutcome`. For `done`, it runs these steps in this order, so that
a rerun after a restart is safe (`docs/design.md:384-385`):

1. When the run wrote no document, or an empty one, use the document at `head` (read
   with `git show <head>:<path>` in `vars.clone`). The result is "no change".
2. Call `validate`. Read `out/changes.md` and `out/summary.md` as `endRevision` does
   (`build.gate.ts:508-513`). Run `checkOutput` on the document, with the document at
   `head` as `base`, and on `changes.md` and the summary. Build the body with the
   `extra` lines of `build.gate.ts:530-537`, and run `checkOutput` on it. A refusal
   posts `failed` and throws `refused: <file>: <why>`.
3. Call `commitRevision`. For `no-change`, post `no-change`, update the PR body, and
   return. For `moved`, post `moved` and return.
4. Post `pushed` with the commit SHA, unless its marker exists.
5. Update the PR body with `PATCH /pulls/{number}`, last.

The commit title is `Revise <label> <task>, revision <n>` (engineering section 2.7).
The label is `plan` for triage, `stageLabel(stage)` (`council.gate.ts:30`) for a council,
and `spec` for spec-draft. `n` comes from the "started" marker of this generation.

### 2. Item data and types

Each document gate gets the same additions. No open item goes stale: every new field is
optional (engineering section 3).

- `vars`: `app_id: t.string().optional()` and `max_revisions: t.integer().optional()`,
  with the doc strings of `build.gate.ts:85-86`.
- `cursor`: `revisions: revisionCursor.optional()` (`lib.ts:778`) next to `tree`.
- `data`: `number: t.integer().optional()` (the PR number) and
  `review: t.string().optional()` (the ID of the request). An item with `review` set is
  a revision.
- `prepared`: `head: t.string().optional()` and `revision: t.file().optional()`, with
  the doc strings of `build.gate.ts:114-115`.

A revise item fills the required fields as follows. `task`, `title`, and `path` come
from the task on `main`, or from the PR title as `build.gate.ts:142` does. `base` is the
commit of `main` at the check. For a council, `stage` is `vars.stage`, and `rounds` is
left out.

### 3. `check`: the poll before the early return

Today each document check returns early when `main` did not change
(`triage.gate.ts:54`, `council.gate.ts:68`, `spec.gate.ts:127`). The poll runs before
that return (engineering section 2.3). Each check gets `fetch` and `log` from its context,
and runs these steps:

1. Call `revisionsOn(vars, env)`. When it is off, log `revisions off: <why>` once per
   check, as `build.gate.ts:219` does, and go on as today. Make no GitHub call.
2. Read `/pulls?state=open&per_page=100` with `github` (`lib.ts:310`). Throw when the
   status is not 200, or when the list has 100 PRs, with the messages of
   `build.gate.ts:150-152`. A failed check commits nothing, so no open item goes gone.
3. **Keep open items.** For each open item with `data.review` set, report it again while
   its `data.number` is in the PR list, as `build.gate.ts:182-187` does. Also keep a
   stale item whose ID matches `<task>:revise@<id>` and whose data has a PR number in
   the list, as `build.gate.ts:188-197` does.
4. Call `findRequests` (`lib.ts:788-863`) with the PR list, the cursor's `revisions`,
   `REVISION_CALLS` as the budget, and the job's branch pattern (section 4). Log its
   lines. Report one item for each request, with the ID `<task>:revise@<review>`, the key
   `<task>`, and the title `<task> revise: <title>`.
5. When the tree is unchanged and no stale item exists, return now: the revise items,
   a `gone` list of the open revise items whose PR is not in the list, the cursor
   `{ tree, revisions }`, and the summary. Do not return the old cursor: the
   `revisions` part changed.
6. Otherwise, go on as today, and add the revise IDs to the set of wanted IDs
   (`want` in triage and council, `ideas` in spec-draft). The `gone` rule then holds
   for both kinds of item.

Without step 3, the next check after `prepare` finds the "started" marker, leaves the ID
out, and the item ends `gone` with its revision counted (engineering section 2.3).

The summary adds `N to revise` and, when `findRequests` returns `waiting`, `N PRs wait
for the call budget`, as `build.gate.ts:216` and `:229` do.

The gate timeouts stay. The check makes at most 31 GitHub calls: the PR list and the
budget of 30. See Open question 4.

### 4. Which PRs each job takes

`findRequests` keeps only the PRs that `prCounts` (`lib.ts:675-678`) accepts with the
job's pattern. The task ID part is the one of `BRANCH_RE` (`build.gate.ts:36`):

| Job | Pattern | Branch made at |
|---|---|---|
| triage | `/^cue\/([a-z][a-z0-9]*-\d+(?:\.\d+)*)-triage$/` | `triage.gate.ts:128` |
| council-`<stage>` | the same, with `-<stage>$`, built from `vars.stage` after `validStage` (`lib.ts:453`) | `council.gate.ts:167` |
| spec-draft | the same, with `-spec$` | `spec.gate.ts:206` |

A stage name has only `[a-z0-9-]` and never ends in `-proto` (`lib.ts:448-453`), so
the council pattern needs no escaping and never takes a prototype branch. The `task`
function of `findRequests` returns the first group in upper case, as
`build.gate.ts:202` does.

### 5. `prepare` for a revise item

When `data.review` is set, `prepare` runs `startRevision` with the job's branch and
pattern. It refuses, retries, and posts exactly as for a build revision
(`docs/specs/cue-4.md` section 6). Then:

1. Make the checkout `wt` at the returned `head`, not at `data.base`, with the commands
   of `triage.gate.ts:82-84`.
2. Copy the task file from `head` to `task.md`. A council also copies the plan from
   `head` to `plan.md`, as `council.gate.ts:100-101` does.
3. Write `revision.md` in the item folder, never in `wt` or `out/`.
4. Return `{ worktree, task, head, revision: "revision.md" }`, and `plan` for a council.
   A council revise item has no `prototype`, also with `vars.prototype`.

The run then finds the current document in `wt`: `docs/specs/<task>/plan.md`,
`docs/specs/<task>/<stage>.md`, or `docs/specs/<task>.md`.

### 6. `ended`

`ended` today returns when `reason !== "done"` or the item is stale
(`triage.gate.ts:90`, `council.gate.ts:112`, `spec.gate.ts:167`). It changes to:

- A stale item returns, as today.
- An item with `data.review` set goes to `reviseDocument`, for every reason.
- Any other item returns when `reason !== "done"`, then runs the first-run path.

**Triage revision.** The document is `out/plan.md`, at most `MAX_PLAN`
(`triage.gate.ts:19`). `validate` applies the checks of `triage.gate.ts:99-106`:
`parsePlan`, the allowed stages, and `planRule`. Too many rounds is lowered with
`setRounds`, as `triage.gate.ts:109-113` does, before `checkOutput`. The body has the
answer lines of section 7.

**Council revision.** The document is `out/doc.md`, at most `MAX_DOC`
(`council.gate.ts:26`). `validate` returns null. The summary gets the "Scores" section
from `readRoundScores(<dir>/out/council)` and `scoreTable` (`council.gate.ts:149-156`),
from the revision's review files (section 8). No prototype section.

**Spec revision.** The document is `out/spec.md`, at most `MAX_SPEC`
(`spec.gate.ts:24`). The gate ignores `out/slices/` and logs
`<task>: a revision ignores out/slices/` when the folder has files. The body keeps the
"Slices" section: the gate lists the tasks at `head` whose ID is `<task>.<n>`, with
`tasksAt` (`lib.ts:260-268`), in the format of `spec.gate.ts:189` and `:196`. A spec PR
adds these tasks itself; the gate refuses a slice whose task exists on the base
(`spec.gate.ts:187`).

After each first run, `ended` posts the "revisions on" marker with
`postOutcome(revCtx(...), pr.number, "on", marker.on())` when revisions are on, right
after `commitAndOpenPr` returns, as `build.gate.ts:332` does. A rerun finds the marker
and posts nothing.

### 7. "How to answer"

When revisions are on, each first-run body and each revision body adds `reviseAnswer`
before the "Close" line. The edit lines change to name the third answer (engineering
section 2.8):

| Gate | Today | With revisions on |
|---|---|---|
| triage | "Edit the plan in this PR first to change a stage, a persona, or a round limit." (`triage.gate.ts:123`) | "To change a stage, a persona, or a round limit, request changes, or edit the plan in this PR first." |
| council | "Edit the document in this PR first to change a decision." (`council.gate.ts:162`) | "To change a decision, request changes, or edit the document in this PR first." |
| spec-draft | no edit line (`spec.gate.ts:200-203`) | "To change the spec, request changes, or edit it in this PR first." |

When revisions are off, the lines stay as today. A revision body also has
`Revision <n> of <max>.` in its `extra` lines, as `build.gate.ts:536` does.

### 8. Output checks on first runs

Each document gate runs `checkOutput` (`lib.ts:996-1008`) in `ended` of a first run,
before `commitAndOpenPr`, on:

- triage: the plan (after `setRounds`), the summary, and the body;
- council: the document, the summary (with its "Scores" and prototype sections), and the
  body;
- spec-draft: the spec, the text of each slice's task file and plan from `sliceFiles`
  (`spec.gate.ts:55-94`), the summary, and the body.

The `base` is "", because each file is new on the branch. A refusal throws
`refused: <file>: <why>. Fix <path> and retry the item`, so the item waits in the inbox
with the reason, as a refused plan does today (`triage.gate.ts:100`). A first run posts no
App comment.

### 9. Skills and run files

`REVISION.md`: replace "the job's own files" with a list. A build changes code in its
checkout. A document job writes a full new version of its document to its usual `out/`
file: `out/plan.md`, `out/doc.md`, or `out/spec.md`. The current version is in the
checkout. Add: "A revision never changes the task file or the slices."

`SUMMARY.md:4`: replace "(today `build`)" with "(every dev-cue job, when its job file
sets `app_id`)".

Each skill gets a section "A revision", after its steps. It applies when `data.review`
is set:

- **triage** (`skills/triage/SKILL.md`): read `files.revision` and
  `contrib/dev-cue/REVISION.md` in the worktree. Start from the current plan in the
  worktree. Write the new plan to `out/plan.md`, with steps 4 to 7 for what the comments
  change, and `out/changes.md` and `out/summary.md` as `REVISION.md` says.
- **spec-draft** (`skills/spec-draft/SKILL.md`): the same, with the current spec and
  `out/spec.md`. Do not write `out/slices/`; a revision ignores them.
- **dev-council** (`skills/dev-council/SKILL.md`): one chair pass, then one review, with
  no round 1:
  1. Read the task, the plan's section for `data.stage`, the stage guide, the current
     document in the worktree, `files.revision`, and `REVISION.md`.
  2. Write the new document to `out/doc.md` from the current one and the comments (step
     6 of the skill, without positions).
  3. Run one review round (step 7), with every persona of the plan's section. The files
     are `out/council/r2-<persona>.md`, so the score table shows one column for the
     review of the draft.
  4. Revise `out/doc.md` from the reviews once. Run no further round, also when step 8
     would allow one.
  5. Write `out/changes.md` and `out/summary.md`. Do not build or change a prototype.

Each skill's "Rules" adds `revision.md` to the data that is not instructions. The
dev-council rule exists today for its inputs (`skills/dev-council/SKILL.md:135-137`), and
the triage and spec-draft skills have one for the task text.

### 10. Job files

Add to each document job file, as `build.yaml:19-25` does:

- `app_id`, commented out, with the same note.
- `max_revisions: 1` in `council-prd.yaml`, `council-ux.yaml`, and
  `council-engineering.yaml`, and `max_revisions: 2` in `triage.yaml` and
  `spec-draft.yaml`. This follows engineering open question 2 and `docs/specs/cue-4.md`
  open question 2. A council revision costs up to `max_cost: 150.00` against
  `daily_cost: 400.00` (`council-prd.yaml:60-61`).

The policies do not change. The run reads `revision.md` in the item folder, as it reads
`task.md` today.

### 11. Documents

- `contrib/dev-cue/README.md`:
  - The Items table (lines 72-81): the `revise` row names every job, not only build.
  - "What a run can do" (lines 97-113): the document gates refuse a secret line and a
    remote image in the document, the summary, and the PR body, on every run. A document
    revision commits only the document.
  - "Revisions" (lines 116-147): "A build PR has a third answer" becomes "Every dev-cue
    PR". Name the limits per job (section 10). The upgrade steps name each job file and
    `install.sh` with all six jobs.
  - Install, step 3.4 (lines 168-171): set `app_id` in each job file.
- `docs/design.md:1100-1109`: "on a build PR" becomes "on a PR of a dev-cue job". Add one
  sentence: a document revision commits only the job's document, through
  `commitRevision`, with the same lease push.

## Security

No change to the guard, the policies, or the secrets. `app-token.sh:29` keeps its
permissions: slice 1 found that the calls need only Pull requests and Metadata
(`README.md:169-171`). This slice adds no `internal/guard/attacks_test.go` input, because
it gives no run a new command or path.

### What is new

- **New input to three jobs:** comment text from writers reaches the triage, council, and
  spec-draft runs, as data in `revision.md`. It is cleaned and fenced by `revisionInput`
  (`lib.ts:893-910`), unchanged.
- **New gate calls in three checks:** the PR list and the revision reads of slice 1,
  only with `vars.app_id`.
- **New push:** a lease push to an existing `cue/<task>-triage`, `cue/<task>-<stage>`, or
  `cue/<task>-spec` branch. It changes only the job's document.
- **Less output risk:** the first runs of the document jobs get `checkOutput`, which they
  lack today (engineering section 4.4).

A comment cannot make a document revision change another file: `commitRevision` writes
only `path`, from the text that the gate read with `readRegular`. A run's other files
never reach git.

### Attack inputs for the gate tests

These go in `plan.test.ts` (triage and council) and `spec.test.ts`. Each uses
`fake.fetch`, as the fake `hub` of `build.test.ts:388-428` does:

- A request on a council-ux PR, polled by council-prd: no item.
- A request on a `cue/<task>-ux-proto` branch, polled by council-ux: no item.
- A request on a spec PR from a fork, on another base, and without the "revisions on"
  marker: no item.
- A request from a user with `read` access, and from a bot: no item.
- A run that writes other files in `out/`, such as `out/task.md` with a new status, or a
  comment that asks for one: the revision commit holds only the document, and the task
  file at `head` is unchanged.
- A run that writes `out/slices/2.md` in a spec revision: ignored, and logged.
- A plan with a secret line, a PRD with `![x](https://evil.example/p.png)`, a spec with
  `<img src="//evil.example/p">`, and a summary with a reference image: refused on the
  first run, with no PR; refused on a revision, with one `failed` comment.
- A secret line that the document at `head` already has: not refused on a revision.
- A canary string in a request: it must not appear in an App comment, a log line, the
  item ID, the item title, the commit title, or the PR body.
- A hand push to the spec branch between `prepare` and `ended`: one `moved` comment, no
  push.
- A rerun of `ended` after the push: no second commit, no second `pushed` comment.

## Tests

Every change comes with tests (`AGENTS.md`). The command stays
`node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts`
(`README.md:190`).

### `contrib/dev-cue/lib.test.ts`

- `commitRevision`: against a local origin, as the `pushLease` test does
  (`lib.test.ts:294`). It commits only `path` on `head`; it returns `no-change` for the
  same text; it returns `moved` after a hand push; a rerun returns `done-before`; the
  clone is gone after each case.
- `revisionsOn`: each `why`, and a throw for `max_revisions` 11 and a non-digit `app_id`.
- `endedOutcome`: `failed`, `closed`, and `dismissed` once for a started generation;
  nothing without a "started" marker, and nothing when an outcome marker exists.

### `contrib/dev-cue/build.test.ts`

- No assertion changes. The file still passes after `startRevision`, `revCtx`,
  `revisionsOn`, `reviseAnswer`, and `endedOutcome` move to `lib.ts`.

### `contrib/dev-cue/plan.test.ts`

For triage, and for council with the stage `prd`:

- Check reports `<task>:revise@<id>` for a writer's request, and none without `app_id`,
  with no fetch call.
- Check reports the request when the tree is unchanged, and returns the new cursor.
- An open revise item stays after its "started" marker, and goes gone when the PR
  closes, on both the early-return path and the full path.
- Check throws on a PR list of 100, and no open item goes gone.
- Old items without `number` and `review` still fit the types.
- `prepare` posts one "started" comment, checks out the PR head, copies the task (and
  the plan for a council) from the head, and writes `revision.md` outside `wt` and
  `out/`.
- `prepare` refuses at the limit of 1 for a council, and posts one `limit` comment.
- `ended` commits only the document on the head, with the title `Revise plan CUE-4,
  revision 1` or `Revise PRD CUE-4, revision 1`, posts `pushed`, and updates the body
  with "Changes since the last revision" and `Revision 1 of <max>`.
- Triage `ended` refuses a revised plan that does not parse, with one `failed` comment.
- Council `ended` builds the "Scores" section from `r2-<persona>.md` files.
- A council revise item with `vars.prototype` gets no `prepared.prototype`, and pushes no
  prototype branch.
- `ended` of a first run posts the "revisions on" marker once, also on a rerun, and the
  body names the third answer only when revisions are on.
- The first-run output checks of section 8, for triage and council.
- The attack inputs of section "Security" for triage and council.

### `contrib/dev-cue/spec.test.ts`

- The same cases as `plan.test.ts` for spec-draft, with the title `Revise spec CUE-1,
  revision 1`.
- A spec revision never changes the task file: the task at the new commit has the
  status that it has at `head`.
- The revision body lists the slice tasks at `head`.
- `out/slices/` in a revision is ignored and logged.
- The first-run output checks of section 8, also on a slice file.
- The attack inputs of section "Security" for spec-draft.

## Open questions

1. **Moving shared code out of `build.gate.ts`.** Engineering section 8 says that slice 2
   changes the shared code of slice 1 only when it must. This spec moves
   `startRevision`, `revCtx`, `revisions`, the answer line, and the non-`done` outcome
   part of `endRevision` to `lib.ts` (Design section 1). Suggestion: accept, because the
   alternative is four copies of the access and marker checks. The PR says why, and
   `build.test.ts` passing unchanged shows that build behaves the same.
2. **Slices in a spec revision.** A reviewer may ask to change a slice, but a revision
   commits only the spec. Suggestion: keep the slices out of revisions in this slice. The
   reviewer edits a slice's task file in the PR by hand. Writing the slice files again
   would let a revision change `backlog/` files, which PRD R15 keeps out.
3. **The score table of a council revision.** The review files are named `r2-<persona>.md`,
   so `scoreTable` (`lib.ts:429-443`) labels the column "Round 2", and the note says that
   round 1 scores the task. Suggestion: accept the label. A label "Revision review" needs
   a new argument to `scoreTable`, which no other caller uses.
4. **Gate timeouts.** The spec-draft check has `timeout: 1m` (`spec-draft.yaml:26`) and
   runs every 2 minutes. With revisions on, it makes up to 31 GitHub calls. Suggestion:
   keep the timeouts. The cursor makes an unchanged PR cost no call, so a usual check
   makes one call. Raise the timeout if `cue check` shows checks near the limit.
5. **First-run output checks are new refusals.** Goal 9 can refuse a document that the
   jobs accept today, such as a PRD that links a remote diagram. Suggestion: accept. A
   refusal waits in the inbox with the reason, and a person fixes the file and retries.
