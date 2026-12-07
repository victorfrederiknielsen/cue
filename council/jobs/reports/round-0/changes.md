The council agreed on a tabbed top-level screen with two tabs, Jobs and Runs, and one run list for both the top level and the Job screen.

**Tabs.** The top-level screen gets a tab line: `[Jobs]  Runs`. `tab` switches. When a run is live, the Runs label carries a blue count (`Runs · 2 running`). Inbox (`i`) and Stats (`s`) stay their own screens: the inbox ranks what needs you, and Stats has its own tab pivots.

**Runs tab.** Every run across all jobs, newest first, and only that order. The columns:
- glyph;
- WHEN, relative and right-aligned;
- JOB;
- WHAT: the item's title, with a dim `reply ·` or `attach ·` in front for those kinds, and `manual run` when there is no item;
- STATUS: amber for a question, red for failed, dim for done;
- TOOK;
- COST.

There is no ID column and no KIND column. The dock shows the run ID, its job, the start time, the duration and cost, then the question (amber), the reason (red) or the summary. ⏎ opens the Run view, and esc returns to the list with the same run selected. `/` filters on the job, title, status, kind and ID.

**The selection holds.** When new runs arrive at the top, the cursor stays on the run the user selected.

**Keys.** `[⏎] open` is the primary key. Then the run's own action: `[r] reply` for a question, `[R] retry` for a failure, `[T] take over` for a run in progress. Navigation: `tab jobs`, `/ filter`, `i inbox`, `s stats`.

**Job screen.** Its Runs tab uses the same list without the JOB column. It is newest first too: the attention ranking goes, because that is the inbox's job.

**Jobs tab.** A job with a run waiting for you shows the amber `?` glyph.

**Taken away.**
- The RUN ID column and the KIND column, from both run lists.
- The attention ranking in the Job screen's Runs tab.
- The empty SUMMARY cell: WHAT always has the item's title.

**Added.**
- The Runs tab.
- The item title per run, which the daemon now sends with each run in `/runs`.
- The tab line and its live count.
- The amber `?` on a job that asks.
