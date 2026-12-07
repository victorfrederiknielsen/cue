SCORE: 8/10. Correct and calm at every width tried (110, 80, 64, 50). Not yet excellent: rows show machine IDs where human titles exist, there is no sense of time, and the detail blocks are written in two grammars.

Round 2 changes: kept. Still wrong: "asked again" is a second value tacked onto WHAT; the tooltip sits 17 rows below the detail it explains; TRIES says "0 tries" on every row.

1. high · 04/06/09/12. The TUI knows each item's human title but leads with the machine source. Fix: the title as the primary text everywhere, and the source as a short dim ref; the title above the question in the reply form.
2. med · 04/06 vs 09/11. There are two detail-block grammars. Fix: one template: a bold title, a dim meta line, then the body with a glyph under a 2-space hanging indent.
3. med · all lists. No time: nothing says when a job last ran or will run next, and the inbox has no age. Fix: a right-aligned relative-time column ("in 7m", "3m ago"), dropped first when narrow.
4. med · 04/03/20. Numeric cells repeat the header word; "asked again" belongs in the KIND cell; the invalid WHAT joins three problems with ";" and gets cut. Fix: bare right-aligned counts; the first problem plus "+2".
5. med · eye travel. The detail block sits under the list, and the consequence line is 15-17 blank rows below it. Fix: dock the detail block at the bottom, directly above the key bar, so that the selection, detail, consequence and keys form one cluster.
6. low · 50x16. Below 64 columns KIND and JOB keep their width while WHAT shrinks to 19. Fix: under about 60 columns, a glyph-only KIND and JOB capped at 12; an empty list hides its column header and says "no runs yet · n runs it now".
