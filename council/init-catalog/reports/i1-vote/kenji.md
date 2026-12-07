# Iteration 1, Vote (Kenji)

**Vote: Mara.** Her design is the best base to build on. It has the only full mockups, with an audit-running state and a write-confirm screen at both sizes. It adds `.cue/facts.json`, which I can cite with the existing evidence check. It checks each suggestion on arrival, so no unchecked state exists. It confirms a write by a typed repo name. The fixes are small: reset on `z`, the issue number parsed by Go from GitHub's closing references, blank kept on a cancelled audit, and a repo-level row. My own design ranks last on ux because its child rows overflow on mono.

```json
{"vote": "mara", "scores": {"tomas": {"coverage": 7, "upstream": 6, "ux": 6, "safety": 7, "cost": 6}, "lena": {"coverage": 7, "upstream": 7, "ux": 7, "safety": 7, "cost": 6}, "mara": {"coverage": 7, "upstream": 6, "ux": 9, "safety": 7, "cost": 7}, "kenji": {"coverage": 8, "upstream": 7, "ux": 5, "safety": 6, "cost": 7}, "ada": {"coverage": 5, "upstream": 5, "ux": 5, "safety": 8, "cost": 5}}}
```
