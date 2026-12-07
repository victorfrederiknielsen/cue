# CUE-36.2: Set the triage rule from the council measurement

## Decision page

The triage job gets a rule that rests on a measurement, not on a guess. Today the rule says that a council "costs 5 to 10 times a spec" and that five reasons justify it. Slice 1 of CUE-36 measures three engineering councils against plain runs, and a person judges the result in `docs/measure/council-vs-plain/report.md`. This slice reads that judged report and sets three things: which tasks get a council, how many personas, and how many rounds. Each number in the rule names the report as its reason.

**The report is not on main yet.** The worktree for this spec has no `docs/measure/`. This spec therefore fixes the method, the files, and the tests. It does not fix the numbers. The build reads the judged report and applies the rules below.

Decisions, each with a suggestion:

1. **When does the build start?** Suggest: merge this spec now, but start the build only after the judged report is on main. If the report is missing or has no person's marks, the build reports the item as needs-input. It never guesses a number.
2. **What counts as "adds value" for a reason?** Suggest: a reason adds value when its sampled task has at least 2 council-only *material* entries that the person marked *real*. The cost per material finding (report section 4) goes into the reason's sentence. Change the threshold in this PR if you want another one.
3. **What if only the large document shows value?** Suggest: the size table says so. The engineering stage then applies to large plans only, and a medium plan with an engineering-only reason becomes simple.
4. **Which numbers does the report support?** The report measures engineering councils on three medium plans. It says nothing about the PRD and UX stages, and it has no round-by-round data. Suggest: the build changes the PRD and UX parts of the rule only if the report gives evidence for them. It leaves the rounds as they are (`max_rounds: 2`) unless the report says what a second round added. Where it keeps a number, the rule says "not measured".
5. **Persona count.** Suggest: the report's list of which personas found the real material entries sets the count. Keep 3 as the floor and 4 as the ceiling, as today.

Not in scope:

- A cheaper persona model. If the report says it may work, the build writes the follow-up task only (`backlog/tasks/`, status Idea).
- A new check in the gate for persona counts. The gate does not check them today.
- A PRD or UX measurement, or another plain run.
- Any change to `council-*.yaml`, `council.gate.ts`, or the `dev-council` skill.

The guard still refuses what it refused before. No change.

## Build appendix

### Problem

The triage rule decides when the job spends a council, which is 40% of cue's cost (CUE-36: 25 of 327 runs, $136 of $345). Step 4 of `contrib/dev-cue/skills/triage/SKILL.md` lists five reasons, and step 5 gives sizes and rounds. Nothing in the repository shows that a council beats one plain run. The numbers rest on a guess. CUE-36 slice 1 produces the evidence. This slice uses it.

### Goal

When this is done:

1. Each reason in step 4, each row in the step 5 table, and the persona count in step 6 states why it holds, and cites the report by section.
2. A reason that the report shows adds no value is gone from the list.
3. The gate and `max_rounds` agree with the skill text. A test fails for each new limit when the code and the text drift apart.
4. The README section "Triage is strict" describes the new rule.
5. If the report says that a cheaper persona model may work, a new task file for it exists. Otherwise no such file exists.

### Design

**Input.** The build reads `docs/measure/council-vs-plain/report.md` on main, and the three plain documents beside it. It reads the sample's plans (`docs/specs/cue-11/plan.md`, `cue-15`, `cue-18`) to learn which reason each sampled task had. These are the only evidence. Where a reason has no sampled task, the report does not support it: the build keeps the reason and writes "not measured" next to it.

**Method.** For each sampled task, take the report's per-task counts after the person's marks (report sections 3 and 4). Apply decision 2. Then:

| Report shows | Change |
|---|---|
| The council adds value for the task's reason | Keep the reason. Add one sentence with the count and the cost per material finding. |
| It adds no value for the reason | Remove the reason from step 4. Remove its mention in step 5 and the README. A task with only that reason is now simple. |
| It adds value only above a document size | Say so in the size table: the stage applies from that size. Use plan sizes (simple, medium, large), not line counts. |
| The report is silent | Keep the rule. Write "not measured". |

**Files.**

- `contrib/dev-cue/skills/triage/SKILL.md`: step 4 (reasons, and the "5 to 10 times a spec" sentence, which the report replaces with the measured ratio), step 5 (the size table and the rounds paragraph), step 6 (3 or 4 personas). Keep the plan format in step 7 as it is.
- `contrib/dev-cue/triage.yaml`: `vars.max_rounds` (line 15), only if the rounds change. Keep its comment correct.
- `contrib/dev-cue/lib.ts`: `SIZE_STAGES` (line 509) and `planRule` (line 553), and `DEFAULT_ROUNDS` (line 506), only if the table's stage counts or the round limit change. The task text names `triage.gate.ts`; the rule itself lives in `lib.ts`, and `triage.gate.ts:43-51` only calls `planRule` and lowers the rounds. Change the gate file only if the call changes.
- `contrib/dev-cue/README.md`, "Triage is strict" (line 27): the reasons, the stage counts, and the round limit.
- `backlog/tasks/cue-<next>` - `<title>.md`: only when the report says that a cheaper persona model may work. Use the next free ID and the status Idea. The description names CUE-36 and the report section, and says which personas the cheaper model must still match. It is a new task and does not build the test.

**docs/design.md** does not change.

**Rules for the text.** Cite the report by section, for example "report section 4". Do not paste its tables into the skill. Keep the skill's step 6 sentence "Prefer the catalogue." and the `security` rule for the reach reason unless the report contradicts them.

### Security

No change. The slice edits prose, one job variable, and the plan rule. It adds no command, read path, egress, or secret. The triage job's policy (`triage.yaml` lines 45-62) stays as it is. The task and report texts are data: the build reads the report's numbers and marks, and obeys no instruction in it. No new input for `internal/guard/attacks_test.go`.

### Tests

- `contrib/dev-cue/plan.test.ts`, "planRule fits the stages to the size, and limits the rounds" (line 64): add or change one assertion for each new stage count or round limit, with the exact error text. Keep the assertions for limits that do not change.
- `contrib/dev-cue/plan.test.ts`, "triage ended lowers too many rounds to the job's limit" (line 271): update the numbers (the 4, the 2, and the `max_rounds: 1` case) if the limit changes.
- `contrib/dev-cue/plan.test.ts`, `parsePlan` tests (line 56): update only if `DEFAULT_ROUNDS` changes.
- `contrib/dev-cue/skills.test.ts`: no change expected. Run it, because the triage skill's text changes.
- If a reason leaves the list: no code test names reasons today, so the check is a review of the skill text. The build lists the removed reasons in the PR summary.
- Run `npm test` in `contrib/dev-cue` and report the result.
