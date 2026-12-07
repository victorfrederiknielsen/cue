Changes made after round 1:

1. **Latest note while running.** A running run shows its latest note on a line of its own above the status line, so the newest words are visible without scrolling. The pane above it stays top-anchored.
2. **One failure sentence.** The failure line shows the reason without cue's internal class (`item:`). When the final report says the same as the reason, the report is not repeated.
3. **Hanging indents** of the question and the failure align with their first word.
4. **Tools grid.** The tool cell cuts two columns short of its width, so a long name never touches the call. `take screenshot` is `screenshot`. Paths are relative to the job's cwd (read from the job file), and the run's own files show as `run/…`.
5. **Refused rows.** The `refused` word is gone; the ✗ and the tool name are red. The status line shows a red ✗ when the latest call was refused.
6. **Dock.** For an allowed call, the dock is one dim line with the full input. For a refusal, the red heading, the rule, and the reason.
7. **One right edge** for both header lines; no trailing spaces in the tab line; no double space in the status line.
