SCORE: 9/10. The TUI does its main job: it opens on what needs you, shows one bold primary action, puts details one level down in a docked block, and fits at 80x24. What is left is mostly where the data contradicts itself, not the layout.

Round 4 changes: kept. Still wrong (low): the invalid row shows "broken" and "broken.yaml"; the help says "each key means one thing" and then lists ⏎ and tab twice; the run screen meta repeats the run ID.

1. med · 11/14/20. "last output" is the run's summary, not the item's output, and can mislead ("Reviewed the new pull requests" on an issue). Fix: item-scoped output, or leave the line out.
2. med · 02/19. "last check 12s ago" in the meta line while the newest gate row says "5s ago". Fix: one source for both, or drop it from the meta line.
3. low · 00/09. The cut WHAT plus "+1" pushes past the AGE column, and the row has no age. Fix: reserve "+1" inside WHAT; give it the file's age.
4. low · 20. A re-asked row swaps ? for ↻, though it still needs an answer. Fix: keep "? question" and put ↻ beside the age.

VERDICT: 4 → 7 → 8 → 8 → 9. No unnecessary information: the legend, empty columns, prefixed IDs, "0 requeues" and teaching tooltips are gone. Progressive disclosure: none in round 1, now a docked detail block on every screen that shows only what the row does not. Few, clear actions: the 14-key bar became 2-4 valid keys with the primary in bold. Alignment: columns sized to content, every screen fits at 80. Colour: one semantic palette, one glyph per meaning, a legend generated from code. The biggest gain was putting the user's loop first: open on the inbox, advance after each action, show the earlier answer. Still to do: (1) item-scoped output for stuck items, so that retry is never blind; (2) one-key yes/no answers; (3) one clock per screen.
