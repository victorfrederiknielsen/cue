# Iteration 2, Vote: Ada

I vote for Rosa. Her empty audit `cwd` and the deletion of `.claude/` and `.mcp.json` are the only defence that the designs wrote against a hole the chair confirmed in cue today (`claude.go:111-114`). She costs every part honestly, about 3,100 lines with no new dependency.

Her gaps can be fixed:
- a plain `npm ci` with no host check;
- skills in `~/.claude/skills`;
- `build` with no write grant;
- signals deleted along with `.claude/`.

Kenji's taint propagation is close, but his gate holds the full `gh` token. My own design missed the child processes in `setup.ts`, and still shows model text in `why`.

```json
{"vote": "rosa", "scores": {"priya": {"coverage": 8, "quality": 8, "control": 8, "safety": 5, "cost": 6}, "kenji": {"coverage": 8, "quality": 8, "control": 8, "safety": 6, "cost": 7}, "ada": {"coverage": 7, "quality": 7, "control": 8, "safety": 7, "cost": 7}, "mara": {"coverage": 7, "quality": 7, "control": 9, "safety": 5, "cost": 6}, "rosa": {"coverage": 7, "quality": 7, "control": 8, "safety": 7, "cost": 8}}}
```
