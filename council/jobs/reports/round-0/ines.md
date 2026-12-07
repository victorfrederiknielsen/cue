SCORE: 6

The glyphs are consistent with the rest of cue. Jobs: `●` active, `▲` hold, the blue spinner for a running job. Runs (04-job-broken-runs): a red `✗` for failed, a dim `✓` for done. The STATUS word repeats the glyph, which is right: colour is never the only signal.

What I see:
- On the Jobs screen, a job that has a run waiting for you does not show it. `ask-open` is `● next in 59m` in green-on-normal, while the header says `◆ 5 in inbox` in amber. The user can't tell which job asks.
- The attach on qa-long is a running process, but the Jobs row says `next in 59m`. In a run list, an attach should show as running, but not with the agent's blue spinner: a person is working in it. I'd keep the spinner, because the session is live, but mark the row's WHAT with a dim `attach ·`, so the glyph means "live" and the word says who.
- In the Job screen's Runs tab, the status words are not coloured. `failed` in 04 is plain text next to a red `✗`. Good: one coloured element per row. Keep that.

For the new Runs list:
- One coloured glyph per row: blue spinner running, amber `?` waits for you, red `✗` failed, red `!` leaked, dim `✓` done.
- The STATUS word takes the glyph's colour only for the two states that need the user to look: amber `question`, red `failed`. Done rows stay quiet: dim `done`, dim times and cost.
- No new colours. Teal stays for code and links only.
- The tab label carries a count only when something is live: `Runs · 2 running`, in blue. An idle Runs tab is just `Runs`.
- The Jobs row for a job with a waiting question gets the amber `?` instead of `●`. That links the inbox count in the header to a job without a new column.
