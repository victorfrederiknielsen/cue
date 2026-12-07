SCORES: TUI-A 4, TUI-B 6, TUI-C 7, CLI-A 5, CLI-B 7
SCORE: 7

PICK: TUI C plus A's two-line summary strip. CLI B, with its tables reached through C's pivot words.
Why: C is the only alternative where the drill path from total to job to item to run to the Run screen is the navigation itself. It gives one primary action (⏎) in every state, and its detail block answers "where is the waste" for the selected row. A and B show the data but make the user assemble the path from tabs or from a run list they cannot pivot. B's summary-first CLI answers the cost question at once, and its tables stay one command away.

FINDINGS:

1. high, tui-C-110x32 and tui-C-80x24: there is no all-jobs answer. The total cost, the start-up share and the cost-a-day trend across all jobs are missing, so a "bad day" is invisible unless you pivot to `day`.
   Fix: put A's strip above the pivot table. It shows on every pivot level, scoped to the current drill:
   ```
    $41.27 in 212 runs · 9 failed · 38 refusals · start-up 34% of the cost
    cost a day  ▁▃ ▃▅▅▂▁ ▃▇█▆▄▂▁▃▄▅▃▂▁▄▄▆▅▄▃▅▄  most $3.40 on 16 Oct
   ```
   Then remove `$41.27 · 212 runs` from the header line, because the strip already says it.

2. high, tui-C-drill-card and tui-B-cards: the scope is mixed. The view says `job board-build`, but the card's detail lists groom, review and reply runs from other jobs. RUNS 6 and $0.71 do not say whether they cover build only or the whole card.
   Fix: the row counts only the drilled job. The detail block labels the card's full journey on its own line:
   ```
    card:0002 in board-build · 2 runs · $0.46 · open
      whole card  groom $0.01 ✓ · build $0.37 ✓ · review $0.17 → reply $0.27
   ```

3. high, all mockups: one concept has three names. "Card", "item" and "KEY" all mean the same thing (`Cards` tab, `by card`, `--by item`, `cue stats items`, `KEY` column). Cards exist only because the trigger is a kanban board.
   Fix: use "item" in every pivot, tab, flag and heading, and keep the key (`card:0002`) as the row's value. The TUI then reads `by job item day run`.

4. med, tui-C-110x32: every row carries two graphs. The SHARE bar repeats the COST column, which with 3 jobs sorted by cost already shows the share. The per-row sparkline is the only graph that shows something new: a job that got more expensive.
   Fix: drop SHARE from the row and keep COST A DAY. If the share is wanted, show it in the detail block as a number: `59% of all cost`.

5. med, tui-A-110x32 and tui-A-80x24: the job table is not selectable, so it is a dead end. The run table shows 13 columns by default (CACHE R, TURNS, TOOLS, REFUSED), and the docked detail then repeats the row (`run r9t2d · board-build · card:0001`). A also has no item level at all. Fix: adopt C. If A survives, cut the run row to `RUN JOB KEY STARTED COST` and move tokens, turns and tools into the detail block, which then shows only what the row does not.

6. med, cli-A and cli-B: the default CLI output is wrong for its reader. CLI-A's default prints a 125-column raw dump for a human and repeats `Nov 03 14:06` in every row. CLI-B's "most expensive items" list is not sorted ($0.71 is above $1.12). CLI-B also adds subcommands (`runs`, `items`) that do not match the TUI pivot.
   Fix: make `cue stats` the B summary, with items sorted by cost. Reach the tables with `cue stats --by run|item|job|day`, the same nouns as the TUI pivot. `--json` and `--csv` apply to whichever table is printed. The footer is:
   ```
    --by run|item|job|day · --json · --csv
   ```

Low notes, not counted as findings:
- In B's Overview, the RUNS and START-UP sparklines have the same shape, so START-UP's sparkline adds nothing.
- B's Overview has no selectable rows, so its primary key is only `[tab]`.
- C has no visible way to change the period. The `f` key should apply to C too, listed under `?`, with the period kept in the header.
- `TRIES 0` and `TRIES 1` are ambiguous. Rename the column to RETRIES.
