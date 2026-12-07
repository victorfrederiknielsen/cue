# CUE-22.2: Skill text: stop naming Grep and Glob, and point to the system prompt

## Decision page

This is slice 2 of 2 of CUE-22. It changes skill text only. Seven skills stop telling a run
to use the Grep and Glob tools. The Claude Code build of the runs ships neither tool, so each
call fails (232 errors in the baseline). Each skill instead holds one pointer sentence: "The
guard rules for Bash are in your system prompt. Follow them, and pass them on to every
subagent that you start." Slice 1 puts those rules into the system prompt of every run.
Slice 2 also stops the `ls out/council` poll, and adds a test that keeps the tool names out.

Decisions, each with a suggestion. Merging the PR accepts them.

1. **A seventh skill.** The task lists six skills. `plain-engineering/SKILL.md:22-23` also
   says "Find files with the Glob and Grep tools". The new test would fail on it. Suggestion:
   change it like the other six.
2. **A second poll line.** The task changes `dev-council/SKILL.md:62`. Line 100 has the same
   words for round 2 ("After each persona's review file exists, run"). Suggestion: change
   both to "When a subagent reports that it is done, run".
3. **`listen-review` names no tool.** It already says "use `grep -rn` and `ls`, not `find`"
   (`:22-23`, `:49`). The task still asks for the pointer sentence there. Suggestion: follow
   the task. This drops the `grep -rn` hint from the skill. Slice 1's paragraph holds it.
4. **`listen-feedback` stays as it is.** Its guard sentence (`:20`) names no tool. The test
   does not require the pointer there.
5. **Order of release.** Ship the slice 1 binary first, then run `contrib/dev-cue/install.sh`
   again. A skill that points to a system prompt without the paragraph leaves a run with no
   Bash rules. Suggestion: merge this PR only after the slice 1 binary is released.

Not in scope: the guard, the harness, and CI (slice 1); `council.gate.ts`; a `sed` or `GOOS`
form in any skill.

What the guard still refuses: No change. This slice does not touch the guard, the policy, or
secrets.

## Build appendix

### Problem

232 of 709 tool errors in the dev-cue runs are `No such tool available: Grep` and `Glob`.
Skills tell the run to use these tools. The Claude Code build that the runs use ships
neither (`docs/specs/cue-22/engineering.md`, "Why Grep and Glob are absent"). Each failed
call costs a turn. Seven errors come from a run that polls for `out/council` before a
subagent makes it. `dev-council/SKILL.md:62` and `:100` say "After each persona's file
exists", which invites the poll.

### Goal

- No `SKILL.md` under `contrib/*/skills/` names the Glob or Grep tool.
- Each skill that had a guard sentence about the tools holds the pointer sentence.
- `dev-council` tells the run to report progress when a subagent says it is done, not when
  a file exists.
- `skills.test.ts` fails when a skill names the tools again.

### Design

The pointer sentence, the same in every skill, word for word: "The guard rules for Bash are
in your system prompt. Follow them, and pass them on to every subagent that you start."
Subagents do not get `--append-system-prompt`, so the main run must pass the rules on. Keep
each sentence that already tells the run to do this. Keep each skill-specific sentence.

| Skill | Lines | Change |
|---|---|---|
| `contrib/dev-cue/skills/triage/SKILL.md` | 21-22 | Replace "Find files with the Glob and Grep tools, not `find`." with the pointer sentence. |
| `contrib/dev-cue/skills/spec-draft/SKILL.md` | 22-23 | Same. |
| `contrib/dev-cue/skills/dev-council/SKILL.md` | 26 | Same. Keep "The engineering job may also run spikes…" and "also your subagents' calls" (`:24`). |
| `contrib/dev-cue/skills/review/SKILL.md` | 24-25 | Same. Keep "To run a command in the checkout, start the call with `cd <dir>/out/base &&`." |
| `contrib/dev-cue/skills/build/SKILL.md` | 42-43 | Same. Keep the `cd <worktree> &&` sentence. After the pointer sentence add: "CI vets both platforms. Do not set `GOOS`." |
| `contrib/dev-cue/skills/build/SKILL.md` | 160 | "Find its path with Glob." becomes "Find its path with `ls` or `grep -rln`." |
| `contrib/dev-cue/skills/plain-engineering/SKILL.md` | 22-23 | Same as triage. Keep "You start no subagent: this test has none." |
| `contrib/dev-listen/skills/listen-review/SKILL.md` | 22-23, 49 | Replace "To search, use `grep -rn` and `ls`, not `find`." with the pointer sentence at both lines. Keep "Pass these rules on to every agent that you start." at `:23`. |

At `plain-engineering`, the pointer sentence says "pass them on to every subagent". The skill
starts none, so write the pointer sentence and keep the "no subagent" sentence after it. The
two do not conflict: the rule applies when a subagent exists.

The poll lines:

- `dev-council/SKILL.md:62`: "After each persona's file exists, run" becomes "When a
  subagent reports that it is done, run".
- `dev-council/SKILL.md:100`: "After each persona's review file exists, run" becomes "When a
  subagent reports that it is done, run".

`council.gate.ts` does not change. The gate does not make `out/council` in advance.

No change to `docs/design.md`: it does not describe the skill text. Re-run
`contrib/dev-cue/install.sh` to install the new text; this is the release step, not code.

### Security

No change. The skills only name fewer tools and point to rules that slice 1 adds. No allow
rule, policy entry, or secret changes. The pointer sentence makes the run follow the
guard rules; it grants nothing. No new attack inputs for `internal/guard/attacks_test.go`.

### Tests

Add to `contrib/dev-cue/skills.test.ts`, in the style of the tests there (`flat`, which
collapses white space so a wrapped line still matches):

1. **No tool names.** Read every `contrib/*/skills/*/SKILL.md`. The file sits at
   `contrib/dev-cue/skills.test.ts`, so list the folders with `readdirSync` of
   `join(import.meta.dirname, "..")` and each folder's `skills` directory. Skip a
   `contrib/*` folder that has no `skills`. Fail with the file name when the flat text
   matches `/Glob tool|Grep tool|Glob and Grep|with Glob/`. The test must not match
   `grep -rn` (lower case, no "tool"). Assert that the scan found at least 8 skills, so an
   empty scan cannot pass.
2. **Pointer sentence.** For `triage`, `spec-draft`, `dev-council`, `review`, `build`,
   `plain-engineering` (in `dev-cue`), and `listen-review` (in `dev-listen`), assert that the
   flat text includes the pointer sentence. For `listen-review`, assert that it appears twice
   (`:22-23` and the lens at `:49`).
3. **Skill-specific sentences stay.** `review` still has "start the call with
   `cd <dir>/out/base &&`". `build` still has "start the call with `cd <worktree> &&`" and
   "CI vets both platforms. Do not set `GOOS`." and "Find its path with `ls` or `grep -rln`".
4. **No poll.** `dev-council` has no "After each persona's file exists" and no "After each
   persona's review file exists". It has "When a subagent reports that it is done, run" twice.

Run: `node --test skills.test.ts` in `contrib/dev-cue`. No other test reads the changed
sentences (checked with a search of `contrib`, `internal`, and `test`).

Not checked: a real run of each skill. Slice 1's measure (engineering design, "How to
measure the change") covers the effect after both slices ship.
