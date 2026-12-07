# Iteration 2, Vote: Kenji

I vote for **Ada**. All five designs adopted her fenced install. Her e2e fixture tests the hostile-text path end to end. She found that runs load project settings today (`internal/harness/claude.go:113`). Her flaws need no redesign:
- `--local` counts as production;
- `why` is free model text;
- `test:admin` passes the scan.

The other designs still carry deeper risks:
- Mara: plain `npm ci` with a full `GH_TOKEN`, so a tracked `.npmrc` can send the token to another host.
- Priya and Rosa: Full Disk Access.

My own loses safety for the token and `--offline`.

```json
{"vote": "ada", "scores": {"priya": {"coverage": 8, "quality": 7, "control": 7, "safety": 5, "cost": 6}, "kenji": {"coverage": 7, "quality": 8, "control": 7, "safety": 6, "cost": 7}, "ada": {"coverage": 7, "quality": 7, "control": 7, "safety": 8, "cost": 7}, "mara": {"coverage": 7, "quality": 7, "control": 9, "safety": 5, "cost": 7}, "rosa": {"coverage": 7, "quality": 7, "control": 7, "safety": 5, "cost": 8}}}
```
