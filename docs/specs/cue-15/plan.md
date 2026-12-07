---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-15: Write a job and its gate in one TypeScript file

## Why this size
One reason applies: **reach**. The daemon must read a TypeScript job file, and that means running code at load time. The design decides where that code runs, what it can reach, and how a computed policy stays reviewable. No other reason applies. The stored state does not change, because the output is the same JSON job file that `cue validate` and `schema/job.v1.json` check today. The task adds no platform and no multi-screen journey. The task answers the product question: the TypeScript form is optional, and the YAML form stays.

## engineering
- Personas: security, go-engineer, maintainer, user (as a person who writes jobs and gates)
- Focus:
  - Where the file runs once, and with what access, so that load time runs no untrusted code in the daemon.
  - How `job({ ... })` output becomes a JSON job file that `cue validate` and `schema/job.v1.json` accept, with typed `vars` and `gate.env`.
  - How jobs share code, as `contrib/dev-cue/lib.ts` does for gates, without a hidden import that changes the policy.
  - How a reviewer reads a computed policy: a rendered JSON form in the PR, or a rule against computing it.
  - What the file must declare statically (trigger, gates, handovers) so that CUE-16 can draw a graph without running the job.
- Scores:
  - load-containment: the daemon runs no job code at load time. 10: the file runs only in the gate kit's sandbox, and the daemon reads JSON.
  - policy-reviewability: a reviewer sees the final policy. 10: the PR shows the rendered policy, and a computed policy cannot hide a widened reach.
  - mismatch-catching: the type checker finds the errors that the task lists. 10: a `vars` typo or a `gate.env` mismatch fails `tsc` and `cue validate`, not a run.
  - yaml-parity: the YAML form and the TypeScript form give the same job. 10: both pass the same schema and checks, and YAML needs no change.
  - graph-readiness: CUE-16 can draw the graph from the file. 10: the graph needs only the rendered JSON, with no run.

## spec
The spec must give the load path, the `job()` API with its types, the rendered JSON form and its check by `cue validate`, the sharing rule, and the data that CUE-16 reads. Do not split the work into slices unless the load path and the typed API are separate enough to merge on their own.
