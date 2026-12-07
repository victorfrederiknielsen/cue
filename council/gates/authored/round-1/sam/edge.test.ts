import { test } from "node:test";
import { run, fake, gate, t } from "./.cue/gate.ts";

const show = (label: string, v: unknown) => console.log(label.padEnd(34), JSON.stringify(v));
const argv = async (f: (sh: any) => Promise<unknown>) => { const sh = fake.sh({ "": "" , x: "" }); await f(sh).catch(e => show("  threw", e.message)); return sh.calls.at(-1); };

test("sh splitting", async () => {
  const sh = fake.sh({ gh: "{}", git: "", jq: "" });
  const repo = "acme/web", msg = "fix the thing", none: any = undefined, labels = ["a", "b"];
  await sh`gh api repos/${repo}/pulls`;          show("repos/${repo}/pulls", sh.calls.at(-1));
  await sh`git commit -m ${msg}`;                show("-m ${msg}", sh.calls.at(-1));
  await sh`gh pr view ${none}`;                  show("${undefined}", sh.calls.at(-1));
  await sh`gh pr view ${{ n: 1 }}`;              show("${object}", sh.calls.at(-1));
  await sh`gh pr edit --label=${labels}`;        show("--label=${array}", sh.calls.at(-1));
  await sh`jq -r ".a | .b"`;                     show("quoted literal", sh.calls.at(-1));
  await sh`git commit -m ${""}`;                 show("${''}", sh.calls.at(-1));
  await sh`gh
     run list`;                                  show("multi-line", sh.calls.at(-1));
});

test("fake.sh matching", async () => {
  const sh = fake.sh({ "gh run list": "A", "gh run list -R acme/web": "B", "gh pr": fake.fail("not found") });
  show("longest prefix", (await sh`gh run list -R acme/web --limit 5`).stdout);
  show("shorter prefix", (await sh`gh run list -R acme/api`).stdout);
  show("arg with a space joins", (await sh`gh run list ${"-R acme/web"}`).stdout);
  await sh`gh pr view 1`.catch(e => show("fail reply", e.message));
  show("try on fail", (await sh.try`gh pr view 1`).code);
  await sh`gh issue list`.catch(e => show("unknown", e.message));
  await sh.try`gh issue list`.catch(e => show("unknown with try", e.message));
});

test("real sh errors", async () => {
  const g = gate({ data: t.object({}), async check({ sh }) { await sh`no-such-cmd-xyz a`; return {}; } });
  await run(g, "check", {}).catch(e => show("ENOENT", e.message));
  const g2 = gate({ data: t.object({}), async check({ sh }) { await sh`ls /nope`; return {}; } });
  await run(g2, "check", {}).catch(e => show("exit 1", e.message));
});

test("validator messages", async () => {
  const data = t.object({ kind: t.enum("review", "rereview"), note: t.string().optional(), sha: t.string().nullable(),
    files: t.array(t.object({ path: t.string(), n: t.integer() })) });
  const out = (d: unknown) => gate({ data, check: () => ({ items: [{ id: "x", title: "x", data: d as any }] }) });
  const ok = { kind: "review", sha: null, files: [] };
  for (const [label, d] of [
    ["typo in a key", { ...ok, shaa: "x" }],
    ["missing key", { kind: "review", files: [] }],
    ["undefined value", { ...ok, sha: undefined }],
    ["nested", { ...ok, files: [{ path: "a", n: 1 }, { path: "b", n: 1.5 }] }],
    ["enum", { ...ok, kind: "revew" }],
    ["constructor key", { ...ok, constructor: 1 }],
    ["toString key", { ...ok, toString: "x" }],
    ["NaN", { ...ok, files: [{ path: "a", n: NaN }] }],
    ["long string", { ...ok, kind: "x".repeat(80) }],
  ] as const) await run(out(d), "check", {}).then(() => show(label, "PASSED"), e => show(label, e.message));
  await run(out(ok), "check", { open: [{ id: "a", data: { kind: "review" } }] }).catch(e => show("open item missing fields", e.message));
  await run(out(ok), "prepare", { item: { data: ok } }).catch(e => show("prepare without hook", e.message));
  await run(out(ok), "check", { cursor: { a: 1 } }).catch(e => show("stored cursor with no type", e.message));
});
