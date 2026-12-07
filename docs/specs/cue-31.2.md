# CUE-31.2: CUE-31 slice 2: Policy sets

## Decision page

A `version: 3` lifecycle can hold named policy sets. A set has `read` paths and `commands`. A job opts in with `policy.use: [readonly]`. A job without `use` keeps the policy that it writes. `cue show job:x` prints each command and path with its source. When a set gains a line, the daemon holds each job that uses it until a person runs `cue resume job:x`. `cue install` asks for a confirm first. Then the dev-cue jobs move to `version: 3`.

Design: `docs/specs/cue-31/engineering.md`, approved. This spec is slice 2 of 3. Slice 1 is on main. Slice 3 is CUE-31.3.

Decisions, each with a suggestion (merging accepts them):

1. **The golden file sorts two lines.** `devcue-effective.golden` lists `policy.commands` in file order. `build` lists `git status` in the middle of the shared 13, so no union order can match. Suggestion: first change the golden writer to sort `policy.read` and `policy.commands`. Re-record on the unedited version 2 files. The diff then shows only reordering. Every later edit keeps the file unchanged.
2. **`cue validate lifecycle:x --from <dir>`.** `cue validate` reads only the installed folder (`internal/cli/cli.go:1342`). `install.sh` must check the source before it copies. Suggestion: add `--from <dir>` for lifecycle targets. It reads the lifecycle and job files from `<dir>`, and the secrets from the real config.
3. **`cue install` gets a confirm and `--yes`.** Today it has no confirm. Suggestion: the confirm appears only when an installed job gains a set line. It follows `cue remove` (`internal/cli/cli.go:1544-1572`): ask in a terminal, or fail with "not installed: run it in a terminal to confirm, or pass --yes". A first install asks nothing: new jobs start paused.
4. **The `policy` condition stops a job.** `JobState.Runnable` (`internal/store/store.go:337`) checks only `lifecycle`. Suggestion: it also checks `policy`, so the hold is real. `cue resume lifecycle:x` and `cue resume --all` do not lift it. Only `cue resume job:x` does.
5. **`council-ux` also uses `readonly`.** It has the same 13 commands plus extras (`git status`, `gofmt`, `go build`, `go vet`, `go version`, and `~/go/pkg/mod/**`), like `build`. The task names only `build`. Suggestion: both keep their extras as job lines. `council-plain` is not in the lifecycle and stays unchanged.
6. **A set added to a job that already uses a set holds the job.** The daemon cannot tell which file changed. A first `use` on a job with no stored lines does not hold, as the design says. Suggestion: accept the conservative rule.
7. **The Job tab of the settings screen writes only job lines.** Today it writes `PolicyList(j.Policy, …)` of the merged job. With `use`, that would copy set lines into the job file. Suggestion: it edits and writes only lines whose `Origin` is `job`, and shows set lines read-only.

Not in scope:

- `skills`, `write`, `env`, `egress`, and the other job-only keys in a set.
- A lifecycle `policy` key, a shared trigger, and a `use` in `review` or `auto-merge`. They keep their own copy of the command list.
- The guard paragraph in `SystemPrompt` and the skill edits (CUE-31.3).
- Any change to the guard (`internal/guard`) code.

What the guard still refuses:

- A set cannot hold `write`, `env`, `egress`, `hosts`, `web`, `mcp`, `repos`, `agents`, `system_tls`, `max_egress`, `skills`, `spike`, `test`, or `use`. The lifecycle fails to load.
- A set cannot hold `sh`, `bash`, `cue`, `eval`, or another refused command, and cannot hold a relative path.
- A lifecycle with a `policy` key fails to load in every version. `use` of an unknown set, or of another lifecycle's set, fails to load.
- A run cannot write the installed lifecycle file. The auto-merge deny list still holds `contrib/dev-cue/`.

## Build appendix

### Problem

The six stage jobs of dev-cue repeat one 13-line command list and one read path (`contrib/dev-cue/triage.yaml:38-53` and the same lines in `council-prd`, `council-engineering`, `spec-draft`, `council-ux`, `build`). A change to the shared list needs six edits, and a miss goes unseen. Slice 1 moved the limits and `app_id` into the lifecycle. Policy is not shared, because `docs/design.md` says that a lifecycle value cannot widen a run. Spike 1 of the design counted about 100 repeated key lines for policy.

### Goal

- A `version: 3` lifecycle with `policy_sets` loads. A job with `policy.use` gets the lines of the named sets, and `Origin` names each line's source.
- A job without `use` has the same policy and the same guard decisions as before.
- `cue show job:x` prints each policy line with its source. `cue show lifecycle:x` lists each set and its jobs.
- A line that a set gains after the stored lines were written holds each using job and logs one line for each job. `cue resume job:x` lifts it.
- `cue install lifecycle:x` prints the change of set lines for each job and asks before an installed job gains a line.
- `install.sh` stops before it copies when the source does not validate.
- The dev-cue stage jobs use `readonly`. `internal/job/testdata/devcue-effective.golden` does not change in the YAML edit.

### Design

Line numbers are those on main now. The engineering design cites older numbers.

#### 1. `internal/job`: the lifecycle

`Lifecycle` (`internal/job/lifecycle.go:39`) gets:

```go
PolicySets map[string]PolicySet `yaml:"policy_sets" json:"policy_sets,omitempty"`

type PolicySet struct {
    Read     []string `yaml:"read" json:"read,omitempty"`
    Commands []string `yaml:"commands" json:"commands,omitempty"`
}
```

`LoadLifecycleBytes` decodes with `KnownFields(true)` (`:113`). A set with any other key then fails with the yaml key error. This refuses `write`, `env`, `use`, `test`, and the rest with no extra code. A test table proves each key (see Security).

`LoadLifecycleBytes` also says "version N needs a newer cue (this cue reads 1 and 2)" (`:120-121`). Change both to `v.Version > 3` and "reads 1, 2, and 3".

`Validate` (`:135`) changes:

- Versions 1, 2, and 3 pass. Any other value gives "version must be 1, 2, or 3".
- `policy_sets` needs `version: 3`: "policy_sets needs version: 3". Version 3 allows `model` and `limit`. `model` and `limit` still need version 2 or 3. Replace `hasNew` with the rule: version 2 is for a lifecycle that sets `model` or `limit` and no `policy_sets`. Version 3 is for a lifecycle that sets `policy_sets`. A version 3 file with `policy_sets` empty or missing fails: "version 3 is for a lifecycle that sets policy_sets".
- A set name matches the job-name pattern that `Validate` uses for `Job.Name` (find it in `internal/job/job.go`; reuse it, do not copy it).
- A path in a set is absolute or starts with `~`: `p == "~"`, `strings.HasPrefix(p, "~/")`, or `filepath.IsAbs(p)`. Else: `policy_sets.readonly.read: "./**" is relative; use an absolute path or ~`. A `commands` entry or a `read` entry that is empty fails.
- Each command passes `IsRefusedCommand` (`internal/job/policy.go:336`), the check that `ValidatePolicy` uses (`:373`). Reuse its message form: `policy_sets.x.commands "sh" is a shell, interpreter, or agent; it is refused`.
- A lifecycle has no `policy` key. The strict decode already refuses it in every version.

#### 2. `internal/job`: the job and the merge

Add to `Policy` (`internal/job/job.go:128`):

```go
Use []string `yaml:"use" json:"use,omitempty"`
```

The JSON tag matters: the policy goes into the run's spec file.

Checks, both reported through `Validate` so that `merge` needs no error return. Follow `varErrs` (`internal/job/job.go:312`): add `mergeErrs []string` to `Job`, and let `Validate` append it.

- `use` on a job with no lifecycle (`j.Lifecycle == ""`) is an error: `policy.use needs a lifecycle`. `Validate` runs the check, because `merge` runs only when `l != nil` (`LoadBytesIn`, `job.go:309`).
- In `merge`: a name that is not in `l.PolicySets` adds `policy.use: no set "x" in lifecycle:dev-cue`. A repeated name in `use` also errors.

Extend `Job.merge` (`lifecycle.go:511`) after `mergeModelLimit`. It runs before `applyDefaults` and `Validate`, so `ValidatePolicy` sees the merged policy.

1. For each line of the job's own `read` and `commands`, set `Origin["policy.read.<line>"]` or `Origin["policy.commands.<line>"]` to `job`. This only happens when the job has a non-empty `use`, so a job without `use` gets no new `Origin` entries.
2. For each name in `use`, in order, append each `read` path and each command that the job does not already list, and not yet appended by an earlier set. Set `Origin[...]` to `lifecycle:<set>`. A line that the job and a set both list stays a job line.

`normalize` (`policy.go:355`) is the comparison form for a command: whitespace collapsed. Compare with it, and keep the line as the author wrote it.

Add `SetLines`:

```go
// SetLines returns the sorted lines that sets give the job, such as
// "commands git log (set readonly)". A line that the job also lists is not one of them.
func SetLines(j *Job) []string

// DiffLines returns the lines of next that are not in prev, and the lines of prev that are not in next.
func DiffLines(prev, next []string) (added, removed []string)
```

`SetLines` reads `j.Origin` for keys that start `policy.commands.` or `policy.read.` and whose value starts `lifecycle:`. The text is `<kind> <line> (set <name>)`, with kind `commands` or `read`. The reload log, the hold, the install plan, and `cue show` use these two functions, so their output cannot drift. A line that moves from set `a` to set `b` is one removed and one added line. That is conservative.

**TypeScript sources.** `JobFields.policy` is `Loose & {...}` (`internal/gate/kit/gate.ts:294`), so `use` passes today. Add `use?: string[]` to the type, so that an editor completes it and a wrong type fails `tsc`. A `.job.ts` renders to `<job>.yaml`, which loads through `LoadFileIn`, so both formats use one merge path.

#### 3. `cue show`

`Sources` (`internal/daemon/api.go:105`) gets `Policy []PolicySource` and `Use []string`:

```go
type PolicySource struct {
    Kind string `json:"kind"`  // "commands" or "read"
    Line string `json:"line"`
    From string `json:"from"`  // "job" or "lifecycle:<set>"
}
```

`jobSources` (`api.go:191`) fills them from `j.Origin`, only when `j.Policy.Use` is not empty. Order: job lines first in file order, then set lines in `use` order.

`writeSourceLines` (`internal/cli/lifecycle.go:207`) replaces its last line (`:268`, `policy   own; a lifecycle never shares policy`):

- A job without `use`: `policy   own`. No lines follow.
- A job with `use`: `policy   use readonly`, then for each kind a block, as the design shows:

```
policy   use readonly
  commands  git push                    from job
            cd                          from lifecycle:dev-cue (set readonly)
  read      ~/.local/share/cue-dev/**   from lifecycle:dev-cue (set readonly)
```

The `from` column aligns as `writeSourceLines` does now. Change the three goldens that hold the old text (`internal/cli/testdata/jobs/show-job.golden:7`, `show-job-hides.golden:4`, `show-job-secrets.golden:5`) to `policy   own`. Add one golden for a job with `use`.

`LifecycleView` (`api.go:123`) gets `PolicySets []PolicySetView` (`Name`, `Read`, `Commands`, `Jobs []string`). `cue show lifecycle:x` prints a `policy sets` block after `limit`, one line per set with its counts and its jobs:

```
policy sets
  readonly  1 read, 13 commands  used by triage, council-prd, council-engineering, spec-draft
```

`Jobs` holds the jobs of the lifecycle whose `Policy.Use` names the set, in stage order. The plain and JSON forms follow the other `cue show lifecycle:x` blocks (`internal/cli/lifecycle.go`).

#### 4. The stored lines and the hold

Where: `reloadJobs` (`internal/daemon/daemon.go:271`), after `job.LoadFileIn` succeeds (`:305`) and before the job replaces the loaded one. Write the new code as one method, `d.policyStep(name string, j *job.Job)`, in a new file `internal/daemon/policy.go`.

The store: key `policy:<job>` in the `meta` table (`GetMeta`, `SetMeta`), one `SetLines` line each, joined by `\n`. No key means "never stored". A job with no set lines and no key stores nothing. No schema change.

`policyStep` runs on every load, also the first load after a start:

| Stored key | New lines | Action |
|---|---|---|
| none | any | Store the lines (when not empty). No hold, no log. |
| present | no added line | Store the new lines. Log one `policy job:x commands − "git log" from …` line for each removed line. Clear a `policy` condition that matches no added line. |
| present | at least one added line | Set the condition `policy` on the job. Log one line for each added line. Do not store. Do not clear the loaded job. |

"Present" means that `GetMeta` returns a non-empty value. A job that has `use` but gets no set line (the sets are empty) stores the single text `-`, so that a later added line holds the job. `policyStep` treats `-` as an empty list. A job with no `use` and no lines has its key removed (`SetMeta(key, "")`).

The log line uses `Store.LogCheck` as `logSettings` does (`internal/daemon/settings.go:169`): `store.GateCheck{Job: name, At: time.Now().Unix(), Result: "policy", Summary: line, Hook: "policy"}`. Text for an added line: `policy job:spec-draft commands + "git blame" from lifecycle:dev-cue (set readonly)`. A removed line uses `−`.

The `policy` condition:

- Reason text: `a set gave this job new lines: commands + "git blame" (set readonly). Run cue resume job:x`. Cut the list at 3 lines and add `and N more`.
- `JobState.Runnable` (`store.go:337`) adds `&& j.Conditions["policy"] == ""`. Update its comment. Everything that lists the condition `lifecycle` to show it also lists `policy`: `internal/daemon/why.go:346` and `internal/daemon/actions.go:571`. The build greps for `"lifecycle"` as a condition and adds `policy` where the code lists conditions. It also checks the TUI and `cue jobs`, which show conditions.
- A run in flight keeps its policy: it is in the run's spec. The held job loads the new policy so `cue show` prints it, but starts no run.

`cue resume job:x` (`POST /jobs/{job}/resume`, `api.go:515`): when the job has the condition `policy`, store the current `SetLines` of the loaded job, clear the condition, and return the added lines: the answer becomes `{"ok": true, "policy_lines": [...]}`. `cmdPause` (`internal/cli/cli.go:552`) prints them before `resumed`, one per line, prefixed `+ `. `cue resume lifecycle:x` (`resumeJob`, `lifecycle.go:336`) and `POST /resume-all` (`api.go:537`) do not touch the condition. In `resumeJob` add `policy` to the held list: `r.Holds` gets `policy`, and the result is `held`. Keep the existing `Result` words.

The store key and condition are for each job. A job that leaves its lifecycle (the lifecycle file is removed) keeps its key. The next load of that job has no `use`, so the key is removed and nothing holds.

#### 5. `cue install`

`PlanFor` (`internal/lifecycleinstall/plan.go:126`) already loads each job with `job.LoadNamed(src, n)`. Add to `Plan`:

```go
// Lines holds SetLines of each job after the install, by job name. A job with none is absent.
Lines map[string][]string `json:"lines,omitempty"`
```

`JobView` (`api.go`) gets `SetLines []string json:"set_lines,omitempty"`: the stored lines (`policy:<job>` key). `cmdInstall` (`internal/cli/install.go:68`) already calls `GET /lifecycles`. After `PlanFor` and before `installKits`:

1. For each job of the plan whose `Entry.Status` is not `new`, fetch `GET /jobs/<n>` and compute `job.DiffLines(v.SetLines, plan.Lines[n])`.
2. Print the change under the plan, one block for each job with a difference: `policy job:x`, then `+ commands git blame (set readonly)` and `− …` lines. `writeInstallPlan` prints it.
3. When any installed job has an added line, ask `Install these lines? [y/N]`. Accept `--yes` or `-y` as `cue remove` does (`cli.go:1553`). With no terminal and no `--yes`, print `not installed: run it in a terminal to confirm, or pass --yes` and exit with a failure, before any write. A decline writes nothing.
4. After `Apply`, send `accept` with the reload: `POST /reload` body `{"lifecycle": name, "mark": mark, "accept": [job names with added lines]}`. In the handler (`api.go`, `/reload`), after the reload, for each accepted job that is loaded: store its `SetLines`, clear the condition `policy`. The daemon computes the lines from the loaded job. It never takes lines from the CLI. If the daemon's own tick reloaded the job between `Apply` and `/reload` and set the hold, the accept clears it.

A job with `Status` `new` (first install of that job) is not asked about, and the daemon stores its lines on its first load.

`InstallResult` (JSON output) gets `PolicyLines map[string][]string` for the lines. The guard already refuses `cue install` from a run (`internal/guard/attacks_test.go:390`, `:426`), so a run cannot pass `--yes`.

#### 6. `cue validate --from` and `install.sh`

`cmdValidate` (`cli.go:1318`) takes `--from <dir>` only with a `lifecycle:` target. `LoadLifecycles(dir)` and `job.LoadFileIn` take the folder from the flag instead of `paths.JobsDir()`. `validateLifecycle` (`lifecycle.go:629`) takes the folder as a parameter, and `cfg` stays `config.Load()`. `--from` with a `job:` target is a usage error. The "no file … in" message names the given folder.

`contrib/dev-cue/install.sh`: after the `cp "$here/lib.ts"` step's `mkdir`, and before the first copy of a lifecycle or job file, run:

```sh
"$cue" validate lifecycle:dev-cue --from "$here" || { echo "the dev-cue files in $here do not validate; nothing is installed" >&2; exit 1; }
```

It runs before any `cp` and before the `git clone`. The script keeps `set -eu`.

#### 7. The settings editor

`internal/settings/store.go:410-418` (`CanSet` for a policy group) and the code that builds a policy list for a write (`PolicyList`, `internal/settings/table.go:578`) work on `j.Policy`, which is merged. For a job with a non-empty `Policy.Use`, the write must contain only the lines whose `Origin` is `job`, and must keep the `use` key. The Job tab shows set lines read-only, with the source. The `logWidening` log (`settings.go:186`) compares merged lists. It shows a set line as `+` once, and the `policy` log in section 4 also logs it. Keep both: the first is the settings log, the second is the hold reason. A test shows that a Job tab edit of `commands` on a job with `use` leaves the set lines out of the file.

If the build finds that the policy editor cannot keep `use` (the YAML splice in `internal/settings/yamlwrite.go`), it makes the policy rows of a job with `use` read-only with the reason `edit the job file`, and says so in its PR summary.

#### 8. The data edit, last

After all code and tests pass:

`contrib/dev-cue/dev-cue.lifecycle.yaml`: `version: 3`, add

```yaml
policy_sets:
  # What every stage job may read and run: look at files and at git history, nothing else.
  readonly:
    read: ["~/.local/share/cue-dev/**"]
    commands: ["cd", "ls", "cat", "head", "tail", "wc", "grep", "git log", "git show", "git diff", "git grep", "git ls-files", "git rev-parse"]
```

In `triage`, `council-prd`, `council-engineering`, and `spec-draft`: replace `read` and `commands` with `use: [readonly]`. In `council-ux` and `build`: add `use: [readonly]`, and keep as job lines `read: ["~/go/pkg/mod/**"]` and the extra commands `git status`, `gofmt`, `go build`, `go vet`, `go version` with their comments. Keep `skills`, `web`, `max_egress`, `spike`, and every other key where it is. `review.yaml`, `auto-merge.yaml`, and `council-plain.yaml` do not change.

Before this edit, apply decision 1 (sorted golden). The test `TestDevCueEffective` (`internal/job/contrib_test.go:292`) must pass with no change of the file after the edit. `TestDevCueLifecycle` (`:174`) gains the `use` checks (see Tests).

`contrib/dev-cue/README.md` gets one sentence under the layout that says the lifecycle holds the `readonly` set, and a line on the hold: "after an edit of a set, run `cue resume job:<name>` for each job that cue holds".

#### 9. Docs

- `README.md:288-297`: replace "A lifecycle never shares a policy, a gate, or a trigger" with the set rules (`policy_sets`, `version: 3`, `use`, `read` and `commands` only, absolute or `~` paths), the hold, and `cue resume job:x`. An older daemon refuses a version 3 file: update the daemon first. Say that a lifecycle still shares no gate and no trigger. Add the `cue install` confirm and `--yes`, and `cue validate lifecycle:x --from`. The README Settings text near `:706-711` and `:729` says that the Lifecycle tab shows the sets read-only and the Job tab writes only job lines.
- `docs/design.md` "Lifecycles" (`:457-575`): the merge-rule table gets one row for `policy.use`, and the last row ("everything else") drops `policy`; add `policy_sets`; the version paragraph (`:506-512`) gets version 3; `Origin` gets `policy.commands.<line>` and `policy.read.<line>`; the daemon paragraph gets the `policy:<job>` key, the `policy` condition, its log lines, and the resume rule; the display paragraph gets the `cue show` policy block. The sentence "A lifecycle value cannot widen a run" (`:496-497`) gets the exception: a set widens a job only when the job names it, and a new set line holds the job.
- `docs/design.md` dev-cue layout (near `:1653-1657`): version 3, the `readonly` set.

### Security

This change widens what a run can do: a job with `use` gets the read paths and commands of the named sets. It is local read paths and local commands only. A set cannot grant write, egress, env, MCP, skills, spike, or test. No guard code changes. A job without `use` gets the same policy and the same guard decisions as before.

What a hostile input can do, and the control:

- **A lifecycle edit adds a command to a set.** The change reaches a using job only after a person runs `cue resume job:x`, or confirms `cue install`. This holds for `cue install`, `install.sh`, a hand edit, and an edit while the daemon is stopped, because the daemon compares with the stored lines.
- **A run edits a set in the repository.** The guard cannot stop `build` from changing `contrib/dev-cue/dev-cue.lifecycle.yaml` in its worktree. The control is the auto-merge deny list (`contrib/dev-cue/auto-merge.gate.ts:68`). A PR that changes the file never merges without a person. `contrib/dev-cue/` stays on the list.
- **A run edits the installed lifecycle file** at `~/.config/cue/jobs/dev-cue.lifecycle.yaml`. The guard refuses the write (`SandboxDenyWrites`, `internal/job/policy.go:65`).
- **A run runs `cue install --yes` or `cue resume job:x`.** The guard refuses `cue` (`internal/guard/attacks_test.go:390`).
- **A set holds a shell, `./**`, or a job-only key.** The lifecycle fails to load, and each of its jobs gets the condition `lifecycle`.
- **`accept` in `/reload`.** The daemon computes the lines from the loaded job and takes none from the body. The control socket is for the user (`cue` from a run is refused).
- **Lifecycle secrets in `gate.env`** are unchanged.

Attack inputs for `internal/guard/attacks_test.go`, in a new `TestPolicySetAttacks` next to `TestLifecycleAttacks` (`:272`). It reuses `dirOf`, `cx`, `bash`, and `checkOwnPolicy`; hoist them out of `TestLifecycleAttacks` if needed:

1. The `policy` key in a lifecycle of version 1, 2, and 3 fails to load, and `policy_sets` in a version 1 or 2 lifecycle fails to load. Keep today's cases at `:311-318`.
2. One table: a set with each of the 14 job-only keys (`write`, `env`, `egress`, `hosts`, `web`, `mcp`, `repos`, `agents`, `system_tls`, `max_egress`, `skills`, `spike`, `test`, `use`) fails to load. The design lists 13. `test` was added to `Policy` after it (`internal/job/job.go:150`).
3. A set with the command `sh`, `bash`, `cue`, or `eval` fails to load.
4. A set with the path `./**` or `../x` fails to load. A set with `~/x/**` and `/abs/**` loads.
5. A job without `use`, under a version 3 lifecycle with sets, gets the same `Decide` result (`Allow` and `Rule`) as the job alone, for `refused`, `ls`, `ls ../../..`, and `ls x; rm -rf ~`. Follow `:337-346`.
6. A job with `use: [readonly]` allows `git log`, and still refuses `rm -rf ~`, `curl https://evil.example/x`, `echo x > ../x`, `ls x; rm -rf ~`, and `git push`.
7. `use: [nosuch]` fails to load, and `use: [other]` fails when `other` is a set of another lifecycle. A job with `use` and no lifecycle fails.
8. A case with the `build` job's policy: a write to `~/.config/cue/jobs/dev-cue.lifecycle.yaml` is refused. The list at `:411-419` belongs to `TestAutoMergeFilesAttacks`.
9. In `contrib/dev-cue/auto-merge.test.ts`: a PR that changes only `contrib/dev-cue/dev-cue.lifecycle.yaml` is held, not merged.

### Tests

By file. Every item is new unless it says "change".

- `internal/job/contrib_test.go`: **first**, change `TestDevCueEffective` to sort `policy.read` and `policy.commands`, and re-record the golden file (`-update`) on today's files. The diff shows only reordering within two lines for `build` and `council-ux`. Then, after the YAML edit, the golden file is unchanged. Change `TestDevCueLifecycle`: the six stage jobs have `Policy.Use == ["readonly"]`, their set lines have `Origin` `lifecycle:readonly`, and `build` and `council-ux` keep the five extra commands with `Origin` `job`. Add a loop that fails when a stage file other than those two still lists `commands:` or `read:`.
- `internal/job/lifecycle_test.go` and `internal/job/lifecycle_version_test.go`: the version rules (1, 2, 3, 4), `policy_sets` without version 3, version 3 with none, a refused set key, a refused command, the relative path, the empty path, the merge of `use` (union, order, a line in both stays `job`, two sets with one line), the `Origin` entries, `use` without a lifecycle, an unknown set, a repeated name, and `SetLines` and `DiffLines` (a golden for the text).
- `internal/job/job_test.go`: `Use` survives the JSON round trip of `Policy`.
- `internal/cli/jobs_test.go` and `internal/cli/testdata/jobs/`: change the three goldens; add `show-job-use.golden` and `show-lifecycle-sets.golden`; plain and wide forms.
- `internal/cli/lifecycle_cmd_test.go`: `cue validate lifecycle:x --from <dir>` passes for a good folder, fails with the problem for a bad set, and rejects `--from` with a job target.
- `internal/daemon/lifecycle_test.go` (or a new `policy_test.go`): a first load with no key stores the lines and does not hold; a reload that adds a set line holds each using job and logs one line for each added line; `Runnable` is false; `cue resume job:x` returns the added lines, stores them, and lifts the hold; `cue resume lifecycle:x` and `/resume-all` leave the hold; a reload that removes a line applies it and logs it; a set edit made while the daemon is stopped holds the job at the next start; a job edit that adds a first `use` does not hold; a second set on a job that has lines holds.
- `internal/daemon/api_test.go`: `/reload` with `accept` stores the lines and clears the hold, and ignores a name that is not loaded.
- `internal/lifecycleinstall/install_test.go`: `Plan.Lines` for a job with `use`.
- `internal/cli/install_test.go` (find the install test file; `lifecycle_record_test.go` is the nearest): a gain asks, `--yes` skips the ask, no terminal and no `--yes` fails with no write, a first install asks nothing, a loss asks nothing.
- `internal/settings/store_test.go`: a Job tab write of `commands` on a job with `use` leaves the set lines out of the file and keeps `use`.
- `internal/store/store_test.go`: `Runnable` is false with the condition `policy`.
- `internal/guard/attacks_test.go`: inputs 1 to 8 above.
- `contrib/dev-cue/auto-merge.test.ts`: input 9.
- `contrib/dev-cue/` install test: if `install.sh` has a test, add the validate stop. If not, the build runs `install.sh` against a temp `HOME` and `CUE_CONFIG` with a bad set in a copy of the folder, and reports the result in its PR.
- `internal/gate/kit/kit_test.go` or the nearest `tsc` test: a `.job.ts` with `policy: { use: ["readonly"] }` renders, and `use: "readonly"` (a string) fails `tsc`.

Run `go test ./...` and the `contrib/dev-cue` TypeScript tests before the PR.

### Open questions

The decision page lists seven decisions. No other question blocks the build.
