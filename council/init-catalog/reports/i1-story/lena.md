## Design: "The ladder" (Lena)

One ladder of eight steps. Each recipe serves one rung, and only the first four rungs touch trackers.

### 1. Story
Dana runs `cue` and presses `I`. The Init screen asks the same confirmation as the CLI: "snapshot, no network, no secrets, at most 1.50 USD". Before the audit starts, Go collects facts: the `origin` remote, the default branch, and whether `gh auth status` works. The audit then streams. The unit rows fill rung by rung, and a header shows the type and the tracker (`origin`, so GitHub). She presses `v` on `spec-gap`. The detail block lists what it reads, that it writes nothing, and that `cue guard test` proved 6 of 6 refusals. She presses `w`, and a confirm lists the files cue writes. She presses `d` on `pr-link`. Later `z` brings it back. Both jobs start paused.

### 2. Mechanism (questions 1 to 10)
1. **Coverage.** Eight read-only recipes (table below). Humans keep idea choice, merge, deploy, and operate beyond `ticket-sync`.
2. **Type and tracker.** The audit writes one `type` record per unit from a closed list. Go maps type to recipe IDs, and each recipe still needs cited evidence. A tracker comes from a Go fact (`origin` on github.com) or a cited file. Otherwise it is `unseen`, and the screen asks.
3. **Parameters.** Read-only recipes need no new kind (globs, paths, branch). `policy.repos` comes only from `origin`, never from the audit. A repository that is not `origin` needs a value that the user types in `--show`.
4. **Reading.** The gate fetches issue and PR text with `gh` and writes it to item files. It caps each body at 4 KB. The skill treats those files as untrusted data. The run has no hosts and no secrets. Slice 1 uses no MCP read.
5. **Writing.** Slice 2 adds `link-comment`. It runs `gh issue comment <n> --body-file <item>/comment.md`. The gate builds the fixed text from checked fields. Go adds a guard limit that allows only `gh issue comment`, `-R` equal to `origin`, and a number equal to the item key. It denies `gh api` (today `checkRepo` in `internal/guard/bash.go:217-222` checks only the repo and refuses graphql). The inbox shows the body first, and `max_egress` is 1. The write job never reads tracker text. `internal/guard/attacks_test.go` gets the attack inputs.
6. **Tokens.** `GH_TOKEN_READ` is fine-grained for one repository: Issues, Pull requests, and Contents, all read. It lives in `secrets` in `config.yaml` and only the gate sees it. `GH_TOKEN_WRITE` holds Issues write only and belongs to `link-comment`.
7. **Layout.** Init is its own screen, opened with `I`. It has a unit grid, a suggestion list, and the detail block at the bottom. At 80 columns, step names shorten to four letters. The grid keeps all eight rungs. The columns that drop are the MODE column and the header cost text.
8. **Live drawing.** Record order is fixed: `facts`, `type`, `unit`, eight `step`, `source`, `suggestion`, `idea` (today's kinds are in `internal/initaudit/assets/audit-skill.md:85-91`). A step shows `·` until its record lands. `?` means the audit looked and cannot tell (state `unseen`, `internal/initaudit/findings.go:18`). Go checks a suggestion's globs against the snapshot when it reads the line, so the state is `unchecked` only until that line passes. Unit-level cross-checks run at the end. A rejected record shows its reason in a "Rejected" line.
9. **Keys.** `I` opens Init. `v` shows, `w` writes (a confirm with `y` or `enter`, as `internal/tui/tui.go:394`), `d` declines (same meaning as dismiss, `tui.go:996`), `z` resets, and `x` cancels the audit (same meaning as cancel run, `tui.go:980`). I grepped `tui.go` for `v`, `w`, `z`, and `I` and found no binding. A row ends in one word: `new`, `unchecked`, `declined before`, `recipe changed`, or `edited by you`. Words carry these states, not glyphs.
10. **Links.** A PR names its issue with `Closes #n`, or the branch matches `n-slug`. A spec names an issue by a `#n` in its text. The gate keeps one item per link: `id` is `pr:<n>` and `key` is the unit (as in `internal/initaudit/assets/gates/release-brief.gate.ts:33`). I did not confirm that the store skips an item id it has already seen, so I treat that as an assumption.

### 3. Catalogue

| Recipe | Hand-off | Does | Params | Mode |
|---|---|---|---|---|
| `issue-intake` | idea to spec | Sorts new issues: duplicate, missing detail, or matches a spec | `specs` (glob, optional) | read |
| `spec-gap` | spec to code | Lists each spec decision with no code or issue | `specs`, `code` (globs) | read |
| `pr-link` | code to merge | Checks that each open PR names an issue or spec and changes tests | `tests` (glob) | read |
| `check-main` | code to check | Runs the unit's tests on each new commit of main, fenced | `test` (path), `branch` | read |
| `migration-pending` | merge to deploy | exists (`recipes.go:34-44`) | exists | read |
| `release-brief` | merge to release | exists (`recipes.go:45-54`) | exists | read |
| `docs-drift` | merge to release | Lists doc pages older than the code they describe | `docs`, `src` (globs) | read |
| `ticket-sync` | merge to operate | Lists open issues whose PR merged, and PRs with no issue | `branch` | read |
| `link-comment` (slice 2) | code to merge | Comments the spec link on one PR | none | write, inbox confirm |

### Samples

| Sample | Recipes | Evidence |
|---|---|---|
| setplanner | `issue-intake`, `spec-gap`, `check-main`, `migration-pending`, `release-brief`, `pr-link` | 22 docs in `docs/design/` (`locks.md:1-3`); no CI |
| cue-init | `spec-gap`, `pr-link`, `check-main`, `release-brief`, `docs-drift`, `ticket-sync` | `docs/design.md`; Go tests |
| acmecorp/mono | `pr-link`, `ticket-sync`, `migration-pending`, `release-brief`, `docs-drift` | 19 workflows, so `check` is automated and `check-main` is dropped; `.context/index.md` points to `knowledge/` |
| acmecorp/hclconfig | `check-main`, `release-brief`, `docs-drift`, `pr-link`, `issue-intake` | `*_test.go`; no `.github/` found |
| acmecorp/gitbook | `docs-drift`, `pr-link` | `.gitbook.yaml`, `SUMMARY.md`; hosted deploy |

### 4. Mockups

100x30:
```
 cue  Init  ~/Documents/setplanner            audit running 0:41   $0.62 of $1.50   x cancels

 Type  worker app, 3 units        Tracker  GitHub victor/setplanner (origin)        CI  none

   UNIT     idea   spec   code   check  merge  release  deploy  operate    SUGGESTIONS
   studio    ○      ◐      ●      ✗      ○      ✗        ◑       ?              3
   admin     ○      ◐      ●      ✗      ○      ✗        ·       ·
   sync      ·      ·      ·      ·      ·      ·        ·       ·

  SUGGESTION         UNIT     HAND-OFF           MODE        STATE
> spec-gap           studio   spec → code        read only   new
  migration-pending  studio   merge → deploy     read only   new
  release-brief      studio   merge → release    read only   unchecked
  pr-link            (repo)   code → merge       read only   declined before
  ticket-sync        (repo)   merge → operate    read only   new

  Rejected 1: check-main studio, package.json has no test script
 ──────────────────────────────────────────────────────────────────────────────────────────────
 spec-gap · studio · spec → code
 Lists each design doc decision that has no matching code or issue.
 Reads     docs/design/*.md, server/src/**, and issues of victor/setplanner (the gate reads them)
 Writes    nothing         Network  none in the run         Cost  about $0.30 a run
 Refuses   gh api, any write, any host      cue guard test: 6 of 6 proven
 Evidence  docs/design/locks.md:1 "Built 2026-10-23"
 Files     jobs/spec-gap-studio.yaml, spec-gap.gate.ts, spec-gap.md (paused)

 j/k move · v show · w write · d decline · z reset · x cancel audit · esc back · ? help
```

80x24:
```
 cue  Init  setplanner                 audit 0:41   $0.62/$1.50   x cancels
 worker app · GitHub victor/setplanner · CI none

  UNIT     idea spec code test mrg  rel  dep  ops   SUG
  studio    ○    ◐    ●    ✗    ○    ✗    ◑    ?     3
  admin     ○    ◐    ●    ✗    ○    ✗    ·    ·
  sync      ·    ·    ·    ·    ·    ·    ·    ·

  SUGGESTION         UNIT    HAND-OFF       STATE
> spec-gap           studio  spec→code      new
  migration-pending  studio  merge→deploy   new
  release-brief      studio  merge→release  unchecked
  pr-link            (repo)  code→merge     declined before
  ticket-sync        (repo)  merge→operate  new
  Rejected 1: check-main studio (no test script)
 ─────────────────────────────────────────────────────────────────────────────
 spec-gap · studio · read only · no network · about $0.30 a run
 Lists each design doc decision with no matching code or issue.
 Reads docs/design/*.md, server/src/** · Refuses gh api, any write, any host
 Evidence docs/design/locks.md:1 · guard test 6 of 6 proven
 j/k move · v show · w write · d decline · z reset · x cancel · esc back · ?
```

### Not verified
- Not run: I could not run the TUI or the audit, so the mockup widths come from hand counts.
- No ticket-flow signals: hclconfig has no `.github/`, and gitbook's `.github/` was not found. I did not read their issue flow.
- `issue-intake` and `ticket-sync` assume GitHub Issues are in use. The audit cannot see that from tracked files.
- The gate reading with `GH_TOKEN_READ`, the exact fields of the `facts` record, the check of a suggestion's globs at read time, and the store skipping a seen item id are proposals, not code I read.
- The `I` key is unbound in `tui.go` by my grep, but I did not read every key handler outside `tui.go`.
