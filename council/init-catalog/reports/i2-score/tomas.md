The verdict is CHANGES. Several of these findings are high and shared across reviewers, and none is built into the draft.

The decisions in v2 hold. The keys, the glyphs, and the signals-only type are all sound. The blocking finding is the `ship-label` row, which appears on slice-1 screens although slice 1 writes nothing and the approval hold does not exist. Three more must close before building:
- The "no network" claim is false while cue asks GitHub for `has_issues`.
- The `needs` rule checks the `To` step, so `test-gap` is not dropped on mono.
- The `repo` row has no rules.

The start confirmation, the tracker question, and `z`/`D` still have no screens. The facts file also needs a schema, and the snapshot cleanup does not delete a repository's own `.cue/`. Each fix is small. Safety stays 6 until the hold exists.

```json
{"verdict": "CHANGES", "scores": {"coverage": 7, "upstream": 7, "ux": 7, "safety": 6, "cost": 7}}
```
