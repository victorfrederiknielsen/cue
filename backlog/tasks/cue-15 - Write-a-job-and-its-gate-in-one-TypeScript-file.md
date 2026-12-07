---
id: CUE-15
title: 'Write a job and its gate in one TypeScript file'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: []
---

## Description

A job is two files today: a YAML job file and, for a gate, a TypeScript gate file that the
job names in `gate.file`. The two files share facts that nothing checks across them:

- The gate reads `vars` from the job file by name, and a typo shows only when the gate runs.
- The gate's `env` list in YAML must match the secrets that the gate code reads.
- The policy, the trigger, and the gate's hooks describe one flow, but you read them in
  two places.

Explore a TypeScript form of the job file that can hold the job and its gate together, so
that one file is the whole job and the type checker catches a mismatch. For example, a
`job({ ... })` call that takes the trigger, the policy, typed `vars`, and the gate hooks,
with `vars` typed from the declaration.

The YAML form stays. The TypeScript form is optional, for a person who wants the job
collocated and typed.

Questions to answer before a spec:

- How the daemon reads a TypeScript job file without running untrusted code at load time:
  for example, run it once in the gate kit's sandbox and read a JSON job file from its
  output. `cue validate` and `schema/job.v1.json` must still apply to that output.
- How a job file in TypeScript shares code with other jobs, as `contrib/dev-cue/lib.ts`
  does for gates today.
- How the guard and the policy stay readable to a reviewer when a policy can be computed.
- Whether a typed job file is also the source for a graph of jobs, gates, and handovers
  (see CUE-16). Decide here what the file must declare so that a graph can be drawn from it
  without running the job.
