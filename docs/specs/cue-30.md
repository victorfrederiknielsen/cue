# CUE-30: A default progress hook in the gate kit

This is slice 1 of 2. It moves the progress code into the kit and keeps every dev-cue
output byte for byte. Slice 2 (`out/slices/2.md`, task CUE-30.2) removes the hand wiring
from the dev-cue gates. The plan is `docs/specs/cue-30/plan.md`. Line numbers are for
`contrib/dev-cue/lib.ts` at the commit before CUE-28.2 lands. Find a name by search, because
CUE-28.2 moves lines.

## Problem

A person follows a run in its PR: a draft PR body that shows the state, one comment for each
step, and the screens of a council round (CUE-6, CUE-10). The code for this is in
`contrib/dev-cue/lib.ts`, from `safeText` (line 2181) to `endDraft` (line 3602), and in the
gate wiring around it:

- `council.gate.ts:224-239` and `build.gate.ts:492-505` call `progressHook` with the branch,
  the base, the title, the placeholder, and the run's records. Each `ended` hook calls
  `endDraft` and `closeDraft` (`council.gate.ts:268,275`, `build.gate.ts:523,543`).
- A job outside dev-cue gets none of this. It must copy about 520 lines, or show no progress.
  The copy loses what the code learned: the PR is checked to be the item's before each write,
  every run text goes through `safeText`, and `postOnce` counts a marker only on the last line
  of a comment by the PR's author.

The `progress` table already holds what the code needs: the newest text, the steps, the
question, the reason, and the time of the next attempt (`ProgressInfo`,
`internal/gate/kit/gate.ts:202`). The kit hands them to the `progress` hook. Only the writing
is missing.

## Goal

When this slice is done:

1. The kit has `.cue/progress.ts`. A gate that names a PR for its item gets the draft body, the
   step comments, and the end comments with one line:

   ```ts
   progress: prProgress(ctx => ({ vars: ctx.vars, branch, base, title, placeholder })),
   ```

2. The kit defines `Writer` and `Target`, the small interface that the default writes through.
   The PR writer is the default. A job can pass another writer and show progress in a place that
   is not a PR, without a kit change.
3. A gate can replace each text (`texts`) and add its own parts (`after`), such as the screens
   of a council.
4. `lib.ts` keeps `progressHook`, `endDraft`, `closeDraft`, and every name that gates and tests
   import today, as thin wrappers over the kit. The two dev-cue gates do not change.
5. For the same records, the kit default writes the same body, the same comments, and the same
   calls as `progressHook` does today. A golden test shows it (see Tests).
6. `kit.Version` is one higher than on main when the build starts (see "The kit version").
7. The dev-cue tests, the kit tests, and the Go tests pass. No job changes what it does.

## Not in scope

- Removing the wiring from `council.gate.ts` and `build.gate.ts`. That is slice 2.
- A Slack writer or an issue writer. The kit ships the interface and the PR writer only.
- The screens: `postScreens`, `roundImages`, `upsertComment`, `SCREEN`, `renderShots`,
  `commitShots`, `screenComment`, and `buildShotsComment`. They stay in `lib.ts` and use the
  kit through `after`.
- A change to a text that a reviewer sees today. A text change in a later task needs its own spec.
- A schema, protocol, daemon, or job file change. The `progress` hook and its input stay.
- A change to the guard, the policy, or a secret name.

## Design

### What needs CUE-28

Before the build: CUE-28.2 is merged (#271), and the symlink `contrib/dev-cue/.cue/progress.ts`
is on `main` (#285). CUE-29 also raises the kit version; this build starts after CUE-29 is Done,
so the two do not take the same number.

The build starts after CUE-28 is Done. The spec needs these names in `internal/gate/kit/github.ts`
(CUE-28 slices 1 and 2, `docs/specs/cue-28.2.md`):

- `openDraft` with its `edit` and `author` options, `pushOver`, `setPrBody`, `markReady`, `closePr`.
- `readComments`, `postComment`, `editComment`, `ghCall`, `GhCtx`, `github`, `openPr`.
- `fakeGithub` with the GraphQL route and the comment `PATCH` route.

CUE-28.2 leaves `postOnce`, `ownPr`, `GhPr`, `GhUser`, `GhComment`, and `GH_LOGIN_RE` in `lib.ts`.
This slice moves them (see the table). Slice 3 of CUE-28 (the merge of `main`) is not needed.

### The file

The kit gets a third file, `internal/gate/kit/progress.ts`. It imports only `node:` modules,
`./gate.ts`, and `./github.ts`. A gate imports it only when it shows progress.

It is a new file, not more lines in `github.ts`, for two reasons. `github.ts` is the git and
GitHub base, and the texts and the hook are a layer above it. A gate that needs git and no
progress then loads less. `kit.go` embeds it (`//go:embed gate.ts github.ts progress.ts run.ts
template.ts`) and `Files()` writes it to `.cue/`.

### What moves

| Name | From `lib.ts` | To |
|---|---|---|
| `cleanText`, `SECRETS`, `safeText`, `flatText` | 28, 42, 285, 2181, 2190 | `progress.ts` |
| `checkMarkdown`, `checkOutput`, and their helpers (`imageAllowed`, `imageRefs`, `imageUrls`, `codeRanges`, `IMAGE_HOSTS`) | 611, 1596-1790 | `progress.ts` |
| `GhUser`, `GhComment`, `GhPr`, `GH_LOGIN_RE` | 597, 711-723 | `github.ts` |
| `postOnce`, `ownPr`, `PR_LINK_RE` | 2355, 3247 | `progress.ts` |
| `progressState`, `WORD`, the help texts, `footer`, `commentFooter`, `checkNames`, `statusHash` | 2229-2316 | `progress.ts` |
| `progressBody`, `stepComment`, `statusComment`, `closedText`, `closedComment` | 2263-2348 | `progress.ts`, as the default `texts` |
| `progressMarker.step`, `.status`, `.closed` | 2204-2213 | `progress.ts` |
| `progressHook`, `endDraft`, `closeDraft` | 3539-3612 | `progress.ts`, as `prProgress`, `endProgress`, `closeProgress` |

`lib.ts` re-exports `cleanText`, `SECRETS`, `safeText`, `checkOutput`, `checkMarkdown`, `postOnce`,
`ownPr`, and the text functions. It keeps `progressMarker.screens`, `SCREEN_MARK`, and a
`PROGRESS_MARK` that adds the `screens=` form to the kit's regex. `lib.ts` keeps
`isMarkdown`, `FORBIDDEN`, and the rest of the run-file code. Code moves as it is. Texts do not
change.

### `Writer` and `Target`

The default hook needs five things from the place where progress shows. The interface names them.

```ts
/** A text that goes to the target once. key tells it apart from other texts, such as "seq=3". */
export type Note = { text: string; key: string };

export type Target = {
  link: string;
  /** Replaces the state text. */
  setBody(text: string): Promise<void>;
  /** Writes the note unless a note with this key is there already. Returns true when it wrote. */
  note(n: Note): Promise<boolean>;
  /** Writes the note once, then ends the target. A rerun after a cut-off call finishes the end. */
  close(n: Note): Promise<void>;
};

export type Writer<T extends Target = Target> = {
  /** Opens the target for an item that has no link, with the first body. Returns the link. */
  open(body: string): Promise<string>;
  /** Reads the target that link names. "closed" when it is over. Throws unless it is the item's. */
  find(link: string): Promise<T | "closed">;
};
```

`find` is where a writer proves identity. A writer that cannot prove it throws.

### The PR writer

```ts
export type PrTarget = Target & { pr: GhPr; ctx: GhCtx };
export type PrSpec = {
  vars: { repo: string; clone: string; branch: string; remote?: string };
  branch: string; base: string; title: string;
  placeholder: { files: Record<string, string>; edit?: (c: string) => Promise<string[]> };
  task?: string;
  texts?: Partial<Texts>;
  after?: (t: PrTarget, c: Commented) => Promise<void>;
};
export function prWriter(o: { ctx: Tools & { dir: string; item: { id: string; uid: string; gen: number } }; spec: PrSpec }): Writer<PrTarget>;
```

- `open` calls the kit `openDraft` with the placeholder, as `progressHook` does today. The
  placeholder files come from the gate. No file of the run reaches the draft.
- `find` is `ownPr`: a `github.com/<vars.repo>/pull/<n>` link, the PR open, from `branch` in
  `vars.repo`, onto `vars.branch`. A closed PR gives `"closed"`. Any other PR throws
  `refused: the PR is not the item's`.
- `setBody` is `setPrBody`.
- `note` is `postOnce`. It writes the note's text, a newline, and the marker
  `<!-- cue:progress item=<uid>-<gen> <key> -->`. It posts nothing when a comment by the PR's author
  already ends with the same marker. The marker is the last line, and only the writer writes it.
- `close` is `note`, then `closePr`.
- `ctx` has no call budget, as `revCtx(…, 0)` has today.

The PR writer needs `env.CUE_DEV_TOKEN`. Without it, the hook throws the message that it throws
now: `CUE_DEV_TOKEN is not set: add it to gate.env and to the secrets in config.yaml`.

### Texts: what is fixed, what a gate sets

```ts
export type Texts = {
  body(o: BodyIn): string;
  step(o: StepIn): Note | null;
  status(o: StatusIn): Note;       // waiting, unsure, or stuck
  closed(o: ClosedIn): Note;
};
export const defaultTexts: Texts;
```

`defaultTexts` holds the current functions: `progressBody`, `stepComment`, `statusComment`, and
`closedComment`. Each returns a `Note` (the text and the key) and not a finished comment. The PR
writer adds the marker. This split keeps the output identical. Today `stepComment` ends with
`commentFooter` and the marker. The note's text is the lines before the marker, and the key is
`seq=<n>`, `status=<word> h=<hash>`, or `closed`.

**The kit fixes** these, and a gate cannot replace them:

- The order of the writes: open, check, body, steps, question, stuck, unsure, then `after`.
- `safeText`. Every text of a run reaches a gate's text function only as raw input, and the
  function calls `safeText`. The default texts do.
- The check of every text before the write. The kit runs `checkMarkdown` on the body and on every
  note, so that a secret or an image from a remote host in a replaced text throws `refused:` and
  nothing is written. The default texts pass it, so their output does not change.
- `checkNames` on the job, the item, the uid, and the run.
- The marker, its place on the last line, and `PROGRESS_MARK`.
- The identity check of `find`, and `gone` for a closed target.
- No cost in the body, because a PR can be public. The text functions never receive a cost.

**A gate sets** `texts` (any of the four, and the rest stay the default) and `after`. A gate text
function receives the names, the status, the attempt numbers, the time, and the run's raw text
(`ProgressInfo`). It returns text. The default `closed` handles the causes `dismissed`, `closed`,
and `gone`. A gate adds its own causes with `closedCauses: Record<string, string>` on the spec.
The text of an added cause is fixed text that the gate writes, never run text. dev-cue adds
`no-doc` and `no-change`.

The default `body` and `closed` texts say "PR" and name cue's inbox. A job with another writer
replaces `body`. The kit does not split the texts by writer: no second writer exists yet.

`task` on the spec names the subject in the `gone` text, "The task <task> is gone, so cue stopped
the run." Without it the text is "The work for this item is gone, so cue stopped the run." The kit
checks `task` against `/^[A-Za-z0-9._:@-]{1,128}$/`. `lib.ts` keeps its own `ID_RE` check before
it calls the kit, so `closedText` still throws for a task ID that is not valid.

### `after`

`after(target, c)` runs last, after the step and status comments. It gets the target and `c`
(`Commented`: the names, the generation, and the attempt numbers, the fields that `progressHook`
builds today as `c`). It is typed with the writer, so a PR gate gets `PrTarget` and reads
`target.pr`. The dev-cue council gate passes `after` and calls `postScreens` with
`target.pr`, as `progressHook` calls it now at line 3577. A throw in `after` fails the hook, as it
does today. A bad screen file never throws: `postScreens` leaves a placeholder.

### The hook and the end

```ts
export function prProgress<V, D, P>(spec: (ctx: ProgressCtx<V, D, P>) => PrSpec | null): Hooks<V, unknown, D, P>["progress"];
export function progress<V, D, P, T extends Target>(o: {
  writer: (ctx: ProgressCtx<V, D, P>) => { writer: Writer<T>; texts?: Partial<Texts>; after?: (t: T, c: Commented) => Promise<void> } | null;
}): Hooks<V, unknown, D, P>["progress"];

export function endProgress<T extends Target>(o: { ctx: EndedCtx<any, any, any>; writer: Writer<T>; texts?: Partial<Texts>; task?: string }): Promise<{ target: T } | null>;
export function closeProgress<T extends Target>(o: { ctx: EndedCtx<any, any, any>; target: T; texts?: Partial<Texts>; cause: string; task?: string }): Promise<void>;
```

`prProgress` is `progress` with `prWriter`. When the spec function returns `null`, the hook
returns `{}` and makes no call. A revise item or a stale item does this today.

The hook does what `progressHook` does at lines 3539-3579, with the same checks and the same
order, and returns `{ link }` for a new target and `{ gone: true }` for a closed one.

`endProgress` is `endDraft`. For `done` it returns the target and writes nothing, so the gate
finishes the work (the final commit, the ready mark). For `gone` and `dismissed` it posts the
closing note, ends the target, and returns `null`. For `stuck` and `reopened` it writes nothing and
returns `null`. For a target that is closed already, it logs `<task>: the PR is closed; wrote
nothing` and returns `null`. `closeProgress` is `closeDraft`.

### What `lib.ts` keeps

`lib.ts` keeps these names with their signatures and calls the kit:

- `progressHook(o: ProgressHookIn)` builds a `PrSpec` from `o` (the placeholder's `task` becomes an
  `edit` that writes the task status, with the checks of line 3286-3292), passes
  `closedCauses` for `no-doc` and `no-change`, passes `after` that calls `postScreens` when
  `o.screens` is set, and calls `progress`.
- `endDraft` and `closeDraft` call `endProgress` and `closeProgress`.
- `ClosedCause`, `EndDraftIn`, `ProgressHookIn`, `DraftVars`, `closedText`, `progressBody`,
  `stepComment`, `statusComment`, `closedComment`, and `progressMarker` stay as exports, so that
  `lib.test.ts` and the two gates compile unchanged.

Slice 2 removes `progressHook`, `endDraft`, and `closeDraft` from `lib.ts`.

### The kit version

`kit.Version` goes up by one from the value on main (10 after CUE-28.2). Reason: `lib.ts` now
imports `./.cue/progress.ts` and the new `github.ts` exports. A machine with an older `.cue/`
folder fails with `Cannot find module` or `does not provide an export named`.
CUE-28.2's `kitHint` (`internal/gate/v2.go`) already adds "; run cue gate init" for both
messages, so this slice changes no Go code for the hint. `MinVersion` stays 4: `gate.ts` keeps its API.

Changes: `kit.go` (`Version`, the embed list, `Files()`), `gate.ts` (`KIT` and the header line
`// cue gate kit <n>,`), the header of `github.ts` and `progress.ts`, `kit_test.go` (the version
and the file list), `AGENTS.md:72`, and `docs/design.md` (see Docs).

### Docs

- `docs/design.md:408`: kit number.
- `docs/design.md:426-437`, "The kit has two files": it has three. Add `progress.ts`: `Writer`,
  `prWriter`, `prProgress`, `endProgress`, the default `texts`, and what the kit fixes. Add the
  upgrade rule: a gate needs kit `<n>` only when it imports `progress.ts`.
- `docs/design.md:1829-1846` (the draft PR paragraph): "`openDraft` in `lib.ts`" becomes "the
  kit's `prProgress`", and `ownPr` and `safeText` are in `progress.ts`. The behaviour does not change.
- `contrib/dev-cue/README.md:83`: `lib.ts` no longer defines `safeText`, `progressBody`, `postOnce`,
  `ownPr`, `openDraft`, `pushOver`, `markReady`, `closePr`; it re-exports them from the kit.
- `AGENTS.md:72`: the kit has `progress.ts`, and the new version number.

## Security

No change to the guard, the policy, or a secret name. The gate already writes to the PR with the
same token. The move gives a run no new access. These rules stay, and each has a test:

- Every run text reaches GitHub only through `safeText`: one line, at most 200 characters, in a
  code span, and refused when it matches `SECRETS`. Attack inputs for the test, in a step, a
  question, a reason, and the run text: `ghp_` followed by 36 letters, `sk-ant-` followed by 20
  letters, a text with a `@mention`, a text with `![x](https://evil.example/a.png)`, a text with a
  backtick and a newline, a text with a zero-width character inside a token, and a text of 100,000
  characters. The code span holds each. A secret writes nothing and logs `refused: the text looks
  like a secret`.
- A comment counts as posted only when its last line is the marker, and only when the PR's author
  wrote it. Attack inputs: a forged comment by another user with the marker; a comment that holds
  the marker in the middle of a run text; a PR with no author login.
- `find` refuses a PR from a fork with the same branch name, another base, a link to another
  repository, and a link that is not `https://github.com/<repo>/pull/<n>`.
- A replaced text is checked by `checkMarkdown` before any write. Attack inputs for a replacement
  text: a secret line, and an image from `https://evil.example/x.png`. A throw leaves no call to
  GitHub.
- The token reaches git only through the credential helper. The test of CUE-28.2 that records every
  command also runs `prProgress` and finds no token.
- The body has no cost. A test passes a `cost` in the records and finds no number from it.

No new entry for `internal/guard/attacks_test.go`: the guard sees the same commands as before.

## Tests

The existing council and build progress tests are the proof that nothing changes, so they stay
unchanged and must pass: the tests in `contrib/dev-cue/plan.test.ts` from line 1157 ("the first
council progress call pushes the placeholder with an empty lease", "a later council progress call
only edits the body", "council progress comments for Waiting, Unsure, and Stuck", the ux screen
tests, and the closed-PR tests), the progress tests in `build.test.ts`, and the draft tests in
`lib.test.ts`.

**`internal/gate/kit/testdata/progress.test.ts`** (new, `node --test`, with `fakeGithub`):

- Golden test. The fixture `testdata/progress-golden.json` holds, for a fixed list of records
  (working with a text, retrying, waiting with a question, unsure, stuck, a step, a closed cause),
  the exact body and the exact comments. The build writes the fixture first, from today's
  `lib.ts` functions, in a commit before the move, and checks that the `lib.ts` test passes. It
  then moves the code. The kit test must give the same text for the same records.
- `prProgress` for a new item opens a draft with the placeholder and an empty lease, for an item with
  a link only edits the body, makes one comment for each step, and makes none twice.
- `prProgress` returns `{}` and makes no call when the spec function returns `null`; returns `gone` for
  a closed PR and writes nothing; throws for a PR that is not the item's.
- `texts`: a replaced `body` is used; a `step` that returns `null` posts nothing; an added cause in
  `closedCauses` gives its text; a replaced text with a secret or a remote image throws before any call.
- `after`: called last, once, with the PR target; not called for a closed target; a throw fails the hook.
- A fake `Writer` (in memory, no GitHub): `progress` opens it, writes the body, posts a note once
  for the same key, and closes it. It shows that a job with another writer works with no kit change.
- `endProgress`: `done` returns the target and writes nothing; `gone` and `dismissed` post the
  closing note once and close, also after a cut-off call; `stuck` and `reopened` write nothing; a
  closed target gives `null`.
- `postOnce` and `ownPr`: the tests that `lib.test.ts` has, moved (find them by name:
  "ownPr returns the PR that cue stored…", "ownPr refuses a PR from another branch…", "ownPr
  throws when GitHub refuses the read", and the `postOnce` tests).
- `safeText`, `cleanText`, `checkMarkdown`, `progressBody`, `stepComment`, `statusComment`,
  `closedComment`: the tests of `lib.test.ts`, moved, with every assertion kept.
- The attack inputs of the Security section.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests. Add one test that `lib.ts` still exports
each re-exported name, and one that `progressHook` and `endDraft` give the same result as before for
a council item and a build item (the plan and build tests above do this through the gates).

**Go tests:**

- `internal/gate/kit/kit_test.go`: the version, the header line, and the three files that a gate
  imports. `progress.ts` imports only `node:` modules, `./gate.ts`, and `./github.ts`.
- `internal/gate/node_test.go`, `internal/cli/gatecmd_test.go`, `internal/initaudit/gaps_test.go`:
  they must pass with the new file and its sum in `kit.sum`.

**Run:** `go test ./...`, `cd internal/gate/kit/testdata && node --test`, and
`cd contrib/dev-cue && node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts review.test.ts auto-merge.test.ts`.

## Open questions

1. **Does the kit check the text of every note, also in the default texts?** Suggestion: yes. It
   adds a `checkMarkdown` call for comments, which only the body had. A default text cannot fail
   it, so the output is the same, and a replaced text gets the same backstop.
2. **Do the default texts stay PR-worded?** A job with another writer must replace `body` and
   `closed`. Suggestion: yes. No second writer exists, and a split by writer would be a guess.
