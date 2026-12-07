# cue init council: brief

cue is a local Go daemon that starts agent skills (Claude Code) on events. A **job** (YAML in
`~/.config/cue/jobs/`) has a trigger (`every`, `cron`, webhook, manual), a **gate** that
reports work **items**, a **skill** that a run executes per item, a **policy** that the guard
enforces on every tool call, and limits. Every new job starts paused. Read `README.md` first,
then the sections of `docs/design.md` that your angle needs. A real job is
`contrib/dev-listen/listen-team-review.yaml` with its gate `listen.gate.ts` and its skill in
`contrib/dev-listen/skills/`.

## The topic

Design an **init process that sets up automation for a GitHub repository**. A user points cue
at a repository. An LLM audits the repository and suggests skills and jobs for the tasks that
are worth triggering on it. The audit covers the path from ideation to production, as far as
the repository has one: ideas and issues, specs, pull requests, CI, releases, deployments, and
operations. A monorepo can hold many services, each with its own build and deployment path.
The user selects which suggested jobs to create.

Today `cue init <name>` writes one commented job file by hand, and `cue gate init` writes a
TypeScript gate. Nothing reads a repository.

## Sample repositories (read-only)

- **Main sample:** `~/Documents/setplanner` (Mixpoint). A Vite and React
  PWA, plus three Cloudflare Workers (`server/`, `admin/`, `site/`, each with a
  `wrangler.jsonc`), D1 migrations in `server/migrations`, a design doc per feature in
  `docs/design/`, a `CLAUDE.md`, and no GitHub Actions. One person builds it.
- `~/Documents/cue`: a single Go binary.
- Any repository in `~/Documents/acmecorp/`, for example `mono`: a
  monorepo with many services, 19 GitHub workflows, `deployments/`, database migrations,
  Temporal workers, and `AGENTS.md`.

Use them to test your ideas. Read them; never change them. Do not read `.env` files or
`fixtures/private`.

## The council

- **Priya, delivery lifecycle engineer.** Maps the path from idea to production: issues and
  specs, pull requests, CI, release, deployment, and operations. In a monorepo, the path of
  each deployable unit. Wants the audit to find the real gaps and hand-offs on that path,
  not a generic list.
- **Kenji, the auditing agent.** He is the LLM that runs the audit. He wants a procedure that
  he can follow without guessing, findings with evidence, and an output that cue can check
  and turn into jobs. Each round he runs his procedure by hand on the sample repositories and
  reports where he hesitated.
- **Ada, security and containment.** The guard, egress, secrets, and least privilege. Each
  suggested job gets the narrowest policy. Nothing changes production without a human. The
  audit itself runs contained, and repository content is untrusted input (prompt injection
  in a README or an issue).
- **Mara, the developer who selects.** The user's flow: how the suggestions appear, how to
  understand each one (what it does, when it fires, what it may touch, what it costs), how to
  select and edit before cue creates anything, and how to run init again later when the
  repository changes. Keeps the TUI council's rules (see the README).
- **Rosa, cue maintainer and operator.** Fit with cue's concepts and code (`cue init`, gates,
  the gate kit, skills, `cue validate`, paused by default), the cost to build in Go, the cost
  per day to run the suggested jobs, testability, and no new dependencies without a reason.

## Scores

Score each design from 1 to 10 in each category. The audience is a developer or a small team
that uses cue to automate their GitHub repository.

| Key | Category | A 10 means |
|---|---|---|
| `coverage` | Lifecycle coverage | It finds the automation worth having from ideation to production, for each deployable unit of a monorepo. |
| `quality` | Suggestion quality | Every suggestion rests on evidence in the repository, fits it, and has a sensible trigger, gate, and skill. Few false positives. |
| `control` | User control | The user understands, previews, selects, and edits each suggestion. Nothing is created or runs without consent. |
| `safety` | Safety | Least-privilege policies, no secrets in runs, a human before production effects, an audit that resists hostile repository content. |
| `cost` | Build and run cost | It fits cue's model and code, is cheap to build and maintain, and the suggested jobs are cheap to run. |

## Process

`council/init/process.md` has the meetings, the word limits, the vote format, and the files.
Three iterations.

## Files

The council folder is `~/Documents/cue-council-init/council/init/`.
Write only your own file for the current meeting, under `reports/`. Do not change any other
file. Do not touch the installed daemon, `~/.config/cue`, or `~/.local/state/cue`. Do not
start Claude Code or make network calls.

Write in plain language: short sentences, active voice, one term per concept.
