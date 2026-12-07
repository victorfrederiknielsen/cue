# CUE-31 engineering design: share policy, triggers, and skill text across the jobs of a lifecycle

## Summary

**Findings about today's code, first:**

- **Limits and model are shared today.** A `version: 2` lifecycle sets `model` and `limit`, and each job without its own value gets them (`internal/job/lifecycle.go:422-459`, from CUE-20.2). The task says that a lifecycle shares only `vars`, `cwd`, and `secrets`. That is out of date. `dev-cue.lifecycle.yaml` is still `version: 1`, so the limits part of the task is mostly a data edit.
- **Six job files repeat a lifecycle secret.** `gate.env: [CUE_DEV_TOKEN]` is in six job files, but the lifecycle already adds `CUE_DEV_TOKEN` to each protocol 2 gate (`lifecycle.go:529-538`). The copies can go now.
- **A run does not snapshot all of its limits.** `launch` writes the policy, the timeout, and `max_cost` into the run's spec (`internal/daemon/runs.go:522-534`). `apply` and `endRun` read `max_attempts`, `max_requeues`, and `unreported` from the live job (`runs.go:671-675`, `runs.go:804-808`), and fall back to fixed values when the job is not loaded. A lifecycle edit then changes these limits for a run in flight. Slice 1 fixes this.
- **The claimed savings are too high.** Spike 1 counts 323 repeated key lines and 115 repeated comment lines in the 8 job files. Most repeated key lines are structure (`trigger:`, `limit:`, `version: 1`). About 200 lines go, not 250. The skills share about 6 lines each, not 60.

**The design:**

1. A `version: 3` lifecycle holds named **policy sets**. A job gets a set only when it names the set in `policy.use`. A job without `use` keeps exactly the policy that it writes.
2. A set can hold only `commands` and `read`. Each path in a set is absolute or starts with `~`.
3. The trigger is not shared. Its repeated comment moves to `contrib/dev-cue/README.md` once.
4. `cue show job:x` prints each command and path of the effective policy, with its source. cue stores each job's set lines. When a load adds a set line to a job, the daemon logs it and holds the job until a person runs `cue resume`.
5. `SystemPrompt` gets one new paragraph: the Bash syntax rules of the guard. Text that describes dev-cue (progress, revisions) stays in the skills.

## Design

### `internal/job`

**The lifecycle file.** Add one field to `Lifecycle` (`lifecycle.go:39-57`):

```yaml
version: 3
policy_sets:
  readonly:
    read: ["~/.local/share/cue-dev/**"]
    commands: ["cd", "ls", "cat", "head", "tail", "wc", "grep",
               "git log", "git show", "git diff", "git grep", "git ls-files", "git rev-parse"]
```

`Validate` (`lifecycle.go:125-175`) gets these rules:

- `policy_sets` needs `version: 3`. Version 3 also allows `model` and `limit`. Next to the rule "version 2 is for a lifecycle that sets model or limit" (`:135-136`) comes "version 3 is for a lifecycle that sets policy_sets".
- A set name matches the job-name pattern. A set holds only `read` and `commands`, by strict decoding with `KnownFields(true)` as at `:111`. Each other key is an error that names the key. The keys `write`, `env`, `egress`, `hosts`, `web`, `mcp`, `repos`, `agents`, `system_tls`, `max_egress`, `skills`, `spike`, and `use` stay job-only (`internal/job/job.go:103-123`).
- A path in a set is absolute or starts with `~`. A relative path such as `./**` resolves against each job's `cwd`, so one line would grant a different folder to each job.
- A command in a set passes the same refused-command check as a job's command (`internal/job/policy.go:89-91`, `:193-246`). A set with `sh`, `bash`, `cue`, or `eval` fails to load.
- A lifecycle still has no `policy` key, in any version.

**The job file.** Add `Use []string` with `yaml:"use" json:"use,omitempty"` to the policy struct (`job.go:103-123`). The JSON tag matters: the policy goes into each run's spec (`runs.go:530`). Two checks:

- In `Validate`, not in `merge`: `use` on a job without a lifecycle is a load error. `merge` runs only when there is a lifecycle (`job.go:267-269`).
- In `merge`: a name that is not a set of the job's own lifecycle is a load error: `policy.use: no set "x" in lifecycle:dev-cue`. A job cannot name a set of another lifecycle.

**The merge.** Extend `Job.merge` (`lifecycle.go:496-540`). It runs before `applyDefaults` and `Validate` (`job.go:267-272`), so the refused-command and egress checks (`policy.go:193-246`) see the merged policy.

- For each set in `use`, in order, cue appends each `read` path and each command that the job does not already list. A line that both the job and the set list stays a job line.
- `Origin["policy.commands.<line>"]` and `Origin["policy.read.<line>"]` get `job` or `lifecycle:<set>`. This is the same `Origin` map that vars, limits, and secrets use.

**The policy diff.** Add one function in `internal/job`, `SetLines(j *Job) []string`, that returns the sorted lines that sets give a job, such as `commands git log (set readonly)`. The reload log, the hold, and the install plan all use it, so that their output cannot drift. One golden test covers it.

**Why `use` and not a default.** The go-engineer proposed one rule for all keys in round 1: a job without `policy.commands` gets the lifecycle list, and a job with its own list keeps it whole. The council did not adopt it, and the go-engineer accepted this in round 2. Under that rule, a job that does not write `commands` gains every command that a later lifecycle edit adds, and the job file shows nothing. `docs/design.md:434-435` says that a lifecycle value cannot widen a run, and `cue show` prints "a lifecycle never shares policy" today. A named `use` keeps that promise for each job that does not opt in, and shows the grant in the diff of each job that does.

**The cost.** `use` is a union, and the limits use "the job's value wins". That is two rules, which lowers one-model. The council accepts this. A set is an explicit include, like an import. It is not a default. The scalar keys keep the CUE-20.2 rule.

**TypeScript job sources (CUE-15).** A `.job.ts` source renders to `<job>.yaml`, and that file loads through `LoadFileIn` (`job.go:228`). So both formats use one merge path. The TypeScript job type gets `policy.use`. A shared TypeScript constant is not the way to share policy: its lines would render as `job` lines, and `cue show` could not name their source.

### `internal/daemon` and `internal/cli`: the display

Extend `jobSources` (`internal/daemon/api.go:175`) with the policy lines and their sources, and print them in `writeSourceLines` (`internal/cli/lifecycle.go:194`) with `fromText` (`:181`). For a job with `use`, the line `policy   own; a lifecycle never shares policy` (`internal/cli/testdata/jobs/show-job.golden`) becomes:

```
policy   use readonly
  commands  git push                    from job
            cd                          from lifecycle:dev-cue (set readonly)
            ls                          from lifecycle:dev-cue (set readonly)
  read      ~/.local/share/cue-dev/**   from lifecycle:dev-cue (set readonly)
```

A job without `use` prints `policy   own` and no lines, as today. `cue show lifecycle:x` lists each set and the jobs that use it.

### `internal/daemon`: the stored set lines and the hold

A changed lifecycle file reloads each job that it lists (`internal/daemon/lifecycle.go:93-100`). Today `logSettings` keeps its "before" values in memory (`internal/daemon/settings.go:130-134`) and logs nothing on the first load (`:148-150`). A policy log built the same way misses an edit that is made while the daemon is down.

So the daemon stores each job's `SetLines` in the store's `meta` table, one key per job, as `lifecycleMeta` does (`internal/daemon/lifecycle.go:18-29`). On each load, also the first load after a start, it compares the new lines with the stored lines:

- **Lines removed:** cue applies the change, stores the new lines, and writes one line per removed line with `Store.LogCheck` (as `settings.go:164` does).
- **Lines added:** cue holds the job with a new `policy` condition, next to the `lifecycle` condition (`internal/daemon/daemon.go:286-294`). It logs each added line with `Store.LogCheck`, for example `policy job:spec-draft commands + "git blame" from lifecycle:dev-cue (set readonly)`. The job starts no run. `cue resume job:x` prints the added lines, stores them, and lifts the hold. A run in flight keeps the policy in its spec.
- **No stored lines** (the first load after the upgrade, or a new job): cue stores the lines and does not hold. A job file edit that adds `use` is a job edit, which the job's own diff shows, so it does not hold either.

`cue install lifecycle:x` prints the `SetLines` change of each job in its plan (`internal/lifecycleinstall/plan.go`), and asks for a confirm when a job gains a line, as `RaisesCost` does for settings (`internal/settings/table.go:519`). After the confirm, cue stores the new lines, so the job does not hold.

### `internal/harness`: the shared skill text

`SystemPrompt` (`internal/harness/claude.go:59-76`) already says how to read `CUE_INPUT`, how to report, and that the guard refuses calls. It does not give the Bash syntax that the guard accepts. Add one paragraph:

> Give each Bash call as one plain command with literal arguments. The guard refuses command substitution, subshells, heredocs, a variable assignment before a command, and `$` expansion other than $CUE_INPUT, … .

Build the list of allowed variables from `sortedVars()` in `internal/guard/shell.go:23-105`, so that the text cannot drift from the guard. The text is a Go constant. It never comes from a lifecycle file, a skill, or a var: the system prompt goes in argv (`claude.go:127`) and outranks the task, so repository text there would be an injection path.

Each dev-cue skill then drops its guard paragraph and its `$CUE_INPUT` introduction, and keeps one line: "cue's system prompt gives the guard rules and the item input." The skill still reads well alone. The "Progress" and "A revision" sections describe the dev-cue gates and their PRs, not cue. They stay in the skills.

## Data and state

- **Lifecycle file:** new `version: 3`, with `policy_sets`. Versions 1 and 2 load as today.
- **Job file:** new key `policy.use`. A job file without it loads as today.
- **Store:** one `meta` key per job that uses a set, with its `SetLines`. No schema change.
- **Run spec:** three new fields, `max_attempts`, `max_requeues`, and `unreported`, written at `runs.go:528-530`. `apply` and `endRun` read them from the spec. A spec without them, from a run that started before the upgrade, falls back to the live job, as today.
- **Install order.** `Apply` renames the lifecycle file first (`internal/lifecycleinstall/apply.go:113-131`), and `install.sh` copies it also in a partial install (`contrib/dev-cue/install.sh:26`). Both mixes are safe. An old job file under a new lifecycle has no `use`, so it keeps its own policy. A new job file with `use` under an old lifecycle has no set, so it fails to load and the daemon holds it. A new set line under an old `use` holds the job by the rule above.
- **dev-cue edits:** `dev-cue.lifecycle.yaml` moves to `version: 3` with the `readonly` set, the shared limits (`max_runs`, `max_items`, `max_attempts`), and the `app_id` var. The six stage jobs replace the command list with `use: [readonly]` and drop the copies. `build` keeps its extra commands as job lines. Each trigger keeps its own lines; its long comment moves to `contrib/dev-cue/README.md`, and each job keeps a one-line pointer to it.

## Security

What changes for a run: nothing, for a job without `use`. For a job with `use`, the run gets the lines of the named sets, which are read paths and local commands only. A set cannot grant write, egress, an env var, an MCP server, a skill, or a spike.

What a hostile input can do:

- **A lifecycle edit adds a command to a set.** It reaches each using job only after a person confirms `cue install` or runs `cue resume`. This holds for every path: `cue install`, `install.sh`, a hand edit, and an edit while the daemon is down, because the comparison uses the stored lines.
- **A run edits a set in the repository.** The guard cannot stop `build` from changing `contrib/dev-cue/dev-cue.lifecycle.yaml` in its own worktree. The control is the auto-merge deny list, which holds `contrib/dev-cue/` (`contrib/dev-cue/auto-merge.gate.ts:68`). A PR that changes a set never merges without a person. `contrib/dev-cue/` stays on that list.
- **A run edits the installed lifecycle file.** The guard refuses a write to `~/.config/cue/jobs/dev-cue.lifecycle.yaml` from a `build` run.
- **The shared prompt text.** It is a Go constant, with no var and no secret in it.
- **Lifecycle secrets in `gate.env`.** These exist today (`lifecycle.go:533-538`). They reach only the gate, not the run, and `cue show` marks them `from lifecycle` (`show-job-secrets.golden`). This design keeps them.

Attack inputs for `internal/guard/attacks_test.go`:

1. Today's test that a lifecycle with a `policy` key fails to load (`attacks_test.go:302-312`) stays. Add: a version 1 or 2 lifecycle with `policy_sets` fails to load, and a version 3 lifecycle with `policy: {...}` still fails.
2. One table test: a set with each of the 13 job-only keys (`write`, `env`, `egress`, `hosts`, `web`, `mcp`, `repos`, `agents`, `system_tls`, `max_egress`, `skills`, `spike`, `use`) fails to load.
3. A set with the command `sh`, `bash`, `cue`, or `eval` fails to load.
4. A set with the path `./**` fails to load.
5. A job without `use`, under a lifecycle with sets, gets the same `Decide` result for each command as the job alone. Follow the pattern at `attacks_test.go:336-341`.
6. A job with `use: [readonly]` allows `git log` and still refuses `rm -rf ~`, `curl https://evil.example/x`, `echo x > ../x`, and `ls x; rm -rf ~`.
7. `use: [nosuch]` fails to load. It is not an empty set. A set of another lifecycle fails the same way.
8. A new case with the `build` job's policy: a write to `~/.config/cue/jobs/dev-cue.lifecycle.yaml` is refused. The list at `attacks_test.go:411-419` belongs to `TestAutoMergeFilesAttacks`, so it does not cover `build`.
9. In `contrib/dev-cue/auto-merge.test.ts`: a PR that changes only `contrib/dev-cue/dev-cue.lifecycle.yaml` is held.

## Tests

- `internal/job/contrib_test.go`, **first, before any YAML edit**: a new golden file of each dev-cue job's effective policy, trigger, and limits, recorded on today's version 1 files. Each later edit must keep it unchanged.
- `internal/job/lifecycle_test.go`: the merge of `use` (union, order, a line in both stays `job`), the `Origin` entries, the version rules, the refused set keys and commands, the relative path, an unknown set, `use` without a lifecycle, and `SetLines`.
- `internal/cli/jobs_test.go`: new golden files for `cue show job:x` with `use`, and for `cue show lifecycle:x` with sets.
- `internal/daemon/lifecycle_test.go`: a reload that adds a set line holds each using job and logs one line per job; `cue resume` lifts the hold; a reload that removes a line applies it; a set edit made while the daemon is stopped holds the job at the next start; a first load with no stored lines does not hold.
- `internal/daemon/runs_test.go`: a lifecycle edit of `max_attempts` does not change the limit of a run in flight.
- `internal/lifecycleinstall/install_test.go`: the plan lists each job's `SetLines` change and asks for a confirm on a gain.
- `internal/harness/fields_test.go`: the prompt has the guard paragraph, and its variable list equals `sortedVars()`.
- `contrib/dev-cue/skills.test.ts`: no skill repeats the guard paragraph.
- `internal/guard/attacks_test.go` and `contrib/dev-cue/auto-merge.test.ts`: the inputs under Security.

## Rollout

- **Upgrade.** Existing job files and lifecycles load unchanged. No edit is needed. The first load stores the set lines of each job and holds none.
- **An old binary** refuses a `version: 3` lifecycle. The daemon then holds its jobs with the `lifecycle` condition (`internal/daemon/daemon.go:286-294`) and runs none of them with a partial policy. Upgrade cue before the dev-cue files.
- **`install.sh`.** In slice 2, `install.sh` runs `cue validate lifecycle:dev-cue` on the source folder and stops when it fails, before it copies a file. A copy that adds a set line then holds the job, as above.
- **The system prompt** changes with the binary. A run of an old skill gets the guard rule twice. That is harmless.
- **Docs.** `README.md:290-293` ("A lifecycle never shares a policy, a gate, or a trigger") changes to describe sets and the hold. `docs/design.md:420-441` gets `policy_sets`, `policy.use`, and the `Origin` entries; `:1653-1657` gets the dev-cue layout. `contrib/dev-cue/README.md` gets the trigger comment. `README.md:706-711` (Settings, Lifecycle tab): the tab shows the sets read-only.

## Alternatives

- **A lifecycle default for the policy, and the job's key wins whole** (go-engineer, round 1). Rejected: a job that does not write `commands` gains every later lifecycle command, unseen.
- **A lifecycle may only narrow a job's policy** (task question). Rejected: it removes no line, because each job must still list its policy in full.
- **A shared TypeScript constant for policy.** Rejected: its lines render as `job` lines, and the source is hidden. It also does not help the YAML jobs.
- **A shared trigger.** A whole trigger block saves nothing, because `events` differs in every job (spike 1). A shared `every` would add a schedule to a job that did not write one. A webhook `secret` and `signature` fill inside the job's own block (round 1 draft) saved 12 lines for a third merge rule and a new `trigger` key. The maintainer asked to drop it, and the council did.
- **Move "Progress" and "A revision" into cue's prompt.** Rejected: they describe the dev-cue gates, and they differ between skills.
- **A policy hash, the file hashes, and the cue version on each run row** (operator, round 1). Not adopted: the spec file holds the merged policy of each run. The operator accepted this in round 2.
- **Install a lifecycle and its jobs as one set** (operator, round 1). Not adopted: Data and state shows that each mix is safe. The operator accepted this in round 2.
- **Print the policy change in `cue validate`** (round 1 draft). Dropped: the install plan shows it, and a third output would drift.

## Slices

1. **Limits and data.** Add the `contrib_test.go` golden file first, on today's files. Write `max_attempts`, `max_requeues`, and `unreported` into the run's spec, and read them from there. Then move `dev-cue.lifecycle.yaml` to `version: 2` with the shared limits and `app_id`, remove the six `gate.env: [CUE_DEV_TOKEN]` copies, and move the trigger comment to the README. Proof: the golden file does not change.
2. **Policy sets.** `internal/job`, `SetLines`, `cue show`, the stored lines and the hold, the install plan, `install.sh`, the attack tests, and the README and design docs. Then the dev-cue jobs move to `version: 3` and `use: [readonly]`.
3. **The guard paragraph in `SystemPrompt`**, and the skill edits in `contrib/dev-cue/skills/`.

Each slice builds and tests alone. Slice 3 does not depend on slice 2.

## Spikes

### Spike 1: how many lines repeat in the job files?

1. **Question.** The task says that 250 of 635 YAML lines go away. The maintainer doubted it. The chair counted the repeated lines, to size the design and the slices.
2. **Status:** Answered.
3. **Script:**

```sh
#!/bin/sh
# Spike 1: how many non-blank YAML lines of the dev-cue job files repeat in another job
# file, split into comment lines and key lines.
set -eu
cd <worktree>/contrib/dev-cue
files="triage.yaml council-prd.yaml council-ux.yaml council-engineering.yaml spec-draft.yaml build.yaml review.yaml auto-merge.yaml"
echo "file total comment key"
for f in $files; do
  t=$(grep -cv '^[[:space:]]*$' "$f" || true)
  c=$(grep -c '^[[:space:]]*#' "$f" || true)
  echo "$f $t $c $((t - c))"
done
echo
echo "lines that appear in 2 or more files (by kind):"
for f in $files; do
  grep -v '^[[:space:]]*$' "$f" | sort -u
done | sort | uniq -c | awk '$1 >= 2 {
  n = $1; $1 = ""; line = substr($0, 2)
  kind = (line ~ /^[[:space:]]*#/) ? "comment" : "key"
  rep[kind] += n; uniq[kind] += 1
} END {
  printf "comment: %d lines in files, %d distinct\n", rep["comment"], uniq["comment"]
  printf "key: %d lines in files, %d distinct\n", rep["key"], uniq["key"]
}'
echo
echo "key lines in 5 or more files:"
for f in $files; do
  grep -v '^[[:space:]]*$' "$f" | grep -v '^[[:space:]]*#' | sort -u
done | sort | uniq -c | sort -rn | awk '$1 >= 5'
echo
echo "files with the 13-line read-only command list (line git rev-parse):"
grep -l '"git rev-parse"' $files || true
```

4. **Command:** `out/spikes/1/run.sh`
5. **Output** (trimmed):

```
file total comment key
triage.yaml 68 23 45
council-prd.yaml 73 27 46
council-ux.yaml 96 40 56
council-engineering.yaml 79 30 49
spec-draft.yaml 72 26 46
build.yaml 104 35 69
review.yaml 74 28 46
auto-merge.yaml 48 24 24

lines that appear in 2 or more files (by kind):
comment: 115 lines in files, 38 distinct
key: 323 lines in files, 65 distinct

key lines in 5 or more files:
   8 trigger:
   8   webhook:
   8   max_items: 1
   8   app_id: "5643240"
   8     signature: github
   8     secret: github-hook
   7   max_attempts: 2
   7   every: 30m
   7     - "~/.local/share/cue-dev/**"
   7     - "cd"   (and 10 more commands in 7 files)
   6   max_runs: 2
   6   env: [CUE_DEV_TOKEN]
   6     - "tail"
   6     - "git rev-parse"
   6     - "git ls-files"

files with the 13-line read-only command list (line git rev-parse):
triage.yaml council-prd.yaml council-ux.yaml council-engineering.yaml spec-draft.yaml build.yaml
```

6. **Answer.** The 8 files have 614 non-blank lines, 233 of them comments. The removable key lines in the six stage jobs are about 18 per job: 13 net from the command list and the read path (14 lines, replaced by one `use` line), three limits, `app_id`, and `gate.env`. That is about 100 key lines, plus most of the 115 repeated comment lines. The total is near 200, not 250. `review.yaml` and `auto-merge.yaml` are outside the lifecycle, and they keep their copies. The trigger lines stay in each job: `events` differs in every job, and a shared `every` would add a schedule.

## Open questions

1. **What about `review` and `auto-merge`?** They are not stages, so they cannot use a set, and they keep their copy of the command list. Suggestion: accept it. A lifecycle that lists non-stage members is a new concept.
2. **May a set hold `skills`?** Each dev-cue job names its own skill, so the council left `skills` job-only. Suggestion: keep it job-only until a second lifecycle needs it.
3. **Does the hold need a person at the keyboard too often?** The operator's angle prefers no manual step. The hold fires only when a set gains a line outside `cue install`, which the council expects to be rare. Suggestion: keep the hold, and look again if it fires for routine edits.
