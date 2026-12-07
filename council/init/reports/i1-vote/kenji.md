# Iteration 1, Vote: Kenji

I vote for **Ada**. As the auditor, I can follow her design with the least guessing. Hand-offs are typed, each param has a pattern, and the audit emits no commands or hosts. In her design, the model decides which scripts are production; Go token matching fixes that cheaply. Her other flaws (no quit or resume, `⏎` that writes, `gh` in the daemon) are small fixes. The flaws of the others are deeper:
- Rosa: `npm ci` with network, and `.env.production` in the clone.
- Mara: prompt-only jobs fail `cue validate`.
- Priya: one policy for all units.

```json
{"vote": "ada", "scores": {"priya": {"coverage": 8, "quality": 7, "control": 6, "safety": 6, "cost": 6}, "kenji": {"coverage": 7, "quality": 7, "control": 7, "safety": 6, "cost": 7}, "ada": {"coverage": 7, "quality": 8, "control": 6, "safety": 9, "cost": 7}, "mara": {"coverage": 7, "quality": 6, "control": 9, "safety": 5, "cost": 6}, "rosa": {"coverage": 7, "quality": 7, "control": 7, "safety": 4, "cost": 8}}}
```
