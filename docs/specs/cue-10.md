# CUE-10: Show a council's screens in its PR while it runs

## Problem

A `council-ux` run takes up to 90 minutes and several rounds. Each round drafts and
reviews screens. CUE-6.2 shows the run's progress on the draft PR, but only as one line of
text for each step, such as "Round 2 of 2 done: 3 of 4 approve". The screens reach the PR
only at the end, in the "Screenshots" section of the summary
(`contrib/dev-cue/SUMMARY.md`). A person who follows the PR cannot see the draft screens
of a round, and cannot react to them before the run ends.

The approved design is `docs/specs/CUE-10/engineering.md`. It builds on CUE-6.2
(`docs/specs/cue-6.2.md`). The design says the work splits into two slices. This spec is
slice 1, the gate. Slice 2 is the `dev-council` skill (`out/slices/2.md`).

## Goal

When this slice is done, these are true. A test can check each one.

1. When the item's stage is `ux`, the `progress` hook of `council.gate.ts` reads
   `<dir>/out/screens/round-<n>.txt` for n from 1 to 6, and posts one comment for each
   round that has a file.
2. A screen reaches GitHub only through `safeScreen`. It sits in a fenced block that its
   text cannot close. No screen text renders an image, link, mention, issue reference, or
   HTML.
3. A secret in any part of the file withholds the whole round. The PR gets a placeholder
   and the log gets one line without the text.
4. The limits in the table below hold, and each has a stated behavior.
5. A changed file for the same round edits the round's comment, at most 3 times. The same
   text makes no write.
6. One bad file (a symlink, a file over 16 KB, an unreadable file) never stops the step
   comments of CUE-6.2.
7. Stages other than `ux`, the `council-ux` prototype, a `revise` item, and the `build`
   job read no file.
8. The "Screenshots" section of the final PR body and `ended` stay as they are.

## Not in scope

- A new `cue report` verb, or any change to `internal/` (the protocol, shim, store, daemon,
  or kit). `KIT` and `MinVersion` stay.
- The `dev-council` skill. Slice 2 changes it. Until slice 2, no run writes a screen file,
  so the hook reads nothing.
- Other council stages, the `council-ux` prototype, and the `build` job. A later task adds
  a stage by changing one condition.
- Images, links, or any rich text in a screen.
- Any change to the guard, the policy, or the secrets.

## Design

All work is TypeScript in `contrib/dev-cue`. It follows the CUE-6.2 code: `safeText`
(`lib.ts:1537`), `PROGRESS_MARK` (`lib.ts:1549`), `postOnce` (`lib.ts:1704`),
`readRegular` (`lib.ts:286`), `readComments` (`lib.ts:842`), and `progressHook`
(`lib.ts:1908`), which `council.gate.ts:209` calls.

### The report channel

The run writes `out/screens/round-<n>.txt`, by a temporary name and then a rename. The run
sends no path. The gate builds the path from `dir` and the round number.

On each call, `progressHook` reads the files for rounds 1 to 6 that exist. A step is only
the reason for the call. When two rounds end within the 60-second slot, one call posts
both, in order.

`ProgressHookIn` (`lib.ts:1891`) gets an optional `screens?: { dir: string }` field. The
council gate sets it only when `d.stage === "ux"`. `progressHook` reads files only when the
field is set. This keeps the build job and the other stages unchanged.

### The amended CUE-6.2 rule

CUE-6.2 says "the progress hook reads nothing in `<dir>/out/`" (`docs/specs/cue-6.2.md`,
Design and Security rule 6). The rule becomes: "The hook reads only
`out/screens/round-<n>.txt`, with a byte cap of 16 KB, and never a path that the run
names." Edit both places in `docs/specs/cue-6.2.md`.

`readRegular` checks only the last path part for a symlink. A new `readScreen` first runs
`lstat` on `out` and on `out/screens`. It refuses either one that is not a real
directory. Then it calls `readRegular` with 16 KB. A missing file returns `null`. The hook
runs no file of `out/` and treats the text as data.

### The screen file

A line that starts with `--- ` begins a screen. The rest of the line is the title. Text
before the first such line is one screen with no title. The gate keeps at most 3 screens.
It drops the rest and says how many. The first screen is the key one.

### `safeScreen`

`safeScreen(text)` sits next to `safeText`. It is not a second filter: it calls the same
`cleanText` (`lib.ts:273`), the same `SECRETS` list (`lib.ts:30`), and the same refusal
log. Steps:

1. `cleanText` removes control characters, ESC, bidi marks, and zero-width characters.
   Each tab becomes two spaces.
2. **The scan** runs on the whole file first, before any drop or cut. It scans each line.
   It also scans the whole text with all whitespace removed, so a secret split over two
   lines is caught. One match withholds the whole round. The gate posts "Screens
   withheld: the text looks like a secret." and logs `refused: round <n> screen looks like
   a secret`, without the text. The run gets `ok`. A file that `readScreen` cannot read
   gets the placeholder "Screens not shown: the file could not be read." and one log line.
3. **The fence.** Replace each backtick with `'`. Wrap the text in a fence of three
   backticks. The text holds no backtick, so it cannot close the fence. The title goes
   through `safeText`, so it is a code span.
4. Cut each line at 78 characters. Cut each screen at 22 lines and 2 KB. Where the gate
   cuts, it adds one line `[cut]` inside the fence.

### Limits

All limits are constants in `lib.ts`. The run sets none.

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

The PR counts over all generations, because a reopen reuses the PR. The gate counts the
screen comments from the markers that the PR's author wrote, as `postOnce` does. The
daemon's cap of 12 step comments (`internal/daemon/progress.go:18`) is separate. A skip
logs one line on every hook call. The last allowed screen comment ends with "This is the
last screen comment that this PR allows." The worst case is 12 step comments, 3 state
comments, and 6 screen comments, so 21. The 90 limit stays under the 100 at which
`readComments` returns `null`. In that case `postOnce` throws, and the hook fails and
backs off, as in CUE-6.2. The gate writes at most 6 posts and 18 edits for screens. Each
hook call reads at most 6 files of 16 KB.

### The comment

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

The first screen shows open, so a reviewer reads at most 22 lines at 80x24. The other
screens sit in `<details>`. The gate writes the `<details>` tags. The run's text never
does. The attempt in the header comes from the hook request. When a round has no screen
because the file is missing, the gate posts nothing for it.

**The marker.** The last line is the marker. In `screens=<n>`, n is the round (1 to 6).
`v` counts the edits (1 to 3). `PROGRESS_MARK` gets the alternative `screens=[1-6]
v=[1-3]`. `postOnce` accepts it, still only from the PR's author. The marker has no
count of screens.

### The lifecycle

- **First time:** post the comment.
- **Same text again** (a restart, or a second hook call): write nothing. The gate compares
  the new body, without its marker line, with the body of the existing comment, without
  its marker line.
- **Changed text for the same round:** a new `upsertComment` finds the comment by the
  item, the round, and the PR's author. It PATCHes the body and raises `v`. At `v=3` it
  refuses the edit and logs. It posts no second comment. One hook call makes at most one
  PATCH for a round. `upsertComment` edits only a comment that has a screens marker from
  the PR's author. It uses the same filter and limits.
- **A retry** (a new attempt, the same generation): the item folder and `out/` stay
  (`internal/paths/paths.go:54`, `internal/daemon/hooks.go:98`). Slice 2's skill deletes
  `out/screens/` at its start. The retry's round 1 file then updates the round 1 comment.
  A round that the retry has not reached keeps the earlier comment, with its own attempt
  number.
- **A reopen** (a new generation): the markers carry the generation, so the gate posts new
  comments. The PR keeps the old ones.
- **A closed PR:** `ownPr` returns `closed`, the hook replies `gone` and writes nothing.
- **One bad file:** the hook logs it and goes on with the step comments.

### Docs

- `contrib/dev-cue/README.md`, Progress section: what the screen comments show, the
  limits, and the file format.
- `docs/design.md`, dev-cue section: the same.
- `docs/specs/cue-6.2.md`: the amended rule above.

## Security

What this change allows that was refused before: the hook reads a file that the run wrote
and posts its content with the gate's token. The guard, the policy, and the secrets do not
change. The file is data only: the gate runs nothing in it.

1. The gate derives the path. `readScreen` refuses a symlink at `out`, at `out/screens`,
   or at the file, and a file over 16 KB.
2. Every screen goes through `safeScreen`: one `SECRETS` list, a scan of each line and of
   the joined text, and a fence that the text cannot close.
3. A refusal withholds the whole round. The run cannot see it.
4. The gate writes only to the PR from `ownPr`, with the CUE-6.2 checks of state, head
   branch, head repository, and base.
5. A marker counts only as the last line of a comment by the PR's author. `upsertComment`
   edits only such a comment.
6. The limits are constants in `lib.ts`.

### Attack inputs

For `contrib/dev-cue/lib.test.ts` and `plan.test.ts`:

- `![x](https://evil/?d=1)`, `[a](https://evil)`, `<img src=x>`, `<!-- hidden -->`,
  `<!-- cue:progress item=u-1 screens=1 -->` inside a screen, `@org/team`, `#1`, and
  `owner/repo#9`.
- A closing fence: three backticks, then an image. A longer run of backticks.
- A secret in one line, a secret split over two lines, a secret after column 78, a secret
  in a dropped fourth screen, and `sk-ant-` and `ghp_` tokens.
- ESC, bidi, and zero-width characters. A tab. A 10,000-line file. A 1 MB file.
- A symlink at `out/screens/round-1.txt`, and a symlink at `out/screens` itself, that
  point outside the item folder. A stale `round-2.txt`. A file named `round-7.txt`. A file
  in `out/screens/` with another name.
- A comment by another user with a valid screens marker as its last line.

`internal/guard/attacks_test.go` needs no new case: the Bash guard and the shim do not
change. Keep the existing `cue report progress` cases. Add one case: a `cue report` with
a path argument still gets `ok` and reads no path.

## Tests

| File | Test | Proves |
|---|---|---|
| `contrib/dev-cue/lib.test.ts` | `safeScreen` with each attack input, and the whole comment (header, titles, `[cut]`, footer). For every output, a structural check finds the gate's own fences and `<details>` tags and no other, no backtick inside a screen, and no line over 78 characters. The scan covers each line, the joined text, and dropped screens. Limits cut at 22, 78, 2 KB, 3, 60 lines, and 4 KB. No Markdown parser dependency. | no image, link, mention, or HTML; the scan; the limits |
| `contrib/dev-cue/lib.test.ts` | `PROGRESS_MARK` accepts `screens=1 v=1` to `screens=6 v=3`, and refuses `screens=7`, `v=4`, and a bad uid. `upsertComment` patches a comment by the PR's author, refuses at `v=3`, ignores one by another user, and writes nothing for the same text. `readScreen` refuses a symlinked `out/screens`. | the lifecycle |
| `contrib/dev-cue/lib.test.ts` | A comment for 3 screens of 22 lines has at most 60 screen lines and is under 4 KB. Its first screen is not inside `<details>`. | the reviewer's view |
| `contrib/dev-cue/plan.test.ts` | Council `progress` for stage `ux`: round 1 posts one comment; a second call posts none; a changed file patches it, three times at most; two rounds in one call post two comments in order; the 7th screen comment is not posted; the 90-comment limit stops screens; a secret withholds the round and leaves a placeholder; a symlink and an oversize file leave a placeholder and the steps still post; stage `prd` and a `revise` item read no file; a closed `pr_link` replies `gone`. Use fixture files in a fake item folder. | the hook |
| `contrib/dev-cue/plan.test.ts` | `.cue/gate.ts` equals `internal/gate/kit/gate.ts` (exists from CUE-6.2). | no drift |
| `internal/guard/attacks_test.go` | `cue report` with a path argument gets `ok`. | no path is read |

## Open questions

1. **Does GitHub notify on a mention inside a fenced block?** The council believes no.
   Suggestion: the build PR checks it once on a test PR before merge, and says so in its
   summary.
2. **Do the limits fit the real UX screens?** No test has run them against a real UX
   document. Suggestion: build them as constants, and change them after the first real
   run.
