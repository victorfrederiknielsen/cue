# CUE-15: Write a job and its gate in one TypeScript file

This spec is slice 1 of 2. It builds the render and the load rule. Slice 2 builds the typed
`job()` call. The design is in `docs/specs/cue-15/engineering.md`. This spec follows it.

## Problem

A job is two files today: a YAML job file and a TypeScript gate file named in `gate.file`.
Nothing checks the facts that the two files share:

- The gate reads `vars` from the job file by name. A typo shows only when the gate runs.
- The `env` list in YAML must match the secrets that the gate code reads.
- The policy, the trigger, and the gate hooks describe one flow, but a person reads them in
  two places.

A person who writes jobs wants one file for the whole job. The daemon must not run job code
to read that file. The daemon reads job files in `internal/daemon/daemon.go:254` on each tick.
It must stay a reader of data.

The gate kit is not a sandbox. `gate.Describe` (`internal/gate/v2.go:312`) starts plain `node`
with `harness.CleanEnv` and a 10 s limit (`DescribeLimit`, `v2.go:37`). A gate file already
runs with the user's file and network reach. The render in this spec adds a real limit.

## Goal

Slice 1 is done when all of these are true:

1. A person writes `jobs/x.job.ts` and runs `cue job render jobs/x.job.ts`. The command writes
   `jobs/x.yaml`. The daemon loads that file with no change to `job.LoadFile`.
2. The daemon never starts `node` to load a job.
3. Plain `cue validate` starts no process and fails when a source hash in the header of
   `x.yaml` no longer matches. `cue validate --render` renders again and fails when the output
   differs from the committed file.
4. The render runs under Node's permission model, with a clean environment, a time limit, an
   output limit, and a determinism check.
5. YAML jobs work with no change.

In slice 1, a `.job.ts` file exports plain job data as its default export. The typed `job()`
call comes in slice 2.

## Not in scope

- `job()`, typed `vars`, typed `env`, and the throwing `env` object (slice 2).
- A handover field. CUE-16 adds it to `schema/job.v1.json`, for YAML and TS alike. Nothing in
  `internal/`, `schema/`, or `README.md` declares a handover today.
- An OS sandbox (Seatbelt or Linux) for the render or for gate hooks. Gate hooks keep running
  outside any grant, as today.
- A `tsc` run. cue adds no TypeScript dependency.
- A change to `Load` (`internal/job/job.go:203`), `LoadFile` (`job.go:225`), or
  `schema/job.v1.json`.
- A watch or an install step that renders by itself. A hidden render could change policy with
  no PR.
- A `render --diff` flag. `git diff` shows the policy change.

## Design

### Terms

- **Job source**: the `x.job.ts` file that a person writes.
- **Job file**: the `x.yaml` file that the daemon reads. A render writes it.
- **Render**: one run of a job source that produces a job file.

### Load path (`internal/job`, `internal/daemon`, `internal/cli`)

- `Load` and `LoadFile` do not change. `Load` takes only `*.yaml` (`job.go:210`), and the
  daemon loop takes only `*.yaml` (`daemon.go:238`). So the daemon never reads `x.job.ts`.
- The render keeps the `.yaml` suffix, so the job name (`job.go:236`) is the same as for a
  hand-written file. YAML is a superset of JSON, so `KnownFields(true)` (`job.go:232`) reads the
  render. The rendered body is JSON. The header comments make the file YAML, not JSON.
- **Stale warning.** On each tick, the daemon reads the header of each `*.yaml` that has
  `# source` lines. It hashes each listed file with Go. It does not run job code. When a hash
  differs, the daemon keeps the job running. It sets the condition `stale` with the text
  "x.job.ts changed; run cue job render". It follows `SetCondition` as used at `daemon.go:272`.
  The condition shows in `cue status` and in the inbox. When the hashes match, the daemon clears
  the condition. The mtime gate at `daemon.go:248` does not cover this check, because a source
  can change while the job file does not. The check runs on every tick.
- `cue validate` (`internal/cli/cli.go:1186`) warns for a `*.job.ts` that has no `.yaml`. The
  name listing at `cli.go:1203` keeps taking only `*.yaml`.

### The header

The first lines of a rendered job file are comments, one for each source:

```
# source x.job.ts sha256:<hash>
# source lib/policy.ts sha256:<hash>
```

The list holds the job source, every imported `.ts` file, and the `gate.file` that the render
names. The paths are relative to the jobs folder. The render collects imported files from the
set of modules that Node loaded. It follows the pattern of `tsFiles` (`v2.go:287`).

### `cue job render` (`internal/cli`, `internal/gate`, `internal/gate/kit/run.ts`)

Add the command to the usage text (`cli.go:43`) and the switch (`cli.go:133`). Use the name
`cue job render` in all text.

Add `gate.Render(ctx, path, env)` in a new file `internal/gate/render.go`. It follows
`gate.Describe` (`v2.go:312`):

- It finds Node with `FindNode` (`v2.go:179`) and checks `MinNode` 22.18 (`v2.go:41`).
- It starts `node` with `harness.CleanEnv` (`v2.go:324`). The render gets no `gate.env` value,
  model key, or daemon token.
- It adds `RenderLimit` (10 s) and an output limit (1 MiB). Past either limit, the render
  stops and fails.
- It starts `.cue/run.ts <file> --render`. `run.ts` has one new branch for `--render`. It
  imports the file, takes the default export, and prints it as JSON to stdout. There is no
  second runner. `kit.Version` rises by one (`internal/gate/kit/kit.go:13`). `MinVersion` stays
  at 4, because no hook shape changes.

**Permission grant.**

- The render starts `node` with the permission flag. The grant is read access to the jobs
  folder, the kit folder, and the Node install.
- The grant has no write, no network, no child process, and no worker. The parent Go process
  writes `x.yaml`.
- The Node flag name differs between Node versions (`--permission` and
  `--experimental-permission`). `gate.Render` detects the flag from `node --help` output and
  uses the one that exists. It records the flag that it used in its test output.
- When Node has neither flag, `cue job render` refuses and prints what to do. The person can pass
  `--trust-source` to render with no grant. The help text for `--trust-source` says: use it only
  for a source that you trust.

**Determinism.**

- The kit stubs `Date` and `Math.random` in a render, and the process environment holds only
  what `CleanEnv` passes.
- The render runs twice and fails when the two outputs differ. A source cannot branch on the
  clock or the host. A CI render equals a local render.

**Output.**

- The Go process checks the JSON with the same decode as `LoadFile`: it decodes the output with
  `KnownFields(true)`, then calls the checks that `LoadFile` calls, including `ValidatePolicy`
  (`internal/job/policy.go:225`, called at `job.go:398`). A TS job has no extra grant.
- The Go process writes the header and the JSON to a temp file in the jobs folder, then renames
  it over `x.yaml`. A failed render writes nothing. The old `x.yaml` stays. The daemon keeps the
  last good job.
- The rendered `gate.file` is `x.job.ts` itself when the source holds hooks, because `Validate`
  needs a `.ts` file there (`job.go:590`). In slice 1, a source may also name another gate file.

**Cache.** `describeCache` (`v2.go:308`) is keyed by job name. Its key adds the hash of the job
source and its imports, so a changed source gives fresh types.

### Gate run on a `.job.ts` file

When `gate.file` is `x.job.ts`, each gate run imports the file again (`Describe`, `v2.go:312`,
and the hook run, `v2.go:442`). Outside `--render`, the kit must not run any job-level code
beyond the import. A gate run never reads policy from the file, and a gate run does not change
the committed policy. In slice 1, the default export of a plain-data source has no hooks, so the
rule matters for slice 2. The test in this slice sets the rule down for slice 2 to keep.

### Sharing code

- A job source imports a local module with a plain relative `import`, as gates import
  `contrib/dev-cue/lib.ts`. Imports resolve inside the jobs folder.
- The permission grant blocks any other read. The render also rejects a symlink that leaves the
  folder: it resolves each header path with `filepath.EvalSymlinks` and checks the prefix.
- A shared helper returns data. The grant and the determinism check enforce that it reads no
  other file, no environment, and no network.
- A change to a shared helper changes the hash and, when it changes the result, the rendered
  lines. So the PR shows it.

### Computed policy

A policy may be computed in TypeScript. The reviewer reads the rendered `policy` block in the
PR. `cue validate --render` in CI fails when the committed file differs from a fresh render.

### Data for CUE-16

The graph needs the rendered file only. It holds the trigger, `skill`, `gate.file`, and
`gate.env`. This slice adds no handover field.

### Changes in docs

- `docs/design.md`: add the render and the load rule to the section on job files. State the
  rule: the daemon never runs job code at load.
- `README.md`: add the job source and `cue job render` to the job file section.
- `AGENTS.md`: update the kit row for the new `--render` flag and kit version.
- `contrib/dev-cue/README.md`: add a worked example with one plain-data source.

Use these terms: "job file" is the YAML that the daemon reads; "job source" is the `.job.ts`.

### Rollout

- `test/ci.sh` adds a step with no secret that runs `bin/cue validate --render` on every
  `*.job.ts` in `contrib/`. The step runs after the build and before the e2e step. It passes
  when `contrib/` has no `*.job.ts`.
- The kit tests run in `go test ./...` through `internal/gate/kit/kit_test.go`, as today.
- A user who skips the TS form notices nothing.
- Removal: at each release, the release owner greps `contrib/` for `*.job.ts`. If none was used
  for two releases, one change removes `cue job render` and the sources. The rendered `.yaml`
  files stay valid.

## Security

The change allows one new thing that was refused before: a person can render a source with
`cue job render`, and the render runs author code under a Node permission grant. The daemon
still runs no job code at load. Plain `cue validate` still starts no process.

- `cue validate --render` and `cue job render` run source code. Their help text says: render
  only a source that you trust.
- The render limit is a Node-level limit, not an OS sandbox. Gate hooks are not covered.
- The guard (`internal/guard`) does not cover a render, because a render is not an agent tool
  call. `internal/guard/attacks_test.go` changes only if the build adds a guard rule for the new
  command. This spec adds none.

Attack inputs for the render tests (`internal/gate/kit/testdata`, `internal/gate`,
`internal/cli`):

- a source that reads `process.env.CUE_DEV_TOKEN` into the output: it gets `undefined`;
- a read of `~/.config/cue/daemon.env` or `client.token`: a permission error;
- a socket connect, a `child_process` spawn, a worker start, and a file write: each fails;
- an endless loop, and output over 1 MiB: the render stops;
- an import of `../../other.ts`, and a symlink out of the jobs folder: refused;
- a source that branches on `Date`, `Math.random`, or `process.env.CI`: the two renders differ,
  so the render fails;
- a `gate.file` that the header does not list: the build adds it to the header;
- `policy.write: ["~"]` or `["/"]`, and an escaping `gate.file` or `cwd`: refused, as in YAML;
- output with a duplicate key or an unknown key: refused;
- plain `cue validate` on a hostile `.job.ts`: no process starts.

## Tests

- `internal/gate/kit/testdata` (`node --test`, run through `kit_test.go`): `--render` prints the
  default export as JSON; `--render` output is stable across two runs; `Date` and `Math.random`
  are stubbed; outside `--render`, the import runs no extra helper; the kit version in Go and
  TypeScript agree (extends `kit_test.go:20`).
- `internal/gate/render_test.go` (new): the render of a fixture equals its YAML twin through
  `job.LoadFile`, with the header lines present; the permission flag detection; the time limit;
  the output limit; the double-render check; the symlink and `../` refusals; the cache key
  changes with the hash of the source. Follow `node_test.go` for Node skips.
- `internal/gate/render_attacks_test.go` (new): each attack input in the Security section.
- `internal/job`: `Load` ignores a `.job.ts`; a rendered file passes `LoadFile` and
  `schema/job.v1.json` (extend `job_test.go`, `contrib_test.go`).
- `internal/daemon`: a stale header sets the condition `stale` and keeps the job loaded; matching
  hashes clear it; the check runs when only the source changes.
- `internal/cli`: `cue job render` writes the file and prints a short result; a failed render
  keeps the old file; plain `cue validate` starts no process and fails on a stale hash;
  `cue validate --render` fails on a hand edit; `cue validate` warns for a `.job.ts` with no
  `.yaml`. Follow `validate_linux_test.go` and `gatecmd_test.go`.
- `test/ci.sh`: the `validate --render` step for `contrib/*.job.ts`.
- A contrib fixture: a plain-data `council-engineering.job.ts` renders to a job equal to
  `contrib/dev-cue/council-engineering.yaml`. Slice 2 turns it into a `job()` example.

## Open questions

1. **Where the render writes.** This spec writes `x.yaml` beside `x.job.ts` in the jobs folder.
   Suggestion: keep that. It keeps the job name the same and `Load` unchanged.
2. **Where the stale warning shows.** Suggestion: both `cue status` and the inbox, through the
   `stale` condition.
3. **The Node permission flag on 22.18.** The flag name and behavior are not verified here. The
   spec makes the code detect the flag at run time and refuse without `--trust-source` when
   none exists. Suggestion: accept this. If the reviewer prefers, raise `MinNode` for the render
   only.
