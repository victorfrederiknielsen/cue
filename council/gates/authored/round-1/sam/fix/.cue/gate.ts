// cue gate kit, protocol version 2. One file, no dependencies, Node 22.18 or later.
// cue writes this file to <gate dir>/.cue/gate.ts. Do not edit it; `cue gate init` replaces it.
//
// A gate file:   export default gate({ data, check, ... })
// cue runs it:   node .cue/run.ts <gate>.ts             (one hook request on stdin, one reply on stdout)
//                node .cue/run.ts <gate>.ts --describe  (the declared types as JSON Schema)
// A test runs:   await run(g, "check", { ... }, { sh: fake.sh({ ... }) })

import { execFile } from "node:child_process";

// ------------------------------------------------------------------ types

export type JSONSchema = {
  type?: string | string[];
  properties?: Record<string, JSONSchema>;
  required?: string[];
  additionalProperties?: false;
  items?: JSONSchema;
  enum?: readonly (string | number)[];
  description?: string;
};

export class Type<T> {
  declare readonly _t: T;
  readonly json: JSONSchema;
  readonly test: (v: unknown, path: string) => string | null;
  readonly isOptional: boolean;
  constructor(json: JSONSchema, test: (v: unknown, path: string) => string | null, isOptional = false) {
    this.json = json; this.test = test; this.isOptional = isOptional;
  }
  /** The field may be absent. */
  optional(): Type<T | undefined> {
    return new Type<T | undefined>(this.json, this.test, true);
  }
  /** The field may be null. */
  nullable(): Type<T | null> {
    const ty = this.json.type;
    const json = { ...this.json, type: [...(Array.isArray(ty) ? ty : ty ? [ty] : []), "null"] };
    return new Type<T | null>(json, (v, p) => (v === null ? null : this.test(v, p)), this.isOptional);
  }
  /** A description for the skill, the TUI, and `cue check`. */
  doc(text: string): Type<T> {
    return new Type<T>({ ...this.json, description: text }, this.test, this.isOptional);
  }
}

export type Infer<S> = S extends Type<infer T> ? T : never;
type Shape = Record<string, Type<any>>;
type OptKeys<S extends Shape> = { [K in keyof S]: S[K]["isOptional"] extends true ? K : undefined extends Infer<S[K]> ? K : never }[keyof S];
type ObjectOf<S extends Shape> =
  { [K in Exclude<keyof S, OptKeys<S>>]: Infer<S[K]> } & { [K in OptKeys<S>]?: Infer<S[K]> } extends infer O
    ? { [K in keyof O]: O[K] } : never;

const kind = (v: unknown) => (v === null ? "null" : Array.isArray(v) ? "array" : typeof v);
const got = (v: unknown) => {
  const s = JSON.stringify(v);
  return s === undefined ? "nothing" : s.length > 40 ? s.slice(0, 40) + "…" : s;
};

export const t = {
  string: () => new Type<string>({ type: "string" }, (v, p) => (typeof v === "string" ? null : `${p}: expected a string, got ${got(v)}`)),
  integer: () => new Type<number>({ type: "integer" }, (v, p) => (Number.isInteger(v) ? null : `${p}: expected an integer, got ${got(v)}`)),
  number: () => new Type<number>({ type: "number" }, (v, p) => (typeof v === "number" && isFinite(v) ? null : `${p}: expected a number, got ${got(v)}`)),
  boolean: () => new Type<boolean>({ type: "boolean" }, (v, p) => (typeof v === "boolean" ? null : `${p}: expected true or false, got ${got(v)}`)),
  null: () => new Type<null>({ type: "null" }, (v, p) => (v === null ? null : `${p}: expected null, got ${got(v)}`)),
  enum: <const V extends readonly [string, ...string[]]>(...values: V) =>
    new Type<V[number]>({ type: "string", enum: values }, (v, p) =>
      values.includes(v as string) ? null : `${p}: expected ${values.map(x => JSON.stringify(x)).join(" | ")}, got ${got(v)}`),
  array: <T>(of: Type<T>) =>
    new Type<T[]>({ type: "array", items: of.json }, (v, p) => {
      if (!Array.isArray(v)) return `${p}: expected an array, got ${got(v)}`;
      for (let i = 0; i < v.length; i++) { const e = of.test(v[i], `${p}[${i}]`); if (e) return e; }
      return null;
    }),
  object: <S extends Shape>(shape: S) => {
    const required = Object.keys(shape).filter(k => !shape[k].isOptional);
    const json: JSONSchema = { type: "object", properties: Object.fromEntries(Object.entries(shape).map(([k, s]) => [k, s.json])), additionalProperties: false };
    if (required.length) json.required = required;
    return new Type<ObjectOf<S>>(json, (v, p) => {
      if (kind(v) !== "object") return `${p}: expected an object, got ${got(v)}`;
      const o = v as Record<string, unknown>;
      for (const k of Object.keys(o)) if (!(k in shape)) return `${p}.${k}: not declared`;
      for (const [k, s] of Object.entries(shape)) {
        if (o[k] === undefined) { if (s.isOptional) continue; return `${p}.${k}: required, got nothing`; }
        const e = s.test(o[k], `${p}.${k}`); if (e) return e;
      }
      return null;
    });
  },
};

// ------------------------------------------------------------------ hook contexts

export type Result = { stdout: string; stderr: string; code: number; json<T = unknown>(): T; lines(): string[] };
export type Sh = ((parts: TemplateStringsArray, ...args: unknown[]) => Promise<Result>) & {
  /** Same as sh, but does not throw when the command exits non-zero. */
  try: (parts: TemplateStringsArray, ...args: unknown[]) => Promise<Result>;
};
export type Status = "ready" | "preparing" | "in_flight" | "started" | "waiting" | "unsure" | "stuck";
export type Ended = "done" | "gone" | "dismissed";

export type Tools = {
  /** Runs one command, no shell. Each ${value} is one argument; an array is several. Throws on a non-zero exit. */
  sh: Sh;
  fetch: typeof fetch;
  now: Date;
  /** A line in the gate log (stderr). */
  log: (msg: string) => void;
};
export type Open<D, P> = { id: string; uid: string; key: string; status: Status; data: D; prepared: P | null };
export type NewItem<D> = { id: string; title: string; key?: string; data: D; reopen?: boolean };
export type Trigger = { kind: "interval" | "cron" | "manual" | "webhook"; at: string; events?: { event?: string; at: string; payload: unknown }[] };

export type CheckCtx<V, C, D, P> = Tools & { job: string; vars: V; cursor: C | null; open: Open<D, P>[]; trigger: Trigger };
export type CheckOut<C, D> = { items?: NewItem<D>[]; gone?: string[]; cursor?: C; summary?: string; cost?: number };
export type ItemRef<D> = { id: string; uid: string; gen: number; key: string; data: D };
export type PrepareCtx<V, D> = Tools & { job: string; vars: V; item: ItemRef<D>; dir: string };
export type EndedCtx<V, D, P> = Tools & { job: string; vars: V; item: ItemRef<D> & { prepared: P | null }; status: Ended; dir: string };

type Decl<VS, CS, DS, PS> = {
  vars?: VS; cursor?: CS; data: DS; prepared?: PS;
};
type Hooks<V, C, D, P> = {
  check: (ctx: CheckCtx<V, C, D, P>) => Promise<CheckOut<C, D>> | CheckOut<C, D>;
  prepare?: (ctx: PrepareCtx<V, D>) => Promise<P> | P;
  ended?: (ctx: EndedCtx<V, D, P>) => Promise<void> | void;
};
type Val<S, Default> = [S] extends [Type<infer T>] ? T : Default;

export type Gate<V, C, D, P> = Hooks<V, C, D, P> & {
  types: { vars: Type<V>; cursor: Type<C>; data: Type<D>; prepared: Type<P> | null };
  describe(): unknown;
};

// ------------------------------------------------------------------ gate()

type NoPrepared = { "declare `prepared: t.object({...})` to use a prepare hook": never };
export function gate<D, V = {}, C = null, P = NoPrepared>(
  g: { data: Type<D>; vars?: Type<V>; cursor?: Type<C>; prepared?: Type<P> } & {
    check: (ctx: CheckCtx<NoInfer<V>, NoInfer<C>, NoInfer<D>, NoInfer<P>>) => Promise<CheckOut<NoInfer<C>, NoInfer<D>>> | CheckOut<NoInfer<C>, NoInfer<D>>;
    prepare?: (ctx: PrepareCtx<NoInfer<V>, NoInfer<D>>) => Promise<NoInfer<P>> | NoInfer<P>;
    ended?: (ctx: EndedCtx<NoInfer<V>, NoInfer<D>, NoInfer<P>>) => Promise<void> | void;
  },
): Gate<V, C, D, P> {
  const types = {
    vars: (g.vars ?? t.object({})) as Type<any>,
    cursor: (g.cursor ?? t.null()) as Type<any>,
    data: g.data as Type<any>,
    prepared: (g.prepared ?? null) as Type<any> | null,
  };
  if (g.prepare && !g.prepared) throw new Error("gate: a prepare hook needs a `prepared` type");
  const out = {
    ...g,
    types,
    describe: () => ({
      version: 2,
      hooks: ["check", ...(g.prepare ? ["prepare"] : []), ...(g.ended ? ["ended"] : [])],
      types: { vars: types.vars.json, cursor: types.cursor.json, data: types.data.json, ...(types.prepared ? { prepared: types.prepared.json } : {}) },
    }),
  } as any;
  return out;
}

// ------------------------------------------------------------------ run(): the one code path for cue and for tests

export class GateError extends Error {}

const LIMITS = { item: 16 * 1024, cursor: 64 * 1024, items: 500, title: 200, id: 256 };

export async function run(g: Gate<any, any, any, any>, hook: "check" | "prepare" | "ended", req: any, tools: Partial<Tools> = {}): Promise<any> {
  const T = g.types;
  const tl: Tools = { sh: tools.sh ?? realSh, fetch: tools.fetch ?? fetch, now: tools.now ?? new Date(), log: tools.log ?? (m => process.stderr.write(m + "\n")) };
  const must = (ty: Type<any>, v: unknown, path: string) => { const e = ty.test(v, path); if (e) throw new GateError(e); };
  const vars = req.vars ?? {};
  must(T.vars, vars, "vars");
  if (hook === "check") {
    const cursor = req.cursor ?? null;
    if (cursor !== null) must(T.cursor, cursor, "cursor");
    const open = (req.open ?? []) as Open<any, any>[];
    open.forEach((o, i) => { must(T.data, o.data, `open[${i}].data`); if (T.prepared && o.prepared != null) must(T.prepared, o.prepared, `open[${i}].prepared`); });
    const r = (await g.check({ ...tl, job: req.job ?? "test", vars, cursor, open, trigger: req.trigger ?? { kind: "manual", at: tl.now.toISOString() } })) ?? {};
    const items = r.items ?? [];
    if (items.length > LIMITS.items) throw new GateError(`check: ${items.length} items, the limit is ${LIMITS.items}`);
    const seen = new Set<string>();
    items.forEach((it, i) => {
      if (typeof it.id !== "string" || !it.id.trim()) throw new GateError(`check: items[${i}].id: required`);
      if (it.id.length > LIMITS.id) throw new GateError(`check: items[${i}].id: longer than ${LIMITS.id}`);
      if (seen.has(it.id)) throw new GateError(`check: items[${i}].id: ${it.id} appears twice`);
      seen.add(it.id);
      if (typeof it.title !== "string" || !it.title.trim()) throw new GateError(`check: items[${i}].title: required`);
      must(T.data, it.data, `check: items[${i}].data`);
      if (JSON.stringify(it.data).length > LIMITS.item) throw new GateError(`check: items[${i}].data: larger than 16 KiB`);
    });
    if (r.cursor !== undefined) { must(T.cursor, r.cursor, "check: cursor"); if (JSON.stringify(r.cursor).length > LIMITS.cursor) throw new GateError("check: cursor: larger than 64 KiB"); }
    return {
      version: 2,
      items: items.map(it => ({ id: it.id, title: it.title.slice(0, LIMITS.title), ...(it.key ? { key: it.key } : {}), data: it.data, ...(it.reopen ? { reopen: true } : {}) })),
      gone: r.gone ?? [],
      ...(r.cursor !== undefined ? { cursor: r.cursor } : {}),
      summary: r.summary ?? "",
      cost: r.cost ?? 0,
    };
  }
  must(T.data, req.item?.data, "item.data");
  if (hook === "prepare") {
    if (!g.prepare) throw new GateError("this gate has no prepare hook");
    const p = await g.prepare({ ...tl, job: req.job ?? "test", vars, item: req.item, dir: req.dir });
    must(T.prepared!, p, "prepare: result");
    if (JSON.stringify(p).length > LIMITS.item) throw new GateError("prepare: result: larger than 16 KiB");
    return { version: 2, prepared: p };
  }
  if (g.ended) await g.ended({ ...tl, job: req.job ?? "test", vars, item: { prepared: null, ...req.item }, status: req.status, dir: req.dir });
  return { version: 2 };
}

/** Answers one hook request from cue. `.cue/run.ts` calls it. */
export async function serve(g: Gate<any, any, any, any>) {
  if (process.argv.includes("--describe")) { process.stdout.write(JSON.stringify(g.describe()) + "\n"); return; }
  let raw = "";
  for await (const c of process.stdin) raw += c;
  try {
    const req = JSON.parse(raw);
    if (req.version !== 2) throw new GateError(`cue sent protocol version ${req.version}; this kit speaks 2`);
    process.stdout.write(JSON.stringify(await run(g, req.hook, req)) + "\n");
  } catch (e) {
    const msg = e instanceof GateError || e instanceof ShError ? e.message : (e as Error)?.stack ?? String(e);
    process.stderr.write(`${msg}\n`);
    process.exitCode = 1;
  }
}

// ------------------------------------------------------------------ sh

export class ShError extends Error {
  readonly argv: string[];
  readonly result: Result;
  constructor(argv: string[], result: Result) {
    super(`${argv.join(" ")}: exit ${result.code}: ${result.stderr.trim().split("\n").slice(-3).join(" | ")}`);
    this.argv = argv; this.result = result;
  }
}

function argvOf(parts: TemplateStringsArray, args: unknown[]): string[] {
  const argv: string[] = [];
  let cur: string | null = null;
  const flush = () => { if (cur !== null) argv.push(cur); cur = null; };
  parts.forEach((part, i) => {
    const words = part.split(/(\s+)/);
    for (const w of words) { if (/^\s+$/.test(w)) flush(); else if (w) cur = (cur ?? "") + w; }
    if (i < args.length) {
      const a = args[i];
      if (Array.isArray(a)) { flush(); for (const x of a) argv.push(String(x)); }
      else cur = (cur ?? "") + String(a);
    }
  });
  flush();
  return argv;
}

export function result(stdout: string, stderr = "", code = 0): Result {
  return { stdout, stderr, code, json: () => JSON.parse(stdout), lines: () => stdout.split("\n").filter(Boolean) };
}

function makeSh(exec: (argv: string[]) => Promise<Result>): Sh {
  const go = (strict: boolean) => async (parts: TemplateStringsArray, ...args: unknown[]) => {
    const argv = argvOf(parts, args);
    const r = await exec(argv);
    if (strict && r.code !== 0) throw new ShError(argv, r);
    return r;
  };
  return Object.assign(go(true), { try: go(false) });
}

const realSh = makeSh(argv => new Promise(resolve => {
  execFile(argv[0], argv.slice(1), { maxBuffer: 64 * 1024 * 1024 }, (err: any, stdout: string, stderr: string) => {
    resolve(result(String(stdout), String(stderr), err ? (typeof err.code === "number" ? err.code : 127) : 0));
  });
}));

// ------------------------------------------------------------------ fakes for tests

type FakeReply = string | object | Result | ((argv: string[]) => string | object | Result);

export const fake = {
  /** A fake sh. Each key is a command prefix; the longest prefix that matches answers.
   *  An object reply is sent as JSON. An unknown command fails the test. `calls` lists every argv. */
  sh(replies: Record<string, FakeReply>): Sh & { calls: string[][] } {
    const calls: string[][] = [];
    const keys = Object.keys(replies).sort((a, b) => b.length - a.length);
    const sh = makeSh(async argv => {
      calls.push(argv);
      const line = argv.join(" ");
      const k = keys.find(k => line === k || line.startsWith(k + " "));
      if (k === undefined) throw new Error(`fake.sh: no reply for: ${line}`);
      let r = replies[k];
      if (typeof r === "function") r = r(argv);
      if (typeof r === "string") return result(r);
      if (r && typeof (r as Result).code === "number" && "stdout" in r) return r as Result;
      return result(JSON.stringify(r));
    });
    return Object.assign(sh, { calls });
  },
  fail: (stderr: string, code = 1) => result("", stderr, code),
};
