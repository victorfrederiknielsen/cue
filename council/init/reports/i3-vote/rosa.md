# I3 Vote: Rosa

I vote for **Priya**. Of the five hooks as written, hers fails least. It pushes `main` by name on `post-commit` and `post-merge`, so it catches setplanner's merges, and it never pushes `HEAD`. Its one gap, a rebase, takes one fix: Ada's forced push and `post-rewrite`. Her slice serves the main sample: the hook, `migration-pending`, and `deploy_marks`, with no TUI. She also dropped "always a mirror". Ada's hook rules are the best, but her own hook misses merges. Kenji's slice cannot serve setplanner. Mara pushes `HEAD`. My design edits the user's hook and lost secret patterns.

```json
{"vote": "priya", "scores": {"priya": {"coverage": 9, "quality": 8, "control": 8, "safety": 7, "cost": 7}, "kenji": {"coverage": 8, "quality": 8, "control": 8, "safety": 7, "cost": 7}, "ada": {"coverage": 8, "quality": 7, "control": 8, "safety": 8, "cost": 7}, "mara": {"coverage": 8, "quality": 7, "control": 9, "safety": 6, "cost": 6}, "rosa": {"coverage": 8, "quality": 7, "control": 7, "safety": 6, "cost": 8}}}
```
