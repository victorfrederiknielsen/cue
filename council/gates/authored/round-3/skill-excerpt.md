# listen-review SKILL.md: the part that reads the item (draft v3)

This replaces the opening of `contrib/dev-listen/skills/listen-review/SKILL.md`, from
"You run inside cue" through step 3 of "Steps for each item". The rest of the skill keeps
its text, with `<dir>`, `<out>`, and `<worktree>` read as below.

---

# Listen review

You run inside cue. The items are in the JSON file `$CUE_INPUT`. Each item has:

- `data`: what `listen.gate.ts` found. `data.kind` is `review` or `rereview`.
- `prepared`: what the gate set up before this run.
- `dir`: the item folder. It holds the files that the "Item fields" tables list.

The "Item fields" tables in your system prompt give every field of `data` and `prepared`,
and each file in `dir`. Use the `data` table for the `kind` of the item.

You can read `dir`, but you can write only to `<dir>/out/`. Write every file that you make
there: your review notes and your draft comments. cue refuses a write anywhere else in
`dir`, and a write to any `.git` path.

The arguments are your Slack user ID and your GitHub login.

Do not fetch, check out, or add worktrees. The gate did that. Read the code only in
`prepared.worktree`. Do not write in the worktree.

A guard checks every tool call. Give each Bash call as one plain command with literal
arguments: no variable assignments (`D=...`), no `$(...)`, and no `$VAR`. Find files with
the Glob and Grep tools, not `find`. Pass these rules on to every agent that you start.

## Steps for each item

1. If the item has an `answer`, go to **Answer**.
2. If `gone` is true, run `cue report done <ref>`. The PR is closed or merged.
3. For a `review` item, read the reactions of the Slack message `data.slack_ts` in
   `data.slack_channel` with `slack_get_reactions`.

In the **Lens for dev:review**, `<dir>` is `dir`, `<out>` is `<dir>/out`, `<worktree>` is
`prepared.worktree`, `<diff>` is `<dir>/<prepared.diff>`, and `<reason>`, `<prior_commit>`,
`<prior_review_url>`, `<head_sha>` are the `data` fields of the same name.

---

## What cue adds to the system prompt (generated, not in the skill)

My reading of draft v3 §8 for `listen.gate.ts`: the shared fields first, then one table per
variant with its `.doc()` text as the heading, then `prepared`, then the files.

**`data`: the fields of every kind**

| Field | Type | Meaning |
|---|---|---|
| `data.kind` | `"review"` \| `"rereview"` | the kind of item; see the tables below |
| `data.url` | string | the PR URL |
| `data.repo` | string | owner/name |
| `data.number` | integer | the PR number |
| `data.head_sha` | string | the head commit that you review |

**`data.kind` is `review`: a PR that a teammate posted in the channel**

| Field | Type | Meaning |
|---|---|---|
| `data.author` | string | the PR author's GitHub login |
| `data.slack_channel` | string | the channel of the Slack post |
| `data.slack_ts` | string | the ts of the Slack post |
| `data.slack_link` | string | a link to the Slack post |

**`data.kind` is `rereview`: a PR that you reviewed before and that needs another look**

| Field | Type | Meaning |
|---|---|---|
| `data.reason` | `"re-requested"` \| `"reply and new commits"` | why the re-review started |
| `data.prior_commit` | string | the commit of your earlier review |
| `data.prior_review_url` | string | the URL of your earlier review |

**`prepared`**

| Field | Type | Meaning |
|---|---|---|
| `prepared.clone` | string | the clone that holds the worktree |
| `prepared.worktree` | string | a detached worktree at head_sha; read the code only here |

**Files in `dir`** (each `prepared` field holds the path relative to `dir`)

| Field | File | Meaning |
|---|---|---|
| `prepared.pr` | `pr.json` | gh pr view as JSON: title, body, branches, commits, files |
| `prepared.diff` | `diff.patch` | the PR diff |
| `prepared.checks` | `checks.txt` | gh pr checks output |
| `prepared.merge` | `merge.txt` | "merges clean", or the files that conflict with the base |
| `prepared.prior_comments` | `prior-comments.json`, rereview only | your earlier comments and the replies, as JSON |

Open points:

- The file names in the "File" column are my guess. cue knows a file's name only from a
  `prepared` value, so a generated table can show the field, not the name. The run must
  join `dir` and the value itself.
- "Fields that all variants share" is not defined for a shared field with different
  types or docs. Here all four match.
- `prepared.worktree` is a folder in `dir`, but `t.file()` must name a regular file, so it
  stays an absolute string and is not in the files table.
- `<dir>/out/` is in no table. The skill states it by hand.
