Changes made after round 1 (commit a9a06f7):
1. Truncation and padding measure terminal width (ANSI-aware); every line is fitted to the width. No colour bleed.
2. Selected row: ▌ cursor bar + background on every cell; dim text lifted to 250 on the selection.
3. Key bar: only actions valid for the selection, primary first in bold, then dim navigation keys. Tooltip: one sentence about the selection, no key list. Flash: ✓ green for success, ✗ red for refusals and errors.
4. Header: "cue  6 jobs", "N/M running" only when runs > 0, ▲ harness warning (dropped when narrow), "◆ 5 in inbox  i".
5. Jobs list: legend line removed (moved to ? help), columns JOB, TRIGGER (dropped under 72 cols), STATE in words without glyphs ("harness hold", "invalid"); RUN and TODAY appear only when any job runs or has cost; GATE and MODE moved to the detail block.
6. Detail block under the jobs list: name, facts line, error once with a hanging indent split per problem, holds and conditions with reasons, gate checks table only for jobs with a gate.
7. Colours: amber = waits for you only; blue = working (ready, in flight, running); red = broken; violet = unsure; dim = paused/canceled/ended. Conditions red △.
8. Job screen: prefixes run:/item: dropped; Runs columns RUN STATUS STARTED TOOK [KIND] [COST] SUMMARY, status "needs you" replaces done+flag; Items columns ITEM STATUS SOURCE [KEY only when it differs from the job] RUN TRIES ("1 try"); Gate log has a header. Detail block under the list for the selected run or item.
9. Run screen: "run ID · job   status", meta line without key/exec/$0.0000, items with waiting first and selected on open, detail block with the full question or error, SESSION and GUARD tables with headers.
10. Inbox: fixed order (question, unsure, stuck, hold, harness, invalid); glyph + human label (? question, ~ unsure, ! stuck, ▲ hold/harness, ✗ invalid); columns KIND JOB WHAT, WHAT leads with the question or reason, ref moved to a detail block with the full text; filter works and shows "1 of 5"; ⏎ on stuck/unsure opens the item's last run (daemon now sends it).
11. Reply form: title + one-line explanation, each question wrapped in full under a dim source line. Delete form: red bold "Delete job x?", consequences in plain text, pluralised, field "type x to confirm". Harness reason "claude exited without a result" instead of an empty colon.
