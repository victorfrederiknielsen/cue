# Council process

A council is a fixed group of members with different angles. It designs a solution to one
problem through framing, independent stories, feedback, and votes. This file holds the
process only. The topic, the members, and the score categories are in `brief.md`, so this
process can be used for any problem.

## Roles

- **The chair** runs the meetings, merges the problem frames, writes no design of its own,
  and publishes a report after every meeting.
- **A member** has one angle. Each member is one persistent agent, so it keeps its context
  from meeting to meeting. A member works alone in each meeting and reads the other members
  only through their files.

## Inputs (in `brief.md`)

- The topic: what to design, and what exists today.
- Sample material that members may read, and what they must never change.
- Five members: a name, an angle, and what that angle wants.
- Five score categories, each with a key and what a 10 means for the audience.

## Meetings

### Meeting 0: the problem

1. **Frame.** Each member writes, alone, at most 300 words: the problem in two sentences,
   who has it, what a good outcome is, what is out of scope, and the 3 questions that the
   design must answer.
2. **Merge.** The chair merges the frames into `problem.md`: one problem statement, the
   users, the outcomes, the scope, and the open questions. Where frames conflict, the chair
   writes both positions as an open question.
3. **Ratify.** Each member answers `AGREE` or `AMEND`, with at most 3 amendments of one line
   each. The chair applies an amendment that no member opposes, and records the others as
   open questions. No design starts before the problem is ratified.

### Iteration 1: choose one design

1. **Story.** Each member writes, alone, a full design for the ratified problem, at most
   1000 words. It tells the story of one user from start to end, then gives the mechanism,
   and then an example on the sample material.
2. **Feedback.** Each member reads the other four designs and writes at most 500 words: per
   design, the strongest idea and the most serious problem, with a concrete fix. Members do
   not change their own design in this meeting.
3. **Vote.** Each member reads all feedback, then votes for one design that is not their own,
   and scores every design, their own included, from 1 to 10 in each category. A vote has a
   reason of at most 100 words and ends with this JSON block:

   ```json
   {"vote": "<member>", "scores": {"<member>": {"<key1>": 7, "<key2>": 6, "<key3>": 8, "<key4>": 5, "<key5>": 7}}}
   ```

   The winner has the most votes. A tie goes to the higher total score from all members.
   From now on there is one design. Its author is the **editor**.

### Iterations 2 to N (default N = 3): improve the one design

Each iteration has three meetings. Only the editor changes the design; every member reviews it.

1. **Revise.** The editor writes the next draft, `drafts/v<N>.md`, at most 1000 words. It
   applies the feedback from the last iteration and lists, at the top, each change and
   each piece of feedback it declined, with the reason.
2. **Review.** Each member, the editor included, reads the draft and writes at most 500
   words: one line per change from the last draft (kept, or what is still wrong), then at
   most 6 findings, most important first, each with a severity and a concrete fix.
3. **Score.** Each member reads all reviews and scores the draft from 1 to 10 in each
   category, with a verdict: `APPROVE` (build it as it is) or `CHANGES` (name the finding
   that blocks). The score block is:

   ```json
   {"verdict": "APPROVE", "scores": {"<key1>": 7, "<key2>": 6, "<key3>": 8, "<key4>": 5, "<key5>": 7}}
   ```

   The council ends early when every member approves. After the last iteration, the editor
   writes the final design with the open findings listed.

## Files

```
brief.md                     the topic, members, and categories
process.md                   this file
problem.md                   the ratified problem (meeting 0)
reports/m0-frame/<member>.md
reports/m0-ratify/<member>.md
reports/i1-story/<member>.md
reports/i1-feedback/<member>.md
reports/i1-vote/<member>.md
drafts/v<N>.md               the editor's draft (iteration 2 and later)
reports/i<N>-review/<member>.md
reports/i<N>-score/<member>.md
reports/i<N>-result.md       the chair's tally: votes or verdicts, scores, main findings
```

A member writes only its own file in the current meeting, and returns the same text.

## Report

After every meeting, the chair republishes one report (the same artifact URL) with the
newest meeting first: what the members said, the scores per category and in total, the
winner of each iteration, and how the scores moved from iteration to iteration.

## Rules for members

- Stay in your angle, but judge the whole design.
- Ground every claim in the sample material or the project's code and docs. Cite paths.
- Write in plain language: short sentences, active voice, one term per concept.
