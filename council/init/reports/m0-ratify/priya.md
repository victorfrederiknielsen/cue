# Priya: ratify

AMEND

1. **Outcomes, 2:** add "Each suggestion names its deployable unit and the hand-off it serves (from step, to step)", so that the user and a second init can trace it to the path.
2. **Outcomes, 6:** add "A job may prepare a production step as an item (for example, migration `0006` merged and not applied, with the command); only a human runs it."
3. **Open questions, 2 (Units):** add "and which resources the units share", because `admin/` binds the production D1 of `server/` and reads `../server/migrations`.
