// The job source of contrib/dev-cue/council-engineering.yaml, written with job(). The Go test
// TestContribTypedJobSourceRendersToItsYAMLTwin renders it and compares the result with the
// YAML twin. To try it: run `cue gate init` in the folder of the source, then `cue job render`.
//
// It has no hooks, because the council hooks stay in council.gate.ts. It shows the typed vars
// and the render. It has no env list: the lifecycle lists the secret CUE_DEV_TOKEN. A job with hooks adds `.hooks({ check, ... })` to the call.
import { job, t } from "./.cue/gate.ts";

export default job({
  version: 1,
  skill: "dev-council",
  model: "opus",
  // vars.type names each var of council.gate.ts. cue job render checks vars.value against it.
  // Like the twin, this job has no repo, clone, branch, cwd, or app_id: the lifecycle
  // dev-cue.lifecycle.yaml shares them, so the type lists them as optional.
  vars: {
    type: t.object({
      repo: t.string().optional(),
      clone: t.string().optional(),
      branch: t.string().optional(),
      remote: t.string().optional(),
      from: t.string().optional(),
      stage: t.string(),
      prototype: t.boolean().optional(),
      app_id: t.string().optional(),
      max_revisions: t.integer().optional(),
    }),
    value: {
      stage: "engineering",
      max_revisions: 10,
    },
  },
  trigger: {
    every: "30m",
    webhook: {
      secret: "github-hook",
      signature: "github",
      events: ["push", "pull_request", "pull_request_review"],
    },
  },
  gate: {
    file: "council.gate.ts",
    timeout: "1m",
    hook_timeout: "5m",
  },
  harness: "claude-code",
  permission: "auto",
  policy: {
    read: ["~/.local/share/cue-dev/**"],
    commands: ["cd", "ls", "cat", "head", "tail", "wc", "grep", "git log", "git show", "git diff", "git grep", "git ls-files", "git rev-parse"],
    skills: ["dev-council"],
    agents: ["general-purpose"],
    spike: { timeout: "5m", max: 3 },
  },
  limit: {
    timeout: "90m",
    max_cost: 150.0,
    daily_cost: 400.0,
  },
});
