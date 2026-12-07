Round 3 was the last review. These changes came after it; the final screens below show them, and no council member has reviewed them.

- The help has a Runs legend row (✓ done, ✗ failed, – canceled, ? question, ! leaked, ⠋ running). The tab line is short again; the Stats legend row says "tab: job › item › day › run" (Ines 1, Mara 4).
- A narrow strip drops "in 192 runs" before the counts: "$34.47 · start-up 51% · 11 failed · 145 refused" at 50 columns (Ines 2).
- "refused most" shows at most three calls everywhere, then "+N" (Ines 5, Mara 2, Theo 5).
- The item detail's run chain is glyphs only (Mara 3, Theo 3).
- On the run rows of Stats, / also matches refused calls: tab to runs, then /curl lists the runs that were refused curl. The help says so (Mara 1).
- Item rows: TITLE keeps at least 20 columns; REFUSED, then RETRIES, then RUNS give way first (Theo 2).
- Run detail parts in the order of use: start-up, output, turns, tool calls, cache read last (Theo 4).
- A cut cost-a-day sparkline says "max $2.70 in the last 15 days" (Mara 5).
- The sample has an attach without a token record; a test checks that its row shows a right-aligned n/a, not $0.00, at 110 and 80 columns (Theo 1).

Open, not done:
- Mara 6: a summary line of grouped denials on the Run screen, above the guard log.
- Ines 3: a red ✗ on most day rows in the sample; whether to mark only days where failed runs are 10% or more is a tuning decision.
- Theo VERDICT: golden tests at 50/64/80/110 × 16/24/32. The tests cover the 50-110 key bar, the filter, n/a, the drill; there is no full golden grid.
- Ines VERDICT: drive the page once on a light terminal with NO_COLOR=1.
