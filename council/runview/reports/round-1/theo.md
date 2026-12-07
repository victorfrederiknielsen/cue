SCORE: 6.5

The pane holds still: 04 and 05 are five seconds apart, and every line of the message is on the same screen row in both. In the Tools tab, 05c shows the table holding after `k` while four calls arrive ("↓ 4 more"). That is the behaviour I asked for.

Grid problems:
1. **The tool column collides.** `browser take screensh…full page`: the name is cut to the full cell width, so the ellipsis touches the call. The cell must cut at its width minus two. And `take screenshot` can be `screenshot`.
2. **Paths are absolute.** `/private/tmp/cue-runview/w/board/done/0008-serve-the-board-as-a-web-pag…` spends 27 columns on the job's directory. Show paths relative to the job's cwd: `board/done/0008-serve-the-board-as-a-web-page.md`.
3. **Hanging indents are off by two.** The question and the failure wrap under column 6, but their text starts at column 4: `? Every move…` / `    bin/board…`. Continuation lines must align with the first word.
4. **Right edges differ.** Line 1 of the header ends at the last column, line 2 one column earlier (a trailing space). The tab line has trailing spaces too. One right edge for the whole header.
5. The status line has two spaces where a call has no input: `→ browser snapshot  · 1s ago`.
