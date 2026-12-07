## Ada, M0 Ratify

**AMEND**

1. **Open questions, 3 (Parameters):** Add that a tracker, repo, or label parameter that comes from repository text (README, `.github/`) never fills `policy.repos` or an egress rule alone. Go checks it against `git remote` or a value that the user confirms in `--show`. A hostile README could otherwise point a write at another repo.
2. **Outcomes, 4:** Change "plain data" to "untrusted data". A run that reads tracker text holds no write rule or write token. Any recipe that writes needs its own separate job, and every write that reaches people waits for a human confirm in the inbox by default. Listing the write in `--show` is not enough.
3. **Out of scope:** Add MCP write tools, `gh api` with a free method or path, and any recipe that reads and writes a tracker in one run. These stay out until a guard limit (method, endpoint, fixed body) exists and `internal/guard/attacks_test.go` tests it. Today `gh api` and `gh pr review` accept any arguments inside the listed repos (`internal/guard/bash.go:66-98`).
