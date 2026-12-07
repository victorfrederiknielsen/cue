---
id: CUE-2
title: Add a description to jobs
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

A job file has no field that says what the job does. Its purpose is only in YAML
comments, and cue shows those nowhere: `cue jobs`, `cue show job:<name>`, and the TUI
show the name, the trigger, and the state. With more jobs, or jobs from a teammate, you
must open each file to know what it does.

Add an optional `description` to the job file: one sentence of plain text, with a length
limit. Show it where a person looks at one job: `cue show`, `cue validate`, and the job's
detail block in the TUI. `cue jobs` keeps its columns; `cue jobs --wide` adds the
description. The TUI keeps the council's rules in the README.

A gate belongs to one job, so the job's description covers the gate. Gates get no field
of their own.

Give the jobs in `contrib/` a description, and update `schema/job.v1.json`.
