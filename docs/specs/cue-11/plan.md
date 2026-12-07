---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-11: Start gate checks when a repository changes

## Why this size
- **state**: the task adds a trigger kind to the gate protocol and new columns to `gate_checks` (duration, trigger kind). This changes the store schema and the upgrade path.
- **reach** does not apply: the watch is cue's own daemon code, not a run. The token question is a design detail inside the engineering stage, not a change to the guard or the sandbox.
- **platform**, **journey**, and **product** do not apply: the goal, the users, and the success measure (a merge starts the next stage in about 20 seconds) are stated in the task.
- Exactly one reason gives one stage: `engineering`.

## engineering
- Personas: go-engineer, operator, maintainer, security (as the owner of the watch token and its egress)
- Focus:
  - What does a job declare to watch, and which watches do jobs share?
  - Where does the watch token come from: a new secret or the job's own?
  - What does the gate get: a new `watch` trigger kind, or an `interval` trigger made due early?
  - Is the GitHub webhook path in this task or left for later, and how does the design leave room for it?
  - Which columns does `gate_checks` need, and how does an old store upgrade?
- Scores:
  - fits-code: the design follows the existing scheduler, gate, and store packages. 10: each change names its file, and no new package is needed.
  - upgrade: an existing store and job file keep working. 10: old job files run unchanged and the migration needs no manual step.
  - backstop: no change is lost when the watch fails. 10: the `every` sweep covers a missed change, a sleep, and a rate limit, and a test proves it.
  - rate-safety: the watch stays inside the GitHub rate limit. 10: the design states the call count per interval, and a burst of changes cannot cause a check storm.
  - measurability: polling and the watch can be compared. 10: the store records duration, trigger kind, and change-to-run time.

## spec
The spec must cover:
- the job file syntax for a watch, with an example for each of the six dev-cue jobs;
- the shared watcher: `git ls-remote` for branch heads, ETag calls for PRs, check runs, and reviews;
- the new trigger kind and what the gate receives;
- the `gate_checks` migration and the new measurements;
- the rate limits and the burst rule;
- the docs to change: `docs/design.md` (Triggers and webhooks), `README.md`, and `AGENTS.md`.

Split the work into two slices: (1) measurement columns, which give the baseline; (2) the watcher and the trigger kind. A webhook slice comes later if the engineering design says so.
