# CUE-35.2: Word limits for stage documents, and a trial of the two-document build

## Decision page

**What changes.** `council.gate.ts` refuses a stage document over its word limit: 1,500
words for `prd`, 2,000 for `ux`, and 2,500 for `engineering`. The count skips fenced
blocks. The check runs on a first run and on a revision. The error holds counts only and
says how to fix the document. The three stage guides and `skills.test.ts` agree with the
check. This slice does not change the spec-draft skill. The rule "refer, do not restate"
waits for a trial that a person runs (decision 4).

**Decisions** (merging accepts each suggestion):

1. One fixed limit for each stage. It does not scale with the size that triage gave.
2. The 55 existing stage documents stay as they are. A revision of one that is over its
   limit is refused until the run cuts it. Suggestion: accept this, as slice 1 does for
   old specs.
3. An unclosed fence counts as prose. A document cannot hide text under a fence that it
   never closes.
4. The trial is a person's task, not a build step. The appendix lists its steps and the
   two outcomes. Suggestion: run it on CUE-13 (it has an engineering document, a spec,
   and a build). Until then, the spec-draft skill stays as it is.
5. After the trial, a person edits the spec-draft skill by hand: the "refer" text if the
   build was good, the "limit repeated text" text if it missed detail. No later slice
   waits for the trial.

**Not in scope.** A word limit for a stage that has none. A limit for the spec. The
"refer, do not restate" text in the skill. A rewrite of any existing document.

**What the guard still refuses.** No change. The check reads the text of `out/doc.md`,
which the gate already reads. It adds no tool, path, or network access for a run.

## Build appendix

### Problem

The stage guides state limits (`prd.md:21`, `ux.md:30`, `engineering.md:53`). Nothing
checks them. The only check on a document is its size: `MAX_DOC = 128 * 1024`
(`council.gate.ts:47`), which a long document passes. A reviewer reads a document that is
over its limit, or merges without reading it. The slice before this one limited the spec
page (`checkPage`, `lib.ts:1825`). The stage documents have no such limit.

### Goal

- A first run with a `prd` over 1,500 words, a `ux` over 2,000, or an `engineering` over
  2,500 (prose only) is refused, and nothing is pushed.
- A revision that writes such a document is refused with one failed comment.
- A stage with no limit has no check.
- The written limit in each guide equals the number in the code, and a test fails when
  they differ.
- A person has a written procedure for the trial of the two-document build.

### Design

**The count.** Add to `lib.ts`, next to `pageScan` (`lib.ts:1798`):

```ts
/** The words of the prose: runs of non-space characters outside fenced blocks. */
export function proseWords(text: string): number;
```

`proseWords` reads the text line by line. It tracks fences as `pageScan` does: a line that
starts, after leading space, with three backticks or three tildes opens a fence, and the
same mark closes it. It counts the whitespace-separated words of the other lines. The
fence lines do not count. When the text ends inside an open fence, `proseWords` counts
the lines of that fence as prose, and returns the full count (decision 3). Move the fence
scan into one helper that `pageScan` and `proseWords` both use.

**The limits and the check.** Add to `council.gate.ts`, next to `MAX_DOC` (line 47):

```ts
/** The most words of prose that a stage document may have. A stage not listed has no limit. */
export const STAGE_WORDS: Record<string, number> = { prd: 1500, ux: 2000, engineering: 2500 };
/** null when the document fits; else the reason, without any text of the document. */
export function checkWords(stage: string, text: string): string | null;
```

`checkWords` returns null when the stage has no entry or the count is at or under the
limit. Else it returns `the ${stage} document has ${n} words; the limit is ${max}. Fenced blocks do not count. Cut the prose`.
Both numbers are plain digits. The reason holds no text of the document.

**Where it runs.** In `council.gate.ts`:

- `ended`, first run: call `checkWords(d.stage, doc)` right after the empty-document
  check (line 279), and before the prototype block (line 281). Throw
  `refused: ${path}: ${why}. Fix ${join(dir, "out", "doc.md")} and retry the item`. This is
  the form of the refusal at line 316. A draft PR that exists stays a draft, as it does
  for the other refusals.
- Revision: pass `validate` to `reviseDocument` (line 252). It calls `checkWords` and
  throws `refused: ${why}`. This follows `revise` in `spec.gate.ts:324`. `reviseDocument`
  runs `validate` before `checkMarkdown` (`lib.ts:2112`) and posts `failed` on a refusal.

**The guides.** In each of `stages/prd.md`, `stages/ux.md`, and `stages/engineering.md`,
write the same sentence form: `At most N words. The limit counts prose. It does not count
fenced blocks. The gate refuses a longer document.` `ux.md` says that a mock-up is a
fenced block. Keep the other rule text of each guide. In `skills/dev-council/SKILL.md`,
where the chair writes `doc.md` (line 81), add: "Count the words of the prose before you
finish. The gate refuses a document over the limit of its stage."

**Other documents.** `contrib/dev-cue/README.md`, the checks list near line 147: add the
word limits. `docs/design.md`, the council paragraph near line 1755: add "a stage document
over its word limit is refused".

**The trial.** The build run changes no skill for it. A person does these steps:

1. Pick a finished task with an engineering stage. Suggestion: CUE-13.
2. Copy its `docs/specs/<task>/` and its task file (status Idea) into a scratch repository
   with the same code as the commit before the task's build.
3. Run `spec-draft` there. The prompt adds: "The spec holds the scope of the slice, the
   differences from the engineering document, and the settled questions, with references
   to its sections. Do not copy its design."
4. Run `build` on the short spec. The run reads the spec and the engineering document.
5. Compare the build with the existing build: the files, the tests, and each behavior that
   the engineering document names. List every detail that the short spec lost.

**The outcomes.** The build matches: edit `skills/spec-draft/SKILL.md` to say "refer, do
not restate" for a task with an engineering stage, and add the check to `skills.test.ts`.
The build misses detail: keep the design in the appendix, and edit the skill to say "Do
not repeat a paragraph of the engineering document; refer to its section". Record the
result in the PR that edits the skill.

### Security

No change. The check reads `out/doc.md`, which the gate already reads and cleans. The
error text holds counts, so a document cannot put its text into a log or a PR comment
through it. No attack input for `internal/guard/attacks_test.go`: the guard, the policy,
and the secrets do not change.

### Tests

`contrib/dev-cue/lib.test.ts`, for `proseWords`:

- Words in prose count; words in a backtick fence and in a tilde fence do not.
- The fence lines do not count. A fence of four backticks closes with four.
- An unclosed fence counts as prose.
- `pageLines` and `checkPage` keep their results (the existing tests pass).

`contrib/dev-cue/plan.test.ts`, near `council ended commits an engineering document`
(line 449):

- `ended` refuses a `prd` of 1,501 words with `/the prd document has 1501 words; the limit is 1500/`.
  It makes no GitHub call, and the branch does not exist.
- A `prd` of exactly 1,500 words, and an `engineering` document with 3,000 words in
  fenced blocks and 2,500 in prose, pass.
- A stage with no entry in `STAGE_WORDS` (call `checkWords("other", ...)`) returns null.
- The error holds the counts and no text of the document.
- A revision with a `ux` document over 2,000 words posts `failed` and pushes nothing.
  Follow the test at line 1125.
- The over-limit refusal comes before the prototype push: with `vars.prototype`, no
  `-proto` branch exists after the refusal.

`contrib/dev-cue/skills.test.ts`, with `flat()` (line 49): for each of the three guides,
the number in `At most N words` equals `STAGE_WORDS[stage]`, and the text says that fenced
blocks do not count. The `dev-council` skill says that the chair counts the words. Change
the existing test at line 64 to the new sentence of `engineering.md`.
