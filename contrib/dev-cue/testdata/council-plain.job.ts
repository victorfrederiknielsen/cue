// The job source of contrib/dev-cue/council-plain.yaml, as plain data. The Go test
// TestContribPlainJobSourceRendersToItsYAMLTwin renders it and compares the result with the
// YAML twin. Like the twin, it sets repo, clone, branch, and cwd itself, because the job is
// not a stage of dev-cue.lifecycle.yaml.
export default {
  version: 1,
  skill: "plain-engineering",
  model: "opus",
  vars: {
    sample: ["CUE-11", "CUE-15", "CUE-18"],
    repo: "victorfrederiknielsen/cue",
    clone: "~/.local/share/cue-dev/cue",
    branch: "main",
  },
  cwd: "~/.local/share/cue-dev",
  trigger: {
    every: "24h",
  },
  gate: {
    file: "plain.gate.ts",
    timeout: "1m",
    hook_timeout: "5m",
    env: ["CUE_DEV_TOKEN"],
  },
  harness: "claude-code",
  permission: "auto",
  policy: {
    read: ["~/.local/share/cue-dev/**"],
    commands: ["cd", "ls", "cat", "head", "tail", "wc", "grep", "git log", "git show", "git diff", "git grep", "git ls-files", "git rev-parse"],
    skills: ["plain-engineering"],
    spike: { timeout: "5m", max: 3 },
  },
  limit: {
    max_runs: 1,
    max_items: 1,
    max_attempts: 2,
    timeout: "90m",
    max_cost: 30.0,
    daily_cost: 100.0,
  },
};
