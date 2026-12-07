The council agreed on a Run view with two tabs, a header that holds the run and its item, and a key bar per state.

**Header (2 lines, fixed).** Line 1: `run r3b5h · qa-long` on the left, state glyph and word, duration, cost and age on the right. Line 2: the item when the run has one item (glyph, title, source dim). With several items: a count per state, and an Items tab.

**Message tab (the default).** The agent's own words, in order: each note it wrote while working, then its final report. A question comes first, in amber. A failure comes first, in red, with its reason. The pane is anchored at the top and never moves by itself: new notes go below the old ones, and j/k scroll it. Markdown-lite: `**bold**` becomes bold, `- ` items get a `•` and a hanging indent, `## heading` becomes a bold line. While the run works, one status line under the pane shows the latest call ("→ browser snapshot · 2s ago"); it changes in place and moves nothing.

**Tools tab.** One row per tool call, from the guard's log: time, tool, the one input that matters, decision. Allowed calls are plain; a refusal is a red ✗ with its rule, and the selected row shows the full reason in the dock. The table follows new rows only while the cursor is on the last row.

**Taken away.** The SESSION stream (its tool calls are the Tools tab, its text is the Message tab). The duplicated item block and the docked item detail for one-item runs. The prompt in the meta line when it is just `/job`. The green on allowed calls. The 10-cell tool column that cut every MCP name.

**Added.** The full final message. Tab labels with counts: `Message`, `Tools 15 · 2 refused`. A status line for running runs. Short tool names (`browser click` for `mcp__playwright__browser_click`). "Reply to run X" and "replied in run Y" links in the header for reply chains.

**Keys per state.** Needs you: `[r] reply`. Running: `[T] take over  [x] cancel`. Failed or stuck: `[R] retry  [d] dismiss`. Done: `[a] attach  [L] log`. Always: `tab tools`, `j/k scroll`, `esc back`.
