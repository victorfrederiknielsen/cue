---
size: medium
stages: engineering
rounds: 2
---

# Plan for CUE-10: Show a council's screens in its PR while it runs

## Why this size
One reason applies: **reach**. Multi-line run text goes to GitHub with the gate's token, so the secret scan, the fence, and the size limits decide what a run with no network can send out. The other open questions follow from that design. The new report channel adds to CUE-6 and breaks no old job file, so **state** does not apply. The product scope is set by the task (screens per round, `council-ux` first), and the journey extends the CUE-6.2 step comment, so neither **product** nor **journey** applies.

## engineering
- Personas: security, go-engineer, operator
- Focus:
  - How does a run report a screen file without reaching GitHub: a new report verb or flag, or a per-round file convention that the progress hook reads?
  - What are the rules for a multi-line screen: a fence that the text cannot close, a secret scan of every line, and no image, link, or HTML?
  - What are the limits per screen, per round, and per PR, so a long council does not flood the PR?
  - Which jobs post per round: `council-ux` only, or also the other councils and the `council-ux` prototype?
  - How does the gate keep one comment per round next to the CUE-6.2 step comment, and how does it update or refuse a comment after a retry?
- Scores:
  - exfiltration: a run with no network cannot send data out through a screen. 10: a test proves that no screen text renders an image, link, mention, or HTML, and the secret scan covers every line.
  - flood-control: a long council does not flood the PR. 10: fixed limits per screen, round, and PR, with a stated behavior at each limit.
  - reuse: the design reuses `safeText` and the CUE-6.2 progress hook. 10: one text path for all run text, with no second filter.
  - reviewer-view: a person who follows the PR sees each round's screens at 80x24. 10: one comment per round, readable without the run's files.

## spec
The spec must cover the report channel, the screen rules (fence, scan, limits), the jobs that post, and the comment lifecycle. It must keep the "Screenshots" section of the final PR body as today. The work should split into two slices: first the gate side (`safeText` for screens, limits, comment posting, tests), then the `dev-council` skill and the report channel in the run.
