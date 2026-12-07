## Iteration 3 Review of draft v3 (Lena, editor)

**Changes since v2**
1. Slice 1 is read-only on every screen, and `ship-label` is in its own section: kept. No slice-1 mockup shows it or `w` for it.
2. The true claim ("the run's only input is an integer and a constant label"): kept.
3. The network wording ("cue asks GitHub once, read only"): kept in mockup 1 and in section 2.
4. `fills` replaces `To`: kept. The mono row now agrees with the rule.
5. `repo` unit rules: kept, but see findings 2 and 3.
6. `facts.json` schema and the `SettingsFiles` fix: kept.
7. Seven 80x24 mockups and one 100x30: heights are right (chair). The legend line is 83 columns in mockups 2 to 7 (finding 1).
8. The audit writes after each step: unverified, and it may collide with cue's `repo` record (finding 3).
9. Smaller points (caps, merged PRs only, internal links, no Contents scope, one `▸`, `esc`): kept.

**Findings**

1. **Med. The legend line is 83 columns at 80.** Fix: indent 1 instead of 3, single spaces between entries, and `blank: unread`. That gives about 76. Re-measure with the chair's script. Mockup 8 stays at 98.

2. **Med. Blank means two things in the `repo` row.** The legend says blank is unread, yet the `repo` row shows blanks for `code`, `check`, `deploy`, and `operate` on a finished audit (mockups 3 to 6). A reader sees "not read" where the row cannot carry the step.
   - Fix: draw the four uncarried cells as a dim `-` only in the `repo` row. State that `-` means "not carried" in the detail block when the `repo` row is selected. Re-use no glyph that has another meaning.

3. **Med. cue's `repo` record may be overwritten.** Section 2 says cue writes `repo` first, and the audit "writes after each step". If the skill rewrites the whole file (`audit-skill.md:78-80`), the `repo` line is lost.
   - Fix: keep `repo` in `facts.json` or a separate file, and have `ReadFindings` merge it. Add an e2e fixture where the audit rewrites the file.

4. **Med. `w` has two meanings.** On the tracker question, `w` means "use github" (mockup 4). On a suggestion it means "write the job".
   - Fix: the question row takes `⏎` to open a two-line choice, or use `y` and `n` in that form only. If `w` stays, say "`w` accepts the row" in the keys section and `?` help.

5. **Low. The delete confirm shows a relative path.** Mockup 6 lists `jobs/spec-gap-app.yaml`. The Jobs tab confirm names the job only (`tui.go:963`). A reader cannot tell which folder this is.
   - Fix: show the full path under `~/.config/cue/jobs/` (or the sample daemon's `CUE_CONFIG`), and list the gate and skill by name.

6. **Low. The facts line says "issues on" even when a Go fact is null.** Mockup 4 handles `gh` not logged in, but a logged-in `gh` that gets a 404 on issues is not shown.
   - Fix: add a `tracker` value `error` with the reason in the facts line, and the same question row.

**Is the first slice the right one?** The content is right: the facts, the rules, two recipes, the screen, and the hostile fixtures. It is too large for one try, because item 4 builds seven screens and four new keys.
- Fix: split the screen. Slice 1 ships mockups 1, 2, 3, and 7 with `I`, ⏎, `w`, `d`, and `x`. The CLI already has `--decline` and `--reset`. The tracker question, `z`, and `D` follow in the next slice.
