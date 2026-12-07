---
id: CUE-36.2
title: 'Set the triage rule from the council measurement'
status: Ready
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-36]
---

## Description

Slice 2 of CUE-36: Measure a council against a plain run. The approved documents are `docs/specs/cue-36/` and `docs/specs/cue-36.md`. Build on the code of the slices before this one, as it landed on main.

This slice waits for slice 1 and for a person to judge the quality list in `docs/measure/council-vs-plain/report.md`. The parent spec is `docs/specs/cue-36.md`, section "Slice 2: the triage rule".

Read the judged report. Then change the rule of the triage job so that it says which tasks get a council, how many personas, and how many rounds. Give the report as the reason for each number. Change `contrib/dev-cue/skills/triage/SKILL.md`: the reasons for a council (step 4), the size table (step 5), and the persona count (step 6).

When the numbers change, change `max_rounds` in `contrib/dev-cue/triage.yaml` and the checks in `contrib/dev-cue/triage.gate.ts` (`planRule`). Add or change tests in `contrib/dev-cue/plan.test.ts` for each new limit. If the report shows that a council adds no value for a reason, remove that reason from the list. If it adds value only above a size, say so in the table.

Update `contrib/dev-cue/README.md`, "Triage is strict". If the report says that a cheaper persona model may work, do not build it here: write the follow-up as a new task in `backlog/tasks/`.
