All five reviewers keep the three decisions of draft v2: the keys `z` and `D`, the glyphs `·` and blank, and the type as signals only. The findings that several reviewers raised:

| Finding | Raised by | Severity |
|---|---|---|
| `ship-label` appears on the slice-1 screens with `w`, but slice 1 has no write and the approval hold does not exist | Ada, Mara, Tomas, Lena | high |
| "No model in its write path" is false: a run with a model still makes the write. Say that the run's only input is an integer and a constant label, or name a daemon action that posts | Lena, Ada | high |
| The `needs` rule tests the hand-off's `To` step, so `test-gap` is not dropped on mono. Each recipe needs a `fills`/`serves` step | Kenji, Lena | high |
| The `repo` unit has no rules: which steps it carries, a reserved slug, recipes flagged repo-wide | Kenji, Tomas | high/med |
| "No network" is false while cue asks GitHub for `has_issues` before the audit. Reword it to "the audit has no network; cue asks GitHub once, read-only", or drop the fact | Tomas, Kenji | high |
| Screens with no mockup: the start confirmation, the tracker question, `z` on a declined row, `D` on a written row, a cancelled audit | Mara, Tomas, Lena | high |
| `ideas` and `sug` share one column; the counts do not add up; mockups are short of their stated height; one line is 81 columns | Mara, Lena, Tomas | med/low |
| `facts.json` needs a schema, must replace any `.cue/` from the repository, and needs a `markers` list | Kenji | med |
| Tracker text in the TUI and the inbox: cap the body, strip control characters from titles | Ada, Lena | med |
| Only a PR merged into the default branch counts, and `max_items` caps the confirms that one PR can raise | Ada | med |

The chair checked one claim: `SettingsFiles` (`internal/initaudit/snapshot.go`) deletes `.claude/` and `.mcp.json`, but not `.cue/`. Kenji is right that a repository's own `.cue/` folder would reach the snapshot today.
