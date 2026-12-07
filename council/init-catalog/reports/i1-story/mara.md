# Design: "Ladder" (Mara)

The Init screen is a ladder of eight steps per unit. The audit fills the ladder live. Each recipe is a rung that cue offers where a rung is missing.

## 1. The story

Anna presses `I` on the Jobs tab and picks `~/Documents/setplanner`. A confirm form shows what the CLI shows today (initcmd.go:64-77): the commit, the files kept and removed, and "no network, no secrets, at most 1.50 USD". She presses ⏎. The Init screen opens. The grid has a row per unit and a cell per step, and the cells fill in as findings land (mockup 1). After three minutes the header turns green. She presses `j` to `migration-pending:sync`. The detail block shows the fixed sentence, the evidence line and what the job touches. ⏎ opens the full draft, the same text as `--show`. She presses `w` and the row turns `written`.

She declines `release-brief:sync` with `d`. For `issue-label:repo` the draft lists the one write the job can make. `w` then asks her to type the repo name (mockup 3). She leaves. The jobs are in the Jobs tab. A month later `cue init --show` prints the same drafts, because the CLI and the screen share the stored choices.

## 2. Mechanism, and the 10 open questions

Init is its own screen (`scInit`). It is not a tab, because tabs show daily lists and init is a one-off flow (tui.go:122-129).

1. **Coverage.** Eight recipes serve `idea→spec`, `spec→code`, `code→merge`, `merge→deploy`, `merge→release` and `check`. Humans keep `deploy` and `operate`, because deploys without a human are out of scope. Humans keep `check` for repositories that have CI.
2. **Type and tracker.** The type is not a record. Each recipe has signals, such as migrations, specs, `SUMMARY.md` or a GitHub origin, and the audit cites them. Before the audit, Go writes `.cue/facts.json` into the snapshot. It holds the `origin` host and repo and the default branch. The audit can cite it with the existing path, line and quote check (verify.go:73-83). A tracker with no cited file or fact is `unseen`. The screen then asks a fixed choice (`github` or `none`), which cue stores in `init_choices`. There is no free text and no Linear in slice 1.
3. **Parameters.** Upstream recipes need no new kind. `spec-gap`, `docs-drift` and `docs-links` use globs and paths. The tracker recipes take no repo parameter. Go takes the repo from `git remote origin` and `--show` prints it. No value from repository text reaches `policy.repos`.
4. **Reading trackers.** The gate holds a read token and fetches issues and PRs. The run gets files in the item folder, with no network and no MCP. No MCP allowlist is needed.
5. **Writing trackers.** One write recipe, `issue-label`. It is a separate job and runs only after a human confirms. Its input is a typed verdict, `{issue:int, label:enum}`, with no free text. Its egress rule is `gh issue edit <n> --repo <origin> --add-label <enum>`. The guard needs a limit on the flags of `gh issue edit`, tested in attacks_test.go. The run asks the human a question, which is the existing `needs_you` inbox kind (tui.go:266-268). The run writes only after the reply `y`. `gh api` stays refused.
6. **Tokens.** The read token has Issues, Pull requests and Metadata read, on one repo. `GH_WRITE` has Issues write on one repo. Both are `secrets` in `config.yaml`, as in listen-team-review.yaml:8, and each rule names one.
7. **Layout.** At 100 columns the grid has full step names and an `ideas` count. At 80 the `ideas` column drops whole, and the steps fit in 77 columns. Below 77, step names shrink to two letters. The grid is not selectable. The cursor moves only over suggestions, and the unit of the selected suggestion gets `▸`.
8. **Live drawing.** A step with no record is blank while the audit runs. `·` means "audited, not seen". At the end, any blank cell becomes `·`. `ReadFindings` already checks each record on arrival (findings.go:112), but `CheckSuggestions` runs after the whole file (recipes.go:120). Run `CheckSuggestion` per record, because the snapshot exists before the run. A suggestion then appears only when it passes, so there is no "unchecked" state. A failure counts in `Rejected` in the header. Order: `unit`, then its 8 `step` records, then `source`, then `suggestion`. This is already enforced (findings.go:154).
9. **Keys.** ⏎ is review (show). `w` is write (select), a confirm step for write recipes. `d` is decline. `D` is reset, with a typed confirm, because reset deletes jobs (initreset.go:46-48) and `D` already means delete in tui.go. `x` is cancel the audit. `/` filters, and `/ declined` shows declined rows. "Recipe changed" is an amber word in the state column (initcmd.go:227). "Edited by you" is dim text after `written`. Declined rows are hidden with a count. I have not checked that `I`, `w` and `x` are free on these screens.
10. **Links.** `pr-link` reads `Closes #n` in the PR body, then `<n>` in the branch name. A spec path is only a hint in the report. The link store is GitHub itself plus the item identity `pr:<n>@<head sha>`. A PR is checked again only when its head or body changes.

## 3. The catalogue

| Recipe | Hand-off | Does | Params | R/W |
|---|---|---|---|---|
| `issue-triage` | idea→spec | Sorts open issues into ready, duplicate, unclear | none (origin) | read |
| `spec-gap` | spec→code | Lists what a design doc promises that the code lacks | `specs` glob, `code` glob | read |
| `pr-link` | code→merge | Lists open PRs with no issue or spec | `branch` | read |
| `migration-pending` | merge→deploy | exists today | exists today | read |
| `release-brief` | merge→release | exists today | exists today | read |
| `docs-drift` | merge→release | Lists doc pages that merged code makes stale | `docs`, `code` globs | read |
| `docs-links` | check | Lists broken links and pages missing from `SUMMARY.md` | `summary` path, `docs` glob | read |
| `issue-label` | idea→spec | Adds one fixed label to a sorted issue | none (origin, enum) | write |

| Sample | Recipes the audit would pick (untested) |
|---|---|
| setplanner | `spec-gap` (22 docs), `migration-pending` (D1), `release-brief` per Worker, `issue-triage`, `pr-link` and `issue-label` if the origin is GitHub. `check` has no CI, so it stays human. |
| cue-init | `spec-gap` (`docs/design.md`), `docs-drift`, `issue-triage`, `pr-link`. `release-brief` only if a deploy file is cited. |
| acmecorp/mono | `pr-link`, `issue-triage`, `migration-pending` and `release-brief` per service that has the files. The 19 workflows show as `automated`, not suggested. The grid scrolls. |
| acmecorp/hclconfig | `docs-drift` (README and `example/` against the Go code), `issue-triage`, `pr-link`. Nothing at `deploy`. |
| acmecorp/gitbook | `docs-links` (`SUMMARY.md`), `pr-link`, `issue-triage`. No `docs-drift`, because the code lives in another repo. |

## 4. Mockups (unit names are illustrative)

### Mockup 1: audit running, 100x30

```
 cue · init setplanner @ 9af4c60 main                  ⠋ audit 2m10s · 0.41 of 1.50 USD · 4 units

   unit         idea     spec     code     check    merge    release  deploy   operate  ideas
   app          ●        ◐        ●        ○        ◑        ✗        ·        ·        1
   sync         ●        ◐        ●        ○        ●        ○        ✗        ·        0
   audio        ●        ○        ●        ○        ◑                                   0
   studio       ●        ◐

   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen   (blank: not read yet)

   Suggestions                              hand-off          state
   spec-gap:app                             spec → code       new
   migration-pending:sync                   merge → deploy    new
   issue-triage:repo                        idea → spec       new
   release-brief:sync                       merge → release   new

   Rejected by cue: 1   line 31: parameter docs "docs/**" matches no file in the snapshot







 ── just landed ──────────────────────────────────────────────────────────────────────────────────
   step studio · code · assisted
   studio/package.json:12   "deploy": "wrangler deploy"

 x cancel audit   j suggestions   / filter   esc back   ? keys

```

### Mockup 2: a selected suggestion with its detail block, 100x30

```
 cue · init setplanner @ 9af4c60 main                    ● audit done · 1.12 USD · 5 units · 6 found

   unit         idea     spec     code     check    merge    release  deploy   operate  ideas
   app          ●        ◐        ●        ○        ◑        ✗        ·        ·        1
 ▸ sync         ●        ◐        ●        ○        ●        ○        ✗        ·        0
   audio        ●        ○        ●        ○        ◑        ✗        ·        ·        0
   studio       ●        ◐        ●        ○        ◑        ✗        ·        ·        0
   repo         ●        ◐        ·        ·        ○        ·        ·        ·        2

   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen

   Suggestions                              hand-off          state
   spec-gap:app                             spec → code       new
 ▸ migration-pending:sync                   merge → deploy    new
   issue-triage:repo                        idea → spec       new
   release-brief:sync                       merge → release   new
   issue-label:repo                         idea → spec       new · writes
   (2 declined before, hidden)

 ── migration-pending:sync ── read only ──────────────────────────────────────────────────────────
   Reviews each new database migration on the main branch, gives you the command that applies it,
   and asks you when it is deployed.
   fires     hourly, when a new migration file reaches main
   watches   sync/migrations/*.sql (14 files)   applies with sync/deploy.sh   branch main
   evidence  sync/deploy.sh:9   "wrangler d1 migrations apply"
   touches   the item folder only · no network · no secrets

 ⏎ review   d decline   w write   / filter   D reset   esc back   ? keys

```

### Mockup 3: a tracker-write confirm, 100x30

```
 cue · init setplanner · issue-label:repo                                  write job · not yet written

   Adds one fixed label to an issue that issue-triage sorted. It never reads issue text.

   Each write  gh issue edit <n> --repo vfn/setplanner --add-label <label>
   label       spec-ready or needs-spec, fixed by cue; the audit does not choose it
   issue       a number from the verdict file of issue-triage · at most 1 write per run
   repo        vfn/setplanner, from git remote origin, not from the audit
   token       GH_WRITE from config.yaml secrets · Issues write on this repo only
   Each write waits in your inbox. You see the issue and the label, and you answer y.

   Refuses     gh api · gh issue create, close, comment · any other repo or label
               a second write in one run · every host except api.github.com
   Proof       cue guard test ran 9 refusals on this job: all denied
   Files       ~/.config/cue/jobs/issue-label-repo.yaml, its gate, its skill


   ┌ Write issue-label:repo? The job can change labels on vfn/setplanner. ───────────────────────┐
   │ Type the repo name to write it:  vfn/setplanner_                                            │
   └─────────────────────────────────────────────────────────────────────────────────────────────┘








 ⏎ write   esc cancel

```

### Mockup 4: audit running, 80x24

```
 cue · init setplanner @ 9af4c60            ⠋ 2m10s · 0.41/1.50 USD · 4 units

   unit      idea    spec    code    check   merge   release deploy  operate
   app       ●       ◐       ●       ○       ◑       ✗       ·       ·
   sync      ●       ◐       ●       ○       ●       ○       ✗       ·
   audio     ●       ○       ●       ○       ◑
   studio    ●       ◐

   ● automated ◐ assisted ◑ partial ○ manual ✗ missing · unseen  (blank: not read)

   Suggestions                      hand-off          state
   spec-gap:app                     spec → code       new
   migration-pending:sync           merge → deploy    new
   issue-triage:repo                idea → spec       new

   Rejected by cue: 1 (line 31)

 ── just landed ─────────────────────────────────────────────────────────────────
   step studio · code · assisted
   studio/package.json:12   "deploy": "wrangler deploy"

 x cancel audit   j suggestions   / filter   esc back   ? keys

```

### Mockup 5: a selected suggestion, 80x24

```
 cue · init setplanner @ 9af4c60               ● done · 1.12 USD · 5 units · 6 found

   unit      idea    spec    code    check   merge   release deploy  operate
   app       ●       ◐       ●       ○       ◑       ✗       ·       ·
 ▸ sync      ●       ◐       ●       ○       ●       ○       ✗       ·
   audio     ●       ○       ●       ○       ◑       ✗       ·       ·
   studio    ●       ◐       ●       ○       ◑       ✗       ·       ·

   Suggestions                      hand-off          state
   spec-gap:app                     spec → code       new
 ▸ migration-pending:sync           merge → deploy    new
   issue-triage:repo                idea → spec       new
   release-brief:sync               merge → release   new
   issue-label:repo                 idea → spec       new · writes
 ── migration-pending:sync ── read only ─────────────────────────────────────────
   Reviews each new database migration on main, gives you the command that
   applies it, and asks you when it is deployed.
   fires     hourly, when a migration file reaches main
   evidence  sync/deploy.sh:9   "wrangler d1 migrations apply"
   touches   the item folder only · no network · no secrets

 ⏎ review   d decline   w write   D reset   esc back   ? keys

```

### Mockup 6: a tracker-write confirm, 80x24

```
 cue · init setplanner · issue-label:repo                write job · not written

   Adds one fixed label to a sorted issue. It never reads issue text.

   Each write  gh issue edit <n> --repo vfn/setplanner --add-label <label>
   label       spec-ready or needs-spec, fixed by cue
   repo        vfn/setplanner, from git remote origin
   token       GH_WRITE · Issues write on this repo only
   Each write waits in your inbox. You read the issue, then you answer y.

   Refuses     gh api · create, close, comment · other repos and labels
               a second write in one run · hosts except api.github.com
   Proof       cue guard test ran 9 refusals on this job: all denied

   ┌ Write issue-label:repo? It can change labels on vfn/setplanner. ──────────┐
   │ Type the repo name to write it:  vfn/setplanner_                          │
   └───────────────────────────────────────────────────────────────────────────┘




 ⏎ write   esc cancel

```

## Not verified

- The mockup unit names (`app`, `sync`, `audio`, `studio`, `repo`) are placeholders. I did not read setplanner's real units. The "9 refusals" count is an example.
- I did not read mono. Its row in the sample table is inferred from the brief.
- I did not check that `I`, `w` and `x` are free keys in tui.go. I did not check that the existing `needs_you` flow can carry a gate-built question for a write confirm. The gate-v2 hooks are unread. A guard limit on `gh issue edit` flags does not exist yet.
- Column widths are by hand. They are not rendered with `fit`, `cell` or `rcell`.
