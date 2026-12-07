---
size: simple
stages: []
---

# Plan for CUE-32.4: CUE-32.4: Show revisions in `cue show`, `cue logs`, and the TUI

## Why this size
A slice of CUE-32, whose design is approved in `docs/specs/cue-32/` and `docs/specs/cue-32.md`. It needs no council.

## spec
This slice follows CUE-32 (slice 1). Its design is in
`docs/specs/cue-32/engineering.md`, section "`cmd/cue` and the TUI".

`cue show item:<id>` prints one line under the status, such as
`revision 2 of 3: writer vic, review 2381234567`, and one line per refused request, such as
`request 2381234599 refused: limit`. The TUI item detail shows the same lines, and the item
row shows `r2`. The lines hold only validated fields, so no review text or terminal escape
reaches the screen. `cue logs item:<id>` gets one line per request decision: `n/max`, the
request ID, the login, and the state. Add screen captures to the tests
(`TestDrive` in `internal/tui/drive_test.go`) and cover a login with an escape sequence.
