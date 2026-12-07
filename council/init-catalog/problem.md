# The problem (ratified)

## Statement

`cue init` suggests only two read-only recipes, both from `merge` onward and both shaped
for a database-backed serverless unit (`internal/initaudit/recipes.go:33-55`). Most
repository types, and every step before `merge` (ideas, specs, issues, tickets) and after
`deploy`, get nothing. The user follows the audit in a plain scroll, sees the steps per unit
only after the run ends, and chooses suggestions by typing `recipe:unit` keys on the
command line (`internal/cli/initcmd.go:171-254`). The CLI commands stay, and share their
stored choices with any new screen. *(Mara)*

## Who has it

- **A developer or small team** that automates a GitHub repository with cue: a serverless
  app (setplanner: three Workers, D1 migrations, 22 design docs, no CI), a Go CLI (cue), a
  monorepo of services (acmecorp/mono, 19 workflows), a library (acmecorp/hclconfig, a Go
  library; confirmed by the chair), a docs site (acmecorp/gitbook: `.gitbook.yaml`,
  `SUMMARY.md`, hosted deploy). Kenji read mono and gitbook; Tomas's listing timed out.
  *(Tomas)*
- **The auditing agent**, which must pick recipes from tracked files alone, with no
  network. The repository type is easy to see; where the tickets live is not. No Linear
  reference was found in mono's `.github/` or `CLAUDE.md`; `.context/` was not searched by
  Kenji, and Lena's search of it found none. *(Kenji)*
- **The people a tracker write reaches.** A teammate who files an issue can be an attacker;
  the owner sees the effects.

## Outcomes

1. **A small catalogue** of about 6 to 8 recipes. Each recipe is keyed to one hand-off and
   one gate, with one fixed sentence, typed parameters that Go checks, and a gate that a test
   runs without a model. A repository type is a list of recipe IDs that the audit picks from
   evidence signals; no recipe is named after a type. *(Tomas)*
2. **Picked from evidence.** The audit names the type and the upstream sources from cited
   files and facts. A tracker is named only from a cited file or from a fact that cue
   collected (for example the `origin` remote). Otherwise it is `unseen`, and the user is
   asked; never a guess. *(Kenji)*
3. **Upstream first, read-only first.** Recipes for `idea → spec`, `spec → code`, and
   `code → merge` (for example a spec-to-issue gap list, a PR-to-ticket link check) start
   read-only. A tracker write is opt-in.
4. **Tracker text never steers a job.** The gate holds the read token (from `secrets` in
   `config.yaml`, with the narrowest read scope), fetches ticket, issue, and PR text outside
   the sandbox, and hands the run **untrusted data**. A run that reads tracker text holds no
   write rule and no write token. Any recipe that writes is a separate job with the
   narrowest rule (exact verbs, `policy.repos`, a `max_egress` cap, one secret per rule),
   and every write that reaches people waits for a human confirm in the inbox by default.
   `--show` lists each write before `--select`, and a test proves each refusal.
   *(Ada, Lena)*
5. **A live, visual init.** A TUI Init screen starts the audit with the same confirmation as
   the CLI (the snapshot, "no network, no secrets, at most 1.50 USD"), shows the run's cost
   and state with a cancel key, and shows each unit's eight steps filling in as findings
   arrive, with the findings that cue rejected. The user reads a suggestion's detail block
   and selects, declines, or resets with one key each. It keeps the TUI council's rules and
   works at 100x30 and 80x24. *(Mara)*
6. **Cheap to grow.** A new recipe costs one gate and one skill on the shared library.

## Out of scope

- Deploys or merges without a human, a web UI, and harnesses other than Claude Code.
- A recipe per repository type, and free-form YAML from the LLM.
- A wide token, or `gh api` without a rule.
- Linear writes in the first slice: GitHub Issues and PRs through `gh` come first. *(Lena)*
- MCP write tools, `gh api` with a free method or path, and any recipe that reads and writes
  a tracker in one run, until a guard limit (method, endpoint, fixed body) exists and
  `internal/guard/attacks_test.go` tests it. *(Ada)*

## Open questions

1. **Coverage.** Which recipes cover each hand-off, and which hand-offs are left to humans?
2. **Type and tracker evidence.** Is the repository type a record in the findings or a set
   of signals that recipes read? How does the audit learn where tickets live when the
   snapshot holds only tracked files: facts that the CLI collects (for example with `gh`),
   or a question to the user?
3. **Parameters.** Can a recipe stay read-only and serve upstream steps with no new
   parameter kind? Answer that before adding one. If a kind is added (a tracker, a repo, a
   label): a value that comes from repository text never fills `policy.repos` or an egress
   rule alone; Go checks it against `git remote` or a value the user confirms in `--show`.
   *(Tomas, Ada)*
4. **Reading trackers.** The gate holds the read token and the run gets untrusted data with
   no network. Does an MCP read need its own read-only allowlist?
5. **Writing trackers.** What is the narrowest write per recipe (a label, a comment, a
   draft issue)? What guard limits does `gh api` need (method, endpoint, a fixed body)? How
   does the inbox confirm a write, and how do `--show` and the screen display it?
6. **Tokens.** Which scope does each recipe need, and where does `config.yaml` set it?
7. **Layout.** How do many units of eight steps fit 80 columns, with whole columns dropping
   out and the detail block at the bottom? Is Init its own screen or a tab?
8. **Live drawing.** What does a step show before the audit reaches it, as opposed to
   `unseen`? What must each record carry, and in what order? Go checks each record when it is
   read, but a suggestion's parameters only after the whole file: does the screen show a
   suggestion as "unchecked" until it passes? *(Kenji)*
9. **Keys.** Which single keys mean show, select, decline, and reset without a clash with
   the TUI's keys? A recipe with a tracker write shows each write in the detail block before
   its select key works, and select is then a confirm step. How do "declined before",
   "recipe changed", and "edited by you" show without noise? *(Mara)*
10. **Links.** How does a job link a ticket to its PR and code: `Closes #n`, a branch name,
    or a path cited in the spec? Where is that link stored, so the next run does not repeat
    it? *(Lena)*
