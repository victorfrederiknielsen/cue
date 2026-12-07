## Meeting 0, Frame (Lena, upstream and trackers)

**Problem.** cue init suggests jobs only from `merge` onward (`internal/initaudit/recipes.go:35,46`: both recipes start at `merge`, read-only). Ideas, specs, issues and tickets stay unconnected to code, and no recipe reads or writes a tracker.

**Who has it.** A developer or small team that automates a GitHub repo with cue. The evidence is that the specs already exist but nothing tracks them: setplanner keeps 22 design docs in `docs/design/` (e.g. `locks.md:1-3`, dated, with "the user's decisions") and has no CI. I found no Linear reference in mono's `.context/`, `knowledge/` or `.github/` (grep returned nothing). Not verified: where Acmecorp's tickets live.

**Good outcome.**
- The audit finds upstream sources from evidence: the docs folder, `.github/` templates, and CODEOWNERS.
- It suggests a few read-only jobs first: spec-to-issue gap list, PR-to-ticket link check.
- A tracker write is opt-in, with one narrow egress rule.
- The user sees what the job writes and where before `--select`.

**Model to copy.** `contrib/dev-listen/listen-team-review.yaml` already shows a safe write. It uses `gh api` and `gh pr review` bound to `secret: GH_TOKEN` (lines 73-77), and a single Slack MCP tool pinned to one channel (78-79). It also pins `hosts: [api.github.com, github.com]` (80), `max_egress: 6` (82) and a `repos` allowlist (61-70), and the PR text is read through a gate, not a prompt.

**Out of scope.**
- Merges or deploys without a human.
- A web UI.
- Harnesses other than Claude Code.
- Writing to Linear before `gh` works.
- Free-form LLM YAML (Go renders jobs, per `i3-result.md:19`).

**Three questions the design must answer.**
1. Which upstream recipes (`idea → spec`, `spec → code`, `code → merge`) fit the current `From/To` model, and what is each one's typed `Param` and `Does` sentence? Today's `Param.Kind` allows only glob, path and branch (`recipes.go:16`), with no `repo` or `tracker` kind.
2. How does a job read issue, PR or ticket text without that text steering it? The text must pass through a gate as data. Does the Linear MCP read then need a separate read-only tool allowlist?
3. How does a write reach people safely? Each write needs a narrow egress entry, a `max_egress` cap and a confirmation, and Ada's refusal tests must show what it still blocks.
