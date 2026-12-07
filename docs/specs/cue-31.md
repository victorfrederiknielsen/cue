# CUE-31: Share policy, triggers, and skill text across the jobs of a lifecycle

This is slice 1 of 3 ("Limits and data"). Slices 2 and 3 are tasks `CUE-31.2` and `CUE-31.3`. They follow `docs/specs/CUE-31/engineering.md`, the approved design.

## Problem

The dev-cue job files repeat each other. The six stage jobs each repeat three limits (`max_runs: 2`, `max_items: 1`, `max_attempts: 2`), `app_id`, and `gate.env: [CUE_DEV_TOKEN]` (`contrib/dev-cue/spec-draft.yaml:21,43,71-73`, and the same lines in the other five). Each job also repeats the long trigger comment. A change to a shared value needs an edit in six files.

The code already shares most of these values:

- A `version: 2` lifecycle sets `model` and `limit`, and a job without its own value gets them (`internal/job/lifecycle.go:422-459`). `dev-cue.lifecycle.yaml` is still `version: 1`, so it uses none of this.
- The lifecycle adds each of its `secrets` to a protocol 2 gate's `env` (`lifecycle.go:528-539`). `dev-cue.lifecycle.yaml:16` lists `CUE_DEV_TOKEN`, so the six `gate.env` copies add nothing.
- Vars are shared today, so `app_id` can move to the lifecycle `vars`.

One part of the limits is not safe to share yet. A run snapshots its policy, timeout, and `max_cost` in its spec (`internal/daemon/runs.go:528-530`). `apply` and `endRun` read `max_attempts`, `max_requeues`, and `unreported` from the live job (`runs.go:563-565`, `:671-675`, `:804-808`). A lifecycle edit then changes these limits for a run in flight. Once the limits come from the lifecycle, one edit reaches every running job.

The task says that about 250 lines go away. Spike 1 in the engineering design counted about 200 for the whole task. Slice 1 removes about 60 of them.

## Goal

- A test records the effective policy, trigger, limits, gate env, and vars of each of the 8 dev-cue jobs, and it passes before and after the data edit with no change to the recorded file.
- `dev-cue.lifecycle.yaml` is `version: 2` and holds `limit` (`max_runs: 2`, `max_items: 1`, `max_attempts: 2`) and the var `app_id`.
- The six stage job files have no `max_runs`, `max_items`, `max_attempts`, `app_id` (the vars entry), or `gate.env: [CUE_DEV_TOKEN]` copy where the lifecycle gives the same value.
- The trigger comment is in `contrib/dev-cue/README.md` once. Each job file keeps a one-line pointer to it.
- A lifecycle edit of `max_attempts`, `max_requeues`, or `unreported` does not change the limits of a run that already started.

## Not in scope

- Policy sets, `policy.use`, `SetLines`, the hold, and the `cue show` marks for policy. They are slice 2.
- The guard paragraph in `SystemPrompt` and the skill edits. They are slice 3.
- A shared trigger. The design rejects it: `events` differs in each job.
- `review.yaml` and `auto-merge.yaml`. They are outside the lifecycle, and `max_runs` is 1 in both. They keep their copies.
- A lifecycle `max_requeues`, `timeout`, `max_cost`, or `daily_cost`. The jobs differ in these values or set none. Only the three limits that all six jobs repeat move.

## Design

### 1. The golden file, first

Add `TestDevCueEffective` to `internal/job/contrib_test.go`. It follows `TestDevCueLifecycle` (`contrib_test.go:170`): it calls `LoadLifecycles` and `Load` on `../../contrib/dev-cue`.

For each of the 8 jobs, in name order, it writes these merged values as text:

- `policy.read`, `policy.write`, and `policy.commands`, one line each
- `trigger.every` and `trigger.webhook.events`
- every `limit` field
- `gate.env`
- `vars`, sorted, with `app_id` and `max_revisions`

It leaves out `Origin`, because the data edit changes the origins on purpose.

The file is `internal/job/testdata/devcue-effective.golden`. The test needs a `-update` flag. `internal/cli/golden_test.go:10` has the pattern; `internal/job` has none, so add the same flag there.

The build records the file on the unedited version 1 files and commits it before it edits any YAML. Every later edit must leave it unchanged. This is the proof that the edit shares values and changes none.

### 2. The run spec holds the limits

Add three fields to `protocol.Spec` (`internal/protocol/protocol.go:20`):

```go
MaxAttempts int    `json:"max_attempts,omitempty"`
MaxRequeues int    `json:"max_requeues,omitempty"`
Unreported  string `json:"unreported,omitempty"`
```

In `launch`, set them from `limits(j)` where the spec is built (`runs.go:528-530`).

In `apply` and `endRun`, read the limits from the run's spec file. Add one helper next to `limits` (`runs.go:563`), `runLimits(r store.Run, j *job.Job) store.Limits`:

1. If the spec file reads and has a non-zero `MaxAttempts`, use its three fields.
2. Otherwise use `limits(j)` when the job is loaded. This is the case for a run that started before the upgrade.
3. Otherwise use the fixed values `MaxAttempts: 3, MaxRequeues: 5, Unreported: "ready"` that the code uses today (`runs.go:672`, `:805`).

Replace the two blocks at `runs.go:672-675` and `:805-808` with a call to the helper. Both read the same file through `protocol.SpecFile`.

### 3. The data edit

`contrib/dev-cue/dev-cue.lifecycle.yaml`:

- Change `version: 1` to `version: 2`.
- Add `limit: {max_runs: 2, max_items: 1, max_attempts: 2}`. Move the comment "Two tasks at once. The gate gives each item its task ID as its key, so the runs of one task never overlap." here from the job files.
- Add `app_id: "5643240"` under `vars`, with one comment that says what it is (the App ID that `app-token.sh` uses; revisions need it).

The six stage job files (`triage`, `council-prd`, `council-ux`, `council-engineering`, `spec-draft`, `build`):

- Remove `max_runs`, `max_items`, and `max_attempts` from `limit` when the value equals the lifecycle value. Keep every other `limit` key.
- Remove `app_id` from `vars`. Keep `max_revisions` and its comment in each job, because the value differs (`build` has 2).
- Remove `env: [CUE_DEV_TOKEN]` from `gate`. The lifecycle adds it. If a job lists a second variable, keep that variable.
- Replace the trigger comment with the pointer `# See contrib/dev-cue/README.md, "Triggers".`.

`review.yaml` and `auto-merge.yaml` stay as they are.

### 4. The README

Add a section "Triggers" to `contrib/dev-cue/README.md`. It holds the text that each job repeated: a push or a review starts a check through the forwarder, `when` cannot differ by event, the sweep every 30m finds a change that no delivery announced, and the per-job route `POST /hooks/<job>` reads the secret while the forwarder route `POST /hooks` ignores it. The README already describes triggers at line 511; the build puts the section there and links the two.

The README table row for the job files (line 94) stays true. Add one sentence: the lifecycle file holds the limits and the App ID that the stage jobs share.

### 5. Docs

`docs/design.md` gets no new concept in this slice. Where it says that dev-cue's lifecycle is `version: 1` (the dev-cue layout, near `:1653-1657`), change it to version 2 and list the shared limits. The build checks the lines before it edits.

## Security

No change. This slice adds no command, path, env var, or egress. The policy of each job is the same before and after, and the golden file proves it for the whole merged policy. `CUE_DEV_TOKEN` still reaches each gate: the lifecycle adds it, as it does today for a job that lists it (`lifecycle.go:533-538`). The golden file lists `gate.env` for each job, so a lost token fails the test.

The run spec change makes a run's retry limits fixed at start. A lifecycle edit can no longer lower or raise them for a run in flight. This is stricter than today, not looser.

The build changes `contrib/dev-cue/`. `auto-merge.gate.ts:68` holds that folder, so the PR does not merge without a person.

## Tests

- `internal/job/contrib_test.go`: `TestDevCueEffective` against `testdata/devcue-effective.golden`. Record it first. It must not change in the YAML edit.
- `internal/job/contrib_test.go`, `TestDevCueLifecycle`: change it to expect that the six jobs get `limit.max_runs`, `limit.max_items`, `limit.max_attempts`, and `vars.app_id` from the lifecycle (`Origin` is `lifecycle`) and that `gate.env` holds `CUE_DEV_TOKEN` with origin `lifecycle`. The check at `:209-211` still passes. Add a loop like `:221-234` that fails when a stage file still sets `max_runs:`, `max_items:`, `max_attempts:`, or `app_id:`.
- `internal/daemon/runs_test.go`: a run starts with `max_attempts: 2`. The test changes the job to `max_attempts: 5` and ends the run. The run uses 2. A second case removes the limit fields from the spec file and checks the fall back to the live job. A third case has no job and no spec fields, and expects 3, 5, and `ready`.
- `internal/protocol`: the spec round trip keeps the three fields, and an old spec file without them still decodes.
- `contrib/dev-cue/skills.test.ts` and the gate tests do not change.

## Open questions

1. **Does `max_requeues` move to the lifecycle?** The six jobs do not set it, so the default applies. Suggestion: leave it out. The golden file stays small, and slice 1 shares only what the jobs repeat.
2. **Where does `runLimits` find the spec file for a run?** The design cites `protocol.SpecFile(runDir)`, and `store.Run` may not hold the run directory. Suggestion: the build derives the folder from the run ID, as `launch` does, and adds no store column.
