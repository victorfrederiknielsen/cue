# Priya: problem frame

## The problem

A repository shows only part of its path from idea to production, and each repository has a different path. A generic list of jobs ("review PRs", "triage issues") misses the real hand-offs, where work waits or breaks between one step and the next.

## Who has it

- A solo developer with no CI. Setplanner has no `.github/`. Ideas start as a design doc per feature (`docs/design/*.md`) and become `feat/*` branches. One script builds, applies D1 migrations, and deploys (`server/scripts/deploy.sh`). "A deploy is the user's go-ahead only" (`CLAUDE.md:21`). Three Workers (`server/`, `admin/`, `site/`) each deploy separately.
- A team with a monorepo. In mono, `config.yaml` maps 26 service roots to Kargo warehouses. `ci-merge.yaml` finds the changed services from PR labels. Seven `db-migrate*.yml` workflows run only by hand. The deploy itself happens in Kargo, outside the repository.

## A good outcome

- The audit draws the path for each deployable unit, with evidence: a file and a line for each step.
- It marks each hand-off as automated, manual, or missing. Example: a migration in `server/migrations/` that is merged but not applied.
- It suggests jobs only at hand-offs where a job saves real work. Each job stops before production and asks a human.
- When it cannot see a step (the Kargo deploy), it says so. It does not guess.

## Out of scope

- Jobs that deploy, migrate a production database, or merge without a human.
- Building CI for a repository that has none. The audit can suggest it as an item, not do it.
- Systems outside the repository: Kargo, Cloudflare, and the issue tracker beyond GitHub.

## Questions the design must answer

1. How does the audit find the deployable units and the path of each, when the evidence is a script (setplanner) or a config map plus workflows (mono)?
2. How does a hand-off become a gate with items? What does the gate watch: a branch, a label, a file, or a workflow run?
3. How does init again detect a changed path (a new service, a new workflow) without repeating suggestions the user already refused?
