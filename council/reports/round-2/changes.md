Changes made after round 2:
1. One word for the state that waits for you: "question" for the run status, the item status, and the inbox kind.
2. The inbox WHAT column shows only the question or the reason. The source moved to the detail block, and the JOB column is as wide as its longest value.
3. The inbox detail block shows what the row does not: "run X asked · 17:54", then the source, then the full question with a hanging indent. A stuck row shows "item X · last run Y · 1 try · time", then the source, then "! reason". The daemon writes "1 try" and leaves out zero requeues.
4. The harness problem has no inbox row any more. It shows in the header and as the job's hold.
5. A question from a resumed run that the user already answered shows an amber "asked again". The flash says "reply sent; run X resumes the job".
6. The tooltip shows only a consequence that the screen does not show ("cue does not retry it by itself"), in dim text, and is empty otherwise. Notes for keys that do nothing show in the default colour with no glyph. A red ✗ means a real failure only.
7. The filter shows in the title ("Inbox  1 of 4  filter acme/api") and in the tabs line, and esc reads "clear filter".
8. The header badge is amber when a question or an unsure item is in the inbox, and red when only broken things remain.
9. Conditions use ▲, the same as holds. A hold line has a label column: "▲ harness hold   claude exited without a result".
10. The jobs detail drops the harness name. The gate table has 2-space gutters.
11. Items: SOURCE is as wide as its longest value, with 2-space gutters, and TRIES always shows a count.
12. IDs: "run X" in prose and the bare ID in tables. Flashes say "paused review-prs", not "job:review-prs".
13. The key bar puts the actions and the navigation keys on separate lines when they do not fit on one, so no key is left alone on a line.
14. The help legend renders each glyph and colour in its own colour and lists all six colours.
15. The delete form leaves out zero clauses and labels its action "[⏎] delete". The label is dim until the typed name matches, then red and bold.
16. The item error glyph on the run screen is "!".
