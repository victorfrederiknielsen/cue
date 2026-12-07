SCORE: 7

The question the user asked now has an answer. In 02-runs, 14 runs from six jobs are in one list, newest first, and the eye reads down WHEN without a break. The question run (`? 38s ago ask-open QA deploy-8: 0011 question`) and the three failed builds stand out without being moved to the top. The inbox still owns that ranking.

What works:
- ⏎ on the question (07) opens the Run view with the question first and `[r] reply` as its primary key. The run list and the inbox lead to the same place, and neither repeats the other.
- The Job screen's Runs tab (10) is the same list without JOB, so a person learns one table.

What does not:
1. **A filter follows you into the run.** In 07, after `/question` and ⏎, the key bar says `esc clear filter`. The first esc clears a filter that the Run view never used (08), and only the second esc goes back. The filter belongs to the list it was typed in.
2. **"manual run" says nothing.** Seven of 14 rows in 02 read `manual run`. That comes from the sample data, whose extra runs were started with no gate, but real manual runs will look the same. The fixture should give each run a real item, so the council judges the real case.
3. **The Jobs tab still ends in 17 empty lines** (01-jobs), and a job's row does not say how its last run went. `broken` shows `▲ failures hold`, but `guarded` gives no sign that its last run was minutes ago and passed. One LAST RUN cell per job (glyph and age) links the two tabs.
