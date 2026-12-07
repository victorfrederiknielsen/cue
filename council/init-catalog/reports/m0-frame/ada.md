## Ada, M0 Frame (security and containment)

**Problem.** The catalogue and the upstream recipes make cue read tickets, issues, PRs and design docs that strangers write, and some recipes write back to people. Today's two recipes are read-only, no network, no secrets (`internal/initaudit/render.go:107-111` sets `hosts: []`, plain read commands). Tracker recipes need `gh` and an MCP tool, and the guard checks only the command prefix and the repo (`internal/guard/bash.go:66-98`).

**Who has it.** A developer or small team that lets cue act on a GitHub repo. A teammate who files an issue is the attacker; the owner sees the effects.

**Good outcome.**
- Every recipe gets the narrowest policy: exact `gh` verbs, `policy.repos`, a `max_egress` cap, one secret per rule (`internal/job/policy.go:113-171`, as in `contrib/dev-listen/listen-team-review.yaml:56-86`).
- `--show` lists each write before `--select`.
- A test proves each refusal, as `refusedSamples` does (`render.go:41`).
- Tracker text cannot widen a policy.

**Out of scope.** Unattended deploys or merges, a web UI, other harnesses (`brief.md:48`). Also out: a wide token or `gh api` without a rule. `gh api` is in `egressCommands` (`policy.go:43`).

**Three questions.**
1. **Read.** How does a job read ticket and PR text with no write path in the same run? Split read and write into separate jobs or runs? Can the gate fetch (outside the sandbox, `prepare`) and hand the run a plain-data item, so the run needs no token and no network?
2. **Write.** What is the narrowest write per recipe: a label, a comment, a draft issue? Does the guard need new limits, such as method, endpoint, or a fixed body template? Today `gh api` and `gh pr review` allow any arguments inside the repo. Which writes need a human confirm in the inbox, which are pre-approved, and how does `--show` display them?
3. **Token and proof.** Which token scope does each recipe need, and where does `config.yaml` `secrets` (`README.md:293-306`) set it? MCP servers run outside the sandbox (`README.md:514`). What test shows that a hostile issue body cannot reach a write, a host, or a repo outside the list (extend `internal/guard/attacks_test.go`, `test/init-e2e.sh`)?

## Not verified
I did not read the guard's argument checks (`checkArgs`, `checkRepo`) in full. Whether `gh api` limits its method or path is open.
