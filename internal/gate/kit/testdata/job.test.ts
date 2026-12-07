import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { run } from "./.cue/gate.ts";
import typed from "./typed.job.ts";
import envProbe from "./env.job.ts";
import nohooks from "./nohooks.job.ts";

const here = resolve(".");
const runTs = join(here, ".cue", "run.ts");

// render runs the kit's run.ts on a job source, as cue job render does.
function render(file: string, cwd = here, pass = "0", extra: Record<string, string> = {}) {
  const r = spawnSync(process.execPath, ["--disable-warning=ExperimentalWarning", runTs, file, "--render"],
    { encoding: "utf8", cwd, env: { PATH: process.env.PATH ?? "", CUE_RENDER_PASS: pass, ...extra } });
  return { code: r.status, out: r.stdout, err: r.stderr };
}

// renderSource writes a job source into a new folder that has the kit, and renders it.
function renderSource(body: string, name = "x.job.ts") {
  const dir = mkdtempSync(join(tmpdir(), "cue-job-test-"));
  symlinkSync(join(here, ".cue"), join(dir, ".cue"), "dir");
  writeFileSync(join(dir, name), `import { job, t } from "./.cue/gate.ts";\n${body}\n`);
  return render(join(dir, name), dir);
}

const base = `version: 1, skill: "x"`;
const vars = `vars: { type: t.object({ repo: t.string(), stage: t.string() }), value: { repo: "acme/web", stage: "prd" } }`;

test("a render of a job() source with hooks prints the job data", () => {
  const r = render("typed.job.ts");
  assert.equal(r.code, 0, r.err);
  const data = JSON.parse(r.out);
  assert.deepEqual(data, {
    version: 1, skill: "x", trigger: { every: "3m" }, policy: { commands: ["ls"] },
    vars: { repo: "acme/web", stage: "prd" },
    gate: { file: "typed.job.ts", timeout: "1m", env: ["CUE_DEV_TOKEN"] },
  });
  assert.deepEqual(Object.keys(data), ["version", "skill", "trigger", "policy", "vars", "gate"]);
  for (const k of ["data", "cursor", "prepared", "hooks", "env"]) assert.ok(!(k in data), k);
});

test("a render never calls a hook", () => {
  const dir = mkdtempSync(join(tmpdir(), "cue-job-marker-"));
  const marker = join(dir, "marker");
  const r = render("typed.job.ts", here, "0", { MARKER: marker });
  assert.equal(r.code, 0, r.err);
  assert.ok(!existsSync(marker), "the hook ran in a render");
});

test("outside a render, .hooks() returns a gate that runs with vars typed and checked", async () => {
  assert.ok(typed.types, "no types");
  assert.equal(typed.describe().hooks.join(), "check");
  assert.deepEqual(typed.env, ["CUE_DEV_TOKEN"]);
  const out = await run(typed, "check", { vars: { repo: "acme/web", stage: "prd" } }, { env: { CUE_DEV_TOKEN: "tok" } });
  assert.equal(out.items[0].data.task, "tok");
  assert.equal(out.summary, "prd");
  await assert.rejects(run(typed, "check", { vars: { repo: "acme/web" } }), /vars\.stage: required, got nothing/);
});

test("a vars typo, a wrong type, and a missing var fail the render with the file, the key, and the action", () => {
  const typo = renderSource(`export default job({ ${base}, vars: { type: t.object({ repo: t.string(), stage: t.string() }), value: { rpeo: "a", stage: "b" } as any } });`);
  assert.notEqual(typo.code, 0);
  assert.equal(typo.out, "");
  assert.match(typo.err, /x\.job\.ts: vars\.rpeo: not declared; the declared keys are repo, stage\. Fix the key in vars\.value, or add it to vars\.type\./);
  const wrong = renderSource(`export default job({ ${base}, vars: { type: t.object({ repo: t.string(), stage: t.string() }), value: { repo: "a", stage: 3 as any } } });`);
  assert.match(wrong.err, /x\.job\.ts: vars\.stage: expected a string, got 3\. Fix the value in vars\.value\./);
  const missing = renderSource(`export default job({ ${base}, vars: { type: t.object({ repo: t.string(), stage: t.string() }), value: { repo: "a" } as any } });`);
  assert.match(missing.err, /x\.job\.ts: vars\.stage: required, got nothing\. Add it to vars\.value\./);
  // A source that reads a secret from the environment gets undefined, and a required var fails.
  const secret = renderSource(`export default job({ ${base}, vars: { type: t.object({ token: t.string() }), value: { token: process.env.CUE_DEV_TOKEN as string } } });`);
  assert.match(secret.err, /vars\.token: required, got nothing/);
});

test("a vars.value with the key constructor or __proto__ is not declared, and no prototype changes", () => {
  for (const k of ["constructor", "__proto__"]) {
    const r = renderSource(`export default job({ ${base}, vars: { type: t.object({ repo: t.string() }), value: JSON.parse('{"repo":"a","${k}":"x"}') } });`);
    assert.match(r.err, new RegExp(`vars\\.${k}: not declared`));
  }
  assert.equal(({} as any).repo, undefined);
});

test("gate.env in the declaration, a bad env name, and a gate.file that is not the source fail the render", () => {
  const gateEnv = renderSource(`export default job({ ${base}, env: ["CUE_DEV_TOKEN"], gate: { file: "g.ts", env: ["ANTHROPIC_API_KEY"] } as any });`);
  assert.match(gateEnv.err, /x\.job\.ts: gate\.env: set env at the top level of job\(\); the render writes gate\.env from it\./);
  for (const name of ["a b", "X=1", "cue-token"]) {
    const r = renderSource(`export default job({ ${base}, env: [${JSON.stringify(name)}] as any });`);
    assert.match(r.err, new RegExp(`x\\.job\\.ts: env: ${JSON.stringify(name)} is not an environment variable name\\. Use letters, digits, and "_"\\.`));
  }
  const hooks = `.hooks({ check: () => ({}) })`;
  const other = renderSource(`export default job({ ${base}, gate: { file: "other.job.ts" }, data: t.object({}) })${hooks};`);
  assert.match(other.err, /x\.job\.ts: gate\.file: a job with hooks needs gate\.file to name this file, such as "~\/\.config\/cue\/jobs\/x\.job\.ts"\./);
  const none = renderSource(`export default job({ ${base}, data: t.object({}) })${hooks};`);
  assert.match(none.err, /gate\.file: a job with hooks needs gate\.file/);
  // The base name counts, not the folder.
  const ok = renderSource(`export default job({ ${base}, gate: { file: "~/.config/cue/jobs/x.job.ts" }, data: t.object({}) })${hooks};`);
  assert.equal(ok.code, 0, ok.err);
});

test("data, cursor, and prepared with no hooks are ignored", () => {
  const r = renderSource(`export default job({ ${base}, data: t.object({}), cursor: t.object({}), prepared: t.object({}) });`);
  assert.equal(r.code, 0, r.err);
  assert.deepEqual(JSON.parse(r.out), { version: 1, skill: "x" });
});

test("job() with no hooks renders, and is not a gate outside a render", () => {
  const r = render("nohooks.job.ts");
  assert.equal(r.code, 0, r.err);
  assert.deepEqual(JSON.parse(r.out), {
    version: 1, skill: "x", vars: { repos: ["acme/web"] }, gate: { file: "ci.gate.ts", env: ["CUE_DEV_TOKEN"] },
  });
  assert.equal((nohooks as any).types, undefined);
  const gateRun = spawnSync(process.execPath, ["--disable-warning=ExperimentalWarning", runTs, "nohooks.job.ts", "--describe"],
    { encoding: "utf8", cwd: here, env: { PATH: process.env.PATH ?? "" } });
  assert.equal(gateRun.status, 2);
  assert.match(gateRun.stderr, /not a gate/);
});

test("the two passes of a render are equal", () => {
  const a = render("typed.job.ts", here, "0");
  const b = render("typed.job.ts", here, "1");
  assert.equal(a.code, 0, a.err);
  assert.equal(a.out, b.out);
});

test("a source that sets the render symbol itself in a gate run reads no policy", async () => {
  (globalThis as any)[Symbol.for("cue.render")] = { source: "/x/other.job.ts" };
  try {
    const out = await run(typed, "check", { vars: { repo: "acme/web", stage: "prd" } }, { env: {} });
    assert.equal(out.summary, "prd");
  } finally {
    delete (globalThis as any)[Symbol.for("cue.render")];
  }
});

test("the env object: a listed name returns its value, an unlisted name throws", async () => {
  const vars = (probe: string) => ({ probe });
  const tools = { env: { CUE_DEV_TOKEN: "tok-value", ANTHROPIC_API_KEY: "secret-xyz", PATH: "/bin" } };
  assert.equal((await run(envProbe, "check", { vars: vars("CUE_DEV_TOKEN") }, tools)).summary, "tok-value");
  assert.equal((await run(envProbe, "check", { vars: vars("UNSET_ONE") }, tools)).summary, "undefined");
  for (const name of ["ANTHROPIC_API_KEY", "PATH"]) {
    await assert.rejects(run(envProbe, "check", { vars: vars(name) }, tools), (e: Error) => {
      assert.match(e.message, new RegExp(`env\\.${name}: not in the env list of job\\(\\) \\(CUE_DEV_TOKEN, UNSET_ONE\\)\\. Add it to env, then run cue job render\\.`));
      assert.ok(!e.message.includes("secret-xyz"));
      return true;
    });
  }
  // cue passes the names in the request and the values in the process environment.
  process.env.CUE_DEV_TOKEN = "from-process";
  try {
    assert.equal((await run(envProbe, "check", { vars: vars("CUE_DEV_TOKEN"), env: ["CUE_DEV_TOKEN", "ANTHROPIC_API_KEY"] })).summary, "from-process");
  } finally {
    delete process.env.CUE_DEV_TOKEN;
  }
});

test("symbol keys, then, JSON.stringify, Object.keys, and in do not throw and do not leak", async () => {
  const tools = { env: { CUE_DEV_TOKEN: "tok-value", ANTHROPIC_API_KEY: "secret-xyz" } };
  const out = await run(envProbe, "check", { vars: { probe: "safe" } }, tools);
  const s = JSON.parse(out.summary);
  assert.deepEqual(s.keys, ["CUE_DEV_TOKEN"]);
  assert.equal(s.json, JSON.stringify({ CUE_DEV_TOKEN: "tok-value" }));
  assert.equal(s.inList, true);
  assert.equal(s.inOther, false);
  assert.equal(s.unset, null);
  assert.equal(s.symbol, "undefined");
  assert.equal(s.awaited, true);
  assert.ok(!out.summary.includes("secret-xyz"));
});
