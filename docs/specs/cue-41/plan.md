---
size: large
stages: ux, engineering
rounds: 2
---

# Plan for CUE-41: Answer a run's question on its PR

## Why this size
- **state**: a question gets a type and choices, and the report protocol (`cue report needs-input`), the items store, and `cue reply` must carry them. Old items without a type must still work.
- **journey**: one question reaches the person on three surfaces (PR comment, TUI inbox, `cue reply`), and the reply form must mean the same on each.
- **reach** does not apply: the task limits PR comment text to an answer, under the trust rules of revisions (CUE-4). The security persona still sits in the engineering stage to check that limit.
- **product** does not apply: the task already says who answers, where, and what success means.
- Two reasons make the plan large. No prd stage is needed, so there are two stages.

## ux
- Personas: user (as a person who reviews PRs on GitHub and rarely uses the terminal), ux-designer, operator
- Focus:
  - What does the PR comment say for each type (choice, fact, "do this and tell me when it is done")?
  - How does the person answer in the PR, and how do they know the run received it?
  - What does the TUI reply form show for each type, so that "done" has one meaning?
  - How are "Decisions for you" shown as a settle-in-place list on the PR?
  - Where does a question go when the item has no PR yet?
- Scores:
  - one-meaning: each reply word has one meaning on every surface. 10: "done" can only mean "task finished" and only for the do-and-tell type.
  - pr-native: a person answers without leaving GitHub. 10: no terminal and no session lookup are needed.
  - no-guess: a vague reply is not accepted as an answer. 10: a reply that does not fit the type gets a prompt, not a guess.
  - feedback: the person sees that the answer arrived and what the run did with it. 10: the PR shows the answer and the resume.

## engineering
- Personas: go-engineer, security, maintainer, release-engineer
- Focus:
  - What is the question record (type, choices, suggested answer), and how does the store migrate old items?
  - Does an answer on the PR resume the same session, as `cue reply` does, or start a revision?
  - How does the trust rule of revisions (`requestFrom`) apply to answer comments, and how is the answer limited to data?
  - How does the gate post the question comment, find the answer, and stay within the GitHub call budget?
  - How do "Decisions for you" become structured questions without a free-text parse that breaks?
- Scores:
  - trust-parity: an answer comment has the same trust limits as a revision request. 10: an untrusted or edited comment never reaches a run.
  - old-items: items and job files from before this change work unchanged. 10: no migration step for the user.
  - one-path: `cue reply`, the TUI, and the PR comment end in one code path that records the answer. 10: no surface has its own logic.
  - call-budget: polling for answers stays inside the GitHub call limits. 10: no extra call when no `updated_at` changes.
  - no-pr-case: a question with no PR yet has a defined route. 10: the route needs no manual step.

## spec
The spec must cover the question record and its types, the PR comment format, the answer rules and trust checks, the TUI and `cue reply` forms, the no-PR route, the session-resume versus revision choice, and the "Decisions for you" structure. Split the work into slices: (1) the question record and typed `cue reply` and TUI forms, (2) the PR comment and the answer from a trusted author, (3) "Decisions for you" as questions.
