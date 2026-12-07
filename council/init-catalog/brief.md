# cue init catalogue council: brief

cue is a local daemon that starts Claude Code skills on events. A **job** (YAML) has a
trigger, a **gate** that reports work **items**, a **skill**, and a **policy** that the
guard enforces on every tool call. Read `README.md` first ("Suggest jobs for a repository",
"Containment", "The TUI"), then `docs/design.md`, section "cue init: suggest jobs for a
repository".

`cue init <folder>` exists on this branch. It snapshots a repository, runs one contained
audit, and checks the findings (units, the eight steps `idea spec code check merge release
deploy operate` with a state each, shared resources, sources, existing automation,
suggestions, ideas). The audit writes them as NDJSON, one record per line, while it runs.
`--show`, `--select`, `--decline`, and `--reset` act on the suggestions. Read these files:

- `internal/initaudit/recipes.go`: the recipe type and the two recipes today
  (`migration-pending`, `release-brief`). The LLM picks recipes and fills typed parameters;
  Go checks them and renders each job.
- `internal/initaudit/assets/`: the audit skill, the gates, and the recipe skills.
- `internal/initaudit/render.go`: how a recipe becomes a job, a gate, and a skill, and how
  the guard proves each refusal before cue writes a file.
- `internal/cli/initcmd.go` (`printAudit`) and `internal/cli/initselect.go`: the plain-text
  experience today.
- `council/init/reports/i3-result.md`: the first council's design and what it left open.
- `internal/tui/view.go`, `internal/tui/tui.go`, and `council/brief.md`: the TUI and the TUI
  council's rules.
- `contrib/dev-listen/listen-team-review.yaml`: a real job with egress through `gh` and a
  Slack MCP tool, which shows how a job may write to an outside service.

## The topic

Design three things that fit together:

1. **A catalogue of recipes for different types of repositories.** For example: a
   serverless app (Cloudflare Workers, like setplanner), a Go CLI (like cue), a monorepo of
   services (like acmecorp/mono), a library, and a docs site. Which recipes, which
   parameters, which hand-off each serves, and how the audit recognises the type.
2. **Upstream suggestions:** the path before code. Ideas and issues (GitHub Issues,
   Linear), specs and design docs, tickets, and pull requests. Which jobs help there, and
   how a job reads or writes a tracker safely: ticket text is untrusted input, and a write
   reaches other people.
3. **The init process as a visual experience with great UX.** The TUI Init screen; a
   timeline per unit from idea to production that fills in live from the NDJSON findings;
   show, select, decline, and reset. It keeps the TUI council's rules (README, "The TUI"):
   one meaning per key, glyph, and colour; only valid keys in the key bar; the detail block
   at the bottom; no line wider than the screen. Prove each screen with an ASCII mockup at
   100x30 and at 80x24.

Out of scope unless a member argues for it: deploys or merges without a human, a web UI,
and harnesses other than Claude Code.

## Sample material (read-only)

- **Main sample:** `~/Documents/setplanner`: a Vite PWA and three
  Cloudflare Workers, with D1 migrations, a design doc per feature in `docs/design/`, and
  no CI.
- `~/Documents/cue-init`: cue itself, a Go CLI and daemon (this branch).
- `~/Documents/acmecorp/`: real repositories. `mono` is a monorepo with
  many services and 19 workflows; there are also libraries, docs sites (`gitbook`,
  `docs.labs.example.com`), and infrastructure repositories.

Never read `.env` files, `.dev.vars`, or `fixtures/private`.

## The council

- **Tomas, recipe curator.** Wants the smallest catalogue that serves every repository
  type from idea to production. Each recipe must be cheap to build, testable without a
  model, and clear in one sentence. He maps each sample to the recipes it would get.
- **Lena, upstream and trackers.** Owns the path before code: ideas, specs, issues, Linear
  tickets, and pull requests, and how they link. Wants jobs that keep tickets and code in
  step, and knows how GitHub and Linear are reached (`gh`, MCP tools).
- **Mara, init experience.** Owns the TUI: what the user sees from `cue init` to a written
  job, how the timeline fills in live, and how show, select, decline, and reset feel. Keeps
  the TUI council's rules and proves every idea with mockups at 100x30 and 80x24.
- **Kenji, the auditing agent.** He is the LLM that runs the audit. Can he recognise the
  repository type, find upstream sources, and fill each recipe without guessing? What must
  the findings carry so the TUI can draw them live?
- **Ada, security and containment.** Ticket and PR text is untrusted input. A write to a
  tracker reaches other people. Tokens, egress rules, MCP tools, and the guard: each new
  recipe gets the narrowest policy, and a test proves what it refuses.

## Scores

Score from 1 to 10 in each category. The audience is a developer or a small team that uses
cue to automate their GitHub repository.

| Key | Category | A 10 means |
|---|---|---|
| `coverage` | Repository coverage | Each repository type gets the recipes worth having, from idea to production, and the audit picks them from evidence. |
| `upstream` | Upstream flow | Ideas, specs, tickets, and pull requests are connected, and the tracker jobs save real work. |
| `ux` | Init experience | The init screen is clear, live, and pleasant; every key and glyph has one meaning; it works at 80x24. |
| `safety` | Safety | Tracker text cannot steer a job; every write is narrow, visible, and confirmed where it reaches people; refusals are tested. |
| `cost` | Build and run cost | It fits cue's code and concepts, the recipes are cheap to build and test, and the jobs are cheap to run. |

## Process

`process.md` in this folder has the meetings, the word limits, and the score formats.
Three iterations: iteration 1 chooses one design by vote; iterations 2 and 3 improve it.

## Files

The council folder is `~/Documents/cue-init/council/init-catalog/`. You
work read-only: never write, edit, or run anything. Return each report as your reply; the
chair saves it under `reports/`. Do not touch the installed daemon, `~/.config/cue`, or
`~/.local/state/cue`.
