Changes made after round 3:
1. The TUI opens on the inbox when anything needs you. It opens on the jobs list otherwise, and esc goes from the inbox to the jobs.
2. Triage flow: after a reply is sent from the inbox, the cursor moves to the next row. After a retry or a dismiss, the row goes away and the cursor lands on the next one.
3. A question asked again shows ↻ and "asked again" in the KIND cell. Its detail block shows "↻ you answered 17:55: <answer>". The daemon now sends the item's last answer.
4. Human titles first: the inbox and run detail blocks lead with the item title in bold, the Items and Run tables have a TITLE column with SOURCE dim beside it, and the reply form puts the title above each question.
5. One detail-block template on every screen: a bold title, a dim meta line (IDs, source, run, tries, relative time), then body lines with a glyph under a 3-space indent.
6. The detail block is docked at the bottom of the content, directly above the consequence line and the keys.
7. Time: the jobs list has a WHEN column ("next in 9m", "running"), the inbox has a right-aligned AGE column, and meta lines use relative times ("asked 11s ago", "last check 12s ago"). WHEN is dropped under 80 columns.
8. Colour is ranked: only glyphs carry colour, and status words are in the default colour. "done" and the gate result "items" are no longer green; green is only the ● of an active job. The whole row of a job that you paused is dim.
9. Item and run rows have a glyph column: ? question, ~ unsure, ! stuck, ○ ready, a blue spinner for in flight or running, ✗ failed, · done. The run header counts what the run left: "? question · ! 1 stuck".
10. Bold marks the one most urgent thing. When a harness is down, its warning is bold red and the inbox badge is plain.
11. The palette adapts to the terminal: light terminals get darker colours, and NO_COLOR drops colour entirely (the glyphs and the ▌ cursor still carry the meaning).
12. The gate summary says "4 new pull requests" instead of "4 new · 4 new pull requests" (daemon).
13. The reply form has only the answer fields when the run asked questions, and the action reads "[⏎] send". The teaching sentence appears only in the reply form, not in tooltips.
14. TRIES, TOOK and COST are bare right-aligned numbers, and a zero count is dim. An invalid job's WHAT cell shows the first problem and "+2".
15. Below 64 columns the inbox KIND cell shrinks to the glyph, and JOB is capped at 12. An empty list hides its column header and says what to do ("no runs yet · n runs the job now").
