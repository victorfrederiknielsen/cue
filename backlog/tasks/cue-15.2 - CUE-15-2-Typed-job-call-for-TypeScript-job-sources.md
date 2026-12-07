---
id: CUE-15.2
title: 'CUE-15.2: Typed job() call for TypeScript job sources'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: [CUE-15]
---

## Description

Slice 2 of CUE-15: Write a job and its gate in one TypeScript file. The approved documents are `docs/specs/cue-15/` and `docs/specs/cue-15.md`. Build on the code of the slices before this one, as it landed on main.

This slice follows the render and load rule of CUE-15. It covers sections 2 ("Types and
mismatch checking", "Computed policy") and 8 (slice 2) of `docs/specs/cue-15/engineering.md`.

Add `job({ ... })` to the gate kit (`internal/gate/kit`), next to `gate.ts`. One call holds the
trigger, the policy, typed `vars`, a typed `env` list, and the gate hooks. It reuses `t` and
`Infer` (`gate.ts:64`, `gate.ts:97`). In a render, `job()` returns the job data. Outside a
render, it returns the hooks and runs nothing else. A gate run never reads policy from it.

`vars` is declared once as a `t.object`, with its values in the same call. Hooks get `vars`
typed from it. The render checks the keys at run time with the same declaration, so a typo
fails `cue job render` with no `tsc`. `env` is a literal `as const` list, for example
`env: ["CUE_DEV_TOKEN"]`. The render writes it to `gate.env`. The hook context `env` is typed
from the list. At run time, the kit passes hooks an `env` object that throws on a key outside
the list. This replaces the hand-written guards in `contrib/dev-cue/council.gate.ts`. `CheckVars`
(`internal/gate/v2.go:342`) stays as the backstop. `env` and `policy.env` must be literal lists,
so a reviewer sees each secret name. Errors name the source file and the key, and say what to
do. cue runs no `tsc` and adds no TypeScript dependency, so the spec states which errors fail
before a run and which fail only in an editor or at first run.

Turn the `council-engineering` fixture of slice 1 into a `job()` example that renders to the
same job as `contrib/dev-cue/council-engineering.yaml`. Update `README.md` and
`contrib/dev-cue/README.md` with the typed form. `job()` takes a handover field only after
CUE-16 adds it to the schema, and renders it unchanged.
