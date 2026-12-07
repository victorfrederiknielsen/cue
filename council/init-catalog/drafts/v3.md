# Draft v3: "The ladder" (Lena, editor)

## Changes from v2
1. **Slice 1 is read-only on every screen.** `ship-label` leaves all slice-1 mockups. Go rejects it with "needs a write hold" until the hold ships. Slice 2 has its own section (section 5). Named by all five reviewers.
2. **The "no model" claim is replaced by the true one** (section 5).
3. **Network truth.** The confirmation now says: "the audit has no network; cue asks GitHub once, read only, before it starts" (mockup 1).
4. **`fills` replaces `To` in the `needs` rule** (Kenji). The sample table now agrees with the rule.
5. **The `repo` unit has rules** (Kenji, Tomas): the audit-written steps, a reserved slug, and a `repo_wide` flag.
6. **`facts.json` has a schema.** cue fixes `SettingsFiles` (`internal/initaudit/snapshot.go:28`) so a repository's own `.cue/` is deleted.
7. **Seven 80x24 screens, one 100x30 screen, one `sug` column.** Each 80x24 mockup is 24 lines with the key bar last. Mockups 1 to 7 are the 80x24 set and mockup 8 is the 100x30.
8. **The audit writes after each step** (Tomas's first option), so rows fill left to right. This is a one-line change to `audit-skill.md:78-80`.
9. **Smaller points.**
   - Gate caps and stripping.
   - Only PRs merged into the default branch count.
   - `docs-links` checks internal links only.
   - `GH_READ` has no Contents scope.
   - `Proof` lists only what `Render` decided.
   - One `▸` marker (the unit that follows the cursor gets `›`).
   - `esc` leaves a running audit running.
   - The slice-1 recipe set is named.

**Declined**
- Kenji's pre-drawn unit rows from markers: only the audit knows the units.
- Kenji's "reject `issue-intake` when `closed_refs_30d` is 0": a young repository with issues still benefits. `has_issues` gates it, and the count is shown as evidence.
- Mara's dim `⏎ write`: it belongs to slice 2 only.

## 1. Story
Anna presses `I` and picks setplanner. The confirmation says: "one run, no network, no secrets, at most 1.50 USD. Before it starts, cue asks GitHub once, read only." She presses ⏎. Rows fill step by step. She presses `j` to `spec-gap:app` and reads the detail block. `w` writes the job, paused. `d` declines `release-brief:sync`, and `z` restores it. If `gh` is not logged in, a question row asks her `github` or `none`.

## 2. Mechanism (open questions 1 to 10)
1. **Coverage.** Slice 1 has 8 read-only recipes (table). Humans keep merge, deploy, and operate.
2. **Type and tracker.** `.cue/facts.json` carries cue's facts. Go writes it after the snapshot cleanup and replaces any `.cue/` from the repository. The skill treats it as cue's and trusted. Keys:
   - `origin` ({host, repo}), checked against `^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$` on `github.com`, and checked again at select.
   - `branch`, `workflows`.
   - `markers` ([{path, kind}], kind from `wrangler`, `go-mod`, `package-json`, `summary`, `gitbook`, `workflow`, `migrations`, `docs-dir`).
   - `tracker` (`github` or `unseen`), `has_issues`, `closed_refs_30d` (both null without a `gh` login).

   A `unit` cites one marker. Go derives the header label from the kinds, for display only. No rule reads the label. An `unseen` tracker shows a question row: `w` for github, `d` for none. Cue stores the answer in `init_choices`.
3. **Parameters.** No new kind. Each recipe declares `fills`, the step it covers. Go rejects a suggestion whose `fills` step is `automated`. `repo_wide` recipes suggest only on `repo`, and no other recipe does. `policy.repos` is always `origin`.
4. **Reading.** The gate holds `GH_READ` (Issues read, Pull requests read). It caps a body at 4 KB and a title at 80 characters, strips control characters, and counts only PRs merged into the default branch. The run has no network, no token, and no MCP. `Render` asserts that the read policy has no egress, hosts, or env.
5. **Writing.** None in slice 1 (section 5).
6. **Tokens.** `GH_READ` in `secrets` in `config.yaml`. `GH_WRITE` appears in slice 2.
7. **Layout.** Init is its own screen. The order is facts line, grid, suggestion list, detail block, key bar. Full step names, one `sug` column. `esc` leaves a running audit running.
8. **Live drawing.** Record order: `repo` (cue), then for each unit its `unit`, eight `step`, `source`, and `suggestion`, then `shared`, `existing`, and `idea`. Go checks each record on arrival, and a suggestion shows only after it passes. Blank means not read, `·` means unseen, and a cancelled audit keeps its blanks. Rows are whole at each step.
9. **Keys.** `I` opens. ⏎ reviews. `w` writes. `d` declines. `z` restores a declined row (`/ declined` shows it). `D` deletes the job that a written row made, with a typed name (as `tui.go:964`). `x` cancels the audit. Whole-repository reset stays on `cue init --reset`.
10. **Links.** `pr-link` reads GitHub's closing references of a merged PR. The item id is `pr:<n>@<head sha>`. Dedup by id is unverified.

`repo` unit: cue writes it first and reserves the slug. The audit writes only its `idea`, `spec`, `merge`, and `release` steps. Go rejects a unit the audit names `repo`.

## 3. Catalogue

| Recipe | Hand-off | Fills | Does | Params |
|---|---|---|---|---|
| `issue-intake` (repo_wide) | idea to spec | idea | Sorts new issues: duplicate, unclear, or ready | none |
| `spec-gap` | spec to code | spec | Lists doc promises that no code or issue backs | `specs`, `code` |
| `pr-link` (repo_wide) | code to merge | merge | Lists merged PRs with no closing issue, and open issues whose PR merged | `branch` |
| `test-gap` | check to merge | check | Lists merged changes with no test change | `code`, `tests`, `branch` |
| `migration-pending` | merge to deploy | deploy | exists | exists |
| `release-brief` | merge to release | release | exists | exists |
| `docs-drift` | merge to release | release | Lists doc pages that merged code makes stale | `docs`, `code` |
| `docs-links` | check to merge | check | Lists broken internal links and pages missing from `SUMMARY.md` | `summary`, `docs` |

| Sample (untested) | Recipes |
|---|---|
| setplanner | `spec-gap`, `migration-pending`, `release-brief`, `test-gap`, `issue-intake`, `pr-link` |
| cue-init | `spec-gap`, `test-gap`, `docs-drift`, `pr-link` |
| acmecorp/mono | `pr-link`, `issue-intake`, `docs-drift`; `ci.yml` and `db-migrate-*.yml` make `check` and `deploy` `automated`, so `test-gap` and `migration-pending` are rejected |
| acmecorp/hclconfig | `test-gap`, `docs-drift`, `release-brief`, `pr-link` |
| acmecorp/gitbook | `docs-links`, `pr-link`, `issue-intake` |

## 4. Mockups

### Mockup 1: start confirmation, 80x24
```
 cue · init setplanner @ 9af4c60 main

   Audit this repository?

   setplanner @ 9af4c60 (main). 41 commits and 9 merges in 30 days.
   Last fetch: 2h ago. cue does not fetch.
   Snapshot: 301 of 312 tracked files. Removed:
     .dev.vars (denied file)
     fixtures/private/key.pem (denied file)
     and 9 more

   Audit: one run, no network, no secrets, at most 1.50 USD.
   Before it starts, cue asks GitHub once, read only, with your gh login:
     are issues on, and how many closing references in 30 days.
   The audit writes no job. Only w writes one, after you read it.
   Tracker: vfn/setplanner on github.com, from the origin remote.

 ── start ────────────────────────────────────────────────────────────────────
   Start copies the snapshot and runs the audit in an empty folder.
   The audit cannot reach GitHub, any host, or any secret.
   The snapshot stays on disk until you run cue init --reset.
   x stops the audit at any time; the cost so far stays on the screen.

 ⏎ start the audit  esc cancel
```

### Mockup 2: audit running, 80x24
```
 cue · init setplanner @ 9af4c60                 ⠋ audit 2m10s · 0.41/1.50 USD
 GitHub vfn/setplanner · issues on · 12 closing refs in 30 days · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
 › app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●
   repo     ○     ◐                  ○      ✗                         2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   Suggestions              hand-off          state
 ▸ spec-gap:app             spec → code       new
   migration-pending:sync   merge → deploy    new
   issue-intake:repo        idea → spec       new
   pr-link:repo             code → merge      new
   Rejected by cue: 1 · line 31: docs "docs/**" matches no file

 ── spec-gap:app ── read only ────────────────────────────────────────────────
   Lists each promise in a design doc that no code or issue backs.
   fills spec · watches docs/design/*.md (22 files) · code src/**
   evidence docs/design/locks.md:1 "Built 2026-10-23"
   reads the item folder only · writes nothing · no network · no secrets

 ⏎ review  w write  d decline  x cancel audit  esc leave  ? keys
```

### Mockup 3: a selected suggestion, audit done, 80x24
```
 cue · init setplanner @ 9af4c60              ● done · 1.12 USD · 5 suggestions
 GitHub vfn/setplanner · issues on · 12 closing refs in 30 days · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
   app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
 › sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●     ○      ◑      ✗        ·       ·        1
   repo     ○     ◐                  ○      ✗                         2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   Suggestions              hand-off          state
   spec-gap:app             spec → code       new
 ▸ migration-pending:sync   merge → deploy    new
   test-gap:audio           check → merge     new
   issue-intake:repo        idea → spec       new
   pr-link:repo             code → merge      new
   3 declined before, hidden · / declined shows them
 ── migration-pending:sync ── read only ──────────────────────────────────────
   Reviews each new database migration on main, gives you the command that
   applies it, and asks you when it is deployed. No network, no secrets.
   fills deploy · migrations sync/migrations/*.sql · branch main
   evidence sync/deploy.sh:9 "wrangler d1 migrations apply" · writes nothing

 ⏎ review  w write  d decline  / filter  esc back  ? keys
```

### Mockup 4: the tracker question, 80x24
```
 cue · init setplanner @ 9af4c60              ● done · 1.12 USD · 3 suggestions
 origin vfn/setplanner · gh not logged in · tracker unseen · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
   app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●     ○      ◑      ✗        ·       ·        1
   repo     ○     ◐                  ○      ✗                         0
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   Suggestions              hand-off          state
 ▸ Which tracker?           github or none    asks you
   spec-gap:app             spec → code       new
   migration-pending:sync   merge → deploy    new
   test-gap:audio           check → merge     new
   2 recipes wait for the answer: issue-intake, pr-link.

 ── Which tracker? ── asks you ───────────────────────────────────────────────
   cue could not ask GitHub: gh is not logged in. The origin is on github.com.
   github   issue-intake and pr-link read vfn/setplanner through a gate.
   none     cue suggests no tracker recipe. z brings the question back.
   Your answer is stored with this repository. No job is written yet.

 w use github  d no tracker  j/k move  esc back  ? keys
```

### Mockup 5: `z` on a declined row, 80x24
```
 cue · init setplanner @ 9af4c60              ● done · 1.12 USD · 5 suggestions
 GitHub vfn/setplanner · issues on · 12 closing refs in 30 days · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
   app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●     ○      ◑      ✗        ·       ·        1
   repo     ○     ◐                  ○      ✗                         2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   Suggestions (filter: declined)
 ▸ release-brief:sync       merge → release   declined before
   docs-drift:app           merge → release   declined
   test-gap:app             check → merge     declined
   3 declined. z puts a row back in the list. Nothing is written or deleted.


 ── release-brief:sync ── read only ── declined before ───────────────────────
   Lists the changes of a unit since its last deploy, with the new migrations
   and the deploy command, when you ask for it.
   You declined it before (2026-10-30). z puts it back in the list as new.
   z writes nothing and deletes nothing.

 ⏎ review  z restore  / filter  esc back  ? keys
```

### Mockup 6: `D` on a written row, 80x24
```
 cue · init setplanner @ 9af4c60              ● done · 1.12 USD · 5 suggestions
 GitHub vfn/setplanner · issues on · 12 closing refs in 30 days · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
 › app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●     ○      ●      ○        ✗       ·        1
   audio    ●     ○     ●     ○      ◑      ✗        ·       ·        1
   repo     ○     ◐                  ○      ✗                         2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   Suggestions              hand-off          state
 ▸ spec-gap:app             spec → code       written
   migration-pending:sync   merge → deploy    new
   test-gap:audio           check → merge     new
   issue-intake:repo        idea → spec       new
   pr-link:repo             code → merge      new
 ┌ Delete job spec-gap-app? ────────────────────────────────────────────────┐
 │ This cancels its runs, dismisses 2 open items, and deletes these files:  │
 │   jobs/spec-gap-app.yaml, its gate, and its skill                        │
 │ Its run history stays. The suggestion goes back to new.                  │
 │ Type spec-gap-app to confirm:  spec-gap-app_                             │
 └──────────────────────────────────────────────────────────────────────────┘

 esc cancel · ⏎ deletes when the typed name matches
```

### Mockup 7: a cancelled audit, 80x24
```
 cue · init setplanner @ 9af4c60            cancelled at 2m10s · 0.62/1.50 USD
 GitHub vfn/setplanner · issues on · 12 closing refs in 30 days · CI none

   unit     idea  spec  code  check  merge  release  deploy  operate  sug
 › app      ●     ◐     ●     ○      ◑      ✗        ·       ·        1
   sync     ●     ◐     ●
   repo     ○     ◐                  ○      ✗                         2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen  blank: unread

   The audit stopped. Blank cells were not read; · means read and unseen.
   To read the rest, run cue init ~/Documents/setplanner again.

   Suggestions              hand-off          state
 ▸ spec-gap:app             spec → code       new
   issue-intake:repo        idea → spec       new
   pr-link:repo             code → merge      new

 ── spec-gap:app ── read only ────────────────────────────────────────────────
   Lists each promise in a design doc that no code or issue backs.
   fills spec · watches docs/design/*.md (22 files) · code src/**
   evidence docs/design/locks.md:1 "Built 2026-10-23"
   reads the item folder only · writes nothing · no network · no secrets

 ⏎ review  w write  d decline  esc back  ? keys
```

### Mockup 8: audit running, 100x30
```
 cue · init setplanner @ 9af4c60 main                    ⠋ audit 2m10s · 0.41/1.50 USD · 4 units
 GitHub vfn/setplanner (origin) · issues on · 12 closing refs in 30 days · CI none · worker app

   unit         idea     spec     code     check    merge    release  deploy   operate  sug
 › app          ●        ◐        ●        ○        ◑        ✗        ·        ·        2
   sync         ●        ◐        ●        ○        ●        ○        ✗        ·        1
   audio        ●        ○        ●
   studio       ●        ◐
   repo         ○        ◐                          ○        ✗                          2
   ● automated  ◐ assisted  ◑ partial  ○ manual  ✗ missing  · unseen   blank: not read yet

   Suggestions                              hand-off          state
 ▸ spec-gap:app                             spec → code       new
   docs-drift:app                           merge → release   new
   migration-pending:sync                   merge → deploy    new
   issue-intake:repo                        idea → spec       new
   pr-link:repo                             code → merge      new
   Rejected by cue: 1 · line 31: docs "docs/**" matches no file in the snapshot

 ── spec-gap:app ── read only ────────────────────────────────────────────────────────────────────
   Lists each promise in a design doc that no code or issue backs.
   Fires when you run it, and when a file in docs/design changes on main.
   fills     spec
   watches   docs/design/*.md (22 files)   code src/**
   evidence  docs/design/locks.md:1   "Built 2026-10-23"
   reads     the item folder only · no network · no secrets
   writes    nothing
   refuses   every command that reaches production; cue proves each one when you press w

 ⏎ review   w write   d decline   x cancel audit   / filter   esc leave   ? keys
```

## 5. Slice 2: `ship-label`
- **What it is.** One recipe, merge to release. It adds the label `cue/shipped` to an issue that a merged PR closed. **True claim:** the run's only input is an integer and a constant label. No tracker text reaches the model.
- **The number.** The gate takes it only from GitHub's same-repo closing references of a PR merged into the default branch, where GitHub shows the issue closed. `max_items: 1` caps the confirms that one PR can raise.
- **The hold.** A new item state `approval` holds the item in the inbox with the capped title and number. cue starts no run and sets no `GH_WRITE` until you answer `y`. The daemon withholds the grant, not the skill. README lists no such state (`README.md:85-87`), so this is new code.
- **Guard limits.** The only argv is `gh issue edit <n> -R <origin> --add-label cue/shipped`.
  - `<n>` equals the item key.
  - No `--body`, `--title`, `--add-assignee`, `--remove-label`, or second number.
  - `gh api` stays denied.
  - Each case is an attack input in `internal/guard/attacks_test.go`.
- **Tests.** In `test/init-e2e.sh`: a hostile issue title cannot start the run, and a run that skips the question cannot post. `--show` lists only the refusals that `Render` decided (`render.go:152-173`).
- **Confirm.** `w` asks you to type the repo name.

## First slice to build
1. Fix `SettingsFiles` to delete `.cue/`. Go writes `facts.json` after one read-only GitHub ask. The confirmation is reworded.
2. Add `fills`, `repo_wide`, and the `repo` unit rules. Go checks each record on arrival. The audit skill writes after each step. Go rejects `ship-label`.
3. Add `spec-gap` and `pr-link`, each with a model-free gate fixture test.
4. Build the Init screen (mockups 1 to 7) with the keys `I`, ⏎, `w`, `d`, `z`, `D`, `x`, and capture it in `internal/tui/view_test.go`.
5. Extend `test/init-e2e.sh` with a hostile `.cue/` folder and a hostile PR title.

## Not verified
- The hand counts of the mockups: I counted by hand and did not render them.
- That `I`, `z`, and `w` are free outside the lines I read, and that `D` on Init can reuse the Jobs confirm.
- That the store skips a seen item id, and that the audit can write after each step.
- Whether a gate `check` can run `gh` with `GH_READ` outside the sandbox.
- That `esc` leaves a running audit running.
