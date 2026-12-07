SCORE: 8

The red now marks failures only. In 19-runs-attach, the done guarded run shows its summary in normal text, and the failed builds keep `✗` and `failed` in red. The amber question row stands out from 15 rows without being moved.

One problem on the Jobs tab:
1. **Two spinners on one row.** In 01-jobs and 02-jobs, `⠹ qa-long … running ⠹ 2s ago` and `⠹ qa-stream … running · 1 queued ⠹ 31s ago`. The row glyph and STATE already say the job is running. The LAST RUN spinner repeats it, and two moving glyphs on one row are the loudest thing on the screen. LAST RUN should be the newest run that has ended: `✓ 10s ago` for qa-long. That's what "last run" means to the user anyway.

A smaller note: in the Job screen (04), three red `✗` rows over `failures hold` is correct and readable. Leave it.
