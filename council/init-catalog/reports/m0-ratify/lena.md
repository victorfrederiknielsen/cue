## Meeting 0, Ratify (Lena)

**AMEND**

1. **Out of scope.** Add "Linear writes in the first slice; GitHub Issues and PRs through `gh` come first". The model to copy is `contrib/dev-listen/listen-team-review.yaml:73-80`, which uses `gh` and one pinned MCP tool, and no Linear reference was found in the sample repos.
2. **Open questions (new 10).** Add "How does a job link a ticket to its PR and code: `Closes #n`, a branch name, or a path cited in the spec? Where is that link stored so the next run does not repeat it?" Outcome 3 needs it, and no question covers it.
3. **Open question 4 and Outcome 4.** Say that the gate, not the run, holds the read token, and that the token comes from `secrets` in `config.yaml` with the narrowest read scope. "No token in the run" is otherwise unclear, because the gate needs a token to fetch (see `GH_TOKEN` in `contrib/dev-listen/listen-team-review.yaml:7-8`).
