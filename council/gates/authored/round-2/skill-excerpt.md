# listen-review SKILL.md: the part that reads the item (draft v2)

This replaces the opening of `contrib/dev-listen/skills/listen-review/SKILL.md`, from
"You run inside cue" through step 3 of "Steps for each item". The rest of the skill keeps
its text, with `<dir>` and `<worktree>` read as below.

---

# Listen review

You run inside cue. The items are in the JSON file `$CUE_INPUT`. Each item has:

- `data`: what `listen.gate.ts` found. `data.kind` is `review` (a new PR) or `rereview`
  (a follow-up). The two kinds have different fields.
- `prepared`: what the gate set up before this run. `prepared.worktree` is a detached
  worktree at `data.head_sha`.
- `dir`: the item folder. It holds `pr.json`, `diff.patch`, `checks.txt`, `merge.txt`, and
  for a `rereview` also `prior-comments.json`. Write your files here, and nowhere else.

The "Item fields" tables in your system prompt give every field of `data` and `prepared`.
Read the `data` table for the `kind` of the item.

The arguments are your Slack user ID and your GitHub login.

Do not fetch, check out, or add worktrees. The gate did that. Read the code only in
`prepared.worktree`.

A guard checks every tool call. Give each Bash call as one plain command with literal
arguments: no variable assignments (`D=...`), no `$(...)`, and no `$VAR`. Find files with
the Glob and Grep tools, not `find`. Pass these rules on to every agent that you start.

## Steps for each item

1. If the item has an `answer`, go to **Answer**.
2. If `gone` is true, run `cue report done <ref>`. The PR is closed or merged.
3. For a `review` item, read the reactions of the Slack message `data.slack_ts` in
   `data.slack_channel` with `slack_get_reactions`.

In the **Lens for dev:review**, `<dir>` is `dir`, `<worktree>` is `prepared.worktree`, and
`<reason>`, `<prior_commit>`, `<prior_review_url>`, `<head_sha>` are the `data` fields of
the same name (`rereview` items only, except `head_sha`).

---

## What cue adds to the system prompt (generated, not in the skill)

Draft v2 §8 says "a union gives one table for each variant", in the declared order. My
guess at the output for `listen.gate.ts`:

**`data` when `data.kind` is `review`**

| Field | Type | Meaning |
|---|---|---|
| `data.kind` | `"review"` | |
| `data.url` | string | the PR URL |
| `data.repo` | string | owner/name |
| `data.number` | integer | the PR number |
| `data.head_sha` | string | the head commit that you review |
| `data.author` | string | the PR author's GitHub login |
| `data.slack_channel` | string | the channel of the Slack post |
| `data.slack_ts` | string | the ts of the Slack post |
| `data.slack_link` | string | a link to the Slack post |

**`data` when `data.kind` is `rereview`**

| Field | Type | Meaning |
|---|---|---|
| `data.kind` | `"rereview"` | |
| `data.url` | string | the PR URL |
| `data.repo` | string | owner/name |
| `data.number` | integer | the PR number |
| `data.head_sha` | string | the head commit that you review |
| `data.reason` | `"re-requested"` \| `"reply and new commits"` | why the re-review started |
| `data.prior_commit` | string | the commit of your earlier review |
| `data.prior_review_url` | string | the URL of your earlier review |

**`prepared`**

| Field | Type | Meaning |
|---|---|---|
| `prepared.clone` | string | the clone that holds the worktree |
| `prepared.worktree` | string | a detached worktree at head_sha; read the code only here |

Open points:

- The tag row has no meaning: `t.union` takes no `.doc()` per variant, so "review: a new
  PR" has nowhere to go. The skill states it by hand (above).
- Four shared fields repeat in both tables. A "both kinds" table first, then the fields
  that differ, would be shorter for the model.
- The file list in `dir` (`pr.json`, `diff.patch`, ...) is still in no type (open
  question 2), so the skill states it by hand.
