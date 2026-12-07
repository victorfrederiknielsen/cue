All five members answered AMEND. No amendment conflicts with another, so the chair applied all 14, and the problem is ratified. Ada and Kenji both asked cue to verify each citation, so the chair merged their two amendments into one.

What the amendments added:
- **Evidence that cue checks** (Ada, Kenji). Each cited path and line must exist and hold the quoted text.
- **No duplicates** of existing automation, such as `.hive/config.toml` and scheduled tasks (Kenji).
- **Production as an item** (Priya). A job may prepare a migration as an item, and only a human applies it.
- **Proven refusals** (Ada). Each suggestion lists the production commands that it still refuses, and a test proves the refusal.
- **Cost from the event rate** (Rosa). A warning when the selected jobs pass `daily_cost`. The audit has its own `max_cost`.
- **Quit without loss** (Mara). Suggestions appear grouped by unit. If the user quits, cue writes nothing, and the audit result stays.
