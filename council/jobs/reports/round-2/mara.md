SCORE: 8

With real titles in the sample (12-runs), the list now reads like a log of work: `Rate-limit the signup endpoint done`, `Move a card left with the h key failed`, `QA deploy-10: 0013, 0014 done`. "manual run" is gone. The filter now stays with its list: in 18-runs-esc-back-filter-kept, one esc from the run brings back `filter question` and the one row. That is the right model.

The LAST RUN column on the Jobs tab (01-jobs) links the tabs: `▲ broken failures hold ✗ 11s ago` tells the whole story in one row.

Two inconsistencies:
1. **The same list has two key orders.** The top Runs tab says `[⏎] open [R] retry [a] attach` (14-runs). The Job screen's Runs tab says `[R] retry [⏎] open [a] attach` (04-job-broken-runs). It is the same list with the same rows, so it should have one primary key: ⏎ first in both, and the run's own action second.
2. **Take over on an attach.** The running attach in 12-runs offers `[T] take over [x] cancel`. An attach already is a person in the session, so there is nothing to take over. For a running attach: `[⏎] open [x] cancel`.
