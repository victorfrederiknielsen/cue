SCORE: 4

Nothing on this screen holds still. The lower area is `lines[len(lines)-room+1:]`, a tail: every refresh during a run (04 → 05, five seconds apart) moves every row up by two. You cannot read a line before it leaves. The height of that area also depends on the item detail and the reason line, so the same row lands on a different screen line from one run to the next.

The grid fails on long tool names. TOOL is 10 cells, so every Playwright call reads `mcp__play…`, and the column then runs into CALL with no gap (`mcp__play…http://127.0.0.1:7471/`). Inputs show raw JSON with escapes (`{"function":"() => document.title"}`). The DECISION column is 13 cells for a word that is `allow` or `deny`.

At 80×24 (02) the screen shows seven guard rows and nothing else useful. The message never gets a line.

What I want:
1. A message pane anchored at the top. New text goes below the old, and the pane scrolls only when I press j/k. A "↓ N more lines" marker tells me there is more.
2. A tools table with fixed columns: time, tool, what it did, decision. Tool names shortened by rule (`mcp__playwright__browser_click` → `browser click`, server shown once in the header). Inputs as the one field that matters.
3. In the tools table, follow the newest row only while the cursor is on the last row. Once I move up, the table holds.
4. Wrapped message text with a hanging indent for list items, at the screen's width.
