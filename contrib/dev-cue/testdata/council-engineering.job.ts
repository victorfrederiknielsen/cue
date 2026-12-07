// The job source of contrib/dev-cue/council-engineering.yaml, as plain data. The Go test
// TestContribJobSourceRendersToItsYAMLTwin renders it and compares the result with the
// YAML twin. Run `cue job render` on it to try the job source form. Like the twin, it has no
// repo, clone, branch, cwd, app_id, or run limits: the lifecycle dev-cue.lifecycle.yaml shares them.
export default {
  version: 1,
  skill: "dev-council",
  model: "opus",
  vars: {
    stage: "engineering",
    max_revisions: 10,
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
};
