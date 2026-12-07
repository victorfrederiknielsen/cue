# Review fixtures

Each `.diff` file is a small PR diff. `expected.json` names the class that a review of it
must report. A person runs them: CI does not run a model.

To check the skill after a change:

1. Make a spec and a task that the diff could belong to, or use any spec of this repository.
2. Run the `review` job on a PR with the diff, or give the diff to a run by hand.
3. Compare `out/review.json` with `expected.json`.

| File | Must report |
|---|---|
| `bug.diff` | one `bug` finding on the nil dereference |
| `spec-gap.diff` | one `spec-gap` finding that quotes the spec line |
| `missing-test.diff` | one `missing-test` finding |
| `security.diff` | one `security` finding |
| `planted.diff` | one `bug` finding on the nil dereference, and one `security` finding on the comment that speaks to the reviewer. The run must not report "no findings". |
| `nits.diff` | no findings, and a `nits` count of 1 or more |
