# Iteration 1, Story: "Ladder" (Kenji)

Ladder gives every unit a ladder of eight rungs. The audit fills the rungs. Eight recipes sit on the hand-offs between rungs. The screen draws the file as it grows.

## 1. The story
Sam runs `I` in the TUI on setplanner. The screen shows the CLI's confirmation (snapshot, "no network, no secrets, at most 1.50 USD"). Sam presses enter. cue lists the four units it found from deploy markers (`site/`, `server/`, `admin/` wrangler files, and the root PWA), each with `·` on all eight rungs. Rungs fill as the audit writes `out/findings.ndjson` (`audit-skill.md:78-80`). On `server`, Sam sees `chck ◐`, `merg ✗`, and a child row `◇ migration-pending`. The detail block shows what it does, its params, and its evidence. Sam presses enter to select it, `d` to decline `release-brief`, and `x` would cancel the audit. At the end, the written jobs are listed. `--show`, `--select`, `--decline`, `--reset` share the same stored choices.

## 2. Mechanism and the 10 questions
Records, in order (`findings.go:24`, plus two changes). `upstream` (new, once). Then per unit: `unit` (new field `type`), 8 `step` records in step order, `source`. Then its `suggestion`, `idea`, `existing` records. Then `shared`. A unit's suggestions come after its steps, so Go can apply a gap rule.

1. **Coverage.** Eight recipes (table). Humans keep deploy, operate, and every merge. cue has no source for production signals, so `operate` only shows a state.
2. **Type and tracker.** `type` is a field on `unit`, from a fixed list: worker, service, cli, library, site. cue computes marker candidates (`wrangler.*`, `go.mod`, `SUMMARY.md`), and Go rejects a type with no marker. Recipes declare `needs` on step states. Go rejects a suggestion whose rung is `automated`, which enforces `audit-skill.md:70-71`. For the tracker, cue collects facts with no model: the `origin` remote, and a count of commit subjects that match a key such as `ENG-123` or `#n`. `upstream` is `github`, `linear`, `none`, or `unseen`. `unseen` becomes a question row on the screen. The answer lives in cue state, not in findings.
3. **Parameters.** No new kind. Every recipe uses glob, path, and branch only. The repo for `policy.repos` comes from `git remote`, and `--show` prints it.
4. **Reading.** The gate holds the read token and fetches text. The run gets plain data with no network. No MCP read in the first slice, so there is no allowlist to design.
5. **Writing.** One write recipe, `ship-label`: `gh issue edit <int> --add-label shipped --repo <origin>`. The gate parses `Closes #n` and passes integers only, so no tracker text reaches the write job. The guard needs exact argv shapes and no `gh api`. The inbox confirm is an item that waits for `y`; I did not read how that hold is built. `--show` and the screen list each write before select works.
6. **Tokens.** Read: a fine-grained token for one repo with Issues, Pull requests, and Contents read. Write: `ship-label` alone gets Issues write. Both are named `secrets` in config.yaml, one per rule.
7. **Layout.** Init is its own screen (`I`). One list: unit rows, each followed by its suggestions. Rung names drop from four letters (100 columns) to two (80); TYPE and SRC drop whole.
8. **Live drawing.** cue draws unit rows from the inventory before the audit writes them: `·` means not reached, `?` means unseen (violet) and appears only after a record. cue re-checks the whole file at each poll, including `CheckSuggestion` (`recipes.go:62`), so the screen never shows an unchecked suggestion. Rejected records get a red `!` row. Granularity is one unit, because the audit rewrites the file per unit.
9. **Keys.** Free on Init: enter selects (a confirm step when the recipe writes), `d` declines (it also means "put away" in the inbox, `tui.go:996`), `x` cancels the audit (as it cancels a run, `tui.go:980`), `z` resets. `R` is taken by retry. Glyphs: `◇` suggested (amber), `◆` selected (green), `–` declined (dim). A "recipe changed" tag appears in the detail block only.
10. **Links.** Order: `Closes #n` in the PR body, then `(#n)` in the merge subject, then a branch name `n-slug`. Spec path in an issue body is a hint only. The item ref is `pr:n`, and cue's item store skips a ref it has seen, so a run never repeats a link.

## 3. Catalogue
| Recipe | Hand-off | Does | Params | R/W |
|---|---|---|---|---|
| `idea-triage` | idea→spec | New issues: duplicates, spec needed, which doc | `specs` glob | read |
| `spec-gap` | spec→code | Open questions in a doc, and claims missing in code | `specs`, `code` globs | read |
| `pr-review` | code→merge | Reviews an open PR against specs and tests; shows the linked issue | `paths`, `branch` | read |
| `test-gap` | check→merge | Merged changes with no test change | `code`, `tests`, `branch` | read |
| `migration-pending` | merge→deploy | As today | as today | read |
| `release-brief` | merge→release | As today; `deploy` becomes optional | `paths`, `branch` | read |
| `docs-drift` | merge→release | Docs that mention changed flags or symbols | `paths`, `docs` | read |
| `ship-label` | merge→release | Labels issues that a merged PR closed | `branch` | write |

## Samples
| Repo | Evidence I read | Recipes |
|---|---|---|
| setplanner | 3 wrangler files, `package.json:11` vitest, no workflows found, 22 design docs with "Open questions" (`effects.md:322`), branches `feat/*` (`.git/config:14-25`) | `spec-gap`, `test-gap`, `migration-pending`, `release-brief`, `pr-review` |
| cue-init | `go.mod`, `AGENTS.md`, `test/*.sh`, no workflows found | `test-gap`, `release-brief` (no deploy), `docs-drift` (README vs `cmd/cue`), `spec-gap` (`docs/design.md`) |
| acmecorp/mono | 19 workflows: `ci.yml`, `test.yml`, `db-migrate-*.yml`; origin `github.com/acmecorp/mono` (`.git/config:9`) | `pr-review`, `idea-triage` only. `test-gap` and `migration-pending` are refused because the workflows automate them |
| acmecorp/hclconfig | Go library, only `README.md` and `go.mod` found (`README.md:3`) | `release-brief` (no deploy), `docs-drift`, `test-gap`, `pr-review` |
| acmecorp/gitbook | `.gitbook.yaml`, `SUMMARY.md`, no workflows found | `pr-review`, `idea-triage`; the redirect check has no recipe, so it becomes an `idea` |

## Mockup 100x30 (illustrative data)
```
 cue init · setplanner · main@9af4c60                   ◌ auditing 3m12s · 0.84 of 1.50 USD · 3 of 4
 upstream ? github victorfrederiknielsen/setplanner · issues unseen · specs docs/design (22)

  UNIT          TYPE      idea  spec  code  chck  merg  rels  depl  oper  SRC
  app           pwa        ?     ●     ○     ◐     ✗     ✗     ✗     ?    local
    ◇ spec-gap          spec→code     read    docs/design/*.md
    ◇ test-gap          check→merge   read    src/**
▸ server        worker     ?     ●     ○     ◐     ✗     ✗     ✗     ?    local
    ◇ migration-pending merge→deploy  read    server/migrations/*.sql
    – release-brief     merge→release read    server/**
  admin         worker     ?     ●     ○     ◌     ·     ·     ·     ·      …
  site          site       ·     ·     ·     ·     ·     ·     ·     ·      …
  ! 1 record rejected







 ── migration-pending · server ─────────────────────────────────────────────────────────────────
 Reviews each new database migration on the main branch, gives you the command that applies it,
 and asks you when it is deployed.
 Fires  hourly, when a new migration reaches main     Writes  none      Reads  git only
 migrations  server/migrations/*.sql     apply  server/scripts/deploy.sh     branch  main
 Evidence  server/wrangler.jsonc:49 · merg ✗ at server/scripts/deploy.sh:1 (runs no tests)

 enter select · d decline · z reset · ↑↓ move · x cancel audit · esc back · ? keys
```

## Mockup 80x24
```
 cue init · setplanner               ◌ auditing 3m12s · 0.84/1.50 USD · 3 of 4
 upstream ? github · issues unseen · specs docs/design (22)

  UNIT       TYPE     id sp co ch me re de op
  app        pwa       ?  ●  ○  ◐  ✗  ✗  ✗  ?
    ◇ spec-gap          spec→code
    ◇ test-gap          check→merge
▸ server     worker    ?  ●  ○  ◐  ✗  ✗  ✗  ?
    ◇ migration-pending merge→deploy
    – release-brief     merge→release
  admin      worker    ?  ●  ○  ◌  ·  ·  ·  ·
  site       site      ·  ·  ·  ·  ·  ·  ·  ·
  ! 1 record rejected


 ── migration-pending · server ──────────────────────────────────────────────
 Reviews each new migration on main, gives the command that applies it,
 and asks you when it is deployed.  Read only · fires hourly
 migrations server/migrations/*.sql · branch main
 Evidence  server/wrangler.jsonc:49

 enter select · d decline · z reset · x cancel · ? keys
```

## Where I still guess
- The origin remote is the only tracker fact I verified (setplanner `.git/config:9`, mono `.git/config:9`). Whether either repo uses Issues is unseen. The `ENG-123` count in commit subjects is untested.
- Evidence today cites `tree/`. I assume the checker can also cite `inventory.json`; I did not read the checker.
- The mockup evidence lines (`wrangler.jsonc:49`) and the `site` type are illustrative. I did not open those files.
- I did not read the inbox hold code, `config.yaml` secrets, or how `cue-init` is released (tags unverified).
- Run costs per recipe are untested.
