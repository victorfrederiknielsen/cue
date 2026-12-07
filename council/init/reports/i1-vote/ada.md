# Iteration 1, Vote: Ada

I vote for Kenji. His inventory runs in Go before the LLM, and it is the only snapshot that is safe as written: it subtracts the deny globs from `git ls-files`. That subtraction caught the tracked `.env.production`. `dropped[]` and the "needs a decision" rule for check jobs keep the user's trust honest.

His worst problem, a check in the live tree, is easy to fix with an item-folder archive. Mara has the best control, but her prompt-only jobs fail `Validate` (`job.go:279`), and her repository note carries injection into every run. Rosa's snapshot reads `.env.production`, and her `npm ci` gets network access.

```json
{"vote": "kenji", "scores": {"priya": {"coverage": 8, "quality": 7, "control": 7, "safety": 5, "cost": 6}, "kenji": {"coverage": 8, "quality": 8, "control": 7, "safety": 6, "cost": 7}, "ada": {"coverage": 6, "quality": 7, "control": 5, "safety": 8, "cost": 7}, "mara": {"coverage": 7, "quality": 6, "control": 9, "safety": 5, "cost": 5}, "rosa": {"coverage": 6, "quality": 6, "control": 7, "safety": 4, "cost": 9}}}
```
