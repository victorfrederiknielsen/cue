SCORE: 8

Colour is now spent only on what matters: a red ✗ and a red tool name for refusals, amber for the question, a blue arrow for the call in progress, and a red ✗ in the status line when that call was refused.

Two refinements:
1. **Dim the routine rows.** cue's own calls (`cue report …`, the read of the run's input) are the same in every run. Dim them, as settled rows are dim everywhere else in the TUI. That keeps one meaning for dim: "you can skip this".
2. **Dim the time column** too, for the same reason Theo gives. Time is meta here.
3. `latest note` as a dim label in front of plain text reads well, and does not compete with the amber question when a run asks.
