Round 3 scores: Ada 8, Kenji 9, Rosa 8, Sam 8 (mean 8.25). All four rated v3 ready to build after their fixes. Draft v4 and kit 4 carry those fixes.

Kenji wrote a new webhook gate from v3 alone (68 lines). tsc passed on the first try. 10 of its 11 tests passed on the first try, and the failure was in the test. His three gates pass 45 tests on kit 4. Sam's first-contact gate is 10 lines and needs 8 concepts.

Kit 4 (30 tests pass; tsc gives only the 4 planted errors):
- **Ada 5.** A `null` from `migrate` is sent as `cursor: null`. The round 2 kit change had broken this, and Ada caught it.
- **Kenji 1.** `env` in `Tools`, holding only the `gate.env` names.
- **Kenji 2.** `run()` checks `t.file()` paths when a test passes `dir`.
- **Sam 1, Kenji 4.** `fake.fetch` reads `Request` objects, types its replies, and records headers.
- **Sam 3.** `sh` checks each array element and refuses an empty array as the command.
- **Sam 4.** `t.file()` is allowed only in `prepared`.
- **Sam 5.** `ended` checks `prepared` for current items.
- **Rosa 1.** `readOut()` reads with `O_NOFOLLOW`, one link, and at most 1 MiB, and refuses a symlinked `out`.
- **Rosa 2.** Real git runs with `-c core.fsmonitor= -c core.hooksPath=/dev/null`. A test shows that a planted fsmonitor command runs without the flags and does not run with them.

Draft v4:
- **Ada 1.** `ended_gen`. An `ended` success always records itself and applies the current reason. Folder removal comes after the commit.
- **Ada 2.** The reopen statuses are stated in one rule.
- **Ada 3.** The hash race. cue compares the describe key before each hook, and drops a reply whose hash does not match and tries again.
- **Ada 4.** Protocol 1 items are re-checked and promoted.
- **Ada 6.** `ended` cleans by `dir`. A retry of a `preparing` item runs now.
- **Rosa 1, 2.** Checks on `<dir>/out`, worktrees made with `clone --reference`, a refusal of a `.git` pointer outside `dir`, and new attack tests.
- **Rosa 3.** Secret values are removed from stderr tails and refused in replies.
- **Rosa 4.** `permissions.allow` entries. Absolute Glob patterns and `..` segments are refused.
- **Rosa 5.** The build order is fixed so that each commit keeps main working. The size estimate is about 3,800 lines of Go.
- **Kenji 3.** The webhook rules: events with any trigger, and a `gone` ID that is not open is ignored.
- **Kenji 5.** `files` on each item, and cue creates `<dir>/out/`.
- **Sam 2, 6.** `item()` is the one rule, and §7 shows a test.
- **Sam's README section** for gate authors is §12.

Left open:
- An npm package for editors.
- Two sandbox claims to confirm in `claude-e2e.sh` in commit 4.
- Two small kit hints for the contrib port.
