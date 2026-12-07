# listen-review SKILL.md: the part that reads the item (draft v1)

This replaces the opening of `contrib/dev-listen/skills/listen-review/SKILL.md`, from
"You run inside cue" through step 3 of "Steps for each item". The rest of the skill keeps
its text, with `<dir>` and `<worktree>` read as below.

---

# Listen review

You run inside cue. The items are in the JSON file `$CUE_INPUT`. Each item has:

- `data`: what `listen.gate.ts` found. `data.kind` is `review` (a new PR) or `rereview`
  (a follow-up).
- `prepared`: what the gate set up before this run. `prepared.worktree` is a detached
  worktree at `data.head_sha`.
- `dir`: the item folder. It holds `pr.json`, `diff.patch`, `checks.txt`, `merge.txt`, and
  for a `rereview` also `prior-comments.json`. Write your files here, and nowhere else.

The "Item fields" table in your system prompt gives every field of `data` and `prepared`.
Fields marked "(review)" or "(rereview)" are set only for that kind.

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
   `data.slack_channel` with `slack_get_reactions`. (Step 4 of the old skill; the old
   step 3 for `prep_error` is gone, because cue does not start a run for an item that
   the gate could not prepare.)

In the **Lens for dev:review**, `<dir>` is `dir`, `<worktree>` is `prepared.worktree`, and
`<reason>`, `<prior_commit>`, `<prior_review_url>`, `<head_sha>` are the `data` fields of
the same name.

---

## What cue adds to the system prompt (generated, not in the skill)

From the `.doc()` text in `listen.gate.ts`, cue should write roughly this. I guessed the
format; draft v1 does not show it.

| Field | Type | Meaning |
|---|---|---|
| `data.kind` | `review` \| `rereview` | review: a new PR; rereview: a follow-up |
| `data.url` | string | the PR URL |
| `data.repo` | string | owner/name |
| `data.number` | integer | the PR number |
| `data.head_sha` | string | the head commit that you review |
| `data.author` | string, optional | the PR author's GitHub login (review) |
| `data.slack_channel` | string, optional | the channel of the Slack post (review) |
| `data.slack_ts` | string, optional | the ts of the Slack post (review) |
| `data.slack_link` | string, optional | a link to the Slack post (review) |
| `data.reason` | `re-requested` \| `reply and new commits`, optional | why a rereview started (rereview) |
| `data.prior_commit` | string, optional | the commit of your earlier review (rereview) |
| `data.prior_review_url` | string, optional | the URL of your earlier review (rereview) |
| `prepared.clone` | string | the clone that holds the worktree |
| `prepared.worktree` | string | a detached worktree at head_sha; read the code only here |
| `dir` | string | the item folder (cue) |

The file list in `dir` (`pr.json`, `diff.patch`, ...) is not in any type, so the skill
still states it by hand.
