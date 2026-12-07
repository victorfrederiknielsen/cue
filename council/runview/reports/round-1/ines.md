SCORE: 7

The palette now works for the reader. Allowed calls are plain, so the two ✗ rows in 03b are the first thing the eye finds. The tab label carries the count in red only when it is not zero (`Tools 16 · 2 refused`, `Tools 7`). The question is amber at the top; the failure is red at the top.

What I would change:
1. **A refused row needs a second signal besides the glyph.** The ✗ is one cell. Make the tool name red too, and drop the `refused` word: glyph plus colour plus the dock is enough, and it is consistent with the stuck and failed rows elsewhere.
2. **The status line arrow is blue for a refused call too.** When the latest call was refused, the arrow should be the red ✗, the same glyph as in the table.
3. **The dock heading "allowed" is plain body text, the same weight as the content.** Make it dim, like other meta, so a refusal's red heading stands out by contrast.
4. Bold in the message works ("Passed", "Not checked in the browser"). Inline `code` lost its marks and now reads as prose: `cue report done` in the last line of 01 looks like a sentence fragment. Give inline code a quiet distinction: dim is too weak for message text; keep it plain but keep it, and leave it as is for now.
