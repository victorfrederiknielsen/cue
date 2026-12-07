SCORE: 7

The brief is met for a finished run. In 01 the agent's whole report is on screen, from its first note to "The run summary … are recorded", with nothing streaming under it. 07 opens with the question, 08 with the failure, and the key bar has one primary key for each state. The SESSION duplicates are gone: 16 calls in the Tools tab, each once.

What still fails:
1. **A running run hides its newest words.** In 05 the pane is full of progress notes, and the 21st note lands below the fold with no marker. Top-anchored is right for reading, but a live run also needs "what is it doing now" without scrolling. The status line answers that for calls only.
2. **The failure says it twice.** In 08 the red line and the final report are the same sentence. When the reason and the report match, show it once. "item:" in "✗ item: The build…" is cue's internal failure class, which means nothing to the reader.
3. **The dock on an allowed call adds nothing.** "allowed · rule mcp: mcp__playwright__browser_navigate" plus the same call again. On allowed rows, the dock should show only what the row cuts: the full input.
4. The `refused` word at the end of a row repeats the ✗ and costs nine columns of the call.

Changes I want: a "latest note" line above the status line while the run works, one failure sentence, and a dock that carries only what the row does not.
