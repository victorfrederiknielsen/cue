The final reviews keep every change of v3. The findings converge:

| Finding | Raised by |
|---|---|
| The legend line is 83 columns at 80. Single spaces, or cut the "blank: unread" tail | all five |
| In the tracker question, `w` and `d` take a second meaning. ⏎ opens a two-choice form instead | Lena, Mara, Tomas, Ada |
| Blank means two things on the `repo` row. Draw a step that the row never has as a dim `–`, or name the row's four steps in the legend | Lena, Tomas, Kenji |
| The first slice is too large. Move `pr-link`, the GitHub ask, `GH_READ`, and the tracker question to a slice 1b. Slice 1 then needs no token, and "no network" is fully true | Tomas, Kenji, Mara, Lena (Ada keeps `pr-link`, but proves the gate's `gh` path first) |
| `facts.json` holds repository paths in `markers`. Trust only the fields that cue computes, and check each path with the plain-path rule and a length cap | Ada, Tomas |
| Writing the whole findings file after each step grows quadratically on mono. Write one part file per step, and let cue read the parts in order | Kenji |
| `fills` needs passing states (manual, missing, partial, assisted) and `requires: [marker kinds]` per recipe | Kenji |
| Ticket text needs C1, bidi, and zero-width stripping, a total cap, and one shared function | Ada |
| Slice 2: at most 5 approval items per PR; the hold is checked in the grant path (`cue exec --grant`); create the label first | Ada |
| `D` shows in no key bar before you press it; one style for key separators; one label for `esc` | Mara |
