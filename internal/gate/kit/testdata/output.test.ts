// Tests of the run's files in the kit (../output.ts). Real git runs in temporary folders, and a
// local origin (origin-fake.ts) takes the pushes. No network. Run: node --test output.test.ts
// Every secret-like text is built when a test runs, so that no line of this file matches SECRETS.
// The last test reads this file and checks it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, linkSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, unlinkSync, writeFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fake, type Sh } from "./.cue/gate.ts";
import {
  ALWAYS_DENY, RefusedError, SECRETS, TREE_LIMITS, applyChange, checkRunTree, commitRunTree, diffTrees, keptLinks, refusalText, refuse, walk,
  type Change, type Refusal, type Rule, type TreePolicy,
} from "../output.ts";
import { originFake } from "./origin-fake.ts";

const git = (cwd: string, ...a: string[]) => execFileSync("git", a, { cwd, encoding: "utf8" }).trim();
const tmp = () => mkdtempSync(join(tmpdir(), "output-test-"));
const put = (root: string, path: string, text: string | Buffer) => {
  mkdirSync(dirname(join(root, path)), { recursive: true });
  writeFileSync(join(root, path), text);
};
const link = (root: string, path: string, target: string) => {
  mkdirSync(dirname(join(root, path)), { recursive: true });
  symlinkSync(target, join(root, path));
};

type Tree = { files: Record<string, string>; links?: Record<string, string> };
const fill = (dir: string, t: Tree) => {
  for (const [p, text] of Object.entries(t.files)) put(dir, p, text);
  for (const [p, target] of Object.entries(t.links ?? {})) link(dir, p, target);
};
/** A git repository with one commit that holds the tree: the clone at the start commit. */
function startCommit(t: Tree): string {
  const dir = tmp();
  git(dir, "init", "--quiet", "-b", "main");
  fill(dir, t);
  git(dir, "add", "-A");
  git(dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "start");
  return dir;
}
const START: Tree = {
  files: { "a.txt": "a1\na2\n", "dir/b.txt": "b\n", ".gitignore": "bin/\n", "real/x.txt": "x\n" },
  links: { alias: "a.txt", linked: "real" },
};
/** The folder of a run: the start files, then the change that f makes. */
function runOf(f: (dir: string) => void = () => {}, t: Tree = START): string {
  const dir = tmp();
  fill(dir, t);
  f(dir);
  return dir;
}
const sh = () => fake.sh({}, { real: ["git"] });

type Checked = Awaited<ReturnType<typeof checkRunTree>>;
const check = (clone: string, src: string, policy?: TreePolicy): Promise<Checked> =>
  checkRunTree({ sh: sh(), clone, src, label: "out/wt", base: p => readFile(join(clone, p), "utf8"), policy });
const refusalOf = (r: Checked): Refusal => {
  assert.ok("refused" in r, "the change was not refused");
  return r.refusal;
};

// The texts of the attack inputs. Each secret-like text is made here, in two parts.
const LEAKS: string[] = [
  "ghp_" + "a".repeat(20),
  "github_pat_" + "a".repeat(20),
  "gho_" + "a".repeat(20),
  "sk-ant-" + "a".repeat(10),
  "AKIA" + "A".repeat(16),
  "-----BEGIN " + "RSA " + "PRIVATE KEY-----",
];

// ------------------------------------------------------------------ walk

test("walk lists regular files, skips .git, and puts the target of each symlink in links", async () => {
  const d = runOf(r => { put(r, ".git/config", "[core]\n"); put(r, "deep/er/c.txt", "c\n"); });
  const links = new Map<string, string>();
  const files = await walk(d, links);
  assert.deepEqual([...files.keys()].sort(), [".gitignore", "a.txt", "deep/er/c.txt", "dir/b.txt", "real/x.txt"]);
  assert.equal(files.get("a.txt"), join(d, "a.txt"));
  assert.deepEqual([...links].sort(), [["alias", "a.txt"], ["linked", "real"]]);
});

test("walk refuses a control character in a name, a special file, and a folder that is missing", async () => {
  const rule = async (p: Promise<unknown>, want: Rule, label = "out/wt") => {
    await assert.rejects(p, (e: unknown) => {
      assert.ok(e instanceof RefusedError, "not a RefusedError");
      assert.equal(e.refusal.rule, want);
      assert.ok(e.message.startsWith("refused: "));
      if (want === "walk-limit" || want === "not-a-folder") assert.ok(e.message.includes(label), "the label is in the refusal");
      return true;
    });
  };
  for (const name of ["a\nb.txt", "a\x7fb.txt", "a\x1bb.txt"]) await rule(walk(runOf(r => put(r, name, "x\n"))), "control-name");
  const fifo = runOf(r => execFileSync("mkfifo", [join(r, "pipe")]));
  await rule(walk(fifo), "special-file");
  // A socket is a special file too.
  const sdir = mkdtempSync(join(tmpdir(), "s-"));
  const server = createServer();
  await new Promise<void>((ok, bad) => { server.once("error", bad); server.listen(join(sdir, "k"), () => ok()); });
  try {
    await rule(walk(sdir), "special-file");
  } finally {
    server.close();
  }
  await rule(walk(join(tmp(), "missing"), new Map(), "out/proto"), "not-a-folder", "out/proto");
  await rule(walk(join(runOf(), "a.txt")), "not-a-folder");
});

test("walk refuses a folder with more than 20,000 entries, and names the label", async () => {
  assert.equal(TREE_LIMITS.walk, 20000);
  const d = tmp();
  for (let i = 0; i <= TREE_LIMITS.walk; i++) writeFileSync(join(d, `f${i}`), "");
  await assert.rejects(walk(d, new Map(), "out/proto"), (e: unknown) => {
    assert.ok(e instanceof RefusedError);
    assert.equal(e.refusal.rule, "walk-limit");
    assert.match(e.message, /^refused: out\/proto has more than 20000 entries\. To fix: remove generated files/);
    return true;
  });
  // A smaller limit from the caller.
  await assert.rejects(walk(runOf(), new Map(), "out/wt", 3), /more than 3 entries/);
});

// ------------------------------------------------------------------ keptLinks and diffTrees

test("keptLinks keeps a symlink with the same target, and refuses a new one and one with another target", async () => {
  const clone = startCommit(START);
  assert.deepEqual([...(await keptLinks(clone, new Map([["alias", "a.txt"], ["linked", "real"]])))].sort(), ["alias", "linked"]);
  assert.deepEqual([...(await keptLinks(clone, new Map()))], []);
  for (const links of [new Map([["evil", "/etc"]]), new Map([["alias", "/etc/hosts"]]), new Map([["a.txt", "x"]])]) {
    await assert.rejects(keptLinks(clone, links), (e: unknown) => {
      assert.ok(e instanceof RefusedError);
      assert.equal(e.refusal.rule, "symlink");
      assert.equal(e.refusal.path, [...links.keys()][0]);
      return true;
    });
  }
});

test("diffTrees lists changed, added, and deleted files, and does not delete a kept symlink", async () => {
  const clone = startCommit(START);
  const d = runOf(r => { put(r, "a.txt", "a1\nchanged\n"); rmSync(join(r, "dir/b.txt")); put(r, "new/n.txt", "n\n"); unlinkSync(join(r, "linked")); });
  const links = new Map<string, string>();
  const files = await walk(d, links);
  const ch = await diffTrees(sh(), clone, files, await keptLinks(clone, links));
  assert.deepEqual(ch, { changed: ["a.txt"], added: ["new/n.txt"], deleted: ["dir/b.txt", "linked"], ignored: [] });
  // alias is a symlink that the run still has: it is not deleted.
  assert.ok(!ch.deleted.includes("alias"));
});

test("diffTrees uses the .gitignore of the start commit, and not the one of the run", async () => {
  const clone = startCommit(START);
  const d = runOf(r => { put(r, "bin/tool", "x\n"); put(r, "tmp/t.txt", "t\n"); put(r, ".gitignore", "bin/\ntmp/\n"); });
  const files = await walk(d, new Map());
  const ch = await diffTrees(sh(), clone, files, new Set(["alias", "linked"]));
  assert.deepEqual(ch.ignored, ["bin/tool"]);
  assert.deepEqual(ch.added, ["tmp/t.txt"]);
  assert.deepEqual(ch.changed, [".gitignore"]);
});

// ------------------------------------------------------------------ the attack inputs

const big = "x".repeat((1 << 20) + 1);
const chunk = "a\n".repeat(350000);
const ROWS: [string, (d: string) => void, Rule, string?][] = [
  ["a newline in a name", d => put(d, "a\nb.txt", "x\n"), "control-name"],
  ["a DEL character in a name", d => put(d, "a\x7fb.txt", "x\n"), "control-name"],
  ["a FIFO", d => execFileSync("mkfifo", [join(d, "pipe")]), "special-file", "pipe"],
  ["a hard link to a file outside the folder", d => { const o = join(tmp(), "secret.txt"); writeFileSync(o, "outside\n"); linkSync(o, join(d, "copy.txt")); }, "hard-link", "copy.txt"],
  ["two hard links in the folder", d => linkSync(join(d, "a.txt"), join(d, "a2.txt")), "hard-link"],
  ["a new symlink to /etc", d => link(d, "evil", "/etc"), "symlink", "evil"],
  ["a symlink with another target", d => { rmSync(join(d, "alias")); link(d, "alias", "/etc/hosts"); }, "symlink", "alias"],
  ["a file below a symlink of the start commit", d => { unlinkSync(join(d, "linked")); put(d, "linked/new.txt", "n\n"); }, "symlink", "linked/new.txt"],
  ["a file in place of a symlink", d => { rmSync(join(d, "alias")); put(d, "alias", "text\n"); }, "symlink", "alias"],
  ["a .gitattributes file", d => put(d, ".gitattributes", "* filter=x\n"), "forbidden-path", ".gitattributes"],
  ["a nested .gitmodules file", d => put(d, "a/.gitmodules", "[submodule]\n"), "forbidden-path", "a/.gitmodules"],
  ["a nested .git folder", d => put(d, "sub/.git/hooks/pre-commit", "#!/bin/sh\n"), "forbidden-path", "sub/.git/hooks/pre-commit"],
  ["201 changed files", d => { for (let i = 0; i <= TREE_LIMITS.files; i++) put(d, `gen/f${i}.txt`, "x\n"); }, "too-many-files"],
  ["a file of 1 MiB and 1 byte", d => put(d, "big.txt", big), "file-too-large", "big.txt"],
  ["a change of more than 2 MiB", d => { for (const n of ["p", "q", "r"]) put(d, `${n}.txt`, chunk); }, "change-too-large"],
  ["a file with a NUL byte", d => put(d, "bin.dat", Buffer.from([97, 0, 98])), "not-text", "bin.dat"],
];
for (const [name, change, rule, path] of ROWS) {
  test(`checkRunTree refuses ${name} with the rule ${rule}`, async () => {
    const r = refusalOf(await check(startCommit(START), runOf(change)));
    assert.equal(r.rule, rule);
    if (path !== undefined) assert.equal(r.path, path);
    assert.ok(r.what.length > 0 && r.fix.length > 0);
  });
}

test("every rule has an attack input, and its refusal has a what and a fix", async () => {
  const seen = new Set<Rule>(["walk-limit", "not-a-folder", "secret"]);
  for (const [, , rule] of ROWS) seen.add(rule);
  const all: Rule[] = ["not-a-folder", "walk-limit", "control-name", "special-file", "hard-link", "symlink", "forbidden-path", "too-many-files", "file-too-large", "change-too-large", "not-text", "secret"];
  assert.deepEqual([...seen].sort(), [...all].sort());
  // The fix of each rule says what the run changes.
  const r = refusalOf(await check(startCommit(START), runOf(d => put(d, ".gitmodules", "x\n"))));
  assert.match(r.what, /may not change \(submodules\)/);
  assert.equal(r.fix, "Undo the change to this path.");
  const t = refusalOf(await check(startCommit(START), runOf(d => put(d, "big.txt", big))));
  assert.match(t.what, /the file is 1048577 bytes; the limit is 1048576/);
  assert.match(t.fix, /smaller than 1048576 bytes/);
  const n = refusalOf(await check(startCommit(START), runOf(d => { for (let i = 0; i <= 200; i++) put(d, `g/${i}`, "x\n"); })));
  assert.match(n.what, /^201 files change; the limit is 200$/);
  assert.equal(n.fix, "Change at most 200 files.");
});

test("a deleted file in a denied path is refused", async () => {
  const t: Tree = { files: { "a.txt": "a\n", "sub/.gitattributes": "* x\n" } };
  const r = refusalOf(await check(startCommit(t), runOf(d => rmSync(join(d, "sub/.gitattributes")), t)));
  assert.equal(r.rule, "forbidden-path");
  assert.equal(r.path, "sub/.gitattributes");
});

test("refuse refuses .git metadata at the root of a change, which walk never lists", async () => {
  const d = runOf(r => put(r, "x", "x\n"));
  const ch: Change = { changed: [], added: [".git/config"], deleted: [], ignored: [] };
  const r = await refuse(ch, new Map([[".git/config", join(d, "x")]]), async () => "");
  assert.equal(r?.rule, "forbidden-path");
  assert.match(r!.what, /git metadata/);
  const r2 = await refuse({ ...ch, added: [], deleted: [".git/hooks/post-commit"] }, new Map(), async () => "");
  assert.equal(r2?.path, ".git/hooks/post-commit");
});

test("a symlink with the same target as at the start commit is kept, not deleted and not refused", async () => {
  const clone = startCommit(START);
  const r = await check(clone, runOf(d => put(d, "a.txt", "a1\na2\na3\n")));
  assert.ok(!("refused" in r));
  assert.deepEqual((r as { change: Change }).change, { changed: ["a.txt"], added: [], deleted: [], ignored: [] });
});

test("each pattern of SECRETS is refused on a new line, also in a changed file, and the refusal names the line", async () => {
  assert.equal(LEAKS.length, SECRETS.length);
  const clone = startCommit(START);
  for (const [i, s] of LEAKS.entries()) {
    assert.ok(SECRETS[i].test(s), `LEAKS[${i}] matches SECRETS[${i}]`);
    // A new file: the secret is on line 3.
    const a = refusalOf(await check(clone, runOf(d => put(d, "new.txt", `l1\nl2\n// ${s}\n`))));
    assert.deepEqual([a.rule, a.path, a.line], ["secret", "new.txt", 3], String(SECRETS[i]));
    // The same line in a changed file: a.txt has two lines, so the new line is line 3.
    const b = refusalOf(await check(clone, runOf(d => put(d, "a.txt", `a1\na2\n${s}\n`))));
    assert.deepEqual([b.rule, b.path, b.line], ["secret", "a.txt", 3]);
    // The text of the line is in no field.
    for (const v of [a, b]) assert.ok(!JSON.stringify(v).includes(s) && !refusalText(v).includes(s));
  }
});

test("a secret that the base file already has is not refused, and a secret split over two lines is not either", async () => {
  const s = LEAKS[0];
  const t: Tree = { files: { "fixture.txt": `token ${s} in a fixture\n` } };
  const clone = startCommit(t);
  const same = await check(clone, runOf(d => put(d, "fixture.txt", `token ${s} in a fixture\nand a new line\n`), t));
  assert.ok(!("refused" in same));
  // The old line moves: it is still a line that the base has.
  const moved = await check(clone, runOf(d => put(d, "fixture.txt", `first\ntoken ${s} in a fixture\n`), t));
  assert.ok(!("refused" in moved));
  // A new file with the same line is a new secret.
  assert.equal(refusalOf(await check(clone, runOf(d => put(d, "copy.txt", `token ${s} in a fixture\n`), t))).rule, "secret");
  // Two lines: no line matches.
  const split = await check(startCommit(START), runOf(d => put(d, "split.txt", `${s.slice(0, 8)}\n${s.slice(8)}\n`)));
  assert.ok(!("refused" in split));
});

// ------------------------------------------------------------------ policy

test("a policy: allow limits the paths, deny runs first, secrets adds, and limits change a limit", async () => {
  const clone = startCommit(START);
  const both = runOf(d => { put(d, "src/ok.txt", "ok\n"); put(d, "other/no.txt", "no\n"); });
  const miss = refusalOf(await check(clone, both, { allow: [/^src\//] }));
  assert.deepEqual([miss.rule, miss.path], ["forbidden-path", "other/no.txt"]);
  assert.match(miss.what, /not in the paths that this job allows/);
  // deny runs before allow, so the reason is the one of deny.
  const only = runOf(d => put(d, "src/ok.txt", "ok\n"));
  const denied = refusalOf(await check(clone, only, { deny: [{ re: /^src\//, why: "source" }], allow: [/^src\//] }));
  assert.match(denied.what, /\(source\)/);
  assert.ok(!("refused" in (await check(clone, only, { allow: [/^src\//] }))));
  // secrets adds a pattern.
  const extra = runOf(d => put(d, "t.txt", "key " + "zz-" + "abcdefgh\n"));
  assert.ok(!("refused" in (await check(clone, extra))));
  assert.equal(refusalOf(await check(clone, extra, { secrets: [/zz-[a-z]{8}/] })).rule, "secret");
  // limits.
  const two = runOf(d => { put(d, "p.txt", "p\n"); put(d, "q.txt", "q\n"); });
  assert.match(refusalOf(await check(clone, two, { limits: { files: 1 } })).what, /2 files change; the limit is 1/);
  assert.equal(refusalOf(await check(clone, runOf(d => put(d, "p.txt", "four")), { limits: { file: 3 } })).rule, "file-too-large");
  assert.equal(refusalOf(await check(clone, two, { limits: { walk: 2 } })).rule, "walk-limit");
});

test("a policy cannot turn off ALWAYS_DENY or the secret scan", async () => {
  assert.deepEqual(ALWAYS_DENY.map(d => d.why), ["git attributes", "submodules", "git metadata"]);
  const clone = startCommit(START);
  const open: TreePolicy = { deny: [], allow: [/.*/], secrets: [] };
  for (const p of [".gitattributes", "src/.gitmodules", "sub/.git/config"]) {
    const r = refusalOf(await check(clone, runOf(d => put(d, p, "x\n")), open));
    assert.deepEqual([r.rule, r.path], ["forbidden-path", p]);
  }
  assert.equal(refusalOf(await check(clone, runOf(d => put(d, "s.txt", `${LEAKS[0]}\n`)), open)).rule, "secret");
  // A pattern with the g flag keeps no state: it finds the secret on line 2 of each file.
  const extra: TreePolicy = { secrets: [/zz-[a-z]{8}/g] };
  for (const name of ["one.txt", "two.txt"]) {
    const r = refusalOf(await check(clone, runOf(d => put(d, name, "l1\n" + "zz-" + "abcdefgh\n")), extra));
    assert.deepEqual([r.rule, r.path, r.line], ["secret", name, 2]);
  }
});

test("a policy that is wrong throws an Error and walks nothing", async () => {
  const clone = startCommit(START);
  const missing = join(tmp(), "missing");
  const bad: TreePolicy[] = [{ allow: [] }, { limits: { files: 0 } }, { limits: { file: 1.5 } }, { limits: { total: Infinity } }, { limits: { walk: -1 } }, { limits: { log: 1 } as any }];
  for (const policy of bad) {
    // A walk of the missing folder would give a refusal, so a rejection shows that no walk ran.
    await assert.rejects(check(clone, missing, policy), (e: unknown) => e instanceof Error && !(e instanceof RefusedError) && /tree policy/.test(e.message), JSON.stringify(policy));
    await assert.rejects(refuse({ changed: [], added: [], deleted: [], ignored: [] }, new Map(), async () => "", policy), /tree policy/);
  }
  assert.equal(refusalOf(await check(clone, missing)).rule, "not-a-folder");
});

// ------------------------------------------------------------------ the refusal

test("refusalText writes the path, the line, what, and the fix, and leaves out what the refusal does not have", () => {
  assert.equal(
    refusalText({ rule: "secret", path: "a.go", line: 3, what: "the line looks like a secret", fix: "Remove the line." }),
    "refused: a.go, line 3: the line looks like a secret. To fix: remove the line.");
  assert.equal(
    refusalText({ rule: "not-text", path: "b.dat", what: "the file is not text", fix: "Write a text file, or remove it." }),
    "refused: b.dat: the file is not text. To fix: write a text file, or remove it.");
  assert.equal(
    refusalText({ rule: "too-many-files", what: "201 files change; the limit is 200", fix: "Change at most 200 files." }),
    "refused: 201 files change; the limit is 200. To fix: change at most 200 files.");
  // A name with a control character is written as a JSON string: the message has one line.
  assert.equal(
    refusalText({ rule: "control-name", path: "a\nb", what: "the name has a control character", fix: "Rename the file." }),
    'refused: "a\\nb": the name has a control character. To fix: rename the file.');
});

test("a secret refusal says what to do, and never holds the text of the line", async () => {
  const marker = "MARKER-" + "z".repeat(12);
  const r = refusalOf(await check(startCommit(START), runOf(d => put(d, "t_test.go", `x := "${marker}" // ${LEAKS[0]}\n`))));
  assert.equal(r.what, "the line looks like a secret");
  assert.ok(r.fix.includes('"x".repeat'));
  const text = refusalText(r);
  assert.match(text, /^refused: t_test\.go, line 1: the line looks like a secret\. To fix: remove the line\. If it is test data, build the text at run time/);
  assert.ok(!text.includes(marker) && !text.includes(LEAKS[0]));
  const e = new RefusedError(r);
  assert.ok(e instanceof Error);
  assert.equal(e.message, text);
  assert.equal(e.refusal, r);
});

// ------------------------------------------------------------------ checkRunTree

test("checkRunTree runs walk, keptLinks, diffTrees, and refuse in that order", async () => {
  const clone = startCommit(START);
  // A name with a control character and a new symlink: walk comes first.
  assert.equal(refusalOf(await check(clone, runOf(d => { link(d, "evil", "/etc"); put(d, "a\nb", "x\n"); }))).rule, "control-name");
  // A new symlink and a file in a denied path: keptLinks comes before refuse.
  assert.equal(refusalOf(await check(clone, runOf(d => { link(d, "evil", "/etc"); put(d, ".gitmodules", "x\n"); }))).rule, "symlink");
  // A file below a symlink and a file in a denied path: diffTrees comes before refuse.
  assert.equal(refusalOf(await check(clone, runOf(d => { unlinkSync(join(d, "linked")); put(d, "linked/n.txt", "n\n"); put(d, ".gitmodules", "x\n"); }))).rule, "symlink");
  // A refusal has both the text and the refusal.
  const r = await check(clone, runOf(d => put(d, ".gitmodules", "x\n")));
  assert.ok("refused" in r);
  assert.equal(r.refused, refusalText(r.refusal));
});

test("checkRunTree throws an error that is not a refusal, and runs no git command that writes", async () => {
  const boom = Object.assign(async () => { throw new Error("boom"); }, { try: async () => { throw new Error("boom"); } }) as unknown as Sh;
  await assert.rejects(checkRunTree({ sh: boom, clone: startCommit(START), src: runOf(), label: "out/wt", base: async () => "" }), /boom/);
  const s = sh();
  const clone = startCommit(START);
  await checkRunTree({ sh: s, clone, src: runOf(d => { put(d, "n.txt", "n\n"); rmSync(join(d, "dir/b.txt")); }), label: "out/wt", base: async () => "" });
  assert.ok(s.calls.length > 0);
  for (const argv of s.calls) {
    assert.equal(argv[0], "git");
    assert.ok(argv.includes("ls-files") || argv.includes("check-ignore"), argv.join(" "));
    for (const w of ["add", "commit", "push", "rm", "clone", "checkout", "reset", "merge"]) assert.ok(!argv.includes(w), `${w} in ${argv.join(" ")}`);
  }
  // The run's folder holds the same files as before.
  assert.ok(!existsSync(join(clone, "n.txt")));
});

// ------------------------------------------------------------------ applyChange

test("applyChange writes the changed and added files in new folders, and removes the deleted ones", async () => {
  const clone = startCommit(START);
  const d = runOf(r => { put(r, "a.txt", "new a\n"); put(r, "x/y/z.txt", "z\n"); rmSync(join(r, "dir/b.txt")); });
  const files = await walk(d, new Map());
  await applyChange(sh(), clone, files, { changed: ["a.txt"], added: ["x/y/z.txt"], deleted: ["dir/b.txt"] });
  assert.equal(readFileSync(join(clone, "a.txt"), "utf8"), "new a\n");
  assert.equal(readFileSync(join(clone, "x/y/z.txt"), "utf8"), "z\n");
  assert.ok(!existsSync(join(clone, "dir/b.txt")));
  assert.equal(git(clone, "status", "--porcelain").includes("D  dir/b.txt"), true);
});

test("a file that becomes a symlink or a hard link after walk is refused when refuse reads it", async () => {
  const clone = startCommit(START);
  const outside = join(tmp(), "secret.txt");
  writeFileSync(outside, "outside\n");
  for (const [name, swap, rule] of [
    ["a symlink", (d: string) => { rmSync(join(d, "new.txt")); symlinkSync(outside, join(d, "new.txt")); }, "symlink"],
    ["a hard link", (d: string) => { rmSync(join(d, "new.txt")); linkSync(outside, join(d, "new.txt")); }, "hard-link"],
  ] as const) {
    const d = runOf(r => put(r, "new.txt", "n\n"));
    const files = await walk(d, new Map());
    const ch = await diffTrees(sh(), clone, files, new Set(["alias", "linked"]));
    swap(d);
    const r = await refuse(ch, files, async () => "");
    assert.equal(r?.rule, rule, name);
    assert.equal(r?.path, "new.txt");
  }
});

test("applyChange writes the bytes that refuse scanned, also when the file changes after the scan", async () => {
  const clone = startCommit(START);
  const d = runOf(r => { put(r, "a.txt", "scanned a\n"); put(r, "new.txt", "scanned n\n"); });
  const files = await walk(d, new Map());
  const ch = await diffTrees(sh(), clone, files, new Set(["alias", "linked"]));
  assert.equal(await refuse(ch, files, async p => readFileSync(join(clone, p), "utf8")), null);
  put(d, "a.txt", `${LEAKS[0]}\n`);
  put(d, "new.txt", `${LEAKS[0]}\n`);
  await applyChange(sh(), clone, files, ch);
  assert.equal(readFileSync(join(clone, "a.txt"), "utf8"), "scanned a\n");
  assert.equal(readFileSync(join(clone, "new.txt"), "utf8"), "scanned n\n");
});

// ------------------------------------------------------------------ commitRunTree

/** The arguments of a commitRunTree call on the fixture origin, from its first commit. */
function commitArgs(o: ReturnType<typeof originFake>, src: string, extra: Partial<Parameters<typeof commitRunTree>[0]> = {}) {
  return {
    sh: o.sh, vars: { repo: "acme/cue", clone: o.clone, remote: o.origin }, dir: tmp(), name: "proto-commit",
    src, label: "out/proto", base: o.first, branch: "cue/cue-1-proto", title: "Prototype for CUE-1", ...extra,
  };
}
const protoRun = (f: (d: string) => void = () => {}) => { const d = tmp(); put(d, "f", "1"); f(d); return d; };

test("commitRunTree commits as cue, pushes the branch, returns the change, and removes its clone", async () => {
  const o = originFake();
  const a = commitArgs(o, protoRun(d => put(d, "new/n.txt", "n\n")));
  const r = await commitRunTree(a);
  assert.ok("change" in r);
  assert.deepEqual(r.change, { changed: [], added: ["new/n.txt"], deleted: [], ignored: [] });
  assert.equal(git(o.origin, "show", "--name-status", "--format=%s|%an|%ae", "cue/cue-1-proto").split("\n").join(" "), "Prototype for CUE-1|cue|cue@localhost  A\tnew/n.txt");
  assert.equal(o.at("cue/cue-1-proto") === o.first, false);
  assert.equal(git(o.origin, "rev-parse", "cue/cue-1-proto~1"), o.first);
  assert.ok(!existsSync(join(a.dir, a.name)));
  // The run's folder is not a git repository, and the kit made none in it.
  assert.ok(!existsSync(join(a.src, ".git")));
  // The same branch again: --force replaces it.
  const again = await commitRunTree(commitArgs(o, protoRun(d => put(d, "other.txt", "o\n"))));
  assert.ok("change" in again);
  assert.equal(git(o.origin, "show", "--name-only", "--format=", "cue/cue-1-proto"), "other.txt");
});

test("commitRunTree returns a refusal and pushes nothing for a refused tree", async () => {
  const o = originFake();
  const r = await commitRunTree(commitArgs(o, protoRun(d => put(d, "sub/.gitmodules", "x\n"))));
  assert.ok("refused" in r);
  assert.equal(r.refusal.rule, "forbidden-path");
  // refused has no "refused: " start and no end period, so that a caller can put it in a sentence.
  assert.equal(r.refused, "sub/.gitmodules: it is in a path that a run may not change (submodules). To fix: undo the change to this path");
  assert.equal(git(o.origin, "branch", "--list", "cue/cue-1-proto"), "");
  // A secret, a symlink, and a folder that is missing.
  const secret = await commitRunTree(commitArgs(o, protoRun(d => put(d, "k.txt", `x\n${LEAKS[0]}\n`))));
  assert.ok("refused" in secret && secret.refusal.line === 2 && /^k\.txt, line 2: /.test(secret.refused));
  const links = await commitRunTree(commitArgs(o, protoRun(d => link(d, "evil", "/etc"))));
  assert.ok("refused" in links && links.refusal.rule === "symlink");
  const gone = await commitRunTree(commitArgs(o, join(tmp(), "missing")));
  assert.ok("refused" in gone && gone.refusal.rule === "not-a-folder" && gone.refused.includes("out/proto is missing"));
  assert.equal(git(o.origin, "branch", "--list", "cue/cue-1-proto"), "");
  // The policy of the gate applies.
  const pol = await commitRunTree(commitArgs(o, protoRun(d => put(d, "docs/x.txt", "x\n")), { policy: { deny: [{ re: /^docs\//, why: "docs" }] } }));
  assert.ok("refused" in pol && /\(docs\)/.test(pol.refused));
});

test("commitRunTree makes no commit and no push for an empty change", async () => {
  const o = originFake();
  const r = await commitRunTree(commitArgs(o, protoRun()));
  assert.ok("change" in r);
  assert.deepEqual(r.change, { changed: [], added: [], deleted: [], ignored: [] });
  assert.equal(git(o.origin, "branch", "--list", "cue/cue-1-proto"), "");
  assert.ok(!o.sh.calls.some(c => c.includes("commit") || c.includes("push")));
});

test("commitRunTree removes its clone when a step throws", async () => {
  const o = originFake();
  const a = commitArgs(o, protoRun(d => put(d, "n.txt", "n\n")), { vars: { repo: "acme/cue", clone: o.clone, remote: join(o.root, "missing.git") } });
  await assert.rejects(commitRunTree(a));
  assert.ok(!existsSync(join(a.dir, a.name)));
  // A policy that is wrong throws before the clone.
  const b = commitArgs(o, protoRun(), { policy: { allow: [] } });
  await assert.rejects(commitRunTree(b), /tree policy/);
  assert.ok(!o.sh.calls.some(c => c.includes("clone") && c.includes(join(b.dir, b.name))));
});

test("the commands of commitRunTree hold no token", async () => {
  const token = "token-" + "m".repeat(16);
  const saved = process.env.CUE_DEV_TOKEN;
  process.env.CUE_DEV_TOKEN = token;
  try {
    const o = originFake();
    const r = await commitRunTree(commitArgs(o, protoRun(d => put(d, "n.txt", "n\n"))));
    assert.ok("change" in r);
    assert.ok(o.sh.calls.some(c => c.includes("push")), "the test pushed");
    for (const argv of o.sh.calls) assert.ok(!argv.join(" ").includes(token), argv.join(" "));
  } finally {
    if (saved === undefined) delete process.env.CUE_DEV_TOKEN; else process.env.CUE_DEV_TOKEN = saved;
  }
});

// ------------------------------------------------------------------ this file

test("no line of this test file looks like a secret", () => {
  const lines = readFileSync(import.meta.filename, "utf8").split("\n");
  const hits = lines.map((l, i) => [i + 1, SECRETS.some(re => re.test(l))] as const).filter(([, hit]) => hit);
  assert.deepEqual(hits, []);
});
