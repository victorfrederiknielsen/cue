# Design: "The ladder" (Tomas)

One ladder of eight steps per unit. Eight recipes, each on one rung. Facts come from cue; text from the repository or a tracker is only ever data.

## 1. The story: Sam and setplanner

Sam runs `cue init ~/Documents/setplanner`. The CLI prints the plan: the snapshot, no network, no secrets, at most 1.50 USD, plus the facts it collected (`origin` is github.com/sam/setplanner, Issues are on). Sam presses `enter`. The Init screen opens. Unit rows fill left to right as the audit writes findings. `site` and `server` show `check` as `✗` (no CI). Three suggestions appear. A fourth, `issue-digest`, reads "needs you: Linear or GitHub?" because the snapshot does not name a tracker. Sam picks GitHub (stored in `init_choices`). Sam moves to `migration-pending`, reads the detail block (reads, writes nothing, the refusals the guard proved), and presses `y`. Sam presses `n` on one and `y` on two more. cue writes three jobs. `cue init --show` prints the same text and uses the same stored choices.

## 2. Mechanism and the 10 open questions

1. **Coverage.** Eight recipes (table below). `operate` and `deploy` stay with humans, except the `migration-pending` mark. Reason: a deploy or merge without a human is out of scope (`problem.md`, Out of scope).
2. **Type and tracker.** The type is **signals, not a record**. Go lists the signals in `inventory.json` (`wrangler.jsonc`, `go.mod`, `.gitbook.yaml`, workflow count). A Go table maps signals to candidate recipes. The audit cites the file and picks (`audit-skill.md:68-71`). Tracker: the CLI collects `origin` and `gh repo view --json hasIssuesEnabled` before the run, outside the sandbox, with the user's token. It reads no ticket text during init. Linear is `unseen` and the screen asks.
3. **Parameters.** The first slice adds none. A recipe stays on glob, path, and branch (`recipes.go:16`). The repository (`owner/name`) is a Go fact from `git remote`, never an LLM value. `policy.repos` is always that fact.
4. **Reading.** The gate holds the read token. It writes `issues.json` or `prs.json` into the item folder, marked untrusted. The run has no hosts and no token. There is no MCP read in the first slice, so no allowlist is needed.
5. **Writing.** One write recipe, `pr-ticket-comment`, in its own job. The only verb is `gh pr comment <n> --body-file`. A Go template renders the body from numbers and fixed words, with no ticket text. The rule has `policy.repos: [origin]`, `max_egress: 3`, and one secret. There is no `gh api`. The item waits in the inbox with the exact body. `--show` and the detail block print it. A guard test refuses `gh api`, another repo, and a free body. I did not verify whether the guard limits `gh api` method or path.
6. **Tokens.** `config.yaml` `secrets` holds `GH_READ` (Issues read, Pull requests read) for gates, and `GH_COMMENT` (Pull requests write) for one rule. `--show` names the scope.
7. **Layout.** Init is its own screen. Eight steps take one 2-cell glyph each, so 24 columns fit at 80. Unit name and source drop out first. The detail block sits at the bottom.
8. **Live drawing.** `·` means not reached. `?` means reached and `unseen`. The audit writes the file after each **step**, not each unit, so a row fills left to right. Order: unit, its eight steps, then source, shared, suggestion. `CheckSuggestion` takes one record and the snapshot (`recipes.go:62`), so the screen can check each suggestion when it lands. It shows `unchecked` for one frame, then `new` or a rejected line.
9. **Keys.** `enter` shows, `y` selects, `n` declines, `r` resets, `c` cancels the audit. The key bar lists only valid keys. For a write recipe, `y` first shows the write in the detail block, and a second `y` confirms. Badges: `was declined`, `recipe v2`, `edited` use one dim word each in the state column. I did not check clashes with the TUI's keys.
10. **Links.** Order: `Closes #n` in the PR body, then branch `n-slug`, then a path the issue cites. The link is an item ID (`pr:<n>`) in the existing item store. A later run skips an item whose ID and fact hash are unchanged.

## 3. The catalogue

| Recipe | Hand-off | Does | Params | R/W |
|---|---|---|---|---|
| `issue-digest` | idea→spec | Ranks open issues and links each to a spec | `specs` glob (opt) | R |
| `spec-gap` | spec→code | Lists design-doc claims that have no code or test | `specs`, `code` globs | R |
| `check-run` | code→check | Runs tests on new commits in the fence; reports failures | `manifest` path, `branch` | R |
| `pr-link-check` | code→merge | Lists PRs with no ticket and tickets with no PR | `branch` | R |
| `pr-ticket-comment` | code→merge | Comments a fixed note on an unlinked PR, after confirm | `branch` | W |
| `migration-pending` | merge→deploy | exists (`recipes.go:34`) | as today | R |
| `release-brief` | merge→release | exists (`recipes.go:45`); also fits a tag release | as today | R |
| `docs-drift` | merge→release | Lists docs pages that mention changed code | `docs`, `code` globs | R |

Each recipe is one gate and one skill on `init-lib.ts`. A model-free test feeds each gate a fixture.

| Sample | Evidence | Recipes |
|---|---|---|
| setplanner | 3 `wrangler.jsonc`, D1, 22 `docs/design/*.md`, no CI | `migration-pending`, `release-brief`, `spec-gap`, `check-run`, `issue-digest` |
| cue-init | `go.mod`, `docs/design.md`, no workflows | `check-run`, `spec-gap`, `docs-drift`, `release-brief` |
| mono | 19 workflows, including `ci.yml`, `test.yml`, `db-migrate*.yml` | `pr-link-check`, `pr-ticket-comment`, `issue-digest`. No `check-run` or `migration-pending`: CI and workflows already do it. |
| hclconfig | `go.mod`, `README.md`, no workflows | `check-run`, `release-brief`, `docs-drift` |
| gitbook | `.gitbook.yaml`, `SUMMARY.md`, no workflows | `issue-digest`, `pr-link-check` (the hosted deploy needs no recipe) |

## 4. Mockups (widths counted by eye; glyph legend: `●` automated `◉` assisted `◐` partial `○` manual `✗` missing `?` unseen `·` not reached)

100x30:
```
 Init  setplanner                      audit running 0:42   $0.31 of $1.50   1 rejected

 UNIT      idea    spec    code    check   merge   release deploy  operate  SOURCE
 server    ?       ○       ◉       ◐       ○       ○       ○       ?        local
 site      ?       ○       ◉       ✗       ○       ○       ○       ?        local
 admin     ?       ○       ◉       ✗       ○       ·       ·       ·
 reading   server/migrations/0007_sets.sql:12

 SHARED    server+admin  one D1 database
 EXISTING  none found

 SUGGESTIONS                                          hand-off       R/W  state
>migration-pending   server                           merge→deploy   R    new
 release-brief       server                           merge→release  R    new
 spec-gap            site                             spec→code      R    unchecked
 check-run           server                           code→check     R    new
 issue-digest        repo                             idea→spec      R    needs you: tracker?
 REJECTED  release-brief admin: apply script is not a file in the snapshot

 ─ migration-pending · server ────────────────────────────────────────────────────────────
 Reviews each new database migration on main, gives you the command that applies it, and
 asks you when it is deployed. Fires hourly, on a new migration file.
 reads    server/migrations/*.sql   apply server/scripts/deploy.sh   branch main
 writes   nothing        network none        secrets none
 refuses  commands that reach production; each one proved by the guard before cue writes



 ↑↓ move  ⏎ show  y select  n decline  r reset  c cancel audit  q back
```

80x24:
```
 Init  setplanner      audit running 0:42   $0.31 of $1.50   1 rejected

 UNIT     id sp co ck mg rl dp op  SOURCE
 server   ?  ○  ◉  ◐  ○  ○  ○  ?  local
 site     ?  ○  ◉  ✗  ○  ○  ○  ?  local
 admin    ?  ○  ◉  ✗  ○  ·  ·  ·

 SUGGESTIONS                                   R/W  state
>migration-pending  server  merge→deploy       R    new
 release-brief      server  merge→release      R    new
 spec-gap           site    spec→code          R    unchecked
 issue-digest       repo    idea→spec          R    needs you

 ─ migration-pending · server ──────────────────────────────────────
 Reviews each new database migration on main, gives you the
 command that applies it, asks when it is deployed.
 reads    server/migrations/*.sql  server/scripts/deploy.sh  main
 writes   nothing   network none   secrets none
 refuses  production commands, each proved by the guard


 ↑↓ move  ⏎ show  y select  n decline  r reset  c cancel  q back
```

## Not verified
- Key clashes with the TUI's keys.
- The contents of mono's workflows, gitbook's pages, and hclconfig's tags. I only listed files: mono has 19 workflows (`ci.yml`, `test.yml`, `db-migrate*.yml`). hclconfig has `go.mod`, `README.md`, and no workflows. gitbook has `.gitbook.yaml`, `SUMMARY.md`, and no workflows.
- `gh pr comment` and `gh repo view` behaviour under the guard; the guard's `gh api` limits (the real job uses `command: "gh api"` with POST, `contrib/dev-listen/listen-team-review.yaml:72-73`).
- Whether the audit can write after every step (today after each unit, `audit-skill.md:78-80`).
- Mockup line widths are counted by eye.
