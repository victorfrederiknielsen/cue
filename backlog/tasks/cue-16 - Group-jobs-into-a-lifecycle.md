---
id: CUE-16
title: 'Group jobs into a lifecycle'
status: Done
assignee: []
created_date: '2026-11-08 00:00'
labels: []
dependencies: []
---

## Description

Some jobs form one flow. In `contrib/dev-cue`, `triage`, the `council-*` jobs,
`spec-draft`, and `build` move one task from Idea to Done. Each job hands its output to the
next through a merged PR. cue does not know that the jobs belong together:

- Each job file repeats the same `vars`, such as `repo`, `clone`, `branch`, and `app_id`,
  and the same secrets, `cwd`, and policy entries.
- `cue jobs` and the TUI show a flat list, so you cannot see the flow, its order, or where
  an item waits.
- You pause, resume, or install the jobs one at a time.

Explore a lifecycle: a named group of jobs that describes one flow. A lifecycle can:

- Hold the `vars`, secrets, and setup that its jobs share, and let a job override them.
- Name its stages and the handover between them: which job's output starts which job, and
  which gate or merge approves it.
- Show as a graph of its jobs, gates, and handovers, with the items at each stage.

Questions to answer before a spec:

- Where a lifecycle is declared: a file of its own, a field in each job file, or the
  TypeScript job form in CUE-15.
- Whether cue derives the handovers from the jobs, or the lifecycle declares them.
- Where the graph shows: the TUI, a generated file such as Mermaid, or both. The graph can
  be a later task, but the lifecycle must declare enough to draw it.
- Which commands act on a whole lifecycle, such as pause and resume.
