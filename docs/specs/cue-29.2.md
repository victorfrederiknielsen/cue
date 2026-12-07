# CUE-29.2: CUE-29 slice 2: Output text checks in the gate kit

## Decision page
This is the last slice of CUE-29. It moves the text checks of `contrib/dev-cue/lib.ts` into the
kit file `output.ts`: remote images, Markdown code ranges, and the secret scan for a single text.
A text check and a file check now return the same `Refusal`, and it names the file and the line.
The revision loop at `build.gate.ts:791-796` goes away, because `checkRunTree` checks images.
Line numbers here are on `main` now. The task's numbers are older.

Decisions, each with a suggestion:
1. **Which checks are on, and which can a gate turn off?** The secret scan has no off switch. The
   image check is on by default, and a gate may set `checks: { images: false }`. A policy with
   `checks: { secrets: false }` throws a plain `Error`. A gate sets the allowed hosts with
   `imageHosts`, which defaults to the three GitHub hosts of `IMAGE_HOSTS` (`lib.ts:502`).
2. **Does the first build turn the image check on for files?** Suggestion: no. Today only the
   revision checks files for images. The first build, the merge, and the prototype keep
   `images: false`, and the revision turns it on. **Reviewer: say if the first build should check.**
3. **Does `safeText` move?** Suggestion: no. Only the secret scan moves, as `hasSecret` and
   `secretLine`. `safeText`, `looksSecret`, and the progress and screen code stay in dev-cue.
4. **The two copies of `cleanText`.** Suggestion: the kit holds both, as `cleanTicketText`
   (the Go-compatible one) and `cleanRunText` (the dev-cue one, byte for byte). No text of a
   ticket or a PR changes. `init-lib.ts` drops its copy and uses `cleanTicketText`.
5. **How do callers read the new result?** A check returns `Refusal | null`, not a string. The
   callers write `refusalText(r)`. For a text that is not a file, `path` holds its name, such
   as `out/summary.md` or `the PR body`.

Not in scope:
- A retry that feeds a refusal back to the run (open question 3 of CUE-29).
- Images in file types that no check reads, and a mode "images only in Markdown and SVG".
- A change to the Go `CleanText`, to `clean.json`, to a job file, or to the guard.
- The spec page checks (`checkPage`, `fenceScan`), which stay in `lib.ts`.

What the guard still refuses: No change. The tree checks stay as they are. The first build
and the merge check no more than today. The revision checks the same files for the same images.

## Build appendix
### Problem
Slice 1 moved the run tree code to the kit, but the text checks stayed in `lib.ts`. A second set
of jobs that commits a run's files must copy them. It then loses what they learned: the HTML
character references that hide a scheme, `srcset`, SVG tags, reference images, and the Markdown
code ranges. The checks also return a string with no line (`lib.ts:1658`, `1665`). The user has
to open the file to find the image. The first build and the merge never check files for images,
and the revision does it in its own loop (`build.gate.ts:791-796`), so the rule is in two places.

The two `cleanText` copies are a second kind of drift. `lib.ts:163` trims and cuts with no
mark. `init-lib.ts:91` mirrors the Go `CleanText` (`internal/initaudit/text.go`), collapses
white space, and ends a cut with "…". The CUE-28 spec says they differ on purpose. Nothing
documents this in code, and `init-lib.ts` carries about 40 lines of its own.

### Goal
When this slice is done:
1. `output.ts` exports `IMAGE_HOSTS`, `imageAllowed`, `imageRefs`, `imageUrls`, `codeRanges`,
   `isMarkdown`, `checkOutput`, `checkMarkdown`, `secretLine`, `hasSecret`, `cleanTicketText`,
   and `cleanRunText`. `lib.ts` no longer defines them (`lib.ts:1484-1686`, `1766-1769`, `502`).
2. `TreePolicy` has `checks?: { images?: boolean }` and `imageHosts?: string[]`. `Rule` has
   `remote-image`. A `remote-image` and a `secret` refusal both have a path and a line.
3. `checkRunTree` and `refuse` check images in every changed or added file, unless the
   policy turns it off. `endRevision` (`build.gate.ts:760`) has no image loop.
4. Every attack input of `lib.test.ts:547-637` and the code range cases has a test in the kit.
5. `init-lib.ts` imports `cleanTicketText` from `./.cue/output.ts`. `clean.json` passes in Go
   and in a kit test.
6. `kit.Version` is one higher than on `main` when the build starts (11 today). Every kit
   file header says the new number.
7. The dev-cue, kit, init, and Go tests pass. No job refuses less than today. The refusal text
   of a text check names the line and the fix.

### Design
**The kit file.** All of this goes into `internal/gate/kit/output.ts`, below the tree code.
The import list does not change (`node:` modules, `./gate.ts`, `./github.ts`). The code moves as
it is, with the changes in the table.

| Export | From `lib.ts` | Change |
|---|---|---|
| `IMAGE_HOSTS` | 502 | exported; the default of `imageHosts` |
| `imageAllowed(raw, hosts = IMAGE_HOSTS)` | 1492 | takes the host list |
| `decodeRefs`, `spanRanges`, `tagEnd` | 1485, 1600, 1635 | private, none |
| `imageRefs`, `imageUrls`, `codeRanges` | 1504, 1531, 1555 | `imageRefs` is exported: `uxScreens` (2900) and `checkDocImages` (3144) use it |
| `isMarkdown` | 1767 | none |
| `checkOutput`, `checkMarkdown` | 1675, 1684 | return `Refusal \| null`; take `o = { path?, policy? }` |
| `secretLine(text, base = "", extra = [])` | `check` (1654-1659) | new: the 1-based line of the first secret line that `base` lacks, or null |
| `hasSecret(s, extra = [])` | `safeText` (2158) | new: whether one string matches `SECRETS` or `extra` |
| `cleanTicketText`, `cleanRunText` | 163, `init-lib.ts:91` | see "cleanText" |

**The policy.** `TreePolicy` gains two fields. `resolvePolicy` (`output.ts:56`) checks them and
throws a plain `Error` for a gate bug, as it does for `limits`.

```ts
checks?: { images?: boolean };  // default { images: true }. The only key. "secrets" throws.
imageHosts?: string[];          // default IMAGE_HOSTS. Lower-case host names: no scheme, port, or wildcard.
```

`imageHosts: []` is allowed: it allows no remote image. The matching in `imageAllowed` stays an
exact host match with https, no user name, and no password. `Resolved` gets `images` and `hosts`.

**The text check.** One internal function, `checkText(text, base, markdown, path, pol)`, does
what `check` (`lib.ts:1654`) does. It scans secrets first, with `secretLine`, then images. The
image test is the one of today: the URL is in the base text, or `imageAllowed`, or it starts in a
code range (Markdown only). `checkOutput(text, base, o)` and `checkMarkdown(text, base, o)` call
it with `markdown` false and true, and with `resolvePolicy(o.policy)`. `refuse` (`output.ts:226`)
calls it for each changed or added file, with `markdown = isMarkdown(p)`, `path = p`, and the
base text it already reads for the secret scan. It skips the image part when `pol.images` is
false. A `refuse` that sees a secret still returns before it sees an image in the same file.

The refusals:

| Rule | What | Fix |
|---|---|---|
| `secret` | the line looks like a secret | unchanged from slice 1 |
| `remote-image` | an image loads from a remote host | Remove the image, or use a path in the repository or a link on `<hosts>`. For Markdown, add: "To show the syntax as text, put it in a code span or a fenced block." |

`line` for `remote-image` is the line where the image starts: `text.slice(0, at).split("\n").length`.
The refusal never holds the URL or the host that the run wrote. `Refusal.path` is now "a path in
the run's folder, or the name of a text, such as `the PR body`". `refusalText` already quotes a
name with a control character.

**The users in dev-cue.**
- `lib.ts` imports the names and re-exports `checkOutput`, `checkMarkdown`, `isMarkdown`,
  `imageAllowed`, `imageUrls`, `imageRefs`, `codeRanges`, and `IMAGE_HOSTS`. It re-exports
  `cleanRunText as cleanText`, so its roughly 40 call sites and imports do not change.
- `safeText` calls `hasSecret(full)`. `looksSecret` (2486) calls `hasSecret` for its three forms.
  Both stay in `lib.ts`.
- `DEV_CUE_POLICY` (`lib.ts:57`) gets `checks: { images: false }`, so the first build
  (`build.gate.ts:568`), the merge (`build.gate.ts:719`, through the `refuse` wrapper at
  `lib.ts:59-61`), and the prototype (`council.gate.ts:314`) check what they check today. A new
  export, `DEV_CUE_REVISION_POLICY = { ...DEV_CUE_POLICY, checks: { images: true } }`, is for the revision.
- `endRevision` passes `DEV_CUE_REVISION_POLICY` to `checkRunTree` (`build.gate.ts:782`), and the
  loop at 791-796 is removed. The refusal reaches `treeRefused` as for any tree refusal.
- Callers of a text check change from `why` strings to a `Refusal`: `build.gate.ts:592`, `797`,
  `819`; `spec.gate.ts:317`; `council.gate.ts:364`; `lib.ts:2049`, `2053`, `2063`, `3420`. Each
  writes `throw new Error(refusalText(r))` with its own suffix, and passes `{ path: name }`. The
  text starts with `refused: ` as today, so the tests of `startsWith("refused: ")` hold. A line
  in `the PR body` counts lines of the body, which the gate builds. The gate checks `out/summary.md`
  first, so a run meets its own file's line.

**`cleanText`: three choices.** The two functions differ in what they do to a text:

| | `lib.ts:163` | `init-lib.ts:91` and Go |
|---|---|---|
| Trim | trims both ends | no trim |
| Body: tab | keeps | becomes a space |
| Body: CR | removes (as a control) | removes |
| Title: tab, LF | removes | each run becomes one space |
| Cut | no mark | "…" |
| Also removes | | U+00AD, U+180E, U+2060, U+061C, U+FFFD, lone surrogates |

1. **A: one Go-compatible function in the kit; `lib.ts` wraps it.** A PR body, a comment, or a
   screen would change: a tab in code becomes a space, text is not trimmed (`lastLineOf` and the
   marker lines read the end of a text), and a cut adds a "…" past `max`. A wrapper cannot
   restore the old trim and the old cut, so "wraps" means a change. A ticket does not change.
2. **B (suggested): the kit holds both.** `cleanTicketText` is the Go-compatible function, moved
   from `init-lib.ts`. `cleanRunText` is `lib.ts:163`, byte for byte. A ticket and a PR keep
   today's text. The kit documents the two and says why they differ. `init-lib.ts` exports
   `cleanText` as `cleanTicketText`, so its gates do not change.
3. **C: each stays.** Nothing changes for a text. The kit does not know the difference, and
   `init-lib.ts` is not a user of `output.ts`.

B costs two names for two concepts: ticket text (from a tracker; any person can write it) and run
text (from a run; the gate checks it after). The names say which. The JSDoc of each names the
other and the Go `CleanText`.

**`init-lib.ts`.** It imports `cleanTicketText` and deletes its `invisible` and `cleanText`
(about lines 70-115). `cue init` already writes every kit file to `.cue/`
(`internal/initaudit/render.go:151-156`), so `output.ts` is there. A gate whose `.cue/` is old
fails with "; run cue gate init" (`kitHint`, `internal/gate/v2.go`). An existing `init-lib.ts`
keeps its own copy until a person updates it.

**The kit version.** `Version` goes up by one in `kit.go`. `KIT` in `gate.ts` and the first
line of `gate.ts`, `github.ts`, and `output.ts` follow. `MinVersion` stays 4. `lib.ts` imports
names that kit 11 does not export, so a dev-cue gate on an old `.cue/` fails with "does not
provide an export named ...; run cue gate init".

**Docs.**
- `docs/design.md:450-468`: `output.ts` also holds the text checks, `hasSecret`, and the two
  clean functions; the policy has `checks` and `imageHosts`; the rule "no off switch for the
  secret scan" now names `checks`; add the sentence for the new kit number.
- `docs/design.md:2177`: "`checkOutput` on every path" names the kit.
- `AGENTS.md:72`: the new KIT number.
- `contrib/dev-cue/README.md:245`: the check of a secret or a remote image is the kit's.

### Security
The checks decide what reaches a PR, so a mistake here lets a run send a reader's browser to a
remote host or leak a token. The slice allows nothing that was refused before. It keeps these
rules, and each has a test:
- The secret scan has no off switch. `checks` accepts only `images`.
- `imageHosts` is data of the gate author. A host name must be lower case, with no scheme,
  port, or wildcard. The run and the repository cannot set it.
- A refusal never holds the URL, the host, or the text of a line.
- The image check reads text with regular expressions. A run controls the text, so a file of
  1 MiB must finish fast.

Attack inputs for the kit tests, `output.test.ts` (the image and code range cases move from
`lib.test.ts:549-637` with their assertions):

| Input | Result |
|---|---|
| every form in `bad` of `lib.test.ts:550-573`: Markdown, reference, `<img>`, `srcset`, `poster`, SVG `image` and `use`, `//host`, `http:`, `&#58;`, `github.com.evil.example`, `user@github.com`, `javascript:`, `>` in a quoted value | `remote-image`, with the line |
| the `shown` cases (607-631): image next to code, tag before backticks, HTML block, `<pre>`, comment, unclosed tag, backtick in info string, escaped backtick | `remote-image` in Markdown |
| the `code` cases (591-603): spans, fences, quote fences, unclosed fence | none in a `.md` file, and `remote-image` in a `.txt` or `.svg` file |
| a secret in a code span of a Markdown file | `secret` |
| a changed file with an image that its base has, or a line that its base has | none |
| the same image in a new file | `remote-image` with `line: 1` |
| an image on line 3 of a new file, a `srcset` part on line 2 | `line: 3`, `line: 2` |
| `checks: { secrets: false }`, `checks: { images: 1 }`, `imageHosts: ["https://a"]`, `["A.com"]`, `[3]` | a thrown `Error`, nothing checked |
| `checks: { images: false }` with a remote image and with a secret | image passes; secret refused |
| `imageHosts: ["cdn.example"]` with `https://cdn.example/a.png` and with `https://github.com/a.png` | first passes, second refused |
| 1 MiB of `<a "` repeated, of `<img ` repeated, of `![` repeated, of backticks, and of `[a]: x` lines | finishes in under 2 seconds |
| `cleanTicketText` on every case of `clean.json` | the `want` value |

`internal/guard/attacks_test.go` needs no entry. The checks are pure functions with no new git or
network command, and the guard sees the same argv as before.

### Tests
**`internal/gate/kit/testdata/output.test.ts`** (`node --test`), add and move:
- The moved tests of `checkOutput`, `checkMarkdown`, and `isMarkdown`. Assertions change from a
  string to `refusal.rule` and `refusal.line`. The tables above hold the inputs. Build each
  secret-like text at run time; the test at line 483 keeps the file free of secret lines.
- `refuse` and `checkRunTree`: an image refusal for a changed `.txt` and a new `.svg`; no refusal
  for the same image in a code span of a `.md` file; the order (secret before image in one file);
  `checks: { images: false }` skips the image part only; the refusal text holds no marker that the
  test put in the URL. Extend "every rule has an attack input" (line 193) with `remote-image`.
- `resolvePolicy` through `refuse`: the wrong-policy rows of the table.
- `secretLine` and `hasSecret`: the line number; a base line passes; `extra` patterns count.
- `cleanTicketText`: runs `../../../initaudit/testdata/clean.json` and the lone surrogate case of
  `initaudit/testdata/lib.test.ts:15`. `cleanRunText`: the cases that `lib.test.ts` has today for
  `cleanText` (find with `grep -n cleanText contrib/dev-cue/lib.test.ts`), plus one case in which
  the two functions differ (a trailing tab; a title with a tab).
- The attack-input time test with the five 1 MiB texts.

**`contrib/dev-cue/lib.test.ts`**: remove the moved tests (lines 547-637 and the `cleanText`
tests). Keep one test that `lib.ts` exports each re-exported name, one that `cleanText` is
`cleanRunText`, and the `uxScreens` and `checkDocImages` tests (they use `imageRefs`).
Add: `DEV_CUE_POLICY.checks.images` is false and `DEV_CUE_REVISION_POLICY.checks.images` is true.

**`contrib/dev-cue/build.test.ts`**: a first build with a remote image in a changed `.md` file
is committed, as today. A revision with the same file gives `refused: <path>, line <n>: an image
loads from a remote host. To fix: ...`, posts `failed`, and pushes nothing. A merge with a remote
image is not refused for the image. The text of the PR body and `out/summary.md` refusals names
the line. The export list test (about line 941) holds the new names.

**`contrib/dev-cue/spec.test.ts`, council tests**: a spec value or a document with a remote
image is refused with the new text. A refused prototype puts `refused` into the PR text.

**`internal/initaudit/testdata/lib.test.ts`**: `cleanText` of `init-lib.ts` still passes
`clean.json`. **`test/init-gates.test.ts`**: the file runs with a `.cue/` that holds `output.ts`.

**Go tests**: `internal/gate/kit/kit_test.go` (the new `Version`, the header of each file),
`internal/gate/node_test.go:66,136`, `internal/cli/gatecmd_test.go`, and
`internal/initaudit/gaps_test.go` and `render_test.go` (the draft holds `.cue/output.ts` and its
sum, as slice 1 set; no new check).

**Run:** `go test ./...`; `cd internal/gate/kit/testdata && node --test`; `cd contrib/dev-cue &&
node --test lib.test.ts plan.test.ts spec.test.ts build.test.ts app-token.test.ts review.test.ts
auto-merge.test.ts`; `cd internal/initaudit/testdata && node --test`; and `node --test
test/init-gates.test.ts` as `test/init-e2e.sh` runs it.
