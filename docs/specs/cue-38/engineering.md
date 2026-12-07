# CUE-38 Engineering: Choose which kinds of PR merge automatically

This document says how to build what the approved UX document (`docs/specs/cue-38/ux.md`)
asks for: the six merge rows, the document checks, and the waiting reason. Line numbers are
for commit `8c4d2fe`. Paths without a folder are in `contrib/dev-cue/`.

## Summary

Three findings about today's code:

- **A writer-approved document PR waits for ever.** CI skips `backlog/` and `docs/specs/`
  (`.github/workflows/ci.yml:23`). With no check run, `greenStrict` returns `running`
  (`auto-merge.gate.ts:171`), and the log says "waits for CI". This explains the user's
  questions of 2026-11-08 and 2026-11-09.
- **A reinstall resets the job file.** `install.sh:41` copies `auto-merge.yaml` over the
  installed file. A value that the Settings screen saved there is lost.
- **A prototype PR can merge today.** Rule 3 (`auto-merge.gate.ts:374`) passes every `cue/`
  branch. A `-proto` PR changes code, so CI runs, and a writer's approval merges it.

The design: a pure function, `verdict()`, decides each PR and returns a reason code. One
table, `reasonLine()`, turns the code into the log line, the `cue show` line, and the commit
status. The six rows are an optional `vars.merge` in `auto-merge.yaml`. Without it, the gate
merges what it merges today. A build PR waits for a writer when cue merged a document PR of
its task without a writer, or when it changes another task's documents.

## Design

The gate changes are in `auto-merge.gate.ts`, `lib.ts`, and `install.sh`. The Go changes are
one read-only section in `internal/cli` and six rows in `internal/settings`. No new
dependency.

### The kind of a PR

`prKind(ref)` in `lib.ts` reads the kind from the branch, with `branchPattern`
(`lib.ts:1813`) and `BRANCH_RE` (`lib.ts:607`):

| Branch | Kind |
|---|---|
| `cue/<id>-triage` (`triage.gate.ts:32`) | `plan` |
| `cue/<id>-prd`, `-ux`, `-engineering` (`council.gate.ts:199`) | the same word |
| `cue/<id>-spec` (`spec.gate.ts:36`) | `spec` |
| `cue/<id>-build` | `build` |
| any other `cue/` branch: `-proto`, `-screens`, another stage | none: cue never merges it |
| outside `cue/`, by a writer | `other`: today's rule |

`other` has no row. It keeps today's rule (a writer's approval, green CI, Jev), so a
writer's own PR merges as now. The UX line `not merged by cue: not a cue branch` applies only
to a non-writer's branch, which rule 3 already holds.

### The verdict function

`handle()` (`auto-merge.gate.ts:365-465`) mixes reads, rules, and log text. Split it:

- **Reads** stay in `handle()`, each done only when a later rule needs it, as today.
- **`verdict(facts, row)`** is pure. It returns `{ code, state, args }`. `state` is `merge`,
  `wait-you`, `wait-ci`, `broken`, or `off`, as in the UX `--json` shape. The merge runs only
  on `merge`.
- **`reasonLine(code, args)`** reads a `Record<Code, string>` with the UX words (ux.md,
  "Reason lines"). TypeScript refuses a code without a line, and a test runs every code.

The rules, in order. The first rule that fails ends the verdict.

1. Today's rules 1 to 4 (`:369-379`): head, base, draft, fork, author, `cue-stop`.
2. **Kind.** No kind: `off`. Row `never`: `wait-you`. No GitHub call, so a `never` PR costs
   nothing.
3. **Reviews and holds** (`approval()`, `:269`). These holds run for every value: a review
   that requests changes, a review that a non-writer dismissed (`:390-399`), and a
   `cue-stop` label that a non-writer removed (`:405`). Only `approved` and `other` need an
   approval of the head. The review bot counts only for `build` (`:403`).
4. **Files**, every kind: a full read (`changedFiles`, `:102`) and the deny list
   (`deniedFile`, `:142`). The bot's approval never counts on a steering path (`:410`), and
   `isSteering` marks `backlog/` and `docs/specs/` (`lib.ts:752`). So the bot never approves a
   document PR.
5. **Own files**, document kinds. `ownFiles(kind, id, files)` in `lib.ts` returns the first
   path, or old path, outside the task's paths, after `normalizePath` (`:78`). With `<id>` in
   lower case:
   - `plan`: `backlog/tasks/<id> - *.md` and `docs/specs/<id>/plan.md`.
   - `prd`, `ux`, `engineering`: under `docs/specs/<id>/`.
   - `spec`: `docs/specs/<id>.md`, `docs/specs/<id>/`, `backlog/tasks/<id> - *.md`, and the
     slice files of `sliceFiles` (`spec.gate.ts:115-116`): `backlog/tasks/<id>.<n> - *.md`
     and `docs/specs/<id>.<n>/plan.md`.

   The ` - ` or `/` after the ID stops `cue-3` from matching `cue-38`.
6. **Build rules 6b and 6c**, as today (`:414-434`).
7. **Steering paths of a build PR**, every `build` value. A build PR that changes a steering
   path outside its own task file and `docs/specs/<id>/` needs a writer's approval of the
   head. The deny list (`:64-70`) does not hold `backlog/` or `docs/specs/`. Without this
   rule, a build PR on `checks` could add a spec for another task, set it to Ready, and start
   its build (`build.gate.ts:187-193`) with no person. Today the bot cannot approve such a PR
   (`:410`), so the default rows behave as before.
8. **CI.** `greenStrict` gains `docOnly`. With zero check runs, it returns `green` only when
   `docOnly` is true: a document kind whose files all pass `codeFile` (`:129`). A build PR
   with zero runs still waits. Check runs that exist must all be green. `greenStrict` never
   reads commit statuses, so cue's own status cannot make CI pass.
9. **Commits**, document kinds. Every entry of `GET /pulls/<n>/commits` has the author
   `cue@localhost`, read as rule 6c reads it (`:425-427`). Only writers can push, so this is a
   hint. Rule 5 is the guard.
10. **Open decision**, document kinds. `openDecisions(body)` counts the items under
    `## Decisions for you` (`SUMMARY.md:23`). A body without that heading counts as one open
    decision, because a model writes the summary.
11. **Person step**, build only. See below.
12. **Replay and Jev** (`:440-457`), every kind, as today.

### The person step

UX decision 5 makes a build PR wait for a writer when cue merged its spec without one. The
spec is not the only input of a build. The build reads `docs/specs/<id>/`
(`skills/build/SKILL.md:135`, `spec.gate.ts:145`), and a slice reads its parent's documents
(`spec.gate.ts:80`, `:94`). So the rule covers every document PR of the task, and of the
parent for a slice.

The UX reads the step from the `cue:automerge` marker. The council does not, for two
reasons. No spec merged so far has a marker, so "a missing marker waits" stops every
existing build. And `trusted()` accepts any comment of the App, which also posts model text
for the council, spec, and build gates.

`personStep(ctx, id)` reads GitHub's own record instead, for the task and for a slice's
parent:

1. For each of `-triage`, `-prd`, `-ux`, `-engineering`, `-spec`:
   `GET /pulls?state=closed&head=<owner>:cue/<x>-<suffix>&per_page=100`. Keep the merged PRs.
2. For each, read `GET /pulls/<n>`, because the list reply has no `merged_by`.
3. `merged_by` is a person and a writer (`isPerson`, `canWrite`): it passes.
4. `merged_by` is not a person, so cue merged it with the App token (`:461`): it passes when a
   writer's review approved its `head.sha`.
5. Else, or on any read error: `wait-you`. Then only a writer's approval of the build head
   passes. The bot does not count.

A document change without one of these PRs came from a writer's push, a writer's own PR, or a
build PR, and rule 7 sends a build PR that changes another task's documents to a writer. The
step reads every merged PR, so a re-spec that cue merged on `checks` makes the build wait
again. It does not read the rows, so a later row change cannot remove it (UX J3 step 4).

Cost: up to 10 list calls and 1 or 2 calls for each merged PR, about 10 to 25 in all. It runs
only for a build PR that passed every other rule. The reason line is `a document of this task
merged without you; approve this build PR`.

### The setting

`vars.merge` is an optional object in the vars schema (`auto-merge.gate.ts:333`):

```ts
merge: t.object({
  plan: Rule.optional(), prd: Rule.optional(), ux: Rule.optional(),
  engineering: Rule.optional(), spec: Rule.optional(), build: Rule.optional(),
}).optional()  // Rule = t.enum(["never", "checks", "approved"])
```

A missing key takes its default: `build` is `approved`, the other five `never`. The schema
refuses an unknown key or value at `cue validate` and at load, as for every var. The operator
proposed "an unknown value counts as `never`". The council does not adopt it: a typo must
fail loudly at `cue validate`, and the Settings screen refuses a bad value before it writes.

### `cue show` and the cursor

The gate returns `items`, `gone`, `cursor`, `summary` (200 characters), and `cost`
(`.cue/gate.ts:190`). Items start runs, so they cannot carry the lines. The gate writes them
into its **cursor**, which the store keeps for each job, up to 64 KiB (`.cue/gate.ts:440`):

```ts
cursor: { at: string, prs: Record<string, {   // key: the PR number
  head: string, kind: string, task: string, state: State, reason: string, status?: string,
}> }
```

- The daemon drops the cursor of a dry check (`internal/daemon/runs.go:185-193`).
- A failed check stores no cursor, so the old lines keep their time (UX J1).
- PRs after a merge or a used budget get `not checked at <at>: <cause>`.
- 100 PRs need about 25 KB. The PR list refuses 100 PRs already (`:357`).

`cue show job:auto-merge` (`internal/cli/cli.go:751`) reads the cursor from the daemon
(`internal/daemon/api.go:595`) and prints the `open PRs` section, newest first, with the
colours of UX decision 9. `--json` prints the entries. The CLI prints `reason` as the gate
wrote it.

### The commit status

After each verdict, the gate posts `POST /statuses/<head>` with the context `cue/auto-merge`
and `<reason> (checked HH:MM UTC)`, cut to 140 characters. The state is `success` for
`merge`, `failure` for `broken`, else `pending`.

- It writes only when the reason or the head changed since `cursor.prs[n].status`. This keeps
  GitHub's cap of 1000 statuses for each head out of reach.
- Status writes have their own budget, `STATUS_CALLS = 30`, apart from `MERGE_CALLS`
  (`:54`).
- A dry check writes none. A refused write is logged once and does not fail the check.
- The App needs **Commit statuses: write**; `auto-merge.yaml:12` names it.

**Pause writes no status.** The daemon has no GitHub client or `CUE_DEV_TOKEN`, and a paused
job runs no check. So UX decision 8 (last bullet) and J5 step 3 are not built. `cue show`
prints the paused state from the job (`cli.go:763`). A status keeps its old time.

### Settings screen (CUE-20)

`internal/settings/table.go:226` marks `vars` as "not a setting". A `Row` has no job scope:
every job row shows for every job (`table.go:178-186`). `KindChoice` holds only permission
modes (`:44`, `:52`). Slice 3 adds `Job` and `Values` fields to `Row`, with an entry in the
drift test, and six rows for `vars.merge.<kind>` in a group **Merge without a person**. The
screen refuses a value outside `Values` before the write. A bad value fails `gate.CheckVars`
(`internal/daemon/gate2.go:40`), and after 5 failures the job backs off
(`internal/daemon/runs.go:175-178`), which also stops build merges.

A change from `never` to `checks` or `approved`, or from `approved` to `checks`, is a widen
with the typed-name confirm of CUE-20. The screen writes one fixed form, which `install.sh`
detects:

```yaml
vars:
  merge:
    spec: approved
```

The effect list of the pick form (UX decision 11) shows each open PR of that kind with its
cursor reason, so it cannot disagree with the gate. It cannot predict the reason under the
new value without the verdict in Go (open question 3).

### Decision page (CUE-35)

CUE-35 must keep the `## Decisions for you` heading of `SUMMARY.md`, because
`openDecisions()` reads it. The status link points to the PR's `#decisions-for-you`.

## Data and state

- **Job file.** `vars.merge` is optional. An old `auto-merge.yaml` behaves as today.
- **`install.sh`.** When the installed file has the line `  merge:`, the script keeps it,
  writes the new one to `auto-merge.yaml.new`, and runs `cue validate job:auto-merge`. It
  already calls `cue` (`install.sh:40`). On success it prints
  `kept: auto-merge.yaml sets vars.merge; compare it with auto-merge.yaml.new`. On failure it
  exits non-zero. Without `merge:`, it copies as today, so a user who changed no row needs no
  step. `cue install lifecycle:dev-cue` does not install `auto-merge` (`README.md:99`).
- **Cursor.** The gate had none (`t.null()`). A `migrate` turns null into an empty cursor
  (`.cue/gate.ts:479-481`).
- **Store, protocol, markers.** No change.

## Security

What is new: cue can merge a document PR with no person, and a merged spec is text that a
build run takes as instructions. Four limits hold:

1. **No path widens.** The deny list holds for every kind, and a document PR changes only its
   task's files. A spec that asks the build to change the guard gives a build PR with a
   deny-list path, which waits.
2. **One person step for each task.** A build merges only when a writer merged or approved
   every document PR of the task, or approves the build. Rule 7 stops a build PR from
   changing another task's documents without a writer.
3. **No PR or run changes the rules.** `auto-merge.yaml`, the gate, and `lib.ts` are on the
   deny list (`:68`). The rules move into `lib.ts`, which `install.sh:19` installs to
   `~/.local/share/cue-dev`. `TestAutoMergeFilesAttacks`
   (`internal/guard/attacks_test.go:430-454`) covers the installed gate and job file, but not
   the installed `lib.ts` or `.cue/gate.ts`. Slice 1 adds both, before it merges.
4. **Hostile file names.** A path in a reason passes `cleanText` and is cut to 80 characters
   before it reaches a status or a terminal.

Attack inputs for `internal/guard/attacks_test.go`, each refused:

- A run writes `~/.config/cue/jobs/auto-merge.yaml`, `~/.local/share/cue-dev/lib.ts`, or
  `~/.local/share/cue-dev/.cue/gate.ts` (Write, Edit, `cp`, `sed -i`, a redirect).
- A run calls `gh api` to approve or merge a PR, or to post a `cue:automerge` comment.
- A run pushes another task's branch, such as `git push origin HEAD:cue/cue-99-spec`.

The design adds no secret holder, no host, and no spike.

## Tests

`auto-merge.test.ts`:

- `verdict()` table: six kinds and `other`, by three values, by no approval, a writer's
  approval, a stale approval, the bot's approval, and a blocking review.
- Every kind and value: a deny-list path holds; a stale approval waits.
- Every value but `never`: a non-writer's dismissal holds; a non-writer's `cue-stop` removal
  holds.
- Rule 7: a build PR that adds another task's spec, on `checks`, bot-approved, and
  writer-approved; only the writer passes. Its own task file and folder pass.
- `never` makes no GitHub call. `-proto`, `-screens`, and an unknown stage give `off`.
- `greenStrict`: zero runs on a build, and on a document PR with a code file, wait; zero runs
  on a document PR with only its files is green; a `cue/auto-merge` status does not count.
- `ownFiles`: each kind; `cue-3` against `cue-38`; `..`, `\`, upper case; a rename from outside.
- `openDecisions`: two items, none, no heading, a heading in a code block.
- `personStep`: merged by a writer; by the App with a writer's, the bot's, or a stale
  approval; no PR; a read error; a re-spec on `checks`; a `ux` PR on `checks` after a
  writer's spec; a slice whose parent's `engineering` PR merged on `checks`. List replies
  have no `merged_by`, as on GitHub.
- `reasonLine`: every code; a path with a newline, an ESC, and 300 characters.
- No `vars.merge`: recorded PRs give today's results. A bad value throws.
- Status: only on a change; none on a dry check; a 403 logged once; its own budget.
- Cursor: `not checked` lines after a merge and after the budget.
- `install.sh`: a file with `merge:` is kept and validated; a failed validation exits
  non-zero; a file without `merge:` is replaced.

Go: `internal/cli` prints the section from a fake cursor, and nothing for a cursor without
`prs`. `internal/settings` shows the rows only for `auto-merge`, refuses a value outside
`Values`, and asks for the name on a widen only. `internal/guard`: the inputs above.

## Rollout

- **CI and release:** no workflow change. The gate files ship in `contrib/dev-cue/`; the Go
  changes ship in the next `cue` release.
- **Upgrade:** with no `vars.merge`, the gate merges what it merges today, except `-proto` and
  `-screens` PRs, which a writer now merges in GitHub. "Commit statuses: write" is optional:
  without it, the gate logs one line for each check, and `cue show` still has the reasons.
- **Risk:** a user who changed a row keeps the old job file at reinstall, and copies other
  changes from `auto-merge.yaml.new` by hand. `cue validate` at install catches a file that
  the new gate cannot run.

## Alternatives

- **The `cue:automerge` marker for the person step** (UX). Every existing build would wait,
  and the App also posts model text. GitHub's `merged_by` and reviews are safer.
- **The newest commit of each build input** (security, round 2): find its PR with
  `GET /commits/<sha>/pulls`. It checks only the newest commit. The branch lists check every
  merged document PR, and rule 7 covers build PRs.
- **A `lines` field in the gate protocol** (go-engineer). Cleaner, but it changes `gate.ts`,
  `gate.go`, and the store, with a migration. The cursor exists and survives a restart.
- **A PR comment for each check.** Noise; a status updates in place.
- **An unknown value counts as `never`** (operator). A typo must fail at `cue validate`.
- **A cap of M merges an hour** (operator, round 1). The person step and rule 7 stop the
  chain at each build, and each run job has its own `limit` (`build.yaml:100`). The operator
  accepted this in round 2.
- **Rotate the start of the PR list** (operator). `never` PRs now cost no call, and the
  `not checked` line names the cause.
- **A status-only check at pause** (operator). A third check mode for one line of text.
- **Size from triage sets the defaults.** Rejected in the UX (decision 13).

## Slices

1. **The merge rule and the setting:** `prKind`, `verdict`, `reasonLine` in the log,
   `ownFiles`, `openDecisions`, rule 7, `personStep`, `greenStrict(docOnly)`, `vars.merge`,
   `install.sh`, and the guard attack inputs.
2. **The waiting reason:** the cursor, the `cue show` section, and the commit status.
3. **The Settings screen:** the `Row` fields, the six rows, the widen confirm, and the effect
   list. It needs the cursor of slice 2.

## Open questions

1. **App permission.** Does the user grant "Commit statuses: write"? Suggestion: yes; without
   it, the reason shows only in `cue show`.
2. **Pause.** UX J5 wants each status to say `paused` at once. Suggestion: accept an old
   status while paused; `cue show` says paused.
3. **Effect list.** Showing the reason under a new value needs the verdict in Go, or a dry
   check with that value. Suggestion: show the current reason and the new rule in slice 3.
4. **Open decision for `build`.** The UX applies the rule to every kind (ux.md open question
   2). Suggestion: the five document kinds only, because build PRs merge without it today.
5. **The person-step words.** The UX says `the spec merged without you`. The rule covers every
   document PR now. Suggestion: `a document of this task merged without you; approve this
   build PR`.
6. **`install.sh` keeps the whole file.** Suggestion: accept it; a later task can move
   `vars.merge` into a file that `install.sh` never copies.
7. **Person-step cost.** About 10 to 25 calls for each build PR near a merge, against
   `MERGE_CALLS` 120. Suggestion: accept it; cache the result in the cursor for each task if
   checks run out of budget.
