---
id: CUE-24
title: 'Do not start a fix run without a CI log'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: []
---

## Description

When CI fails on a build PR, the `build` gate starts a fix run and gives it `ci.log`. Six
fix runs (rjwex, rm2r2, rfkmw, rqq4v, rj4ui, rwsi5) ended with the same result: "CI logs …
404 BlobNotFound, so the cause is unknown". GitHub no longer had the log, so the run had
nothing to fix. Each such run uses one of the fix rounds (`MAX_FIXES`) and gives no change.

A related case: run rtij9 (a revision) asked "The review says only 'fix ci' and gives no
CI log… Which CI job fails, and what is its error output?"

- The gate checks that it has a log before it adds a fix item.
- When the log is gone, the gate uses another source: the annotations of the check run, or
  a rerun of the failed job followed by a new download.
- When no source gives the failure, the item goes to the inbox with the reason. It does not
  use a fix round.
- A revision that asks to fix CI gets the same log as a fix run.

## Open questions

- Should the gate store the log when it first sees the failure, so a later fix round does
  not depend on GitHub's retention?

## Source

Analysis of 228 run transcripts, 2026-11-04 to 2026-11-09: 31 fix runs, 6 with a missing
log.
