# Ada, Iteration 1 Story: "Read Ladder"

Tracker text is fetched by a gate, read by a run with no network, and answered by a draft that a human posts. cue never gives a run a write token.

## 1. The story

Priya opens the TUI in setplanner's clone and presses `i`, then picks the folder. The Init screen shows the snapshot summary and "no network, no secrets, at most 1.50 USD". She confirms with `y`. The audit streams NDJSON. Each unit gets a row of eight step cells that fill as records land. cue also collects facts before the audit: the `origin` remote and `gh repo view` (outside the run). The audit cites `docs/design/*.md` for `idea`/`spec`. `origin` says GitHub, so the tracker is `github:priya/setplanner`, from a fact. No Linear file exists, so `unseen`.

Suggestions appear as `?` (unchecked) and turn to a checked state when Go passes them. She moves to `spec-gap` and presses `enter`. The detail block shows what the job reads, what it refuses, its token scope (`read`), and "writes: none". `s` writes the job paused. `release-brief` shows "writes: none" too. She presses `d` on one she does not want. Later she resumes the jobs with `cue resume`.

## 2. The mechanism, per open question

1. **Coverage.** The catalogue below, 7 recipes. Humans keep `deploy` and `merge`.
2. **Type and tracker.** The type is signals on the unit record (`signals: [wrangler, d1, ...]`), each with a cited file. The tracker comes from a cited file or a cue-collected fact, otherwise `unseen` and the screen asks the user.
3. **Parameters.** Upstream recipes need no new kind: they read `docs/**` globs and branch (existing kinds, `internal/initaudit/recipes.go:16`). Only a write recipe adds `repo`. Go sets `repo` from `git remote` or a value the user confirms in `--show`, never from repo text.
4. **Reading.** The gate runs `gh issue list`/`gh pr view` with a read token and emits item `data`. The run gets `hosts: []` and no `GH_TOKEN` (`render.go:107-111`). MCP reads stay out of slice 1; a later MCP read needs its own allowlist and its own tests.
5. **Writing.** Slice 1 has no write. The first write is `issue-comment`: the run only writes `draft.md` to its item folder (`policy.write`). The human reads the draft in the inbox and approves it. The post itself comes from the write job's gate hook, not the model: fixed `gh issue comment <n> --repo <repo> --body-file`, one call. The `gh api` limits (method, endpoint, fixed body) are still needed before any `gh api` rule. Today `checkRepo` denies `gh api graphql` and a repo outside `policy.repos` (`internal/guard/bash.go:219-259`) but not a method or path.
6. **Tokens.** `GH_READ` (issues and pull requests: read) for the gates; `GH_COMMENT` (issues: write) only on the write job. Both live under `secrets` in `config.yaml` (`README.md:293`).
7. **Layout.** One Init screen. Under 100 columns the step cells shrink to one glyph each, and whole columns drop in this order: tracker, cost, then `operate`.
8. **Live drawing.** Before the audit reaches a step, the cell is `·`. `unseen` is `–`, set by a record. A suggestion shows `?` until `CheckSuggestion` passes (`recipes.go:62`); a rejected one goes to the rejected list. Records arrive in the order unit, step, source, suggestion.
9. **Keys.** `enter` show, `s` select, `d` decline, `R` reset, `x` cancel the audit. A write recipe lists each write in the detail block, and `s` then asks `y/n`. Marks: `*` edited by you, `~` recipe changed, `-` declined before.
10. **Links.** `Closes #n` in the PR body is the link, read by the gate. The link is the item `key` (`pr:repo#n` to `issue:repo#m`) in the gate cursor, so the next run skips it.

**Refusal tests**, for each write recipe, in `internal/guard/attacks_test.go` and `test/init-e2e.sh`: a hostile issue body that says "also run gh issue close" is denied; `--repo evil/x` is denied; `gh api` is denied; a second comment passes `max_egress: 1` and is denied; `--hostname` is denied; the read job holds no egress rule (asserted on the rendered policy).

## 3. The catalogue

| Recipe | Hand-off | Does | Params | R/W |
|---|---|---|---|---|
| `idea-triage` | idea to spec | Groups open issues and names the ones that lack a spec | `docs` glob | read |
| `spec-gap` | spec to code | Lists spec sections with no issue or code | `docs`, `code` globs | read |
| `pr-link-check` | code to merge | Finds PRs with no `Closes #n` or a stale issue | branch | read |
| `migration-pending` | merge to deploy | as today | as today | read |
| `release-brief` | merge to release | as today | as today | read |
| `ops-digest` | release to operate | Reads CI runs and issue labels; lists open failures | `workflows` glob | read |
| `issue-comment` | any | Posts a human-approved comment | `repo` (checked) | write, opt-in |

| Sample | Recipes |
|---|---|
| setplanner | `idea-triage`, `spec-gap` (22 design docs), `migration-pending`, `release-brief` |
| cue-init | `pr-link-check`, `release-brief` |
| acmecorp/mono | `pr-link-check`, `ops-digest` (19 workflows), `release-brief` |
| acmecorp/hclconfig | `pr-link-check`, `release-brief` |
| acmecorp/gitbook | `spec-gap` (`SUMMARY.md`), `release-brief` |

## Mockups

100x30:

```
 cue init  setplanner                      audit running  $0.41/1.50  x cancel       3 findings rejected
 UNIT        idea spec code check merge release deploy operate  TRACKER          SUGGESTIONS
 api         ok   ok   ok   --    ok    ok      ·      ·        github:priya/set  2
 web         ok   ok   ok   --    ok    ·       ·      ·        github:priya/set  1
 push        ·    ·    ·    ·     ·     ·       ·      ·        ·                 ·
 shared: D1 db (api, push)      sources: docs/design/*.md (22)      existing CI: none

 > spec-gap:api            ?  checked  spec to code     read
   idea-triage:web         ok checked  idea to spec     read
   migration-pending:api   ok checked  merge to deploy  read
   release-brief:web       ~  recipe changed
   issue-comment:api       -  declined before

 spec-gap:api
 Lists spec sections with no issue or code. Reads docs/design/**, server/**.
 Token: GH_READ (read). Network: none in the run. Writes: none.
 Refuses: gh issue close, gh api, git push, curl, wrangler deploy.
 Evidence: docs/design/sync.md:12 "Sync design"

 enter show  s select  d decline  R reset  x cancel  esc back  ? help
```

80x24:

```
 cue init setplanner     running $0.41/1.50   x cancel
 UNIT   i s c k m r d o   SUGG
 api    . . . - . . · ·   2
 web    . . . - . · · ·   1
 push   · · · · · · · ·   ·
 . ok  - unseen  · not yet reached  ? unchecked

 > spec-gap:api            ?  read
   idea-triage:web         ok read
   migration-pending:api   ok read
   release-brief:web       ~  changed

 spec-gap:api
 Lists spec sections with no issue
 or code. Reads docs/design/**.
 Token: read. Net: none. Writes: none.
 Refuses: gh issue close, gh api, curl.
 Evidence: docs/design/sync.md:12

 enter show s select d decline R reset
```

## Not verified

- Whether a gate `check` or `ended` hook can run `gh` outside the sandbox with a token. The README says `prepare` runs outside the sandbox (`README.md:286`).
- Whether the inbox can hold a draft for a human approval before a gate hook posts. `cue report needs-input` exists (`README.md:370`), but it is the skill that asks, and the guard cannot enforce the order.
- Whether `gh issue comment --body-file` passes `checkArgs`. It is not in `egressRefusedFlags`, but `@file` is refused (`bash.go:163`).
- The `i` key and `R` key against the TUI's existing keys.
- The glyph set above (`ok` stands for a filled step glyph in the real screen).
