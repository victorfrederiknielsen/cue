# Iteration 2, Score of draft v2 (Kenji)

**Verdict: CHANGES.** The blocking finding is the `needs` rule. It tests the hand-off's `To` step, so `test-gap` still passes on mono, where CI already runs the checks. It needs an explicit `fills` step per recipe. Close behind are the unruled `repo` unit (reserved slug, which steps it carries, repo-wide flag) and `ship-label` on the slice-1 screens, since the approval hold does not exist. The facts schema, the `.cue/` replacement (the chair confirmed that `snapshot.go` does not delete it), and the "no network" wording are small fixes. The design is sound and close. The catalogue and the layout are good. Safety is held back by the unbuilt hold.

```json
{"verdict": "CHANGES", "scores": {"coverage": 7, "upstream": 7, "ux": 8, "safety": 7, "cost": 7}}
```
