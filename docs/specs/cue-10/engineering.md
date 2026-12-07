# Engineering design for CUE-10: Show a council's screens in its PR while it runs

This document says how to post the key screens of each `council-ux` round on the draft PR
while the run works. It builds on CUE-6 and CUE-6.2 (`docs/specs/cue-6/engineering.md`,
`docs/specs/cue-6.2.md`). The council was security, go-engineer, and operator.

## 1. Summary

The item folder is keyed by generation, not attempt (`internal/paths/paths.go:54`,
`internal/daemon/hooks.go:98`), so a retry keeps `out/` and a stale screen file can be
posted again. The skill must delete `out/screens/` at its start (Section 2).
The change is TypeScript only, in `contrib/dev-cue`. The run writes each round's screens
to `out/screens/round-<n>.txt` and then reports its usual step. The `progress` hook reads
that fixed path, filters the text with a new `safeScreen` (same `SECRETS` and `cleanText`
as `safeText`), and posts or updates one comment per round. A screen is a fenced block
that the text cannot close. The gate enforces every limit. This amends the CUE-6.2 rule
that the hook reads nothing in `out/` (decision 3).

## 2. Design

### What the code has today

- `cue report progress` takes one line of at most 200 characters (`internal/cli/inrun.go:88`,
  `internal/shim/shim.go:243`). The shim writes at most 500 progress entries per run.
- `safeText` (`contrib/dev-cue/lib.ts:1537`) cleans, scans with `SECRETS` (`lib.ts:30`), and
  wraps one code span. `postOnce` (`lib.ts:1704`) posts a comment once, by its marker
  (`PROGRESS_MARK`, `lib.ts:1549`). `progressHook` (`lib.ts:1908`) is called by
  `council.gate.ts:209`.
- `readRegular` (`lib.ts:286`) reads a regular file with a byte cap, never a symlink.
  `ended` already uses it on `out/` (`council.gate.ts:253`).
- `readComments` (`lib.ts:842`) returns `null` at 100 comments, and `postOnce` then throws.
- The daemon sends at most 12 step comments per item (`internal/daemon/progress.go:18`).

### Decisions

1. **Report channel: a file convention, no new verb.** The run writes
   `out/screens/round-<n>.txt` (n from 1 to 6), by a temporary name and a rename, so the
   hook never reads half a file. It then reports the existing step, such as "Round 1 of 2
   done". The step text carries no screen. The run never sends a path: the gate builds
   the path from `dir` and the round number. A new socket verb is rejected: it would change
   the protocol, shim, store, daemon, and kit for one user (go-engineer), and it would
   carry bytes through the shim (security).
2. **When the hook reads.** On each call, `progressHook` reads the files for rounds 1 to 6
   that exist. A step is only the reason for the call. If two rounds finish within the 60
   second interval, one call posts both, in order.
3. **Amend the CUE-6.2 rule.** The rule "the progress hook reads nothing in `<dir>/out/`"
   becomes: "The hook reads only `out/screens/round-<n>.txt`, with a byte cap of 16 KB, and
   never a path that the run names." `readRegular` (`lib.ts:286`) checks only the last
   path part for a symlink. So a new `readScreen` first runs `lstat` on `out` and on
   `out/screens`, and refuses either when it is not a real directory. Then it calls
   `readRegular`. The hook runs no file of `out/`
   and treats the text as data only. The shim need not read the file (go-engineer's
   alternative of a Go change in four packages is rejected).
4. **One text path.** Add `safeScreen(text)` next to `safeText`. It is not a second filter:
   it calls the same `cleanText`, the same `SECRETS` list, and the same refusal log.
5. **Jobs.** `council-ux` only: the hook posts screens when the item's stage is `ux`
   (`council.gate.ts:209`). Other councils and the `council-ux` prototype post nothing
   extra. A later task adds a stage by changing one condition.

### The screen file

A line that starts with `--- ` begins a screen, and the rest of the line is its title.
Text before the first such line is one screen with no title. The gate keeps at most 3
screens; it drops the rest and says how many. The first screen is the key one.

### `safeScreen`

For each screen:

1. `cleanText` removes control characters, ESC, bidi marks, and zero-width characters.
   Each tab becomes two spaces.
2. **The scan.** It runs on the whole file first, before any drop or cut, so a secret
   in a dropped screen or after column 78 is still caught. The gate scans each line, and
   also the whole text with all whitespace removed, so a secret split over two lines is
   caught. One match refuses **the whole round**: the gate posts the placeholder "Screens
   withheld: the text looks like a secret." and logs `refused: round <n> screen looks like
   a secret`, without the text. The run still gets `ok`. A file that `readScreen` cannot
   read gets a placeholder too ("Screens not shown: the file could not be read.") and one
   log line.
3. **The fence.** Replace each backtick with `'`. Wrap the text in a fence of three
   backticks. The text now holds no backtick, so it cannot close the fence. The title goes
   through `safeText`, so it is a code span.
4. Cut each line at 78 characters and each screen at 22 lines and 2 KB. Where the gate
   cuts, it adds one line `[cut]` inside the fence.

A fenced block renders no image, link, mention, issue reference, or HTML. This is the one
rule that the exfiltration test proves (Section 5). The 80-column width keeps GitHub from
scrolling the block sideways.

### Limits

| Limit | Value | At the limit |
|---|---|---|
| Lines per screen | 22 | cut, add `[cut]` |
| Columns per line | 78 | cut |
| Bytes per screen | 2 KB | cut, add `[cut]` |
| Screens per round | 3 | drop the rest, say "<k> screens not shown" |
| Lines per round comment | 60 | drop whole screens from the end |
| Bytes per round comment | 4 KB | drop whole screens from the end |
| Edits per round comment | 3 | refuse the edit, keep the text, log |
| Screen comments per PR | 6 | post nothing, log `limited: over 6 screen comments` |
| Comments on the PR | 90 | post no screen comment, log |

The PR counts, over all generations, because a reopen reuses the PR. The gate counts them
from the markers that the PR's author wrote, as `postOnce` does, apart from the daemon's
step cap of 12. A skip logs one line on every hook call. The last allowed screen comment
ends with "This is the last screen comment that this PR allows." The worst case is 12 step
comments, 3 state comments, and 6 screen comments, so 21. The 90 limit stays under the
100 at which `readComments` fails. When `readComments` returns `null`, `postOnce` throws
and the hook fails and backs off, as in CUE-6.2. The gate writes at most 6 posts and
18 edits to the PR for screens. Each hook call reads at most 6 files of 16 KB.

### The comment and its lifecycle

```
**Screens, round 2 of 2** · attempt 1 of 3
`Run list`
<fenced screen: the key screen, open>

<details><summary>`Item detail`</summary>

<fenced screen>

</details>
_cue run r4k9x, council-ux, item i7m2q_
<!-- cue:progress item=i7m2q-1 screens=2 v=1 -->
```

The first screen shows open, so a reviewer reads one screen of at most 22 lines at 80x24.
The others sit in `<details>`. The gate writes the `<details>` tags; the run's text never
does. The marker is the last line, and `v` counts the edits (1 to 3). `PROGRESS_MARK`
(`lib.ts:1549`) gets the alternative `screens=[1-6] v=[1-3]`. `postOnce` (`lib.ts:1707`)
accepts it, still only from the PR's author.

- **First time:** post the comment.
- **Same text again** (a restart, or a second hook call): do nothing.
- **Changed text for the same round** (the run rewrote the file, or a retry made a new
  draft): a new `upsertComment` finds the comment by its marker and the PR's author, then
  PATCHes its body and raises `v`. At `v=3` it refuses the edit and logs. It posts no
  second comment. One hook call makes at most one PATCH for a round. `upsertComment` is a
  second write path, but it edits only a comment that has a screens marker from the PR's
  author, and it uses the same filter and limits. Without it, each change makes a new
  comment and the PR floods.
- **A retry** (a new attempt, the same generation): the item folder and `out/` stay, so
  the skill deletes `out/screens/` at its start. A stale file would otherwise post a
  draft of the earlier attempt. The retry's round 1 file updates the round 1 comment, and
  the header takes the attempt from the hook request. A round that the retry has not
  reached keeps the earlier comment, with its own attempt number in the header.
- **A reopen** (a new generation): the markers carry the generation, so new comments are
  posted. The PR keeps the old ones.
- **A closed PR:** `ownPr` returns `closed`, the hook replies `gone` and writes nothing,
  as in CUE-6.2.
- **One bad file** (a symlink, over 16 KB, unreadable): the hook logs it and goes on with
  the step comments. A screen error never fails the whole hook.

The "Screenshots" section of the final body stays as today. `ended` changes nothing.

### Skills

`dev-council` (`contrib/dev-cue/skills/dev-council/SKILL.md`), for the `council-ux` job
only. After the draft exists (step 6) and after each review round (step 7): write the key
screens of the current draft to `out/screens/round-<r>.txt`, in the screen file format,
then report the step as CUE-6.2 says. At its start (step 2, after `started`), the skill
deletes `out/screens/`, because a retry keeps `out/`. The skill keeps each line at 78 characters and takes
screens from the draft's mock-ups, not from the repository. A revision writes no screens.
The rule "A progress report that fails does not stop the work" stays.

## 3. Data and state

No change to job files, the store, the protocol, or the kit (`KIT` and `MinVersion` stay).
The new files are `out/screens/round-<n>.txt`. They survive a daemon restart, and the
comments carry markers.

## 4. Security

### What is new

The hook now reads a file that the run wrote, and posts its content with the token. The
file is data only: the gate runs nothing in it, and nothing in it is an instruction.

### The rules

1. The gate derives the path. The run names no path; `readScreen` refuses a symlink at
   `out`, at `out/screens`, or at the file, and a file over 16 KB.
2. Every screen goes through `safeScreen`: one `SECRETS` list, a scan of each line and of
   the joined text, and a fence that the text cannot close.
3. A refusal withholds the whole round, and the run cannot see it.
4. The gate writes only to the PR from `ownPr`, with the CUE-6.2 checks of state, head
   branch, head repository, and base.
5. A marker counts only as the last line of a comment by the PR's author. `upsertComment`
   edits only such a comment.
6. The limits are constants in `lib.ts`. The run sets none.

### Attack inputs

`contrib/dev-cue/lib.test.ts` and `plan.test.ts`:

- a Markdown image whose URL is `https://evil/?d=1`, `[a](https://evil)`, `<img src=x>`, `<!-- hidden -->`,
  `<!-- cue:progress item=u-1 screens=1 -->` inside a screen, `@org/team`, `#1`, and
  `owner/repo#9`.
- A closing fence: three backticks, then an image. A longer run of backticks.
- A secret in one line, a secret split over two lines, a secret after column 78, and
  `sk-ant-` and `ghp_` tokens.
- ESC, bidi, and zero-width characters; a tab; a 10,000-line file; a 1 MB file.
- A symlink at `out/screens/round-1.txt`, and a symlink at `out/screens` itself, that point
  outside the item folder; a stale `round-2.txt` from an earlier attempt; a file
  named `round-7.txt`; a file in `out/screens/` with another name.
- A comment by another user with a valid screens marker as its last line.

`internal/guard/attacks_test.go` needs no new case: the Bash guard and the shim do not
change. Keep the existing `cue report progress` cases. Add one: a `cue report` with a
path argument still gets `ok` and reads no path.

## 5. Tests

| File | Test | Proves |
|---|---|---|
| `contrib/dev-cue/lib.test.ts` | `safeScreen` with each attack input, and the whole comment that the gate builds (header, titles, `[cut]`, footer). For every output, a structural check finds the gate's own fences and `<details>` tags and no other, no backtick inside a screen, and no line over 78 characters. The scan covers each line, the joined text, and the dropped screens. Limits cut at 22, 78, 2 KB, 3, 60 lines, and 4 KB. This adds no Markdown parser dependency; Open question 5 checks the real render once. | exfiltration, flood-control |
| `contrib/dev-cue/lib.test.ts` | `PROGRESS_MARK` accepts `screens=1 v=1` to `screens=6 v=3`, refuses `screens=7`, `v=4`, and a bad uid. `upsertComment` patches a comment by the PR's author, refuses at `v=3`, ignores one by another user, and does nothing when the text is the same. `readScreen` refuses a symlinked `out/screens`. | lifecycle |
| `contrib/dev-cue/plan.test.ts` | Council `progress` for stage `ux`: round 1 posts one comment; a second call posts none; a changed file patches it, three times at most; two rounds in one call post two comments in order; the 7th screen comment is not posted; the 90-comment limit stops screens; a secret withholds the round and leaves a placeholder; a symlink and an oversize file leave a placeholder and the steps still post; stage `prd` and a `revise` item read no file; a closed `pr_link` replies `gone` | the hook |
| `contrib/dev-cue/plan.test.ts` | the dev-cue copy of the kit equals `internal/gate/kit/gate.ts` (exists from CUE-6.2) | no drift |
| `contrib/dev-cue/lib.test.ts` | the comment for 3 screens of 22 lines has at most 60 screen lines and is under 4 KB, and its first screen is not inside `<details>` | reviewer-view |

The skill change has no test. The reviewer reads the `SKILL.md` change.

## 6. Rollout

- Update the gates and skills with `contrib/dev-cue/install.sh`. cue does not change, so
  no cue release is needed.
- Order does not matter: an old skill writes no file, and an old gate reads none.
- Nothing breaks for an existing job file or store.
- Docs: `contrib/dev-cue/README.md` (Progress section), `docs/design.md` (dev-cue
  section), and `docs/specs/cue-6.2.md` (the amended rule in decision 3).

## 7. Alternatives

- **A new report verb that names a file**, which the shim reads and journals. Rejected:
  Go changes in the protocol, shim, store, daemon, and kit, and the shim would carry
  bytes. The fixed path gives the same property.
- **Escape each Markdown character, or grow the fence past the longest backtick run.**
  Rejected: replacing backticks is one rule and one test.
- **Refuse a changed round after a retry** (security). Rejected: see Open question 3.
- **One comment per screen.** Rejected: it floods the PR.
- **All councils and the prototype.** Rejected for now: more reach, no screens there.

## 8. Slices

1. **The gate.** `safeScreen`, the limits, the `screens` marker, `upsertComment`, the hook
   reading, the docs, and the tests. Test it with fixture files in a fake item folder. No
   skill changes yet.
2. **The skill.** The `dev-council` change for `council-ux`, and the README text for the
   skill. It needs slice 1.

## 9. Open questions

1. **Is a fenced block acceptable to read?** Suggestion: yes. It keeps the mock-up layout
   and is the one rule that makes every mention, link, and image harmless.
2. **Is deleting `out/screens/` in the skill enough for a retry?** The item folder is per
   generation, so `out/` stays (Section 1). Suggestion: yes, with the stale-file test. If
   the reviewer wants more, the gate could also compare the file's modification time with
   the attempt's start. That needs the start time in the hook request, a Go change.
3. **Edit in place, or refuse after a retry?** Security asked to refuse a changed round and
   never edit. Suggestion: edit, at most 3 times a round, because a retry must replace a
   stale draft. The go-engineer asked for a text hash in the marker with no edit; that
   makes a new comment for each change, so it floods.
4. **Do the limits fit the real UX screens?** 22 lines by 78 columns, 3 screens, 60 lines,
   4 KB, and 6 comments are proposals that no test has run against a real UX document. Suggestion:
   build them as constants, and change them after the first real run.
5. **Does GitHub notify on a mention inside a fenced block?** The council believes no.
   Suggestion: the build PR checks it once on a test PR before merge.
