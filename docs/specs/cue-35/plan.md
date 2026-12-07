---
size: simple
stages: []
---

# Plan for CUE-35: Specs that a person can approve in two minutes

## Why this size
- reach: no. The guard, the sandbox, secrets, egress, and the files that a run may change stay the same.
- state: no. The change adds checks to `council.gate.ts` and `spec.gate.ts` and changes the spec format. It changes no store schema and no protocol between processes. The 36 existing specs stay valid, so no upgrade path breaks.
- platform: no. No platform, install path, or service manager is added.
- journey: no. The reviewer still reads one PR and merges it.
- product: no. The task states who it is for (the person who merges a spec PR), the scope (four changes), and success (a spec a person can approve in two minutes). The open questions are design choices that the spec can settle with a suggestion each.

## spec
The spec must cover:

- The decision page: its sections, its limit of about 40 lines, and its place at the top of the spec. Update `docs/specs/README.md`.
- The build appendix: whether it sits below the page or in `docs/specs/<id>/build.md`. Pick one and give the reason.
- The "refer, do not restate" rule for a task with an engineering stage, and how the build run reads both documents. Settle the first open question with a trial on one task before the format applies to all.
- The ended hooks in `council.gate.ts` and `spec.gate.ts`: count words, refuse a document over its limit, and refuse a decision page over its line limit. Give the error text.
- Whether the limits scale with the size that triage gave the task. Suggest one fixed limit per document type unless the audit shows a need.
- What happens to the 36 existing specs. Suggest that the gates apply to new and revised documents only.
- Updates to the stage guides and the spec-draft skill so that the written limits and the checks agree.

Split into two slices:

1. The format and the guides, with the gate checks for the decision page.
2. The word limits for stage documents, and the trial of the two-document build.
