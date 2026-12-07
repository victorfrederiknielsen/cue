## Score of draft v2 (Mara)

Verdict: CHANGES. The draft keeps the right decisions (the `z` and `D` keys, `·` and blank, type as signals). It is not ready to build.

Two blocking findings:
- **Missing screens.** The start confirmation, the tracker question, `z` on a declined row, `D` on a written row, and a cancelled audit have no mockup. Several mockups are also short of their height, and one line is 81 columns.
- **Slice 1 shows a slice 2 write.** `ship-label` appears with `w` on the slice 1 screens, but the approval hold does not exist yet.

The chair's safety claims also need rewording: "no model in its write path" and "no network" are both false as written. The `needs` rule and the `repo` unit still need rules.

```json
{"verdict": "CHANGES", "scores": {"coverage": 7, "upstream": 7, "ux": 6, "safety": 6, "cost": 6}}
```
