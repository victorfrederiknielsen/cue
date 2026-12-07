# CUE-36: Measure a council against a plain run

## Problem

The council jobs are 40% of the cost of cue (25 of 327 runs, $136 of $345). `council-engineering` alone has 17 runs at $6.00 on average, against $1.34 for a build run and $0.88 for a spec-draft run. Nobody has measured what a council adds over one plain run on the same model. The user asked this on 2026-11-06 ("reason if they've significantly improved what a simple query would've done"). The plan was never run.

Without the measurement, the triage rule (`contrib/dev-cue/skills/triage/SKILL.md`, step 4 and 5) rests on a guess: a council costs "5 to 10 times a spec", and that is worth it for five reasons. Nothing shows that it is.

## Goal

When this is done:

1. Three finished engineering documents have a plain twin: one run, the same model, the same input. The twins are in the repository, outside `docs/specs/`.
2. A report in `docs/measure/council-vs-plain/report.md` gives, for each of the three tasks, the cost, the length, and a quality list of what only the council found and what only the plain run found.
3. A person has judged the quality list, in the report's PR.
4. The triage rule says which tasks get a council, how many personas, and how many rounds, with the report as its reason (slice 2).

## Not in scope

- The polling of the council runs (`wc -w doc.md`, `ls out/council`). Treat it as a separate task.
- The spec that restates the council documents (CUE-35). This spec does not touch it.
- A comparison of the PRD and UX stages. See "Decisions made" in the summary.
- A test with cheaper models for the personas. See Open questions.
- Any change to `council-engineering`, `council.gate.ts`, or the `dev-council` skill.
- A change to the 17 existing engineering documents.

## Design

### The sample

Three tasks, chosen from the finished engineering stages in `docs/specs/*/engineering.md`. A task qualifies when all of these hold:

- Its plan has `stages: engineering` only. Then the council's input is the task, the plan, and the code, with no PRD or UX document that a plain run would also need.
- Its engineering run ran no spike. This excludes CUE-13.
- Its engineering document was merged, so that it is the approved result of the council.

From the qualifying tasks, the sample takes one small, one medium, and one large document, so that the result shows whether size changes the answer:

| Task | Plan | Document | Why |
|---|---|---|---|
| CUE-11 | medium, 2 rounds | 112 lines, one revision | smallest document |
| CUE-15 | medium, 2 rounds | 216 lines | middle |
| CUE-18 | medium, 2 rounds | 323 lines | largest of the qualifying plans |

The sample is a list in the job file (`vars.sample`), so that a reviewer can change it in the PR. The build checks that the three differ in document length and in council cost. A council cost comes from `cue stats --by run` for the item `<task>:engineering`.

### The plain run

One run of a new job, `council-plain`, for each task:

- **Model.** `opus`, as in `council-engineering.yaml`.
- **Input.** The task file and the plan as they were when the council started, and the worktree at the commit that the council took as its base. The commit is the parent of the first commit on `cue/<task>-engineering`. The earlier council document is not in that worktree. The gate checks this and refuses an item where `docs/specs/<task>/engineering.md` exists.
- **Instructions.** The stage guide `skills/dev-council/stages/engineering.md`, and the plan's "Focus" and "Personas" lines as plain context. There are no subagents and no rounds. One run writes one document.
- **Same limits as the council.** The same read policy, commands, and spike rule (3 of 5 minutes) as `council-engineering.yaml`. The policy has no `agents` entry. The cost limit is `max_cost: 30.00`.
- **Trigger.** Manual only. The job reports an item for each task in `vars.sample` that has no plain document yet. `cue run` starts it.
- **Output.** The gate commits the plain document to `docs/measure/council-vs-plain/<task>.plain.md` on the branch `cue/cue-36-plain`. A new path outside `docs/specs/` means that no real spec changes. The gate follows the item, preparation, and hook pattern of `council.gate.ts` (`contrib/dev-cue/council.gate.ts:74`) and reuses its checks on document size (`MAX_DOC`, line 47).

New files:

- `contrib/dev-cue/council-plain.yaml`: the job.
- `contrib/dev-cue/plain.gate.ts`: the gate.
- `contrib/dev-cue/skills/plain-engineering/SKILL.md`: the skill. It reads the stage guide and writes `out/doc.md` and `out/summary.md`.
- `contrib/dev-cue/plain.test.ts`: the gate tests.
- `contrib/dev-cue/testdata/council-plain.job.ts`: the job as plain data, as `testdata/council-engineering.job.ts` is for its job.

`contrib/dev-cue/README.md` gets one row in the job table and a short section "Measuring a council". `docs/design.md` does not change.

### The measures

The report has one table for each task, and a summary table.

| Measure | Council | Plain | Source |
|---|---|---|---|
| Cost | all runs of `<task>:engineering`, with its revisions | the plain run | `cue stats --by run`, pasted into the report |
| Length | lines and words of the merged `engineering.md` | lines and words of the twin | `wc -l`, `wc -w` |
| Words in the Summary section | count | count | `wc -w` |

**The quality list.** For each task, a model reads both documents and writes two lists:

- **Only the council.** Each decision or risk that the council document states and the plain document lacks.
- **Only the plain run.** The reverse.

A **decision** is a choice that the document makes in Design, Data and state, Alternatives, or Open questions. A **risk** is a stated hazard in Security or Rollout. Each entry has one line, the section it comes from, and a mark: *material* (a wrong choice would change the build or break an existing user) or *minor*. Two entries that say the same thing in other words count as found by both.

The comparison is a separate run, item `<task>:compare`, in the same job. It uses the same model, reads both documents with their sources hidden (the files are named A and B in a random order that the gate records), and writes `out/compare.md`. This keeps the council document from being read as the winner. The gate refuses a compare run that has no list for both sides.

**A person judges the list.** The report's PR is the place. Merging the PR does not accept the list: the reviewer marks each *material* entry as real, wrong, or doubtful, in a comment or in the file. The report ends with the counts after the judgement.

### The report

`docs/measure/council-vs-plain/report.md` has these sections:

1. **Answer**: one paragraph. Does the council add value, and for which tasks?
2. **Table**: the measures for the three tasks.
3. **What only the council found**, and **what only the plain run found**, per task, with the person's marks.
4. **Cost per material finding**: the council's extra cost divided by the count of material findings that only it made. The same for the plain run.
5. **Limits of this test**: three tasks; one plain run each, so run-to-run variation is not measured; the personas' input differs in that the council saw the plan's personas.

The gate that merges the plain documents does not write the report. The report is written by the last compare run, from the three `compare.md` files, in a second PR on `cue/cue-36-report`. The person pastes the `cue stats` output into the PR comment that the job asks for, because a gate cannot read the cost of runs of another job (open question 3).

### Slice 2: the triage rule

Slice 2 reads the judged report and changes the rule. It is a separate task (`CUE-36.2`) because it waits for a person to judge the quality list. It changes `contrib/dev-cue/skills/triage/SKILL.md` (steps 4 to 6 and the size table) and, where the numbers change, `max_rounds` in `contrib/dev-cue/triage.yaml` and the checks in `triage.gate.ts` (`planRule`) with `plan.test.ts`. The text for slice 2 is in `out/slices/2.md`.

## Security

No change to the guard, the policy engine, or the secrets. `council-plain.yaml` is a new job file whose policy is the policy of `council-engineering.yaml` without `agents`. It adds no command, no read path, no egress, and no secret. The new job runs model-written spikes under the same limits as the council: no network, no secret, and no model key.

The job reads a task file and two documents as data. The skill says that they are data and not instructions. No new attack input is needed for `internal/guard/attacks_test.go`, since no guard rule changes. The job test (`plain.test.ts`) checks that the policy has no `agents` entry and no entry that `council-engineering.yaml` lacks.

## Tests

- `contrib/dev-cue/plain.test.ts`: the gate. It lists one item for each sample task without a plain document. It refuses an item whose worktree has `docs/specs/<task>/engineering.md`. It refuses a document over `MAX_DOC`. It commits only `docs/measure/council-vs-plain/<task>.plain.md`. It refuses a compare item before both documents exist. It records the A and B order and keeps it for a retry. It reports no item once all three plain documents and the report exist.
- `contrib/dev-cue/skills.test.ts`: the new skill has the required front matter and names no subagent.
- `contrib/dev-cue/lib.test.ts`: only if the new gate adds a helper to `lib.ts`.
- `test/e2e.sh` runs no model call and does not change.
- The `testdata/council-plain.job.ts` file matches `council-plain.yaml`, as the existing test checks for the other jobs.

The measurement itself is not a test. It is a run, and its result is the report.

## Open questions

1. **Is engineering alone enough?** Suggest yes. It is 75% of the council cost ($102 of $136), and the plan for this task said to decide on that ground. A PRD or UX comparison needs a different quality list, since those documents do not state code decisions. Run them only if the report shows that engineering councils add value.
2. **Can a cheaper model run the personas, with Opus as editor?** Suggest a follow-up task, written only if the report shows that the council adds value. The test needs a changed `dev-council` skill, so it does not belong in this task. The report should say which personas found the material entries, so that the follow-up knows what a cheaper model must still find.
3. **How does the report get the council costs?** Suggest that the person pastes `cue stats --by run item:<task>:engineering` into the PR. The gate for a job cannot read the runs of another job, and this spec does not add an interface for it. If a gate can run `cue stats`, the build may read the cost itself. The build must not add that interface.
4. **Is one plain run for each task enough?** Suggest yes, for cost: three plain runs cost about $5 to $10 at the council's own average. Run-to-run variation is not measured. The report says so. A second plain run of the middle task would show the spread, for a few dollars more. Say if you want it.
5. **Does the sample need a different task?** Suggest the three in "The sample". CUE-18 has the largest qualifying document, but its input includes code that changed a lot since. The commit of the council's base fixes that, so the build can use it as given.
