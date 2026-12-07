# Draft v2: "The ladder" (Lena, editor)

## Changes from v1

1. **Reset key (open point 1).** `z` undoes a decline. `D` deletes the job that init wrote (typed job name, as `internal/tui/tui.go:964`). Whole-repository reset stays on `cue init --reset`. Reason: Mara is right that reset deletes files (`internal/cli/initreset.go:46-52`), so that half belongs on `D`. A decline touches no file, so `z` stays safe. Each key keeps one meaning.
2. **Unseen glyph (open point 2).** `·` means unseen, as in the CLI (`internal/cli/initcmd.go:189`). A blank cell means not read yet. `?` is not used: the README gives an amber `?` to a job that asks you (`README.md:156-157`). I drop v1's `?` rule.
3. **Type (open point 3).** Signals only, in `.cue/facts.json`. There is no `type` field or record. Go derives the header label from the signals, for display only. No policy or recipe choice reads the label.
4. **Cuts.** `ticket-sync` folds into `pr-link` (Tomas). `check-main` becomes `test-gap`, a read-only gap report (Kenji). `link-comment` becomes `ship-label` (an integer write with a fixed label). `v` is dropped, because ⏎ shows.
5. **Additions.** `.cue/facts.json` (Mara). A `needs` rule (Kenji). A `repo` row for repo-wide suggestions. `docs-links` for docs sites (Mara). Ada's hold on the write grant. Full step names at 80 columns.

**Declined**
- Kenji's child rows: they overflow on mono.
- Mara's "just landed" block: it takes the detail block's slot. A header line says what the audit is reading instead.
- Ada's `issue-comment`: model text reaches people.
- Mara's `issue-label`: the label follows a model verdict that read hostile text.
- Tomas's "no type": it is partly kept. The screen shows the label, but it has no field.

## 1. Story
Anna presses `I` and picks setplanner. The screen shows the confirmation: "no network, no secrets, at most 1.50 USD". cue writes `.cue/facts.json` and the audit starts. Rows fill as records land. She presses `j` to `spec-gap:app`, and ⏎ opens the full draft, the same text as `--show`. `w` writes the job, paused. `d` declines `pr-link:repo`, and later `z` restores it. Slice 2: `w` on `ship-label` asks her to type the repo name, then each write waits in the inbox for her `y`.

## 2. Mechanism (open questions 1 to 10)
1. **Coverage.** Eight read-only recipes and one write in slice 2. Humans keep merge, deploy, and operate.
2. **Type and tracker.** Before the audit, Go writes `.cue/facts.json`: `origin` host and repo, default branch, `has_issues`, workflow count, and marker signals (`wrangler.*`, `go.mod`, `SUMMARY.md`). The audit cites it with the existing check (`verify.go:73-83`, per Mara). A tracker with no cited file or fact is `unseen`, and the screen asks `github` or `none`. There is no Linear in slice 1.
3. **Parameters.** No new kind. `policy.repos` is always `origin`, never from repository text. Each recipe has a `needs` field, and Go rejects a suggestion whose `To` step is `automated` (Kenji, `audit-skill.md:70-71`).
4. **Reading.** The gate holds the read token and writes untrusted files to the item folder. The run has no network and no MCP.
5. **Writing.** `ship-label` has no model in its write path. The gate takes the issue number only from GitHub's same-repo closing references of a merged PR. The run's argv is `gh issue edit <n> -R <origin> --add-label cue/shipped`. The guard limits it: `<n>` equals the item key, one flag, one value, and `gh api` denied (today `checkRepo` binds only the repo, `bash.go:219`). The inbox shows the issue title and number. **Ada's hold:** cue starts no run and sets no `GH_WRITE` until you answer `y`. The tests: a hostile issue title cannot start the run, and a run that skips the question cannot post. This needs a new item hold (README:85-87 lists no approval state). Not verified.
6. **Tokens.** `GH_READ` has Issues, Pull requests, and Contents read on one repo. `GH_WRITE` has Issues write on one repo and belongs to `ship-label` only. Both live in `config.yaml` `secrets`.
7. **Layout.** Init is its own screen. The order is fixed: facts line, unit grid, suggestion list, detail block, key bar. The grid keeps full step names at 80 columns. The `ideas` column drops first.
8. **Live drawing.** Order: `unit`, its eight `step`, `source`, then `suggestion`. Go checks each suggestion when it arrives, and the screen shows it only after it passes. A failure counts in `Rejected`. cue checks again at select, when `Render` proves the refusals (Ada). On a cancelled audit, unread steps stay blank.
9. **Keys.** `I` opens. ⏎ shows. `w` writes (a confirm for a write recipe). `d` declines. `z` restores a declined row. `D` deletes a written job. `x` cancels the audit. The key bar shows only keys that act on the row. `Declined before`, `recipe changed`, and `edited by you` are one dim word in the state column.
10. **Links.** A merged PR's closing references from GitHub link it to an issue. `pr-link` also reads `Closes #n` and a branch `n-slug` as hints only. The item id is `pr:<n>@<head sha>`. A run checks a PR again only when its head or body changes. I did not confirm that the store skips a seen id.

## 3. Catalogue

| Recipe | Hand-off | Does | Params | Mode |
|---|---|---|---|---|
| `issue-intake` | idea to spec | Sorts new issues: duplicate, unclear, or ready | none (origin) | read |
| `spec-gap` | spec to code | Lists promises in a design doc that no code or issue backs | `specs`, `code` (globs) | read |
| `pr-link` | code to merge | Lists PRs with no issue, and open issues whose PR merged | `branch` | read |
| `test-gap` | check to merge | Lists merged changes with no test change | `code`, `tests`, `branch` | read |
| `migration-pending` | merge to deploy | exists | exists | read |
| `release-brief` | merge to release | exists | exists | read |
| `docs-drift` | merge to release | Lists doc pages that merged code makes stale | `docs`, `code` (globs) | read |
| `docs-links` | check to merge | Lists broken links and pages missing from `SUMMARY.md` | `summary` (path), `docs` (glob) | read |
| `ship-label` (slice 2) | merge to release | Labels `cue/shipped` on an issue that a merged PR closed | none (origin) | write, inbox confirm |

| Sample | Recipes (untested) |
|---|---|
| setplanner | `spec-gap` (22 docs), `migration-pending`, `release-brief`, `test-gap`, `issue-intake`, `pr-link`; no CI, so `check` is open |
| cue-init | `spec-gap`, `test-gap`, `docs-drift`, `pr-link`; `release-brief` only if a deploy file is cited |
| acmecorp/mono | `pr-link`, `issue-intake`, `migration-pending`, `release-brief` per service; the 19 workflows show as `automated`, so `needs` drops `check` suggestions |
| acmecorp/hclconfig | `test-gap`, `docs-drift` (README and `example/`), `release-brief` (tags), `pr-link` |
| acmecorp/gitbook | `docs-links`, `pr-link`, `issue-intake`; no `docs-drift` (the code is elsewhere) |

## 4. Mockups
Unit names are illustrative. Widths are by hand.

### 1. Audit running, 100x30
```
 cue · init setplanner @ 9af4c60 main                  ⠋ audit 2m10s · 0.41 of 1.50 USD · 4 units
 GitHub vfn/setplanner (origin) · CI none · issues on · worker app       reading studio/package.json

   unit         idea     spec     code     check    merge    release  deploy   operate  ideas
   app          ●        ◐        ●        ○        ◑        ✗        ·        ·        1
   sync         ●        ◐        ●        ○        ●        ○        ✗        ·        0
   audio        ●        ○        ●        ○        ◑
   studio       ●        ◐
   repo         ●        ◐        ·        ·        ○        ·        ·        ·        2

   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen   (blank: not read yet)

   Suggestions                              hand-off          writes   state
 ▸ spec-gap:app                             spec → code       none     new
   migration-pending:sync                   merge → deploy    none     new
   issue-intake:repo                        idea → spec       none     new
   pr-link:repo                             code → merge      none     new

   Rejected by cue: 1   line 31: parameter docs "docs/**" matches no file in the snapshot

 ── spec-gap:app ── read only ────────────────────────────────────────────────────────────────────
   Lists each promise in a design doc that no code or issue backs.
   watches   docs/design/*.md (22 files)   code src/**
   evidence  docs/design/locks.md:1   "Built 2026-10-23"
   touches   the item folder only · no network · no secrets

 ⏎ review   w write   d decline   x cancel audit   / filter   esc back   ? keys
```

### 2. A selected suggestion, audit done, 100x30
```
 cue · init setplanner @ 9af4c60 main                    ● audit done · 1.12 USD · 5 units · 7 found
 GitHub vfn/setplanner (origin) · CI none · issues on · worker app

   unit         idea     spec     code     check    merge    release  deploy   operate  ideas
   app          ●        ◐        ●        ○        ◑        ✗        ·        ·        1
 ▸ sync         ●        ◐        ●        ○        ●        ○        ✗        ·        0
   audio        ●        ○        ●        ○        ◑        ✗        ·        ·        0
   studio       ●        ◐        ●        ○        ◑        ✗        ·        ·        0
   repo         ●        ◐        ·        ·        ○        ·        ·        ·        2

   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen

   Suggestions                              hand-off          writes   state
   spec-gap:app                             spec → code       none     new
 ▸ migration-pending:sync                   merge → deploy    none     new
   issue-intake:repo                        idea → spec       none     new
   pr-link:repo                             code → merge      none     recipe changed
   ship-label:repo                          merge → release   1 label  new
   (2 declined before, hidden)

 ── migration-pending:sync ── read only ──────────────────────────────────────────────────────────
   Reviews each new database migration on the main branch, gives you the command that applies it,
   and asks you when it is deployed.
   fires     hourly, when a new migration file reaches main
   watches   sync/migrations/*.sql (14 files)   applies with sync/deploy.sh   branch main
   evidence  sync/deploy.sh:9   "wrangler d1 migrations apply"
   touches   the item folder only · no network · no secrets

 ⏎ review   w write   d decline   / filter   esc back   ? keys
```

### 3. Slice-2 write confirm, 100x30
```
 cue · init setplanner · ship-label:repo                                   write job · not yet written

   Adds the label cue/shipped to an issue that a merged pull request closed. It has no model.

   Each write  gh issue edit <n> -R vfn/setplanner --add-label cue/shipped
   issue       <n> comes only from GitHub's closing references of a merged PR in vfn/setplanner
   label       cue/shipped, the only value; cue sets it, not the audit
   repo        vfn/setplanner, from git remote origin
   token       GH_WRITE from config.yaml secrets · Issues write on this repo only
   Approval    each write waits in your inbox with the issue title and number. cue starts no run
               and sets no GH_WRITE before you answer y.
   Refuses     gh api · create, close, comment · -R other repo · other labels · other flags
               a second write in one run · every host except api.github.com
   Proof       cue guard test: 9 of 9 refusals denied · a run that skips the question cannot post
   Files       ~/.config/cue/jobs/ship-label-repo.yaml, its gate

   ┌ Write ship-label:repo? The job can label issues on vfn/setplanner. ─────────────────────────┐
   │ Type the repo name to write it:  vfn/setplanner_                                            │
   └─────────────────────────────────────────────────────────────────────────────────────────────┘





 ⏎ write   esc cancel
```

### 4. Audit running, 80x24
```
 cue · init setplanner @ 9af4c60              ⠋ 2m10s · 0.41/1.50 USD · 4 units
 GitHub vfn/setplanner · CI none · worker app · reading studio/package.json

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
   app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●     ○      ●      ○        ✗       ·        0
   audio    ●     ○     ●     ○      ◑
   studio   ●     ◐
   repo     ●     ◐     ·     ·      ○      ·        ·       ·        2
   ● automated ◐ assisted ◑ partial ○ manual ✗ missing · unseen (blank: not read)

   Suggestions                  hand-off         writes  state
 ▸ spec-gap:app                 spec → code      none    new
   migration-pending:sync       merge → deploy   none    new
   issue-intake:repo            idea → spec      none    new
   Rejected by cue: 1 (line 31)
 ── spec-gap:app ── read only ─────────────────────────────────────────────────
   Lists each promise in a design doc that no code or issue backs.
   writes none · no network · no secrets · evidence docs/design/locks.md:1

 ⏎ review  w write  d decline  x cancel audit  esc back  ? keys
```

### 5. A selected suggestion, audit done, 80x24
```
 cue · init setplanner @ 9af4c60                ● done · 1.12 USD · 5 units · 7 found
 GitHub vfn/setplanner · CI none · worker app

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
   app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
 ▸ sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●     ○      ◑      ✗        ·       ·        0
   repo     ●     ◐     ·     ·      ○      ·        ·       ·        3

   Suggestions                  hand-off         writes   state
   spec-gap:app                 spec → code      none     new
 ▸ migration-pending:sync       merge → deploy   none     new
   issue-intake:repo            idea → spec      none     new
   ship-label:repo              merge → release  1 label  new
 ── migration-pending:sync ── read only ───────────────────────────────────────
   Reviews each new migration on main, gives you the command that applies it,
   and asks you when it is deployed. Fires hourly.
   writes none · no network · no secrets
   evidence sync/deploy.sh:9   "wrangler d1 migrations apply"

 ⏎ review  w write  d decline  / filter  esc back  ? keys
```

### 6. Slice-2 write confirm, 80x24
```
 cue · init setplanner · ship-label:repo              write job · not written

   Adds the label cue/shipped to an issue that a merged PR closed. No model.

   Each write  gh issue edit <n> -R vfn/setplanner --add-label cue/shipped
   issue       <n> from GitHub's closing references of a merged PR only
   token       GH_WRITE · Issues write on this repo only
   Approval    each write waits in your inbox with the issue title. No run
               starts, and no GH_WRITE is set, before you answer y.
   Refuses     gh api · create, close, comment · other repos and labels
               a second write in one run · hosts except api.github.com
   Proof       cue guard test: 9 of 9 denied · a run that skips the question
               cannot post

   ┌ Write ship-label:repo? It can label issues on vfn/setplanner. ────────────┐
   │ Type the repo name to write it:  vfn/setplanner_                          │
   └───────────────────────────────────────────────────────────────────────────┘

 ⏎ write  esc cancel
```

## Not verified
- No item hold that waits for approval exists in the README (`README.md:85-87`). `ship-label` needs one, and the `GH_WRITE` withhold needs code. This blocks slice 2, not slice 1.
- `.cue/facts.json` may not survive the snapshot cleanup, and `verify.go` was not read.
- The repo row needs `suggestion` to accept the unit `repo` (`internal/initaudit/findings.go:184`).
- The store skipping a seen item id, the "9 of 9 refusals" count, and every mockup width are by hand.
- `I`, `z`, `w`, and `D` on the Init screen: the chair checked `I`, `v`, `w`, and `z` as free. `D` is bound to delete a job on the Jobs screen (`tui.go:949`), and the Init screen calls the same confirm.
