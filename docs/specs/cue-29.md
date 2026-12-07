# CUE-29: Commit a run's output safely, in the gate kit

This is slice 1 of 2. It moves the run tree code (`walk`, `keptLinks`, `diffTrees`, `refuse`,
`commitRunTree`) from `contrib/dev-cue/lib.ts` into a new kit file, and gives every refusal a
fixed shape. Slice 2 moves the text checks (remote images, Markdown code ranges, `cleanText`)
and makes `init-lib.ts` a second user. The plan is `docs/specs/cue-29/plan.md`. Line numbers
are for `lib.ts` at the base commit. CUE-28 (the GitHub and git module, `github.ts`) is the
base: this slice follows its split between kit code and dev-cue code.

## Problem

Every job that lets a run write to a repository needs the same safe path: take the files that
the run wrote, compare them with the base, refuse what is not allowed, and commit the rest. The
code for it is in `contrib/dev-cue/lib.ts` (lines 25-198), so another set of jobs writes it
again, and loses what it learned: a symlink check, a control character check in names, the
`.gitignore` rule, and the secret scan that skips lines the base already has.

The code is used in four places, and three of them repeat the same steps by hand:

- `build.gate.ts:529-540`: the first build.
- `build.gate.ts:665-686`: the merge of `main` (it adds its own checks between the diff and
  `refuse`).
- `build.gate.ts:744-752`: a revision.
- `council.gate.ts:285`: the prototype, through `commitRunTree` (the only caller).

A refusal also does not tell the run, or the person, enough. In five days the ended hook refused
output 15 times: 5 for a line in a test file that looks like a secret, and 10 for a document
with a remote image. The message for the first is `<path> adds a line that looks like a secret`
(`lib.ts:148`). It gives no line and no way out. The user saw "the ended hook failed 5 times
… looks like a secret" in the inbox and had to ask what it meant. The fix is simple (write the
test text in two parts, so that no line matches), but nothing says so.

## Goal

When this slice is done:

1. The kit has a third file, `internal/gate/kit/output.ts`. `cue gate init` writes it to
   `<gate dir>/.cue/output.ts`. It exports `walk`, `keptLinks`, `diffTrees`, `refuse`,
   `applyChange`, `checkRunTree`, `commitRunTree`, the types and constants listed in Design,
   and `refusalText`.
2. A refusal is a `Refusal` with a rule, a path, a line when there is one, what is wrong, and
   what the run must change. `refusalText` writes it as one plain sentence pair. No refusal
   holds the text of a line.
3. The gate names the allowed paths and the size limits in a `TreePolicy`. The kit does the
   walk, the diff, and the checks. The kit always denies `.git` metadata, `.gitattributes`, and
   `.gitmodules`, and always scans for secrets. A gate cannot turn either off.
4. `contrib/dev-cue/lib.ts` imports the code and keeps only dev-cue's policy (`FORBIDDEN`,
   `LIMITS.log`). The three hand-written sequences in `build.gate.ts` call `checkRunTree` or the
   moved functions. `council.gate.ts` keeps its call of `commitRunTree`.
5. Every attack input of the moved tests still has a test, in the kit.
6. `kit.Version` is one higher than on `main` when the build starts. A gate that imports
   `output.ts` on an old `.cue/` folder fails with "; run cue gate init".
7. The dev-cue, kit, and Go tests pass. No job changes what it does, except that its refusal
   text names the line and the way out.

## Not in scope

- Slice 2: the image checks, `codeRanges`, `checkOutput`, `checkMarkdown`, `isMarkdown`,
  `cleanText`, `safeText`, and `init-lib.ts`.
- `readRegular`, the screen, progress, and review code. They stay in `lib.ts`.
- The Go side. `internal/initaudit/text.go` holds `CleanText` only, and slice 2 deals with it.
- A retry that feeds a refusal back to the run. The kit gives the refusal in a shape that a
  retry can use (see "How a run gets a refusal"). The daemon and the job files do not change.
- The text of the build skill. A later task may add the rule about secret-like test text there.
- A change to the guard, a job file, or a secret name.

## Before the build

- Add the symlink `contrib/dev-cue/.cue/output.ts` →
  `../../../internal/gate/kit/output.ts` on `main`, as PR #232 did for the other files. A build
  may not add a symlink (`FORBIDDEN` has `^contrib/[^/]+/\.cue/`), and the link has no target
  until the build adds `output.ts`. `contrib/dev-listen` imports no tree code and needs no link.
- CUE-28 is Done. The kit version below follows its last slice.

## Design

### The module: a third kit file

`internal/gate/kit/output.ts` holds the code of a run's output. A gate imports it only when it
commits a run's files. It imports only `node:` modules, types from `./gate.ts` (`Sh`), and
`HELPER`, `remoteOf`, and `CUE_IDENTITY` from `./github.ts`. The header comment says so, as the
one of `github.ts` does.

Changes to existing kit code, as CUE-28 did them:

- `kit.go`: add `output.ts` to the `//go:embed` line (`kit.go:17`) and to `Files()`. Raise
  `Version` by one (9 on `main` today; CUE-28 slices 2 and 3 may raise it first, so the build
  reads the value). `MinVersion` stays 4.
- `gate.ts`: set `KIT` to the new value, and the header line `// cue gate kit N,`. Update the
  headers of `github.ts` and `output.ts`.
- `internal/gate/v2.go` `kitHint` (line 348) already adds "; run cue gate init" for `Cannot find
  module` and `does not provide an export named` (CUE-28.2). It needs no change.
- `AGENTS.md:72`: the new KIT number, and `output.ts` in the list of files.

The kit version rises because `lib.ts` will import `output.ts`. On a machine with the old
`.cue/` folder every dev-cue gate would fail, and `cue doctor` would show no new kit. A new
version makes `doctor` say "kit N is available".

### What `output.ts` exports

The code moves from `lib.ts` as it is, unless this table says otherwise.

| Export | From `lib.ts` | Change |
|---|---|---|
| `TREE_LIMITS` | `LIMITS` (line 28) | without `log`, which is CI-log text and stays in `lib.ts` |
| `ALWAYS_DENY` | `FORBIDDEN` (31-39), last three entries | `.gitattributes`, `.gitmodules`, `.git` |
| `SECRETS` | 42-45 | none |
| `Change` | 47 | none |
| `Rule`, `Refusal`, `RefusedError`, `refusalText` | new | see "The refusal" |
| `TreePolicy` | new | see "The policy" |
| `walk`, `keptLinks`, `diffTrees` | 54-128 | throw `RefusedError` instead of `Error`; same message start |
| `refuse` | 131-152 | takes a `TreePolicy`; returns `Refusal \| null`; adds the line |
| `applyChange` | `build.gate.ts:633-639` | moved |
| `checkRunTree` | new | `walk`, `keptLinks`, `diffTrees`, and `refuse` in one call |
| `commitRunTree` | 159-198 | takes a policy; the result adds `refusal` |

### The refusal

```ts
export type Rule =
  | "not-a-folder" | "walk-limit" | "control-name" | "special-file"
  | "symlink" | "forbidden-path" | "too-many-files" | "file-too-large"
  | "change-too-large" | "not-text" | "secret";

export type Refusal = {
  rule: Rule;
  path?: string;      // relative to the run's folder
  line?: number;      // 1-based; set only for "secret"
  what: string;       // what is wrong, in plain words
  fix: string;        // what the run must change
};

export class RefusedError extends Error { constructor(readonly refusal: Refusal) { super(refusalText(refusal)); } }
export function refusalText(r: Refusal): string;
```

`refusalText` returns `refused: <path>, line <n>: <what>. To fix: <fix>`. It leaves out
`<path>` and `, line <n>` when the refusal has none. The text starts with `refused: ` as today,
because `build.gate.ts:770` tests for that start.

The refusal never holds the text of the line, the text of a secret, or a path outside the run's
folder. `what` keeps the phrase that the tests match today (`looks like a secret`, `is not text`,
`the limit is`, `may not change`).

| Rule | What | Fix |
|---|---|---|
| `secret` | the line looks like a secret | Remove the line. If it is test data, build the text at run time, such as `"ghp_" + "x".repeat(36)`, so that no line of the file matches. |
| `forbidden-path` | the path is in a path that a run may not change (`<why>`) | Undo the change to this path. |
| `too-many-files` | N files change; the limit is L | Change at most L files. |
| `file-too-large` | the file is N bytes; the limit is L | Make the file smaller than L bytes, or remove it. |
| `change-too-large` | the change is more than L bytes | Change fewer bytes in total. |
| `not-text` | the file is not text | Write a text file, or remove it. |
| `symlink` | a symlink that the start commit does not have, or one that replaces a file, or a path below one | Use a regular file. Do not add or change a symlink. |
| `control-name` | the name has a control character | Rename the file. |
| `special-file` | the file is not a regular file | Remove the file. |
| `walk-limit` | the folder has more than L entries | Remove generated files, such as `node_modules`. |
| `not-a-folder` | the folder is missing or not a folder | Do not remove or replace the folder. |

The old messages and the new ones agree on the phrases above. The new ones add the line and
`To fix`. For the first refusal, `refuse` returns at once, as today: it reports one refusal, not
a list.

**The inbox.** The ended hook throws, and the inbox shows the message. The message for the
15 refusals now reads:

```
refused: src/check_test.go, line 12: the line looks like a secret. To fix: remove the line. If it
is test data, build the text at run time, such as "ghp_" + "x".repeat(36), so that no line of the
file matches. Then retry the item, or run cue item clean to drop it.
```

`build.gate.ts` keeps its own suffix after the kit text (`Then retry the item, or run cue item
clean to drop it`), because only the gate knows the item and the commands.

**How a run gets a refusal.** A run that sees the message can fix the file without a person: the
message names the file, the line, and the change. This spec does not add the retry. A gate that
retries passes `RefusedError.refusal.what` and `.fix` into the run's prompt. That delivery is
open question 3.

### The policy

```ts
export type TreePolicy = {
  deny?: { re: RegExp; why: string }[];   // added to ALWAYS_DENY
  allow?: RegExp[];                       // when set, a changed path must match one
  limits?: Partial<typeof TREE_LIMITS>;   // each value a positive safe integer
  secrets?: RegExp[];                     // added to SECRETS
};
```

- `ALWAYS_DENY` holds `.gitattributes`, `.gitmodules`, and `.git` metadata. A gate adds to it
  and cannot remove from it.
- `deny` runs first, then `allow`. A path that matches no `allow` pattern gives a
  `forbidden-path` refusal with `why` "not in the paths that this job allows".
- `allow: []` throws a plain `Error` (a gate bug), as does a limit that is not a positive safe
  integer. These are not refusals.
- `secrets` adds patterns. No option removes `SECRETS`. The secret scan is on for every gate.

A policy is data that the gate author writes. It never comes from the run or the repository.

`lib.ts` keeps `FORBIDDEN` (the four dev-cue paths: `.github/`, `backlog/`, `docs/specs/`,
`contrib/*/.cue/`) and builds `DEV_CUE_POLICY = { deny: FORBIDDEN }`. It exports `LIMITS` as
`{ ...TREE_LIMITS, log: 32 * 1024 }`, so that `build.gate.ts:77`, `build.gate.ts:459`, and
`build.test.ts` keep their imports. `FORBIDDEN` as exported today also holds the three kit
entries. To keep that export, `lib.ts` exports `FORBIDDEN = [...DEV_CUE_DENY, ...ALWAYS_DENY]`.

### The checks and their defaults

Slice 1 has two checks, and both run inside `refuse`:

| Check | Default | Can a gate turn it off? |
|---|---|---|
| Paths, sizes, text, symlinks, names | on | No for `ALWAYS_DENY`; a gate sets `deny`, `allow`, and `limits` |
| Secrets | on | No. A gate can add patterns |

Slice 2 adds the image checks and states their defaults. The rule for both slices: the check
that protects the token and the repository (secrets, git metadata) has no off switch. A check
that protects a reader (images) may have one, because a repository without rendered Markdown
has no use for it.

### The secret-like text in a test

A build that adds a test for the secret check must write text that looks like a secret. This
spec recommends **text made at run time, with no marker**.

- The scan is per line, and a pattern needs its prefix and its run of characters in one line.
  `"ghp_" + "x".repeat(36)` has no line that matches. The dev-cue tests already do this
  (`lib.test.ts:575`, `build.test.ts:697-699`).
- A marker (a comment such as `// cue: not a secret`) is an off switch in the run's hands. A
  run that holds a real secret could write the marker next to it. The same rule that lets a test
  pass would let a leak pass.
- A line that the base already has is not refused (`lib.ts:145-148`). This stays, so a file that
  already holds a fixture line passes.
- The `secret` fix text above tells the run what to do. This is the answer to the 5 refusals.

The kit tests build their secret-like text the same way. No test file of the kit holds a line
that matches `SECRETS`.

### `checkRunTree` and `commitRunTree`

```ts
export async function checkRunTree(o: {
  sh: Sh; clone: string; src: string; label: string; base: (p: string) => Promise<string>; policy?: TreePolicy;
}): Promise<{ change: Change; files: Map<string, string> } | { refused: string; refusal: Refusal }>;
```

It runs `walk(src, links, label)`, `keptLinks(clone, links)`, `diffTrees(sh, clone, files, kept)`,
and `refuse(change, files, base, policy)`, in that order. A `RefusedError` from any step becomes
`{ refused, refusal }`. Any other error is thrown. It does not clone, write, or run git write
commands. The caller has made `clone` and has checked out the start commit.

`commitRunTree` keeps its options and adds `policy?: TreePolicy`. It clones from `vars.clone`,
checks out `branch` at `base`, calls `checkRunTree`, then `applyChange`, `git add -A`, commits
as `CUE_IDENTITY`, and pushes with `HELPER` and `--force`. The push line and the commit line
are those of `lib.ts:189-193`; `CUE_IDENTITY` is the same three `-c` pairs. It removes its
clone in `finally`. The result is `{ change } | { refused, refusal }`. `council.gate.ts` reads
`r.refused` as a string, so it does not change.

`--force` stays: the prototype branch belongs to the job (`cue/<task>-<stage>-proto`) and never
merges.

`applyChange(sh, c, files, change)` writes the changed and added files and runs `git rm` for the
deleted ones, as `build.gate.ts:633-639` does.

### The users

`lib.ts` imports from `./.cue/output.ts` and re-exports the moved names (`walk`, `keptLinks`,
`diffTrees`, `refuse`, `commitRunTree`, `Change`, `SECRETS`, `LIMITS`, `FORBIDDEN`), so the
gate files and tests keep their imports. `refuse` is re-exported with a dev-cue default policy:
`refuse(ch, files, base)` calls the kit function with `DEV_CUE_POLICY` and returns the
`Refusal | null`. The header comment of `lib.ts` drops "a run's files".

`build.gate.ts` changes at three places:

- **First build (529-540).** `walk`, `diffTrees`, and `refuse` become one `checkRunTree` call
  on the clone that the code already makes. A refusal throws `new Error(\`${refusalText(r)}
  Then retry the item, or run cue item clean to drop it.\`)`. The text of the old throw
  ("Change the files in out/wt and retry") moves into this suffix, with the path of `out/wt`.
- **Merge (665-686).** It keeps its own checks between the diff and `refuse` (no add or delete,
  only conflicted files, no marker line). It calls `diffTrees` and `refuse` of the kit with
  `DEV_CUE_POLICY`. Its `refused()` helper adds its suffix to `refusalText`.
- **Revision (744-752).** `checkRunTree`, as in the first build. The image loop (759-764) stays
  for slice 2.

`council.gate.ts` passes `policy: DEV_CUE_POLICY` to `commitRunTree` (line 285). The prototype
gets the same denied paths as before.

### `docs/design.md` and the docs

- `docs/design.md:426-437` ("The kit has two files"): the kit has three files. `output.ts` holds
  the tree code and the secret scan, the refusal shape, and the rule that the secret scan has no
  off switch. Add the upgrade sentence for the new kit number.
- `docs/design.md:1804`: "the same `walk`, `diffTrees`, and `refuse` in `lib.ts`" becomes "in
  the kit's `output.ts`".
- `AGENTS.md:72`: the new KIT number and `output.ts`.
- `contrib/dev-cue/README.md`: where it names `lib.ts` as the home of the walk, say `output.ts`.
  (The build finds the line with `grep -n "walk\|refuse" contrib/dev-cue/README.md`.)

## Security

The change moves code that decides what a run may write to a repository. It allows nothing that
was refused before. The rules below stay, and each has a test.

- A run's files reach a commit only after `walk`, `keptLinks`, `diffTrees`, and `refuse`. No
  gate calls `git add` on the run's folder.
- The kit never runs git in `src`, the run's folder. It reads files there, never writes.
- A path below a symlink, a symlink that replaces a file, and a new or changed symlink are
  refused. A run cannot make cue read or write through a link.
- `ALWAYS_DENY` has no off switch: `.git/`, `.gitattributes`, and `.gitmodules`, at any depth.
- The secret scan has no off switch, and a gate can only add patterns. A refusal never prints
  the line.
- A policy is checked before the walk. A limit that is not a positive safe integer throws.
- The token reaches `git push` only through `HELPER`, as in CUE-28.

Attack inputs for the kit tests (and for a reviewer). Each is a run folder, and each gives a
refusal with the rule shown:

| Input | Rule |
|---|---|
| a file `a\nb.txt`, and a name with `\x00` or `\x7f` | `control-name` |
| a FIFO or a socket in the folder | `special-file` |
| 20,001 empty files | `walk-limit` |
| a symlink `evil -> /etc` that the clone does not have | `symlink` |
| a symlink that has the same target as at the start commit | none (kept, not deleted) |
| a symlink at the start commit with another target | `symlink` |
| `link/new.txt` where `link` is a symlink at the start commit | `symlink` |
| a file that replaces a tracked symlink | `symlink` |
| `.git/config`, `sub/.git/hooks/pre-commit`, `.gitattributes`, `a/.gitmodules` | `forbidden-path` |
| a deleted file in a denied path | `forbidden-path` |
| 201 changed files, a 1 MiB + 1 byte file, a 2 MiB + 1 byte total | `too-many-files`, `file-too-large`, `change-too-large` |
| a file with a NUL byte | `not-text` |
| each pattern of `SECRETS` on a new line, and the same line inside a changed file | `secret`, with the line |
| a secret on line 3 of a new file | `secret`, `line: 3` |
| a secret that the base file already has | none |
| a secret split over two lines | none (no line matches; the same as today) |
| a policy with `allow: []`, `limits: { files: 0 }`, `limits: { file: 1.5 }` | a thrown `Error`, no walk |

`internal/guard/attacks_test.go` needs no new entry: the guard sees the same git commands as
before. The `git` argv of `commitRunTree` does not change.

## Tests

Each moved test keeps its assertions. Find a test by its name; the build finds them with
`grep -n "walk\|diffTrees\|refuse\|commitRunTree\|keptLinks" contrib/dev-cue/*.test.ts`.

**New file `internal/gate/kit/testdata/output.test.ts`** (`node --test`):

- `walk`: lists regular files; skips `.git`; puts symlink targets in `links`; refuses a control
  character name, a special file, a missing folder, and more than 20,000 entries. The `label`
  appears in the refusal.
- `keptLinks` and `diffTrees`: every symlink row of the attack table; added, changed, and deleted
  files; kept links are not deleted; `.gitignore` at the start commit ignores new files and the
  run's own `.gitignore` does not.
- `refuse`: every row of the attack table for paths, sizes, text, and secrets. A line that the
  base has is not refused. `allow` and `deny` order; `secrets` adds; `ALWAYS_DENY` cannot be
  removed by a policy.
- `Refusal`: each rule gives a `Refusal` with `what` and `fix`. `refusalText` starts with
  `refused: `, has the line for `secret`, and never holds the text of the line (search the
  message for a marker that the test put in the line). The secret fix text holds `"x".repeat`.
- `checkRunTree`: the order of the steps; a `RefusedError` becomes `refused`; another error
  throws; it runs no git write command (check the recorded argv).
- `commitRunTree`: with real git and `testdata/origin-fake.ts` (CUE-28): commits and pushes,
  returns the change; returns `{ refused, refusal }` and pushes nothing for a refused tree; makes
  no commit for an empty change; removes its clone after a throw; the pushed command holds no
  token (set `CUE_DEV_TOKEN` to a marker, search every argv).
- `applyChange`: writes changed and added files in new folders, and removes the deleted ones.
- The test file builds each secret-like line at run time, so that `output.test.ts` has no line
  that matches `SECRETS`. A test reads its own source and asserts this.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests. Keep one test per re-export that
checks `lib.ts` exports the name, and one that checks `FORBIDDEN` holds the dev-cue paths and
the kit paths.

**`contrib/dev-cue/build.test.ts`**: the refusal table (lines 321-326, 697-699, 1505) must pass.
Change the expected text only where the new text adds the line or `To fix`. Add: a secret on
line 2 gives `main.go, line 2` and `To fix`; the thrown message holds no text of the line; the
first build, the merge, and a revision each give the same text. The export list (line 941) holds
the same names.

**`contrib/dev-cue/` council test** (the one that covers the prototype; find it with `grep -n
proto contrib/dev-cue/*.test.ts`): a refused prototype puts `refused` into the PR text as before.

**Go tests:**

- `internal/gate/kit/kit_test.go`: `Files()` holds `output.ts`; `Version` has the new value; the
  header test finds `// cue gate kit N,`.
- `internal/gate/node_test.go:66,136`: they compare with `kit.Version`; they must pass.
- `internal/cli/gatecmd_test.go`: `cue gate init` writes `.cue/output.ts` and records it in
  `kit.sum`. An old `kit.sum` with no entry for it gets no "changed by hand" error.
- `internal/initaudit/gaps_test.go`: the draft holds `.cue/output.ts` and its sum.

**Run:** `go test ./...`, `cd internal/gate/kit/testdata && node --test`, and `cd contrib/dev-cue
&& node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts
review.test.ts auto-merge.test.ts`, and `node --test test/init-gates.test.ts` as
`test/init-e2e.sh` runs it.

## Open questions

1. **Does the first build turn on image checks for files?** Not for this slice: `refuse` has no
   image check, so nothing changes. Slice 2 must choose, because only the revision path checks
   files for remote images today. Suggestion: the kit default is on, and the first build passes
   it off to keep its behavior until a person chooses. See `slices/2.md`.
2. **A new kit file, or more in `gate.ts`?** Suggestion: a new file `output.ts`. `gate.ts` is 847
   lines and every gate loads it. The tree code is about 175 lines, and slice 2 adds about 260.
   A gate that commits nothing pays nothing. The cost is a third `.cue/` file and a kit version
   bump.
3. **Who sends a refusal back to the run?** This spec gives the shape (`what`, `fix`), and the
   gate throws it to the inbox. Suggestion: a later task adds a retry in the build gate that
   puts `what` and `fix` into the next run's prompt, with a limit of 2 retries. It needs a job
   file and daemon change, which this task does not hold.
4. **One refusal, or all of them?** Suggestion: one, as today. A run fixes the first and meets
   the second after the retry. A list needs a cap and a longer message, for little gain. The
   `Refusal` type makes a list possible later.
