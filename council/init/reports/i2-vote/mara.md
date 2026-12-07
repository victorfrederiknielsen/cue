# Iteration 2, Vote: Mara

I vote for **Ada**. Her fenced install is now the council's answer for `node_modules`
(5 of 5). Her e2e fixture proves the fence in one run. Her finding on `--setting-sources`
(`internal/harness/claude.go:113`) closes a hole in cue as it is now. For the user, she
keeps my screen, the `⏎` preview, the red row on a widened edit, and the inbox result.
Her flaws are small: `why` is model text on screen, and her `--local` matches are false
positives. My own design leaks `GH_TOKEN` through a tracked `.npmrc`. It also leaves
`.claude/` in item folders.

```json
{"vote": "ada", "scores": {"priya": {"coverage": 9, "quality": 8, "control": 8, "safety": 6, "cost": 7}, "kenji": {"coverage": 8, "quality": 8, "control": 8, "safety": 7, "cost": 7}, "ada": {"coverage": 8, "quality": 8, "control": 8, "safety": 9, "cost": 7}, "mara": {"coverage": 8, "quality": 7, "control": 9, "safety": 6, "cost": 7}, "rosa": {"coverage": 7, "quality": 7, "control": 8, "safety": 6, "cost": 8}}}
```
