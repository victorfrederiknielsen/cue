---
id: CUE-20
title: 'Change settings quickly, globally and per job'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

Today a setting changes only when you edit a YAML file by hand:

- **Global** settings are in `~/.config/cue/config.yaml`: `max_runs`, `max_gates`,
  `max_runs_per_hour`, `daily_cost`, `notify`, `keep_runs`, and more.
- **Job** settings are in each job file: `model`, `trigger` (`every`, `cron`), `limit`
  (`daily_cost`, `max_cost`, `max_runs`, `timeout`, and more), `permission`, and the
  gate's `model`. A job that a lifecycle or a
  `.job.ts` source writes is overwritten when you install or render it again, so a hand
  edit does not last.

`cue pause` and `cue resume` are the only quick changes. To raise a job's daily budget,
change its model, or poll less often, you find the file and edit it.

Let the user change a setting in one step, in the app (the TUI), at three levels:
global, lifecycle, and job.

## Decisions (2026-11-09)

- **In the app.** The TUI is where you change settings. A CLI command is not required.
- **No overrides.** A change is written to the file that holds the value:
  `config.yaml`, the lifecycle file, or the job file. There is no separate override
  file or store.
- **All settings, if possible.** Settings that widen what a run can do, such as
  `permission`, `policy`, and `gate.env`, are in scope too; the design says how the app
  makes such a change deliberate.
- **Lifecycle level: yes.** A setting can be changed for a whole lifecycle, between the
  global level and the job level.
- **Edit the source.** For a job that a `.job.ts` render or a lifecycle install writes,
  the app edits the source (the `.job.ts` file or the lifecycle's job), so the next render
  or install keeps the change.
- **Apply at once.** A change takes effect for the next check or run, with no reload.

## Open questions

- **Sources.** How the app shows where each value comes from: global, lifecycle, job, or
  a default.
