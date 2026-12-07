# CUE-15 engineering design: write a job and its gate in one TypeScript file

## 1. Summary

**Finding about today's code: the gate kit is not a sandbox.** `gate.Describe`
(`internal/gate/v2.go:309-336`) starts plain `node` with `harness.CleanEnv` and a 10 s limit
(`DescribeLimit`, `v2.go:37`). `gate.ts:528` says hooks "run outside the sandbox". A gate file
already runs with the user's file and network reach. The task's phrase "run it once in the gate
kit's sandbox" has no code behind it. This design adds a permission-limited render (see
"Render") and does not call the gate kit a sandbox.

The design in five sentences:

1. A person writes `jobs/x.job.ts` with one `job({ ... })` call that holds the trigger, the
   policy, typed `vars`, a typed `env` list, and the gate hooks.
2. A new command, `cue job render`, runs the file once under Node's permission model and writes
   `jobs/x.yaml`: a YAML file whose body is JSON, committed next to the source.
3. The daemon reads only `*.yaml` through `job.LoadFile` (`internal/job/job.go:225`). It never
   starts `node` to load a job, and `Load` and `LoadFile` do not change.
4. Plain `cue validate` starts no `node`: it checks the committed file and compares the source
   hashes in its header. `cue validate --render` renders again and compares the output. CI
   uses `--render`.
5. The PR shows the rendered file, so a reviewer reads the final policy, and a computed policy
   cannot hide a wider grant.

What stays supported for years: the `job()` signature, the rendered file shape (today's job
schema plus one header comment), and one kit version number.

## 2. Design

### Load path (`internal/job`, `internal/daemon`)

- No change to `Load` (`job.go:203`) or `LoadFile`. `Load` takes only `*.yaml` (`job.go:210`),
  so `x.job.ts` is never read by the daemon. The rendered file keeps the `.yaml` suffix, so the
  job name (`job.go:236`) is the same as for a hand-written file. YAML is a superset of JSON,
  so `KnownFields(true)` (`job.go:232`) reads the render.
- The daemon never renders. It can hash files: when the header of `x.yaml` lists a source
  whose hash no longer matches, the daemon keeps the job running and shows a warning in `cue
  status` and the inbox: "x.job.ts changed; run cue job render". This is a Go file hash, not
  job code. A solo user with no CI then does not run a stale policy unseen.
- `cue validate` warns for a `*.job.ts` with no `.yaml`.

### Render (`cmd/cue`, `internal/cli`, `internal/gate`)

- `cue job render <file>.job.ts` follows `gate.Describe` (`v2.go:309`): the same `FindNode`
  (`v2.go:176`), `MinNode` 22.18 (`v2.go:41`), and `harness.CleanEnv` (`v2.go:321`). It adds a
  `RenderLimit` (10 s) and an output limit (1 MiB). It starts `run.ts` with a `--render` flag,
  so there is no second runner. `kit.Version` rises by one. `MinVersion` stays
  (`kit/kit.go:12-15`), because `job()` and `--render` change no hook shape.
- **Permission grant.** The render starts `node` with `--permission`. The grant is read
  access to the jobs folder, the kit folder, and the Node install. It has no write, no
  network, no child process, and no worker. The parent process writes `x.yaml`. The render
  gets no `gate.env` value, model key, or daemon token, because `CleanEnv` passes none.
- **Fallback.** If the installed Node lacks the flag, `cue job render` refuses unless the user
  passes `--trust-source`. The flag name and behaviour on Node 22.18 are **not verified** in
  this document. The build confirms them first (open question 1).
- **Determinism.** The kit stubs `Date` and `Math.random` in a render. The render runs twice
  and fails when the two outputs differ. A source cannot branch on the clock, the host, or
  the environment, so a CI render equals a local render.
- Cache: `describeCache` (`v2.go:305`) is keyed by job name. The key adds the hash of the job
  file and its imports.

### `gate.file` and `job()` in a gate run

- The rendered `gate.file` is `x.job.ts` itself, because `Validate` needs a `.ts` file there
  (`job.go:590`). So each gate run (`Describe`, `v2.go:309`; the hook run, `v2.go:439`)
  imports the file again.
- Rule: outside `--render`, `job()` returns the hooks and does nothing else. It runs no
  helper. A gate run never reads policy from it. Gate hooks still run author code, as today.
- Test: a gate run on a `.job.ts` file does not change the committed policy.

### Types and mismatch checking (`internal/gate/kit`)

- `job()` lives in the kit next to `gate.ts`, so one declaration feeds the job file and the
  hooks. It reuses `t` and `Infer` (`gate.ts:64`, `gate.ts:97`).
- `vars`: declared once as a `t.object`, with values in the same call. Hooks get `vars` typed
  from it. A misspelled key fails `tsc`. The render checks keys at run time with the same
  declaration, so `cue job render` fails on a typo with no `tsc`.
- `env`: a literal `as const` list, for example `env: ["CUE_DEV_TOKEN"]`. The render writes it
  to `gate.env`. The hook context's `env` is typed from the list, so `env.CUE_OTHER` fails
  `tsc`. At run time, the kit passes hooks an `env` object that throws on a key outside the
  list. The hand-written guards (`council.gate.ts:213`, `:246`) become a kit start check.
  `CheckVars` (`v2.go:339`) stays as the backstop.
- **Who runs `tsc`.** Node 22.18 strips types and does not type check. cue adds no TypeScript
  dependency and runs no `tsc`. Three errors fail before a run: a `vars` typo and a `gate.env`
  mismatch fail `cue job render`; a schema error fails `cue validate`. An `env.CUE_OTHER` read
  inside a hook fails in the editor or `tsc --noEmit`, and at the first run through the
  throwing `env` object. The design does not claim more.
- `env` and `policy.env` must be literal lists, so a reviewer and the type checker see each
  secret name.
- An error names the source file and the key, and says what to do.

### Sharing code

- A job file imports a local module with a plain relative `import`, as gates import
  `contrib/dev-cue/lib.ts`. Imports resolve inside the jobs folder. The permission grant
  blocks any other read, and the render also rejects a symlink that leaves the folder.
- The header of `x.yaml` is one comment line per source: `# source x.job.ts sha256:<hash>`.
  It lists the job source, every imported `.ts` file, and the `gate.file` that the render
  names. `tsFiles` (`v2.go:284`) is the pattern for collecting them. A change to a shared
  helper changes the hash and the policy lines, so the PR shows it.
- Helpers return data. The permission grant and the determinism check enforce that they read
  no other file, no environment, and no network.

### Computed policy

- A policy may be computed in TypeScript. The reviewer reads the rendered `policy` block.
  `cue validate --render` in CI fails when the committed file differs from a fresh render.
- The render passes the same `ValidatePolicy` (`internal/job/policy.go:225`, called at
  `job.go:398`) as a YAML job. The TS form has no extra grant.

### Data for CUE-16

- The graph needs the rendered file only. Today it holds the trigger, `skill`, `gate.file`,
  and `gate.env`. No file in `internal/`, `schema/`, or `README.md` mentions a handover, so
  nothing declares one today.
- This design adds no handover field. CUE-16 adds it as an optional field in
  `schema/job.v1.json`, for YAML and TS alike. `job()` takes it and renders it unchanged.

## 3. Data and state

- No change to the store, the protocol, or `schema/job.v1.json`.
- New files on disk: `jobs/x.job.ts` (source) and `jobs/x.yaml` (rendered, with header lines).
  The body is JSON. The header comments make the file YAML and not JSON. The schema check
  decodes it through the YAML decoder first, as `LoadFile` does (`job.go:225-232`).
- Existing YAML jobs work unchanged. To go back, delete the `.job.ts` and keep the `.yaml`.
- A hand edit of the rendered file is overwritten by the next render. `cue validate --render`
  fails on the difference and names the source.
- A failed render writes nothing. The old `x.yaml` stays, and `cue job render` prints the
  error. The daemon keeps the last good job.

## 4. Security

- The daemon runs no job code at load. This is the hard rule.
- Plain `cue validate` starts no `node`. A reviewer can validate a PR with no PR code running.
  `cue validate --render` and `cue job render` run source code. Their help text says: render
  only a source that you trust.
- The render runs under the permission grant, with a clean environment, a time limit, an
  output limit, and a determinism check. This is a Node-level limit, not an OS sandbox. A gate
  hook is not covered: it runs outside any grant, as today.
- Attack inputs. The guard does not cover a render, so these go in
  `internal/gate/kit/testdata` and `internal/cli` tests. `internal/guard/attacks_test.go`
  changes only if a rule for the new command is added:
  - a `.job.ts` that reads `process.env.CUE_DEV_TOKEN` into `vars` (gets `undefined`);
  - a read of `~/.config/cue/daemon.env` or `client.token` (permission error);
  - a socket connect, a `child_process` spawn, a file write (each fails);
  - an endless loop, or output over 1 MiB (the render stops);
  - an import of `../../other.ts` or a symlink out of the folder (refused);
  - a source that branches on `Date`, `Math.random`, or `process.env.CI` (the double render
    differs, so the render fails);
  - a `gate.file` that the hash does not cover (the header lists it);
  - `policy.write: ["~"]` or `["/"]`, or an escaping `gate.file` or `cwd` (refused as in YAML);
  - a rendered file with a duplicate or unknown key (refused);
  - plain `cue validate` on a hostile `.job.ts`: no process starts.

## 5. Tests

- `internal/gate/kit/testdata` (`node --test`): `job()` types and run-time checks; the `vars`
  typo fails; `env` outside the list fails (also the throwing `env` object in a hook);
  `--render` output is stable; the render limits; outside `--render`, `job()` runs no helper.
- `internal/gate`: a Go test renders a fixture and compares it with its YAML twin through
  `job.LoadFile`, with the header lines present; the render limit; the cache key.
- `internal/job` and `internal/daemon`: `Load` ignores a `.job.ts`; a rendered file passes
  `LoadFile` and `schema/job.v1.json`; a stale header produces the warning.
- `internal/cli`: `cue job render` writes the file; plain `cue validate` starts no process and
  fails on a stale hash; `cue validate --render` fails on a hand edit.
- A contrib job in TypeScript (the `council-engineering` example) renders to the same job as
  its YAML.

## 6. Rollout

- CI (`test/ci.sh`) adds the kit tests, and runs `cue validate --render` on every `*.job.ts`
  in `contrib/`, in a step with no secret.
- `kit.Version` rises, `MinVersion` stays. An existing gate keeps working. A YAML job needs no
  change, and a user who skips the TS form notices nothing.
- Docs change: `README.md` (job file section), `AGENTS.md:70` (the kit row), `docs/design.md`
  (load path and render), `contrib/dev-cue/README.md` (worked example). Use one command name,
  `cue job render`. "Job file" means the YAML that the daemon reads. "Job source" means the
  `.job.ts`.
- Removal: at each release, the release owner greps `contrib/` for `*.job.ts`. If none has
  been used for two releases, remove `cue job render` and the sources in one change. The
  rendered `.yaml` files stay valid.

## 7. Alternatives

- **The daemon runs the `.ts` at load.** Rejected: it runs author code in the daemon on every
  sweep.
- **Render at install, or by a watch on the `.ts`.** Rejected: a hidden re-render could change
  policy without a PR.
- **A rule against computed policy.** Rejected: helpers and loops are the point of the form.
  The committed render shows the result.
- **An OS sandbox (Seatbelt or Linux) for the render.** Not adopted: a larger build. It could
  cover gates and renders together in a later task.
- **Run `tsc` in the render.** Rejected: a new dependency.
- **A static scan of hooks for `env.<NAME>`.** Not adopted: the throwing `env` object gives
  the same check at run time with less code.
- **A `render --diff` flag.** Not adopted: `git diff` shows the policy change. Add it only if
  reviewers ask.
- **A new suffix, `x.job.json`.** Rejected: `Load` would change.

## 8. Slices

1. **Render and load rule.** `--render` in `run.ts`, `cue job render`, the permission grant,
   the determinism check, the header, plain and `--render` `cue validate`, the daemon warning,
   and the attack tests. A `.job.ts` here can export plain data.
2. **Typed `job()`.** `job()`, typed `vars` and `env`, the run-time key checks, the throwing
   `env` object, and the `council-engineering` example.

## 9. Open questions

1. **The permission flag.** Does `node --permission` work on Node 22.18 as this design needs?
   Suggestion: the build checks this first. If not, raise `MinNode` for the render, or ship
   with `--trust-source` and the refusal.
2. **Where the stale warning shows.** `cue status`, the inbox, or both? Suggestion: both.
3. **Output location.** Beside the source in `jobs/` (proposed), or in a separate folder?
4. **The handover field.** CUE-16 names it. It must be optional so that YAML stays valid.
