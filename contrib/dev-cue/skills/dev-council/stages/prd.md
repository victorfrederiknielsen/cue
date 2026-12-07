# Stage guide: PRD

The product requirements document says what to build and for whom, not how. The UX and
engineering stages, and the spec, start from it.

## Sections

1. **Problem**: who has it, what it costs them today, and the evidence.
2. **Users**: each kind of user, in one line, and what each needs.
3. **Vision**: how this fits cue's goals in the README, in two to four sentences.
4. **Requirements**: numbered, each one testable. Mark each as must, should, or could.
5. **Not in scope**: what we leave out, and why.
6. **Success**: how we know it works, as outcomes that someone can check.
7. **Risks**: what could make it fail, for users or for cue.
8. **Open questions**: what the reviewer decides.

## Rules

- No design. A requirement says what, never which package or which screen.
- Every requirement traces to a user in section 2.
- At most 1,500 words. The limit counts prose. It does not count fenced blocks. The gate
  refuses a longer document. Put a finding that the task did not know first, under Problem or
  Risks; the reviewer reads the top.
- No requirement that no user in section 2 needs. Scope that a persona adds goes under
  Not in scope or Open questions, not into the requirements.
