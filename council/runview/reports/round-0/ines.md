SCORE: 5

The palette is mostly right but is spent in the wrong places. Every guard row has a green `allow`, so the one red `deny` in 01 is two red words among fifteen green ones. Green should not mark the normal case: an allowed call is the default and can stay plain. A refusal is the exception and deserves the red glyph and the reason.

The blue `→` arrows in the session stream and the green decisions say the same thing in two colours. The final result line is dim (`= …`), which is the opposite of its weight: the agent's conclusion is the most important text on the screen and is drawn like a footnote.

The question in 07 sits at the bottom, under the docked detail, in plain text with a small amber `?`. It is the reason I opened the screen.

What I want:
1. The question in amber at the top of the Message view, with `[r] reply` bold as the first key.
2. Plain text for allowed calls; red ✗ and the reason for refusals; violet for egress and grants, as elsewhere.
3. The refusal count in the tab label (`Tools 15 · 2 refused`), red only when it is not zero.
4. Markdown bold in the agent's message as terminal bold, and list bullets as `•`, so its structure shows without colour.
