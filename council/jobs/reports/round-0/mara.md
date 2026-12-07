SCORE: 4

The Jobs screen answers "which jobs exist and what state are they in". It does not answer the question the user asked for: "what ran just now, and how did it go?" In 01-jobs the sample daemon has 14 runs across six jobs, two of them still running (a streaming QA run and an attach), three failed builds, a question waiting, and a reply. None of them is on the screen. The only trace is `⠧ qa-stream running · 1 queued` and the `▲ broken failures hold`.

To see the newest run of a job, you need three steps: select the job, ⏎, and read the Runs tab. To compare runs across jobs, you have to repeat that for each job. For "the broken build failed three times while QA kept running", that is six screens.

The Job screen's Runs tab (04-job-broken-runs, 05-job-runs) is the right idea, but in the wrong place, and it is ordered by attention, not time. It ranks needs-you, failed and running first, and only then by time. With STARTED next to it, a list sorted by importance reads as a list sorted by time, until one row breaks the order. Attention is the inbox's job. A run list should be a log.

The list also does not say what a run worked on. RUN `rjufv` and an empty SUMMARY (05-job-runs: two `done` rows with nothing after `$0.10`) give the user no reason to open the run. The item's title ("QA deploy-6: 0009") is the one fact that tells runs apart, and it is missing.

What I want:
1. The top-level screen has tabs: Jobs and Runs. Runs lists every run across all jobs, newest first, with no other ordering.
2. Each row says what the run worked on: the item's title. A reply or an attach says so in the same cell.
3. The run ID leaves the row and goes to the dock. Nobody scans by `rjufv`.
4. The Job screen's Runs tab uses the same list, with the same order, without the JOB column.
5. The inbox stays the only place that ranks by what needs you. The Runs tab marks a question with its glyph, and opening the run gives `r reply`. It does not repeat stuck items or holds.
