# Ada, Iteration 2 Score of draft v2

**Verdict: CHANGES.** The blocking finding is the `ship-label` row on the slice-1 screens (chair finding 1, with finding 2).

**Reason.** Draft v2 is the right base: slice 1 gives the run no token, no network and no write. The blocking finding is that the `ship-label` row appears on the slice-1 screens with `w` offered. Neither the approval hold nor the guard limits exist yet. The draft also says "no model" while a run with a model makes the write. Fix both before approval. Also reword "no network", since cue asks GitHub once before the audit. Cover `.cue/` from the repository in `facts.json`, and strip control characters from ticket text. The rest is fixable without a redesign.

```json
{"verdict": "CHANGES", "scores": {"coverage": 8, "upstream": 8, "ux": 7, "safety": 6, "cost": 7}}
```
