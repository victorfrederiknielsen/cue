# Iteration 3, Vote: Ada

I vote for Priya. As written, her hook is the safest of the five:
- it pushes `main` by name, never `HEAD`;
- it never edits an existing hook or `core.hooksPath`;
- `post-merge` catches merges, which mine misses.

Her slice is also the only one a user can try on setplanner: it has the hook, `deploy_marks`, and `cue mark deployed`. Her gaps have agreed fixes: force the push on a rebase, and archive a readable clone.

The others have worse hook problems. Mara pushes `HEAD` as `main`. Rosa chains the user's hook and drops secret patterns. Kenji's unfiltered `reference-transaction` can abort ref updates.

```json
{"vote": "priya", "scores": {"priya": {"coverage": 8, "quality": 8, "control": 8, "safety": 7, "cost": 7}, "kenji": {"coverage": 8, "quality": 8, "control": 8, "safety": 6, "cost": 7}, "ada": {"coverage": 8, "quality": 8, "control": 7, "safety": 7, "cost": 7}, "mara": {"coverage": 8, "quality": 7, "control": 9, "safety": 6, "cost": 6}, "rosa": {"coverage": 7, "quality": 7, "control": 7, "safety": 5, "cost": 8}}}
```
