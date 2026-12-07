# CUE-16: Group jobs into a lifecycle

This spec is slice 1 of 4. It covers the declaration, the shared values, the checks, and the
hold when a lifecycle file breaks. Slices 2 to 4 are listed under "Not in scope".

## Problem

The operator of `contrib/dev-cue` runs six jobs that form one flow: `triage`, the three
`council-*` jobs, `spec-draft`, and `build`. cue does not know that they belong together.

- Each job file repeats `repo`, `clone`, `branch`, and `cwd`. See `contrib/dev-cue/triage.yaml:12-16`,
  `contrib/dev-cue/spec-draft.yaml:15-26`, and `contrib/dev-cue/build.yaml:15-27`. A change
  needs six edits, and one missed edit shows only when a gate runs.
- Nothing records the order of the jobs or which job starts which. A person must know it.
- A person pauses, resumes, and installs the jobs one at a time.

The task and the approved UX document (`docs/specs/cue-16/ux.md`) describe the cost. This
slice fixes the first two points. Slices 2 to 4 fix what a person sees and the commands.

## Goal

When this slice is done:

1. A file `<jobs dir>/<name>.lifecycle.yaml` declares a lifecycle: shared `vars`, `cwd`,
   and `secrets`, and the `stages` with their handovers.
2. A job that a lifecycle lists gets the shared values. The job's own value wins.
3. `cue validate` checks the lifecycle file and prints `✓ lifecycle:<name> is valid · N jobs · M handovers`,
   or each problem.
4. A broken lifecycle file holds its jobs with the condition `lifecycle`. A job that no
   lifecycle lists behaves exactly as today.
5. `contrib/dev-cue` ships `dev-cue.lifecycle.yaml`, and its job files lose the repeated
   `repo`, `clone`, `branch`, and `cwd`.

A test checks each point (see "Tests").

## Not in scope

- `cue jobs` output, `--json` fields, `cue show` output, and the API fields for them: slice 2.
- `cue pause`, `cue resume`, `cue install`, and `cue remove` for a lifecycle, and the new
  daemon endpoint: slice 3.
- The TUI heading row, the keys, and the detail block: slice 4.
- The graph itself (the TUI drawing or Mermaid). The declaration holds the data for it.
- Sharing policy, `limit`, `gate`, `trigger`, or `policy.env`. A lifecycle never shares them.
- Counting items that wait for a merge (open question 2).
- The TypeScript job form (CUE-15). The declaration is a plain YAML file, so that CUE-15
  can render the same file from TypeScript later. See "Decisions made" in the summary.

## Design

### Where a lifecycle is declared

A lifecycle is a file of its own, in the jobs directory (`paths.JobsDir()`,
`internal/paths/paths.go:43`), named `<name>.lifecycle.yaml`.

Why a file of its own: a field in each job file repeats the facts again. A TypeScript form
needs CUE-15, which is not built.

Why this name and not another folder: the job loader reads every `*.yaml` file in the jobs
directory (`internal/job/job.go:210`). It decodes with `KnownFields(true)`
(`internal/job/job.go:232`). A cue binary that does not know lifecycles reads the new file
as a job, fails on the key `stages`, and shows the file as an invalid job. The UX document
asks for this: an older cue must fail on the file and not ignore it. A separate folder
would make an older cue ignore the file, and the jobs would lose their shared values with no
warning.

New cue skips `*.lifecycle.yaml` when it loads jobs. These places read `*.yaml` in the jobs
directory and must skip the suffix: `job.Load` (`internal/job/job.go:210`),
`Daemon.reloadJobs` (`internal/daemon/daemon.go:238`), `cmdValidate`
(`internal/cli/cli.go:1205`), and the other places that `grep 'HasSuffix(.*".yaml")'` finds
in `internal/cli/initreset.go` and `internal/initaudit/`. The build checks each hit. A job
name cannot end in `.lifecycle`.

### The file

```yaml
version: 1
name: dev-cue                 # must equal the file name without ".lifecycle.yaml"
description: One task from Idea to Done
vars:                         # shared; a job's own vars win, key by key
  repo: victorfrederiknielsen/cue
  clone: ~/.local/share/cue-dev/cue
  branch: main
cwd: ~/.local/share/cue-dev   # shared; a job's own cwd wins
secrets: [CUE_DEV_TOKEN]      # names of secrets; see "Security"
stages:                       # one entry per job, in build order
  - job: triage
    approve: merge            # merge | review | none
    then: [council-prd, council-ux, council-engineering]
  - job: council-prd
    approve: merge
    then: [spec-draft]
  # ... as in docs/specs/cue-16/ux.md, "Declaration"
  - job: build
    approve: review
    then: []
```

The Go type is `job.Lifecycle` in a new file `internal/job/lifecycle.go`. It follows `Job`:
a struct with `yaml` tags, decoded with `KnownFields(true)`, and a `Validate() []string`
that returns the problems. `vars` use the existing `varStrings` (`internal/job/job.go:618`),
so a list or number var behaves as in a job file.

### The merge rule

`job.Load(dir)` reads the lifecycle files first, then each job file. For a job that a
lifecycle lists, the loader decodes the job, then merges **before** `applyDefaults` and
`Validate`, so that the merged job passes the same checks as any job:

| Field | Rule |
|---|---|
| `vars` | The lifecycle gives each key that the job does not set. The job wins, key by key. |
| `cwd` | The lifecycle gives it when the job's `cwd` is empty. |
| `secrets` | The lifecycle appends each name to `gate.env`, without duplicates, for a job that has a gate. A job without a gate gets nothing. |
| everything else | Never shared. |

`LoadFile(path)` stays as it is and means "no lifecycle". A new `LoadFileIn(path, *Lifecycle)`
does the merge, and `LoadFile` calls it with nil. `Job` gains two fields with `yaml:"-"`:
`Lifecycle string` and `Origin map[string]string`. The origin maps `vars.<key>`, `cwd`, and
`gate.env.<name>` to `lifecycle` or `job`, and records the value that an override hides.
Slice 2 prints them. This slice only fills them, and a test reads them.

### Handovers: the file declares, `cue validate` checks

cue does not derive the handovers. A job's trigger and its gate do not say which job comes
next, so the lifecycle declares it. A handover runs nothing. The jobs still start each
other through their own triggers (a merge pushes a commit, and the webhook starts the next
check). The declaration is for display and for the checks below.

`Lifecycle.Validate` and `cue validate` check these rules:

1. `version` is 1. `name` equals the file name. Unknown keys fail.
2. Every `job` names a job file in the same directory. Each job appears once in `stages`.
3. A job is in one lifecycle only. The loader finds a second claim and names both.
4. Every `then` target is a job in `stages`, and it comes **later** in the list. This gives
   each job its stage number (its 1-based position) and rules out a cycle. A near miss
   gets a hint: `did you mean "build"?` (edit distance of at most 2).
5. A `then` target must be startable by a handover. Its trigger must have `every`, `cron`,
   or `webhook` with no `events` list or with `push` in it. A manual-only target fails.
   This is the definition of "fits" that the UX document asks for. It reads
   `job.Trigger` (`internal/job/job.go:66`) and `Webhook.Events`
   (`internal/job/webhook.go:20`), and nothing else.
6. `approve: none` needs a job with no gate. `approve: merge` and `approve: review` need a
   job with a gate. cue cannot tell `merge` from `review`, because a job file does not say
   how its output is approved. The word is a label that slice 2 shows. The spec does not
   claim that cue checks it.

A failure of rules 1 to 3 is a **load failure**: cue cannot trust the shared values. A
failure of rules 4 to 6 is a **handover failure**: the shared values are fine, but the
declared flow is wrong.

### What the daemon does

`reloadJobs` (`internal/daemon/daemon.go:234`) reloads a job when its file mtime changes.
A lifecycle file change must reload every job that the lifecycle lists. The daemon keeps
the mtime of each lifecycle file, and a change marks its jobs as changed.

- **Load failure.** The daemon sets the condition `lifecycle` with the reason (file, line,
  problem) on each job that the last good parse listed. It keeps that list in the store
  meta table (`Store.SetMeta`, used at `internal/daemon/daemon.go:229`), under the key
  `lifecycle:<name>`, so that a restart with a broken file still knows the jobs. A job
  that no lifecycle lists is not affected. A fixed file clears the condition on the next
  tick.
- **Handover failure.** The jobs load and run. The daemon records the problem for the
  lifecycle itself and keeps it out of the flow display that slices 2 and 4 draw. The
  display shows `▲ lifecycle` with the reason. A wrong flow is never drawn as true.
- **The condition blocks a start.** `JobState.Runnable()` (`internal/store/store.go:323`)
  checks only `Paused` and `Holds`. A condition only displays today. This slice makes
  `Runnable()` return false when the condition `lifecycle` is set. It does not change the
  other conditions (`invalid`, `cwd`, `failing`): a test pins them.
- **One inbox row.** Each condition makes one inbox row today (`internal/daemon/actions.go:533`).
  Six held jobs would make six rows. The build raises **one** row for the lifecycle, with
  the file and the line, and skips the `lifecycle` condition in the per-job loop.

### `cue validate`

`cmdValidate` (`internal/cli/cli.go:1186`) gets `lifecycle:<name>` as a ref and checks every
`*.lifecycle.yaml` when it has no arguments. The `ref` function (`internal/cli/cli.go:233`)
learns the kind `lifecycle`. Output follows the UX document ("Errors"):

```
✓ lifecycle:dev-cue is valid · 6 jobs · 7 handovers

✗ lifecycle:dev-cue is invalid
    stage "spec-draft" hands over to "bild": no such job; did you mean "build"?
```

Each job in a lifecycle is validated **after the merge**, so `cue validate job:x` of a
listed job loads its lifecycle too. The secret check in `cmdValidate` (`config.CheckSource`,
`internal/cli/cli.go:1239`) covers the names that the lifecycle adds.

### `contrib/dev-cue`

- Add `contrib/dev-cue/dev-cue.lifecycle.yaml` with the six jobs. `review` and `auto-merge`
  are not stages of the Idea-to-Done flow, so they stay outside it.
- Remove `repo`, `clone`, `branch`, and `cwd` from `triage.yaml`, the three `council-*.yaml`
  files, `spec-draft.yaml`, and `build.yaml`. Keep the comments that say why the clone sits
  outside `~/Documents`: move that comment to the lifecycle file. `app_id` and
  `max_revisions` stay in the jobs, because `max_revisions` differs (`build.yaml:26`).
- `contrib/dev-cue/install.sh` copies the lifecycle file to `$jobs`. A partial install
  (`install.sh triage`) still copies it, because a job that needs shared values fails
  without it. Slice 3 replaces this with `cue install`.
- The tests that load contrib job files one by one (`internal/job/contrib_test.go`) switch
  to `job.Load(dir)`, so that they see the merged jobs.

### `docs/design.md` and the other docs

- `docs/design.md`: add "### Lifecycles" after "### Job" (the job section starts at line
  178). It holds the file, the merge rule, the six checks, and the condition. Add the
  lifecycle file to "Jobs that develop cue" (line 1360).
- `README.md`: one paragraph and the file name under the job-file section.
- `AGENTS.md`: the layout row for `internal/job` adds "lifecycles".

### Existing behavior that does not change

A job file that no lifecycle lists loads through the same code path with a nil lifecycle.
`LoadFile` keeps its signature. A directory with no `*.lifecycle.yaml` loads exactly as
today, and a test compares the loaded jobs field by field against the old loader.

## Security

The lifecycle changes what a job can receive, so this is a change to secrets and to the
load of policy-relevant fields.

What the change allows that was refused before:

- A lifecycle appends secret names to a job's `gate.env`. That job's gate hooks then read
  those secrets. Before, only the job file could grant them.
- A lifecycle sets `cwd` for a job that has none.

What the change does not allow:

- A lifecycle has no `policy`, `limit`, `gate` (other than `env` through `secrets`),
  `trigger`, `command`, `harness`, `mcp_servers`, or `policy.env` key. `KnownFields(true)`
  rejects each one. A lifecycle can never widen what the guard allows.
- `secrets` reaches the **gate hooks** only (`gate.env`, `internal/job/job.go:80`). It
  never reaches a run's environment (`policy.env`).
- The guard (`internal/guard`) is not changed. It reads the merged job's policy, which is
  the job's own policy.
- A name in `secrets` must exist in `config.yaml`. `cue validate` and the daemon check it
  with `config.CheckSource`, as for `gate.env` today.

Attack inputs for `internal/guard/attacks_test.go` and `internal/job/lifecycle_test.go`:

1. A lifecycle file with `policy: {commands: ["rm"], write: ["/**"]}`. Expected: a load
   failure naming the key. The listed jobs get the condition `lifecycle` and the job's
   own policy is unchanged.
2. A lifecycle with `limit`, `mcp_servers`, `command`, or `harness`. Expected: the same
   refusal.
3. A lifecycle with `secrets: [NOT_IN_CONFIG]`. Expected: `cue validate` fails, and no
   gate hook receives a value.
4. A lifecycle with `secrets: [CUE_DEV_TOKEN]` and a job with no gate. Expected: no change
   to that job.
5. A shared var `repo: "x; rm -rf ~"` and `clone: "../../.."`. Expected: the value is data,
   as a job var is today. The guard decision for a run that uses it equals the decision
   for the same var in a job file. The test runs both.
6. Two lifecycle files that list the same job, one of them with a wider `secrets` list.
   Expected: both fail, and the job gets neither list.
7. A job that sets its own `cwd` while the lifecycle sets another. Expected: the job's
   `cwd` is used.
8. A file named `x.lifecycle.yaml` that is a symlink to a file outside the jobs directory.
   Expected: the loader reads it as a lifecycle file, as it reads a symlinked job file
   today; the test pins the existing rule and the spec does not widen it.
9. A broken lifecycle file and a daemon restart. Expected: the jobs from the last good
   parse stay held (the meta list), and none starts.

## Tests

New, in `internal/job/lifecycle_test.go` (table-driven, like `internal/job/job_test.go`):

- Parse and `Validate`: each of the six rules, each with a passing and a failing file.
- The merge rule: vars (key by key, job wins), `cwd`, `secrets`, and the origin map.
- A directory with no lifecycle file loads the same jobs as before (field by field).
- A job outside any lifecycle is unchanged when a lifecycle file exists.
- The attack inputs 1 to 8.

Changed or new elsewhere:

- `internal/job/contrib_test.go`: load `contrib/dev-cue` through `job.Load`, and check that
  the six jobs have `repo`, `clone`, `branch`, and `cwd` from the lifecycle, and that
  `contrib/dev-cue/dev-cue.lifecycle.yaml` is valid.
- `internal/store/store_test.go`: `Runnable()` is false for the condition `lifecycle` and
  unchanged for `invalid`, `cwd`, and `failing`.
- `internal/daemon/hold_test.go` (or a new `lifecycle_test.go` beside it): a broken file
  holds the listed jobs; a fixed file clears them; a lifecycle file change reloads its
  jobs; a restart with a broken file keeps the hold (attack input 9); the inbox gets one
  row, not one per job; a job outside the lifecycle still starts.
- `internal/cli/jobs_test.go`: `cue validate` output for a valid file, an unknown job, a
  bad `then`, and a job in two lifecycles, in the text of "`cue validate`" above.
- `internal/guard/attacks_test.go`: attack inputs 1, 2, 5, and 6, as guard decisions on
  jobs that a lifecycle merged.
- `test/e2e.sh`: with `QUICK=1`, load a lifecycle, break it, and see the hold.

Every command in `AGENTS.md` "Build and test" must pass: `test/ci.sh`, and `go vet` for
both platforms.

## Open questions

1. **Does `secrets` in a lifecycle stay?** It appends to `gate.env` only. Sharing a
   secret widens what a gate can read. Suggest: keep it, with the limits above, because
   the task names secrets and one lifecycle file is reviewed as one unit. The other
   choice is to cut `secrets` and keep `gate.env` in each job.
2. **Items that wait for a merge.** The UX document asks for a per-job count with the gate
   name and the oldest age. The code I read has `JobView.Counts` by item state
   (`internal/daemon/api.go:162`) and no state for "a PR waits for a merge". I did not
   confirm how a gate item is stored after its PR opens. Suggest: do not block slice 1. Add
   it as a separate task after slice 2, when a gate can report the wait.
3. **Both `then` and `approve` stay in slice 1.** Rule 5 defines "fits" from the trigger,
   so the removal test in the UX document passes: it is not cut. Rule 6 checks only
   gate or no gate. Suggest: accept this partial check. A stronger one needs a gate that
   declares how it approves, which is a CUE-15 question.
4. **A handover failure does not hold the jobs.** The UX document says a mismatch holds
   "the lifecycle's display". This spec holds the display only, and the jobs keep
   running. Suggest: keep it, because a false `then` should not stop work that is
   otherwise correct.
