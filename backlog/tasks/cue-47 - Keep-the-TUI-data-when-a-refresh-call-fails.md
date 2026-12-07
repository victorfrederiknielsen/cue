---
id: CUE-47
title: 'Show the TUI data of the current screen: failed calls and out-of-order loads'
status: Idea
assignee: []
created_date: '2026-11-11 00:00'
labels: []
dependencies: []
---

## Description

The TUI flickers, and sometimes shows "0 jobs · No jobs yet" while the daemon has jobs.

On 2026-11-11 at 10:09 the TUI showed "0 jobs · No jobs yet" for more than 20 seconds,
while `cue jobs` listed all 10 jobs from the same daemon. At other times the job list
blinks empty and comes back.

**Cause, in the code.** The TUI reloads every 2 seconds (`tick` in
`internal/tui/tui.go`). The reload calls `/status`, `/jobs`, `/lifecycles`, `/inbox`,
`/queue`, and more (`internal/tui/tui.go:428-430` on main). Only an error from `/status`
stops the reload. The errors of `c.Get("/jobs", …)`, `/lifecycles`, and `/inbox` are not
checked. A failed call leaves its field empty, and the `dataMsg` handler replaces all of
`m.data` with the result. So one failed `/jobs` call while `/status` succeeds gives an
empty job list for one reload, and the next good reload fills it again. When calls fail
for longer, the screen stays empty.

**Evidence that calls fail.**

- 2026-11-10 at 13:00: `cue inbox` and `cue queue` timed out for about 30 seconds
  ("context deadline exceeded"), while `cue runs` answered.
- 2026-11-11 morning: `/runs` took 3.2 seconds and `cue jobs` 2 seconds; later the same
  calls took under 0.3 seconds.
- That a failed `/jobs` call blanked the screen at 10:09 is an inference; the call itself
  was not caught. The code path is certain.

**Second cause: a load can land on the wrong screen.** The user also sees a wrong run list
when they open a screen, which is replaced a little later. The code explains it:

- Three things start a load: the 2-second tick, every event on the daemon's event stream
  (`eventMsg`, one load per event, `internal/tui/tui.go:52` and `:519`), and the end of a
  cursor move (`settledMsg`). Each load runs on its own, with no limit, and makes up to 10
  calls one after another. On a busy daemon several loads run at once.
- `load()` reads the screen, the job, and the run when it starts, and asks for the data of
  that screen: `/runs?limit=100&job=<job>` on a job screen, `/runs?limit=200` on the Jobs
  tab and the Runs tab.
- `dataMsg` does not say which screen, job, or run it was loaded for, and the `dataMsg`
  handler applies every result to the screen that is open when it arrives
  (`m.data = msg`). Loads also finish out of order.
- So a load that started on the Jobs tab (all runs) and finishes after the user opened the
  job screen of job A shows all runs on A's screen, until A's own load arrives. A slow load
  for job A that finishes after the user moved to job B shows A's runs under B. An older
  load can also replace a newer one.
- Until the first load of a new screen arrives, the screen shows the data of the screen
  before it.

## The change

- Each load carries the view it was made for (screen, job, run, tab) and a sequence number.
  The handler applies a result only to the same view, and never a result older than the one
  it shows.
- When the view changes, the lists of the old view are not shown on the new one: show
  "loading" until the new view's data arrives.
- At most one load runs at a time. A request for a load while one runs marks one more load
  to run when it ends, so a burst of events gives at most two loads, not one per event.
- Check the error of each call in the reload.
- When a call fails, keep the last good data for that part of the screen.
- Show that the data is stale, or show the error, in the header. Never show the empty
  state ("No jobs yet") because a call failed.
- Show "loading" until the first reload has data, in place of the empty state.

## Tests

- `internal/tui/view_test.go`: a reload where `/status` succeeds and `/jobs` fails keeps the
  job list and marks it stale.
- The first screen before any data shows "loading", not "No jobs yet".
- A result loaded for the Jobs tab that arrives after the job screen of job A opened does
  not change A's run list; a result for job A that arrives on job B's screen is dropped.
- An older load that finishes after a newer one does not replace it.
- A burst of 20 events while one load runs starts one more load, not 20.

## Open questions

- After how many failed reloads does the header turn from "stale" into an error?
- The slow daemon is a separate problem (a large `cue.db`, run folders with
  `events.jsonl`). CUE-42 and CUE-43 work on it. Does this task also log slow API calls in
  the daemon, so the cause can be found next time?

## Source

The orchestrator's session on 2026-11-11, after the user asked why no jobs rendered and
why the TUI flickers.
