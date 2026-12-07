# The problem (ratified)

## Statement

A developer who wants cue to automate a GitHub repository must write each job by hand
(trigger, gate, skill, policy, limits), and `cue init` writes one fixed template that never
reads the repository (`internal/cli/cli.go`, `exampleJob`). Nothing finds the hand-offs on
the repository's path from idea to production where a job saves real work, and nothing
shows what each job would do, touch, and cost before the user commits to it.

## Who has it

- **A solo owner** (the main case). Setplanner has one author, nearly every commit goes
  straight to `main`, and there is no `.github/`. Ideas live in `docs/design/*.md`. Three
  Workers (`server/`, `admin/`, `site/`) deploy by hand, and `server/scripts/deploy.sh`
  also applies D1 migrations to production. `CLAUDE.md` says a deploy is the user's
  go-ahead only. Automation already exists outside cue (`.hive/config.toml`).
- **A small team on a monorepo.** Mono has 19 workflows, 7 `db-migrate-*` workflows that
  run by hand, a service map in `config.yaml`, and a deploy step outside the repository.
- **The auditing agent.** It has no procedure, no rules for evidence, and no output that
  cue can check.

## Outcomes

1. The audit draws the path of each deployable unit and marks each hand-off as automated,
   manual, or missing. Each step cites a file and a line. Where it cannot see a step, it
   says so and does not guess.
2. It suggests a job only at a hand-off where a job saves real work, and only with evidence.
   Each suggestion names its deployable unit and the hand-off it serves (from step, to
   step). cue checks that each cited path and line exists and holds the quoted text, and
   drops a suggestion whose citation fails. No suggestion duplicates automation that
   already exists (workflows, `.hive/config.toml`, Claude scheduled tasks); the audit
   reports that automation instead. *(Priya, Kenji, Ada)*
3. Each suggestion shows what it does, when it fires, what it may touch, its runs and cost
   per day, and its evidence. The user judges one suggestion in under 30 seconds. Runs and
   cost per day come from the repository's event rate times a run's start-up cost (30k to
   50k tokens), and init warns when the selected jobs together pass the configured
   `daily_cost`. The suggestions appear grouped by deployable unit, and the screen keeps the
   TUI rules in the README. *(Rosa, Mara)*
4. The user selects, edits, or declines each suggestion before cue writes a file. cue writes
   only the selected jobs. Each job passes `cue validate`, each gate file passes the kit's
   `--describe` type check, and each job starts paused. The user can quit at any point; cue
   then writes nothing, and the audit result stays, so the user can select later without a
   second audit. *(Rosa, Mara)*
5. The audit runs contained: read-only, no secrets, no egress, writes only to its output
   folder. Repository content is untrusted input and never chooses its own policy, hosts,
   or secrets.
6. cue, not the LLM, checks every policy before it writes it. Each policy is the narrowest
   that works. No suggested job changes production. A job may prepare a production step as
   an item (for example, migration `0006` merged and not applied, with the command); only a
   human runs it. Each suggestion lists the production commands that its policy still
   refuses, and a test proves the refusal. *(Priya, Ada)*
7. A second init shows only what changed, never repeats a declined suggestion, and never
   overwrites a hand edit.
8. It builds on cue as it is: the gate kit, skills, `cue validate`, and no new Go
   dependency. A test runs the flow on a fixture repository without model calls. The audit
   is one run with its own `max_cost`, and init shows that cost before the audit starts.
   *(Rosa)*

## Out of scope

- Jobs that deploy, migrate a production database, or merge without a human.
- Building CI for a repository that has none (the audit may report the gap).
- Systems outside the repository (Kargo, Cloudflare, trackers other than GitHub), new
  trigger kinds, a GitHub App, hosting, and shared job files.
- Auto-resume of created jobs. Changes to the repository during the audit.
- General guard hardening, except where the audit or a suggested job needs a new
  always-denied path or egress command (`.dev.vars`, `.wrangler/`, the wrangler login,
  `wrangler`, `npx`, `gh workflow run`). *(Ada)*

## Open questions

1. **Reach.** What may the audit read: local files only, or also `gh` (issues, PRs,
   workflow runs)? What does it always skip (`.env*`, `.dev.vars`, private fixtures), and
   how does it skip copies of the tree (`.claude/worktrees/*`, `node_modules`, `dist`) that
   would count one piece of evidence many times? *(Kenji)*
2. **Units.** How does the audit find the deployable units, the path of each, and the
   resources the units share (`admin/` binds the production D1 of `server/` and reads
   `../server/migrations`), when the evidence is a script (setplanner) or a service map
   plus workflows (mono)? *(Priya)*
3. **Gates.** How does a hand-off become a gate with items: what does it watch (a branch, a
   label, a file, a workflow run)? Does the LLM write gate code, or fill parameters of known
   gate templates? A gate runs outside the sandbox, so generated gate code is untrusted.
4. **Policy.** Who writes the policy: the LLM, or cue from fixed templates with each grant
   tied to evidence? Which commands are production effects (`wrangler deploy`,
   `gh workflow run`, `npx`), and how do they reach the deny list?
5. **Output.** What does the audit emit for cue to check: full job YAML, or a typed
   suggestion that cue turns into YAML? What happens when a needed skill does not exist?
6. **Where it runs.** Is the audit an ordinary cue run under a read-only policy, or a new
   path?
7. **Selection.** Which fields does a suggestion show, in what order? Does editing happen in
   the TUI, in `$EDITOR` on a draft, or both, and how does a bad edit fail?
8. **Again.** How does a second init match a suggestion to an existing job, where does it
   remember a "no", and how does it notice a stale clone?
