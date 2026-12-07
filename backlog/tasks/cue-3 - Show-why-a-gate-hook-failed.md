---
id: CUE-3
title: Show why a gate hook failed
status: Done
assignee: []
created_date: '2026-11-06 00:00'
labels: []
dependencies: []
---

## Description

When a gate hook fails, cue stores and shows only the last line of the hook's output. For a
TypeScript gate that throws, the last line is the end of the stack trace, such as
`at async file:///…/.cue/run.ts:10:1`. The message that says what went wrong is on the
first line, so the inbox, `cue show job:<name>`, and the gate log do not say why the hook
failed.

This happened on the first real build of CUE-2: the `ended` hook refused the change with
`refused: contrib/dev-listen/.cue/gate.ts is not a regular file`, but cue showed only the
stack line. Finding the reason took a replay of the hook by hand.

Show the error message itself. For a kit gate, that is the thrown error's message, not the
stack. Keep the full output, within a size limit, where a person can read it, such as
`cue logs item:<id>`. The stored and shown text must not hold a secret from `gate.env`.
