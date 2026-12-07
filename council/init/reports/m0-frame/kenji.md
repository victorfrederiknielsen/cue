# Kenji: frame

## The problem

A user who wants cue to automate a repository must write each job by hand: trigger, gate, skill, policy, and limits (see `contrib/dev-listen/listen-team-review.yaml`). Nothing reads the repository, and I, the auditor, have no procedure, no evidence rules, and no output format that cue can check.

## Who has it

A developer or small team with a GitHub repository. Also me. I hesitated here:

- setplanner has three `wrangler.jsonc`, but `server/` serves the app, and `admin/` reads `../server/migrations`. Three deployable units, or two?
- It has no CI. Ideas live in `docs/design/*.md`, not in issues. Only 5 of 246 commits are merges. Offline, I cannot tell if issues or PRs exist.
- `CLAUDE.md`, `site/README.md`, and `admin/README.md` say "deploy only with the user's go-ahead". `.hive/config.toml` and `.claude/scheduled_tasks.lock` show automation that already exists.
- In mono, `.claude/worktrees/*` copies the tree, and the deploy step leaves the repository.

## A good outcome

A fixed procedure. Each suggestion cites its evidence (path and line) and is a draft job, with a gate and a skill, that passes `cue validate` and starts paused. A suggestion without evidence is dropped.

## Out of scope

- Jobs that deploy or migrate production without a human.
- Changes to the repository during the audit.
- Reading `.env*`, `.dev.vars`, or `fixtures/private`.
- Hosts other than GitHub.

## Questions the design must answer

1. What may the audit read: local files only, or also `gh` (issues, PRs, workflow runs)? What does it skip?
2. What evidence makes a finding a job, and how do I name a deployable unit when folders and Workers do not match?
3. What does the audit emit for cue to check: full job YAML, or a typed template that cue fills? What happens when a skill does not exist yet?
