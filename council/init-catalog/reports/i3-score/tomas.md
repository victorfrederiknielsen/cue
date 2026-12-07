Approve, with the findings in `_chair.md` applied. None of them blocks building. The v3 decisions all hold: the keys, the glyphs, signals-only facts, `fills`, the `repo` unit, and a read-only slice 1.

The one finding that changes what the first build contains is moving `pr-link`, the GitHub ask, `GH_READ`, and the tracker question to a slice 1b. That is a cut, not a redesign. It also makes "no network" fully true. The other fixes are small:
- Shorten the legend.
- Use a form for the tracker question.
- Mark the `repo` row's absent steps.
- Check the `markers` paths.
- Write one part file per step.

Safety holds at 7. Slice 2's approval hold is new code that does not exist yet, so slice 2 is untested.

```json
{"verdict": "APPROVE", "scores": {"coverage": 8, "upstream": 7, "ux": 8, "safety": 7, "cost": 7}}
```
