# CUE-15.2: Typed job() call for TypeScript job sources

This spec is slice 2 of 2 of CUE-15. Slice 1 landed: `cue job render`, the permission grant,
the header, and `cue validate --render`. The design is in `docs/specs/cue-15/engineering.md`
(section 2, "Types and mismatch checking" and "Computed policy", and section 8) and in
`docs/specs/cue-15.md`. This spec follows them.

## Problem

Slice 1 lets a job source export plain data. That form checks nothing that the job and its gate
share:

- The gate reads `vars` by name. A typo in the job source shows only when the gate runs.
- The `env` list (`gate.env`) must match the secrets that the hooks read. Today the hooks guard
  by hand: `contrib/dev-cue/council.gate.ts:213` and `:247` test `env.CUE_DEV_TOKEN`.
- A person who writes the job source and a person who writes the hooks cannot see each other's
  types.

The plain-data form of slice 1 has no hooks, so the gate stays in a second file. This slice
adds `job()`, so one file holds the job and its gate, and one declaration feeds both.

## Goal

This slice is done when all of these are true:

1. `job({ ... })` exists in the gate kit (`internal/gate/kit/gate.ts`), next to `gate()`. One
   call holds the trigger, the policy, typed `vars`, a typed `env` list, and the hooks.
2. In a render, the default export of a source that uses `job()` is the job data. Outside a
   render, it is the gate (the hooks and their types), and `job()` runs nothing else.
3. A `vars` typo fails `cue job render` with no `tsc`. A `gate.env` list always equals the `env`
   list, because the render writes it from `env`.
4. In a hook, `env.NAME` has a type error in an editor for a `NAME` outside the list. At run
   time, the same read throws.
5. A `job()` example in `contrib/dev-cue/testdata/` renders to the same job as
   `contrib/dev-cue/council-engineering.yaml`.
6. `README.md` and `contrib/dev-cue/README.md` show the typed form.
7. The plain-data form of slice 1 and the YAML form need no change.

## Not in scope

- A handover field. CUE-16 adds it to `schema/job.v1.json`. `job()` renders any job field
  unchanged, so it takes the field with no code change after CUE-16. This slice adds no field.
- A `tsc` run, or a TypeScript dependency in cue (design, section 2, "Who runs `tsc`").
- Precise TypeScript types for `policy`, `trigger`, and `limit`. They are typed as loose
  objects. The Go check of slice 1 (`job.LoadFile` and `ValidatePolicy`) is the check, as for
  YAML. A bad key there fails the render.
- A change to `Load`, `LoadFile`, `schema/job.v1.json`, the daemon, or `cue validate`.
- Moving the council hooks into a job source. `council.gate.ts` stays as it is.
- A change to `MinVersion`. No hook shape changes.

## Design

### Terms

Use the terms of slice 1: "job source" is the `x.job.ts`, "job file" is the `x.yaml` that the
daemon reads, "render" is one run of the source. "Declaration" is the object that a person
passes to `job()`.

### The call: `job(decl).hooks(h)`

`job()` follows `gate()` (`gate.ts:243`): the declaration comes first and the hooks second, so
TypeScript fixes the types before it checks the hooks. The comment at `gate.ts:242` gives the
reason. The task text writes `job({ ... })` with the hooks in the same call. One object cannot
infer the hook types from fields of the same object, so the hooks go in `.hooks()`.

```ts
import { job, t } from "./.cue/gate.ts";

export default job({
  version: 1,
  skill: "dev-council",
  trigger: { every: "30m" },
  policy: { read: ["~/work/**"], commands: ["ls", "cat"] },
  limit: { max_runs: 2 },
  gate: { file: "~/.config/cue/jobs/x.job.ts", timeout: "1m", hook_timeout: "5m" },
  env: ["CUE_DEV_TOKEN"],
  vars: {
    type: t.object({ repo: t.string(), stage: t.string() }),
    value: { repo: "acme/web", stage: "prd" },
  },
  data: t.object({ task: t.string() }),
}).hooks({
  async check({ vars, env }) { /* vars.repo is a string; env.CUE_DEV_TOKEN is a string */ return {}; },
});
```

**The declaration** (type `JobDecl`):

| field | meaning |
|---|---|
| job fields | `version`, `description`, `skill`, `args`, `params`, `item_id`, `cwd`, `trigger`, `harness`, `command`, `model`, `permission`, `policy`, `limit`, `mcp_servers`. Rendered unchanged. |
| `gate` | `file`, `timeout`, `hook_timeout`, `runtime`, `protocol`. It has no `env`: the top-level `env` owns it. |
| `vars` | `{ type, value }`. `type` is a `t.object`. `value` is typed as `Infer<type>`, so `tsc` checks its keys. |
| `env` | A literal list of secret names. |
| `data`, `cursor`, `prepared` | The gate's types, as in `gate()` (`gate.ts:244`). They need `.hooks()`. The render ignores them. |

The names `vars`, `env`, `data`, `cursor`, and `prepared` do not clash with a job field. The
job struct (`internal/job/job.go:20`) has `vars` and `gate.env` only. The render rejects a
declaration that has `gate.env`, with the message in the error table.

**The return value.** `job(decl)` returns an object with one method, `.hooks(h)`. Its other
keys are the job data. The `hooks` method is not enumerable, so `JSON.stringify` skips it.

- **In a render**, `.hooks(h)` returns the job data and runs nothing else. `job(decl)` with no
  `.hooks()` is also a valid default export. It is the form for a job whose gate is another
  file (`gate.file` names that file).
- **Outside a render**, `.hooks(h)` builds the gate with `gate()` from `data`, `cursor`,
  `prepared`, and `vars.type`. It adds the env list (see "The `env` object") and returns it. A
  gate run never reads policy from the value, and `job()` runs no helper
  (design, "`gate.file` and `job()` in a gate run"). Outside a render, `job(decl)` with no
  `.hooks()` is not a gate. `run.ts` then fails with its existing message at `run.ts:15`.

**How `job()` knows that it is in a render.** `run.ts` sets
`globalThis[Symbol.for("cue.render")] = { source }` in `render()` (`run.ts:30`), before it
imports the source. `source` is the absolute path. A module flag does not work: the source
imports `./.cue/gate.ts` from the jobs folder, and `run.ts` runs from the temp kit folder
(`render.go:131`). These are two module instances. A symbol on `globalThis` is shared. A source
that sets the symbol changes only its own render.

**The rendered job data.** In a render, `.hooks()` (or `job(decl)` with no hooks) returns:

1. the job fields of the declaration, in the order that they were written;
2. `vars` set to `vars.value`, when the declaration has `vars`;
3. `gate` set to the declaration's `gate` plus `env`, when `env` is not empty.

It leaves out `data`, `cursor`, `prepared`, `vars.type`, and the top-level `env`. The key order
matters: the render is compared to a fresh render, and the header holds the source hash.

**The `gate.file` rule.** A job with hooks needs `gate.file` to name the source itself, as the
design says (`gate.file` is `x.job.ts`, because `Validate` needs a `.ts` file, `job.go:590`).
`gate.file` is relative to the job's `cwd` (`GateFile`, `v2.go:233`), and the jobs folder is
not the `cwd`. `job()` cannot compute a path that holds on every machine. So the author writes
`gate.file`, and the render checks that its base name equals the base name of the source.
This keeps hooks and `gate.file` from naming two files. See open question 1.

### Typing (`gate.ts`)

```ts
type EnvList<E extends readonly string[]> = string extends E[number] ? never : E;
export function job<V, D, C = null, P = NoPrepared, const E extends readonly string[] = []>(
  decl: JobDecl<V, D, C, P, E>,
): JobSource<V, D, C, P, E>;
```

- `const E` makes `env: ["CUE_DEV_TOKEN"]` a literal tuple without `as const`. A list that
  is a plain `string[]` (a computed list) makes `E[number]` equal `string`, so the `EnvList`
  guard turns the parameter type into `never` and `tsc` fails. This is the "literal list" rule
  of the design. It holds in an editor or `tsc --noEmit` only.
- `policy.env` gets the same guard. It is a literal list in `JobDecl`'s `policy` type.
- The hook contexts are the contexts of `gate.ts:180-219` with `env` replaced:
  `Omit<Ctx, "env"> & { env: Record<E[number], string> }`. A read of `env.CUE_OTHER` is a type
  error. A helper type `WithEnv<Ctx, E>` does this once for each context.
- `Gate` (`gate.ts:231`) gets an optional field `env?: readonly string[]`. Gates that `gate()`
  builds do not set it, so they behave as before.

### The `env` object (`run()` in `gate.ts:342`)

When `g.env` is set and the caller passes no `tools.env`, `run()` wraps the object that
`envFrom` returns (`gate.ts:270`) in a `Proxy`. The wrapper:

- returns the value (or `undefined` when cue passed none) for a name in the list;
- throws for any other string key that a hook reads;
- returns `undefined` for a symbol key and for `then`, `toJSON`, and `constructor`, so that
  `await`, `JSON.stringify`, and a logger do not throw;
- has a `has` trap that tells the truth, so `"X" in env` does not throw.

A test that passes `tools.env` with a name outside the list also gets the wrapper. A test then
fails on the same typo as production.

This replaces the guards at `council.gate.ts:213` and `:247` for a gate that uses `job()`. A
hook still tests `!env.NAME` for a value that is unset, because a name in the list can have no
secret behind it (`config.yaml` has no source for it). `CheckVars` (`v2.go:347`) stays as the
backstop: it checks the job file's `vars` against the declared type at describe time.

### Errors

Each error names the source file (or the job, where the kit knows only that), the key, and what
to do. The render knows the source from the `cue.render` symbol.

| when | message (example) |
|---|---|
| render: a `vars.value` key not in `vars.type` | `x.job.ts: vars.rpeo: not declared; the declared keys are repo, stage. Fix the key in vars.value, or add it to vars.type.` |
| render: a `vars.value` that fails its type | `x.job.ts: vars.stage: expected a string, got 3. Fix the value in vars.value.` |
| render: a required var with no value | `x.job.ts: vars.stage: required, got nothing. Add it to vars.value.` |
| render: `gate.env` in the declaration | `x.job.ts: gate.env: set env at the top level of job(); the render writes gate.env from it.` |
| render: a bad env name | `x.job.ts: env: "cue-token" is not an environment variable name. Use letters, digits, and "_".` |
| render: `gate.file` missing or not the source | `x.job.ts: gate.file: a job with hooks needs gate.file to name this file, such as "~/.config/cue/jobs/x.job.ts".` |
| render: `data`, `cursor`, or `prepared` with no hooks | the render ignores them. No error. |
| hook: `env.CUE_OTHER` outside the list | `x.job.ts: env.CUE_OTHER: not in the env list of job() (CUE_DEV_TOKEN). Add it to env, then run cue job render.` |

The run-time `env` error names the source when `process.argv[2]` ends in `.job.ts`, and the job
name otherwise (`run()` has `req.job`).

The first four render errors reuse `Type.test` (`gate.ts:35`): `objectTest` already says
`<path>: not declared` and `<path>: required, got nothing`. The render adds the file name, the
declared keys, and the action.

### What fails when (no `tsc`)

cue runs no `tsc`. Node 22.18 strips types and does not check them.

| error | fails at | by what |
|---|---|---|
| `vars` key typo, wrong value type, missing required var | `cue job render` and `cue validate --render` | run-time check with `vars.type` |
| `gate.env` in the declaration, a bad env name | `cue job render` | run-time check |
| a bad job field or policy | `cue job render` | `job.LoadFile` and `ValidatePolicy`, as for YAML |
| a hand edit of `gate.env` in `x.yaml` | `cue validate --render` | the diff against a fresh render |
| a `vars` value in `x.yaml` that the gate type refuses | the first gate describe | `CheckVars` (`v2.go:347`), the backstop |
| `env.CUE_OTHER` in a hook | the editor or `tsc --noEmit`; else the first hook that reads it | `WithEnv` type; then the throwing `env` object |
| a computed `env` or `policy.env` list | the editor or `tsc --noEmit` only | the `EnvList` guard; at run time the list is data, and the rendered file shows it |

The design claims no more than this table.

### Header and kit version

- The header of a typed job file lists `.cue/gate.ts`, because the source imports it and the
  render collects every loaded module (`render.go:309`). A new `cue gate init` that changes the
  kit makes the job file stale until the next render. The warning text says: run
  `cue job render`. This is correct: the kit change can change the job data.
- `KIT` in `gate.ts:15` and `kit.Version` (`kit.go:13`) rise from 7 to 8. The first line of
  `gate.ts` says "kit 8". `MinVersion` stays at 4.

### The contrib example

Add `contrib/dev-cue/testdata/council-engineering.typed.job.ts`. It uses `job()` with no hooks
and renders to the same job as `contrib/dev-cue/council-engineering.yaml`.

- It declares `vars.type` with the nine vars of `council.gate.ts:70-80` and `vars.value` with
  the values of the YAML. It sets `env: ["CUE_DEV_TOKEN"]`, and `gate.file: "council.gate.ts"`.
- It has no hooks, because the council hooks stay in `council.gate.ts`. It shows `vars` and
  `env` typing and the render, not a self-contained gate. The self-contained form has its own
  fixture in `internal/gate/kit/testdata` (see Tests).
- The plain-data `council-engineering.job.ts` of slice 1 keeps its name and content.
  `render_test.go:101` and `contrib/dev-cue/README.md:451` use it. The new file has its own
  test.
- The example imports `./.cue/gate.ts`. The testdata folder has no `.cue` folder, so the Go test
  writes `kit.Files()` to `<jobs dir>/.cue/`, as `cue gate init` does. `test/ci.sh:82` looks
  only two levels under `contrib/`, so CI does not render testdata sources.

### Docs

- `README.md` ("A job source in TypeScript", `README.md:267`): add the typed form with the
  example above, the `vars` and `env` rules, and the "what fails when" table in short form.
- `contrib/dev-cue/README.md` ("A job source", `:449`): add the typed example, and the steps
  `cue gate init` in the folder, then `cue job render`.
- `AGENTS.md` (kit row): kit 8, and `job()`.
- `docs/design.md` (job source section, `:292`): one paragraph on `job()` and the env object.
- Do not document a handover field. Add that when CUE-16 lands.

## Security

The change adds no new reach to the daemon, the guard, or the policy. What it changes:

- **A job source can now hold hooks.** The hooks run outside any grant, as every gate file does
  today. The render still runs under the permission grant with a clean environment. In a
  render, `.hooks(h)` never calls a hook. This is the new rule to test: a hook that throws or
  writes a file must not run during a render.
- **The env object narrows secrets.** A hook that reads a name outside `gate.env` throws.
  Before, `envFrom` returned only the names in the request, so the value was `undefined`. This
  moves the failure earlier and names the key. It grants no secret.
- **`gate.env` comes from `env`.** The list is rendered into the committed job file, so a reviewer
  sees each secret name in the PR. A computed list is allowed in the data, and the rendered
  file shows it.
- **`cue.render` symbol.** A hostile source can set it. It changes only that render's output,
  which `ValidatePolicy` and the double render check.

`internal/guard/attacks_test.go` does not change: a render is not an agent tool call.

Attack inputs for the new tests (`internal/gate/kit/testdata`, `internal/gate/render_attacks_test.go`):

- a source whose hook writes a file or spawns a process: the render does not call it;
- a source whose `job()` call reads `process.env.CUE_DEV_TOKEN` into `vars.value`: gets
  `undefined`, as in slice 1, and the `vars.type` check fails for a required var;
- a declaration with `gate.env: ["ANTHROPIC_API_KEY"]` next to a top-level `env`: refused;
- `env: ["a b"]` and `env: ["X=1"]`: refused;
- a hook that reads `env.ANTHROPIC_API_KEY` or `env.PATH`: throws, with the key in the message;
- a hook that does `Object.keys(env)`, `JSON.stringify(env)`, or `"X" in env`: does not throw
  and does not leak a name outside the list;
- a `vars.value` with the keys `__proto__` or `constructor`: refused as "not declared" by
  `objectTest` (`gate.ts:82`), with no change to any prototype;
- a source that sets `Symbol.for("cue.render")` itself in a gate run: the effect stays in that
  source's own process, which runs its own hooks anyway; the test shows no policy is read;
- a source with `gate.file` that names another file while it holds hooks: refused.

## Tests

- `internal/gate/kit/testdata/job.test.ts` (new, `node --test`, run through `kit_test.go`):
  - a render of a `job()` source with hooks prints the job data, with `vars`, `gate.env`, and
    no `data`, `cursor`, `prepared`, or `hooks` key;
  - a render never calls a hook;
  - outside a render, `.hooks()` returns a gate with `types` and `describe()`, and `run()` runs
    its hooks with `vars` typed and checked;
  - a `vars.value` typo, a wrong type, and a missing var each fail with the file name, the
    key, and the action in the message;
  - the `env` object: a listed name returns its value; an unlisted name throws; symbol keys,
    `then`, `JSON.stringify`, and `in` do not throw; `tools.env` from a test is wrapped too;
  - `gate.env` in the declaration, a bad name, and a `gate.file` that is not the source fail;
  - `job(decl)` with no hooks renders, and is not a gate outside a render;
  - the render of two passes is equal (the determinism check holds for `job()`).
- `internal/gate/kit/testdata/job.types.ts` and a Go test `TestJobTypesFailTsc` (new): a type
  check of a fixture with `env.CUE_OTHER` and a `string[]` env list. The test runs `tsc` only
  when `tsc` is on `PATH`, and skips otherwise. cue itself never runs `tsc`. (Open question 3.)
- `internal/gate/kit/kit_test.go:12`: `Version` is 8 and the TypeScript `KIT` is 8.
- `internal/gate/render_test.go`: `TestContribTypedJobSourceRendersToItsYAMLTwin` writes the
  example and `kit.Files()` to a temp jobs folder, renders it, and compares it with
  `contrib/dev-cue/council-engineering.yaml` through `job.LoadFile`, as `render_test.go:99`
  does. A second test renders a source with hooks and checks that the header lists
  `.cue/gate.ts` and the source, and that `job.SourceChanged` reports a changed kit file.
- `internal/gate/render_attacks_test.go`: the attack inputs above that need a render.
- `internal/gate/v2_test.go` (or `node_test.go`): a gate file built with `job().hooks()` runs
  through `Describe` and a hook, and `CheckVars` accepts the rendered job's `vars`.
- `internal/cli`: `cue job render` on a typed source writes the file; a `vars` typo prints the
  error with the source name and writes nothing, and the old `x.yaml` stays.

## Open questions

1. **`gate.file` for a job with hooks.** This spec makes the author write `gate.file` and checks
   its base name. Another option: `job()` fills it from the source path, as an absolute path.
   That path differs between machines, so a CI render and a local render differ and
   `cue validate --render` fails. Suggestion: keep the explicit field.
2. **Two calls, not one.** The task says one call holds the hooks. This spec uses
   `job(decl).hooks(h)` so that TypeScript can type the hooks. Suggestion: accept.
3. **A `tsc` test.** The type-level promises (the `env` literal list and `env.CUE_OTHER`) have a
   test only where `tsc` is installed. Suggestion: accept the skip. CI has no TypeScript
   dependency and this spec adds none.
