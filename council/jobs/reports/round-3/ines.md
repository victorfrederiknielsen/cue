SCORE: 8.5

One spinner per running job (01-jobs: `⠇ qa-long running ✓ 9s ago`) makes the Jobs tab calm. LAST RUN is now a fact about the past, and the spinner is the present.

One row is still too loud:
1. **Three amber marks on `ask-open`.** `? ask-open … waits for you ? 32s ago`: an amber glyph, an amber state and an amber LAST RUN glyph. The row's glyph and state already say it waits for you. LAST RUN's glyph should carry its shape without its colour (`? 32s ago`, plain), so each row keeps one coloured glyph and one coloured word at most. The same goes for the red `✗` in LAST RUN next to `▲ broken failures hold`.
