# Specs

A spec says what to build and why, before anyone writes the code. Each spec belongs to one
task in `backlog/tasks/`, and its file name is the task ID in lowercase: `cue-12.md` for
CUE-12.

## How a spec gets here

1. Add a task with the status Idea, and merge it into `main`.
2. The `spec-draft` job (`contrib/dev-cue`) writes a spec and opens a PR on the branch
   `cue/<task id>-spec`. The PR also moves the task to Ready.
3. Review the spec in the PR. Change it, or close the PR to reject it.
4. Merge the PR to approve the spec.

## Format

A spec has two parts. The decision page comes first: merging the PR approves it. The build
appendix follows: it is for the build run and the review. Leave out a section only when it
has nothing to say.

```markdown
# CUE-12: <the task title>

## Decision page
What changes for the user, in a short paragraph. Then the decisions, each with a
suggestion. Then what is out of scope. Then what the guard still refuses (write
"No change" when nothing changes). At most 40 non-blank lines.

## Build appendix
### Problem
Who has the problem, what it costs them today, and how we know.

### Goal
What is true when this is done, in terms that a test or a person can check.

### Design
The change: the files, types, commands, and screens that it adds or changes. Name the
existing code that it follows. Say what changes in docs/design.md.

### Security
What the change allows that was refused before, and the test that shows what is still
refused. Name the attack inputs for internal/guard/attacks_test.go. Write "No change"
when the guard, the policy, and the secrets do not change.

### Tests
The tests to add or change, by file. Every change comes with tests (AGENTS.md).
```

The page holds "Not in scope" and the open questions. Security keeps its full form in the
appendix; the page says only what the guard still refuses.

**The limit.** The decision page is every line before `## Build appendix`. A spec with no
such heading is all page. The spec gate refuses a page over 40 non-blank lines, on a first
run and on a revision, with the error "the decision page has N lines; the limit is 40.
Move the design and the tests under "## Build appendix"". Specs written before this rule
stay as they are.

Keep the prose plain: short sentences, active voice, and one term for each concept.
