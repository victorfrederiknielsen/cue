# Ada, Iteration 1 Feedback

**Cross-cutting finding for every write.** The guard sees only the call; it cannot see that a human answered `y`. Today `checkRepo` binds only the repo (`internal/guard/bash.go:219-259`), `countEgress` caps a count (`guard.go:145-165`), and `gh issue edit` flags are not limited. Each design says "the run asks, then writes". That makes the skill enforce the order, and a hostile ticket can talk the skill out of it. cue must hold the write: the run gets no `GH_WRITE` grant until the item is approved. A test must show that a run that skips the question still cannot post.

## Tomas (`pr-ticket-comment`)
- **Strongest.** The comment body is a Go template of numbers and fixed words, so no ticket text reaches a person.
- **Problem.** `max_egress: 3` is per item, and each PR is an item, so a burst of unlinked PRs gives unbounded comments. `gh pr comment` also takes `--body`, `-b`, `--editor`, and `--web`.
- **Fix.** Bind `<n>` to the item key (`ctx.CurrentItem` exists). Allow only `--body-file` inside the item folder. Post once per PR (item id) and cap the daily count.

## Lena (`link-comment`, slice 2)
- **Strongest.** Her guard limit is the best of the five: only `gh issue comment`, `-R` equals `origin`, number equals the item key, `gh api` denied. She also defers the write until that limit exists.
- **Problem.** The "spec link" comes from a path in repository text. A path or title can carry `@mentions`, a markdown link, or a URL.
- **Fix.** Accept a path only if it matches `^[\w./-]+$` and is in the snapshot. Render it as a code span plus a fixed `blob/<sha>/<path>` URL that the gate builds.

## Mara (`issue-label`)
- **Strongest.** The typed-repo confirm and the guard test of nine refusals, shown before select.
- **Problem.** "It never reads issue text" is false in the chain. The verdict `{issue, label}` comes from `issue-triage`, which read hostile text. An attacker can pick which issue gets `spec-ready`, and a label can trigger other automation. The select-time confirm approves the job, not each write.
- **Fix.** The gate checks that `issue` is in the fetched set and `label` is in a `cue/`-prefixed enum. The inbox shows the issue title and number for each write. Allow only `--add-label` on `gh issue edit`.

## Kenji (`ship-label`)
- **Strongest.** The narrowest write: a constant label, an integer from a merged PR, and no text at all.
- **Problem.** The integer comes from `Closes #n` in a PR body that a stranger wrote. It can name any issue, or `owner/other#n`.
- **Fix.** The gate takes the integer only from same-repo references of a merged PR. Show the issue title in the confirm, and cap labels per run.

## My position on the chair's table
- **Type.** Signals, each cited. Policy must never depend on an LLM-asserted `type`; a type field is for display only (Go still rejects one with no marker).
- **The one write.** Rank: `ship-label`, then `issue-label` with the fixes above, then comments. A comment puts words in front of people, so it is the widest. My own `issue-comment` carries LLM text and is the widest of the five; I prefer Kenji's label. No write in slice 1.
- **Before a step is read.** `·` not reached, `?` unseen (four of five). A blank must not look like "fine".
- **Unchecked suggestions.** Never selectable before they pass. Re-check at select, because `Render` proves the refusals then (`render.go:152-173`).
- **Layout.** A "Writes" line stays in the detail block at 80x24 (Mara's 80x24 omits it).
- **Keys.** Lena's `I v w d z x`. Mara's `D` for reset clashes with delete (`tui.go:949`). A write recipe needs a second confirm that lists each write.

## Not verified
- How the inbox holds an item before a run. Whether the daemon can withhold a grant until approval is unread.
