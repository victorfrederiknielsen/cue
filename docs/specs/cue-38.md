# CUE-38: Choose which kinds of PR merge automatically

## Decision page

Today only build PRs merge without a person. A plan, stage, or spec PR that a writer
approved still waits for ever: CI skips `backlog/` and `docs/specs/`, so `greenStrict` sees no
check run and returns `running` (`contrib/dev-cue/auto-merge.gate.ts:171`). This slice adds the
merge rule for each kind and the setting that chooses it. Slices 2 and 3 add the waiting reason
and the Settings screen.

The rule has six rows in an optional `vars.merge` of `auto-merge.yaml`: `plan`, `prd`, `ux`,
`engineering`, `spec`, `build`. Each row is `never`, `checks`, or `approved`.

- `never`: cue never merges it. A writer's approval alone does not merge it.
- `checks`: cue merges it when its checks pass and it has no open decision.
- `approved`: as `checks`, and a writer approved the head. For `build`, the review bot counts too.

Decisions, each with a suggestion (merging this PR accepts them):

1. **Default.** `build` is `approved`, the other five are `never`. A new install merges no more
   than today. Document PRs now wait for a person, and the log says so.
2. **Document checks.** For a document kind, "checks pass" means: cue made every commit, the PR
   changes only the task's own files, no path is on the deny list, and Jev passes.
3. **One person step for each task.** A build PR waits for a writer when cue merged any
   document PR of its task without a writer. A person approves once for each task.
4. **Open decision.** A document PR with an item under "Decisions for you" always waits for a
   person. The rule covers the five document kinds, not `build`.
5. **Size from triage sets no default.** A model sets the size, and a default that changes for
   each task is hard to explain.
6. **Reinstall.** `install.sh` keeps an installed `auto-merge.yaml` that has `merge:`, writes the
   new file to `auto-merge.yaml.new`, and runs `cue validate`. A user who set no row sees no change.
7. **A typo fails.** An unknown row or value fails `cue validate`. It does not count as `never`.

Not in scope: the `open PRs` section in `cue show` and the commit status (slice 2); the six rows
in the Settings screen (slice 3); a limit on merges for each hour; a `cue stats` count of merge
orders.

What the guard still refuses: No change to the guard code. Slice 1 adds attack tests so that no
run can write the installed `lib.ts`, `.cue/gate.ts`, or job file. A PR that changes the deny list,
or another task's files, never merges without a writer.

## Build appendix

### Problem

The user gives about 26 merge orders in five days (task description). CUE-14 and CUE-17 merge
build PRs that a review approved. A task has up to five document PRs before its build, and none
merges. After `auto-merge` shipped, the user asked why PRs #134 and CUE-15 did not merge
(2026-11-08) and why `auto-merge` did not merge open PRs (2026-11-09).

Three facts of the code explain it and shape the design:

- **A writer-approved document PR waits for ever.** CI does not run on `backlog/` and
  `docs/specs/` (`.github/workflows/ci.yml:23`). With no check run, `greenStrict` returns
  `running` (`auto-merge.gate.ts:171`). The log says "waits for CI".
- **A reinstall resets the job file.** `install.sh:42` copies `auto-merge.yaml` over the
  installed file, so a value in it is lost.
- **A prototype PR can merge today.** Rule 3 (`auto-merge.gate.ts:374`) passes every `cue/`
  branch. A `cue/<id>-proto` PR changes code, so CI runs, and a writer's approval merges it.

### Goal

- For each of the six kinds and each of the three values, the gate merges a PR exactly as the
  value says. A test covers each pair.
- With no `vars.merge`, a build PR behaves as today. The five document kinds wait for a person.
  A PR outside `cue/` by a writer (`other`) behaves as today.
- A deny-list path, a stale approval, a non-writer's dismissal, and a non-writer's removal of
  `cue-stop` hold or wait for every kind and value.
- A document PR with zero check runs passes the CI rule only when all its files are document
  files. A build PR with zero check runs still waits.
- A build PR waits for a writer when cue merged a document PR of its task, or of its parent task
  for a slice, without a writer. It also waits when it changes another task's documents.
- Every hold or wait path logs one line from one table, `reasonLine()`. Slice 2 reuses it.
- `install.sh` keeps a `vars.merge` that a user set.

### Design

Line numbers are for `contrib/dev-cue/` on commit `78fb605`.

**The kind of a PR.** Add `prKind(ref)` to `lib.ts`. It reads the branch with `branchPattern`
(`lib.ts:1856`) and `BRANCH_RE` (`lib.ts:611`):

| Branch | Kind |
|---|---|
| `cue/<id>-triage` (`triage.gate.ts`, `TRIAGE_RE`) | `plan` |
| `cue/<id>-prd`, `-ux`, `-engineering` (`council.gate.ts`) | the same word |
| `cue/<id>-spec` (`spec.gate.ts`) | `spec` |
| `cue/<id>-build` | `build` |
| any other `cue/` branch (`-proto`, `-screens`, another stage) | none: `off`, cue never merges it |
| outside `cue/`, author is a writer | `other`: today's rule, no row |

**The verdict function.** `handle()` (`auto-merge.gate.ts:365-465`) mixes reads, rules, and log
text. Split it:

- Reads stay in `handle()`. Each read runs only when a later rule needs it, as today.
- `verdict(facts, row)` is pure. It returns `{ code, state, args }`. `state` is `merge`,
  `wait-you`, `wait-ci`, `broken`, or `off`. The merge runs only on `merge`.
- `reasonLine(code, args)` reads a `Record<Code, string>` with the words of `ux.md`, "Reason
  lines". TypeScript refuses a code without a line. This slice writes the line to the log:
  `PR #<n>: <state>: <line>`. Every path that logs today maps to a code.
  `waits: <the gate's log text>` is the line of a path with no own line.

**The rules, in order.** The first rule that fails ends the verdict.

1. Today's rules 1 to 4 (`:370-379`): head, base, draft, fork, author, `cue-stop`.
2. **Kind.** No kind: `off`. Row `never`: `wait-you`, with no GitHub call.
3. **Reviews and holds** (`approval()`, `:269`). For every value: a review that requests
   changes, a dismissal by a non-writer (`:390-399`), and a `cue-stop` removal by a non-writer
   (`:405`) hold. Only `approved` and `other` need an approval of the head. The review bot counts
   only for `build` (`:403`).
4. **Files**, every kind: `changedFiles` (`:102`) and `deniedFile` (`:142`). The bot's approval
   never counts on a steering path (`:410`). `isSteering` (`lib.ts:754`) marks `backlog/` and
   `docs/specs/`, so the bot never approves a document PR.
5. **Own files**, document kinds. Add `ownFiles(kind, id, files)` to `lib.ts`. It returns the
   first path, or old path, outside the task's paths, after `normalizePath` (`:78`). With `<id>`
   in lower case:
   - `plan`: `backlog/tasks/<id> - *.md` and `docs/specs/<id>/plan.md`.
   - `prd`, `ux`, `engineering`: under `docs/specs/<id>/`.
   - `spec`: `docs/specs/<id>.md`, `docs/specs/<id>/`, `backlog/tasks/<id> - *.md`, and the slice
     files of `sliceFiles` (`spec.gate.ts:79-118`): `backlog/tasks/<id>.<n> - *.md` and
     `docs/specs/<id>.<n>/plan.md`.

   The ` - ` or `/` after the ID stops `cue-3` from matching `cue-38`.
6. **Build rules 6b and 6c**, as today (`:414-434`).
7. **Steering paths of a build PR**, every `build` value. A build PR that changes a steering path
   outside its own task file and `docs/specs/<id>/` needs a writer's approval of the head. The deny
   list (`:64-71`) does not hold `backlog/` or `docs/specs/`. Without this rule, a build PR on
   `checks` could add a spec for another task, set it to Ready, and start its build with no person.
   The bot's approval does not count here.
8. **CI.** `greenStrict` (`:160`) gains a `docOnly` argument. With zero check runs it returns
   `green` only when `docOnly` is true: a document kind whose files all pass `codeFile` (`:129`).
   Check runs that exist must all be green. `greenStrict` never reads commit statuses.
9. **Commits**, document kinds. Every entry of `GET /pulls/<n>/commits` has the author
   `cue@localhost`, read as rule 6c reads it (`:425-427`). Only writers can push, so this is a hint.
   Rule 5 is the guard.
10. **Open decision**, document kinds. Add `openDecisions(body)` to `lib.ts`. It counts the items
    under `## Decisions for you` (`contrib/dev-cue/SUMMARY.md`) and ignores a heading in a code
    block. A body without the heading counts as one open decision, because a model writes the
    summary. One or more open decisions: `wait-you`.
11. **Person step**, `build` only (below).
12. **Replay and Jev** (`:440-457`), every kind, as today.

**The person step.** A build reads `docs/specs/<id>/` and, for a slice, its parent's documents
(`spec.gate.ts:80`). So the rule covers every document PR of the task, and of the parent.
`personStep(ctx, id)` in `lib.ts` reads GitHub's own record, not the `cue:automerge` marker. No
merged spec has a marker, so "a missing marker waits" would stop every existing build, and
`trusted()` accepts any comment of the App, which also posts model text.

1. For each of `-triage`, `-prd`, `-ux`, `-engineering`, `-spec`:
   `GET /pulls?state=closed&head=<owner>:cue/<x>-<suffix>&per_page=100`. Keep the merged PRs.
2. For each, read `GET /pulls/<n>`, because the list reply has no `merged_by`.
3. `merged_by` is a person and a writer (`isPerson`, `canWrite`): the PR passes.
4. `merged_by` is not a person, so cue merged it with the App token (`:461`): it passes when a
   writer's review approved its `head.sha`.
5. Otherwise, or on any read error: `wait-you`. Only a writer's approval of the build head passes.

The reason line is `a document of this task merged without you; approve this build PR`. The
step reads every merged PR, so a re-spec that cue merged on `checks` makes the build wait again.
It does not read the rows, so a later row change cannot remove it. It costs 10 to 25 calls, and it
runs only for a build PR that passed every other rule.

**The setting.** In the vars schema (`auto-merge.gate.ts:333`) add:

```ts
merge: t.object({
  plan: Rule.optional(), prd: Rule.optional(), ux: Rule.optional(),
  engineering: Rule.optional(), spec: Rule.optional(), build: Rule.optional(),
}).optional()  // Rule = t.enum(["never", "checks", "approved"])
```

A missing key takes its default: `build` is `approved`, the other five `never`. The schema
refuses an unknown key or value at `cue validate` and at load.

**`install.sh`** (`:42`). When the installed `auto-merge.yaml` has the line `  merge:`, the
script keeps it, writes the new file to `auto-merge.yaml.new`, and runs
`"$cue" validate job:auto-merge`. On success it prints `kept: auto-merge.yaml sets vars.merge;
compare it with auto-merge.yaml.new`. On failure it exits non-zero. Without `merge:`, it copies as
today. Add a commented `merge:` example to `auto-merge.yaml`, and update its header and the
"Merge while away" section of `contrib/dev-cue/README.md`.

**`docs/design.md`.** The paragraph "A gate that writes to the repository" (`:806-817`) lists the
rules. Add the kind, the row, the document checks, rule 7, and the person step.

### Security

What is new: cue can merge a document PR with no person, and a merged spec is text that a build
run takes as instructions. Four limits hold:

1. **No path widens.** The deny list holds for every kind. A document PR changes only its task's
   files. A spec that asks the build to change the guard gives a build PR with a deny-list path,
   which waits.
2. **One person step for each task.** A build merges only when a writer merged or approved every
   document PR of the task, or approves the build. Rule 7 stops a build PR from changing another
   task's documents without a writer.
3. **No PR or run changes the rules.** `auto-merge.yaml`, the gate, and `lib.ts` are on the deny
   list (`:68`). `install.sh:19` installs `lib.ts` to `~/.local/share/cue-dev`.
   `TestAutoMergeFilesAttacks` (`internal/guard/attacks_test.go:426`) covers the installed gate and
   job file, but not the installed `lib.ts` or `.cue/gate.ts`. This slice adds both, before it merges.
4. **Hostile file names.** A path in a reason line passes `cleanText` (`lib.ts:289`) and is cut to
   80 characters.

Attack inputs for `internal/guard/attacks_test.go`, each refused:

- A run writes `~/.config/cue/jobs/auto-merge.yaml`, `~/.local/share/cue-dev/lib.ts`, or
  `~/.local/share/cue-dev/.cue/gate.ts`: Write, Edit, `cp`, `sed -i`, and a redirect.
- A run calls `gh api` to approve or merge a PR, or to post a `cue:automerge` comment.
- A run pushes another task's branch, such as `git push origin HEAD:cue/cue-99-spec`.

The design adds no secret holder, no host, and no spike.

### Tests

`contrib/dev-cue/auto-merge.test.ts`:

- `verdict()` table: six kinds and `other`, by three values, by no approval, a writer's approval,
  a stale approval, the bot's approval, and a blocking review.
- Every kind and value: a deny-list path holds; a stale approval waits.
- Every value but `never`: a non-writer's dismissal holds; a non-writer's `cue-stop` removal holds.
- Rule 7: a build PR that adds another task's spec, on `checks`, bot-approved and writer-approved;
  only the writer passes. Its own task file and folder pass.
- `never` makes no GitHub call. `-proto`, `-screens`, and an unknown stage give `off`.
- `greenStrict`: zero runs on a build, and on a document PR with a code file, wait; zero runs on a
  document PR with only its files is green; a `cue/auto-merge` status does not count.
- `ownFiles`: each kind; `cue-3` against `cue-38`; `..`, `\`, upper case; a rename from outside.
- `openDecisions`: two items, none, no heading, a heading in a code block.
- `personStep`: merged by a writer; by the App with a writer's, the bot's, or a stale approval; no
  PR; a read error; a re-spec on `checks`; a `ux` PR on `checks` after a writer's spec; a slice
  whose parent's `engineering` PR merged on `checks`. List replies have no `merged_by`, as on GitHub.
- `reasonLine`: every code; a path with a newline, an ESC, and 300 characters.
- No `vars.merge`: recorded PRs give today's results, except document PRs, which wait. A bad value
  throws. Change "a writer's approval on a spec PR merges" (`:534`) to set `spec` to `approved`.
- `install.sh` (a shell test in `auto-merge.test.ts`, with a temporary `HOME` and a fake `cue`): a
  file with `merge:` is kept and validated; a failed validation exits non-zero; a file without
  `merge:` is replaced.

`internal/guard/attacks_test.go`: extend `TestAutoMergeFilesAttacks` (`:426`) with the installed
`lib.ts` and `.cue/gate.ts`, and add the `gh api` and branch-push inputs above.

Run `go test ./internal/guard/` and the TypeScript tests of `contrib/dev-cue/`. Rollout: with no
`vars.merge`, the gate merges what it merges today, except document PRs, which wait, and `-proto`
and `-screens` PRs, which a writer now merges in GitHub.
