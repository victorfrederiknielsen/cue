import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";

// render runs the kit's run.ts on a fixture, as cue job render does.
function render(file: string, pass: string, flag: string) {
  const r = spawnSync(process.execPath, ["--disable-warning=ExperimentalWarning", ".cue/run.ts", file, flag],
    { encoding: "utf8", env: { PATH: process.env.PATH ?? "", CUE_RENDER_PASS: pass } });
  return { code: r.status, out: r.stdout, err: r.stderr };
}
const modules = (err: string) => err.split("\n").filter(l => l.startsWith("cue-render-module ")).map(l => l.slice("cue-render-module ".length));

test("--render prints the default export as one line of JSON", () => {
  const r = render("plain.job.ts", "0", "--render");
  assert.equal(r.code, 0, r.err);
  assert.equal(r.out, JSON.stringify({ version: 1, skill: "triage", vars: { repo: "acme/web" }, limit: { max_runs: 1 } }) + "\n");
});

test("--render output is stable across two runs", () => {
  const a = render("clock.job.ts", "0", "--render");
  const b = render("clock.job.ts", "0", "--render");
  assert.equal(a.code, 0, a.err);
  assert.equal(a.out, b.out);
});

test("Date and Math.random are stubbed, and each pass has its own values", () => {
  const a = JSON.parse(render("clock.job.ts", "0", "--render").out);
  const b = JSON.parse(render("clock.job.ts", "1", "--render").out);
  assert.equal(a.vars.now, "1000000000000");
  assert.notEqual(a.vars.now, b.vars.now);
  assert.notEqual(a.vars.iso, b.vars.iso);
  assert.notEqual(a.vars.r, b.vars.r);
});

test("--render names the modules that the import loaded", () => {
  const r = render("imports.job.ts", "0", "--render");
  assert.equal(r.code, 0, r.err);
  const m = modules(r.err);
  assert.ok(m.some(p => p.endsWith("/imports.job.ts")), String(m));
  assert.ok(m.some(p => p.endsWith("/shared.ts")), String(m));
});

test("--render refuses fetch", () => {
  const r = render("net.job.ts", "0", "--render");
  assert.notEqual(r.code, 0);
  assert.match(r.err, /fetch is not allowed in a render/);
});

test("outside --render, a job source is not rendered", () => {
  const r = render("plain.job.ts", "0", "--describe");
  assert.equal(r.code, 2);
  assert.equal(r.out, "");
  assert.ok(!r.err.includes("cue-render-module"));
  assert.match(r.err, /not a gate/);
});
