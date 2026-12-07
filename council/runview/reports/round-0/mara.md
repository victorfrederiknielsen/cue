SCORE: 3

The Run view does not answer the one question the screen exists for: what did the agent say? In 01-long-message the final report is not on screen at all. The lower half is the tail of the guard log, so the agent's 14-line QA report is replaced by `22:09:05 allow Bash cue report started`. In 07-needs-you and 08-failed the message appears once as a single line cut at 200 characters (`= I could not test card moves, so I filed…`).

The screen shows the same tool call twice: once in the SESSION stream (`→ Bash ls .qa/b38facf95040`) and again in the GUARD table (`allow Bash ls .qa/b38facf95040`). Half the rows are noise.

The items table and the docked item detail repeat each other for a one-item run, which is nearly every run (most jobs use max_items 1): title, source, item ID and run ID appear twice, and "33s ago" next to "started 35s ago".

What I want:
1. A Message view that shows the agent's words, complete, from the top.
2. A Tools view that lists each call once, with the guard's decision on that row.
3. The item folded into the header when there is one item. A list only when there are several.
4. One primary key per state: reply when it asks, take over when it runs, retry when it failed.
