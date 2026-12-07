# Meeting 0, Frame: Ada (security and containment)

## The problem

An LLM reads a whole repository and then writes policies that other runs execute unattended. The audit reads untrusted text next to live credentials, and one generous suggested policy turns a review job into a production deploy.

## Who has it

- The developer who cannot judge each policy line.
- The production systems behind the repo. Setplanner deploys by hand with `server/scripts/deploy.sh` (`wrangler d1 migrations apply DB --remote --env production`, `wrangler deploy`); its CLAUDE.md says "A deploy is the user's go-ahead only." Mono reaches production through `workflow_dispatch` workflows that hold `secrets.GITOPS_KEY` (`.github/workflows/db-migrate.yml`, `ci-merge.yaml`).

## A good outcome

- The audit runs as a cue job with a read-only policy: no egress, no secrets, writes only to its output folder.
- Each suggested policy is the narrowest that works, and shows what it still refuses.
- No suggested job changes production. A production effect becomes an item that waits for a human.
- cue, not the LLM, checks every policy before it is written.

## Gaps I found

- `server/.dev.vars` holds `AUTH_SECRET` (CLAUDE.md line 47). `AlwaysDeniedPaths` in `internal/job/policy.go` does not cover `.dev.vars`, `.wrangler/`, or `~/Library/Preferences/.wrangler` (the wrangler login).
- `egressCommands` does not list `wrangler`, `npx`, `npm run`, `gh workflow run`, or `gh run rerun`. A policy that allows `npx` reaches `npx wrangler deploy`.

## Out of scope

General guard hardening, secrets in CI, and cloud-side permissions.

## Questions

1. Who writes the policy: the LLM, or cue from fixed templates with each grant tied to evidence?
2. Which commands are production effects in each repository, and how do they reach the deny list?
3. How does the audit read hostile content (README, issues, `CLAUDE.md`) without that content choosing its own policy, hosts, or secrets?
