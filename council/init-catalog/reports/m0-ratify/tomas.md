## Ratify (Tomas): AMEND

1. **Outcomes, item 1:** Add a rule that a recipe is keyed to one hand-off and one gate. A repository type is then a list of recipe IDs that the audit picks from evidence signals, so no recipe is named after a type (this keeps open question 2 from adding a type field by default).
2. **Open questions, question 3:** Add "can a recipe stay read-only and still serve upstream steps with no new parameter kind?" Answer it before any new kind (tracker, repo, label) is added. `checkParam` handles only glob, path, and branch, all checked against the snapshot (`internal/initaudit/recipes.go:89-111`).
3. **Who has it:** Mark the acmecorp types (mono's 19 workflows, library, gitbook) as "read by Kenji only; Tomas's listing timed out". Say whether the library type has a confirmed sample. The `Who has it` list names a library but cites no file for it.
