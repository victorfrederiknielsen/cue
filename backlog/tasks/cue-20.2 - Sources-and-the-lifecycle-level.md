---
id: CUE-20.2
title: 'Sources and the lifecycle level'
status: Done
assignee: []
created_date: '2026-11-09 00:00'
labels: []
dependencies: [CUE-20]
---

## Description

Slice 2 of CUE-20: Change settings quickly, globally and per job. The approved documents are `docs/specs/cue-20/` and `docs/specs/cue-20.md`. Build on the code of the slices before this one, as it landed on main.

This slice lets the Settings screen write the jobs that slice 1 shows read-only, and adds the lifecycle level. It builds on the write layer of slice 1 (`internal/settings`, the YAML writer, `Apply` with `Data`, the loader that takes bytes).

**Sources.** Add the small Go lexer that reads the `job({...})` literal of a `.job.ts` file. It edits a number, a string, or an array of strings. Any other value shows `set in code`, and `e` opens the source. `gate.env` maps to the top-level `env` of `job()` (`internal/gate/kit/gate.ts:326`). A save of a rendered job writes the `.job.ts` file, renders it with `gate.Render` and `TrustSource` false, and writes the new `<job>.yaml`. The app restores the source when the render fails. The render checks run: `Rendered.Modules` must equal the files of the `# source` header, and the old job with the target value set must equal the new render (`reflect.DeepEqual`). The base checks run before any render: the install-folder file equals the installed copy, and `job.SourceChanged` (`internal/job/source.go:66`) reports no change.

**The install record.** `cue install lifecycle:<name> --from <dir>` also writes `~/.config/cue/installs/<lifecycle>.yaml` with the absolute `--from` folder. A save for a lifecycle-installed job writes the install folder first and then the installed copy, so a reinstall keeps the change. A lifecycle installed before this change gets the refusal message of UX "Words".

**The lifecycle level.** The lifecycle file gets two keys, `model` and `limit`, and `merge` gives them to each job that has no value of its own, with `Origin` entries for FROM. A lifecycle file is version 2 only when it sets one of them. Add the Lifecycle tab, which also shows `vars`, `cwd`, and `secrets`. A change of `model` or a `limit.*` value on this tab asks `y` first when it raises the cost. The model order is haiku, sonnet, opus, and an unknown model counts as a raise. The Job tab shows `lifecycle` in FROM for a value from the lifecycle.

Sections of the documents that this slice covers: UX decisions 2, 3, 5, 6, 7, 9 (lifecycle part), 14, and journey J2; engineering "The files of a save", "The render checks", the `internal/job` and `internal/lifecycleinstall` parts, the "Security" base checks, and the attack inputs for sources and the install folder; the Open questions 1, 2, and 4 of both documents. Add the README and `docs/design.md` text for the lifecycle keys and change the README sentence "A lifecycle never shares a policy, a limit…" to "…a policy, a gate, or a trigger". The release notes say that an older daemon refuses a version 2 lifecycle file.
