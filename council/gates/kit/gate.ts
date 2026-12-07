// cue gate kit 4, protocol version 2. One file, no dependencies, Node 22.18 or later.
// `cue gate init` writes this file to <gate dir>/.cue/gate.ts. Do not edit it.
//
// A gate file:   export default gate({ data, ... }).hooks({ check, ... })
// cue runs it:   node .cue/run.ts <gate>.ts             (one hook request on stdin, one reply on stdout)
//                node .cue/run.ts <gate>.ts --describe  (the declared types as JSON Schema)
// A test runs:   await run(g, "check", { ... }, { sh: fake.sh({ ... }) })

import { execFile } from "node:child_process";
import { createHash } from "node:crypto";

export const KIT = 4;

// ------------------------------------------------------------------ types

export type JSONSchema = {
  type?: string | string[];
  properties?: Record<string, JSONSchema>;
  required?: string[];
  additionalProperties?: false | JSONSchema;
  items?: JSONSchema;
  enum?: readonly (string | number | null)[];
  const?: string;
  oneOf?: JSONSchema[];
  format?: "file";
  description?: string;
};

type Test = (v: unknown, path: string) => string | null;
type Shape = Record<string, Type<any>>;

export class Type<T> {
  declare readonly _t: T;
  readonly json: JSONSchema;
  readonly test: Test;
  readonly isOptional: boolean;
  /** The fields of an object type; t.union reads them. */
  readonly shape: Shape | undefined;
  constructor(json: JSONSchema, test: Test, isOptional = false, shape?: Shape) {
    this.json = json; this.test = test; this.isOptional = isOptional; this.shape = shape;
  }
  /** The field may be absent. */
  optional(): Type<T | undefined> { return new Type<T | undefined>(this.json, this.test, true, this.shape); }
  /** The field may be null. */
  nullable(): Type<T | null> {
    const j = this.json;
    let json: JSONSchema;
    if (j.oneOf) json = { ...j, oneOf: [...j.oneOf, { type: "null" }] };
    else {
      const ty = j.type;
      json = { ...j, type: [...(Array.isArray(ty) ? ty : ty ? [ty] : []), "null"] };
      if (j.enum) json.enum = [...j.enum, null];
    }
    return new Type<T | null>(json, (v, p) => (v === null ? null : this.test(v, p)), this.isOptional, this.shape);
  }
  /** A description for the skill, the TUI, and `cue check`. */
  doc(text: string): this { return new Type<T>({ ...this.json, description: text }, this.test, this.isOptional, this.shape) as this; }
}
/** An object type: a Type that keeps its fields. */
export type ObjectType<T, S extends Shape = Shape> = Type<T> & { readonly shape: S };

export type Infer<S> = S extends Type<infer T> ? T : never;
type OptKeys<S extends Shape> = { [K in keyof S]: undefined extends Infer<S[K]> ? K : never }[keyof S];
type Flat<O> = { [K in keyof O]: O[K] } & {};
type ObjectOf<S extends Shape> = Flat<{ [K in Exclude<keyof S, OptKeys<S>>]: Infer<S[K]> } & { [K in OptKeys<S>]?: Infer<S[K]> }>;

const has = (o: object, k: string) => Object.prototype.hasOwnProperty.call(o, k);
const kind = (v: unknown) => (v === null ? "null" : Array.isArray(v) ? "array" : typeof v);
const got = (v: unknown) => {
  if (typeof v === "number" && !isFinite(v)) return String(v);
  const s = JSON.stringify(v);
  return s === undefined ? "nothing" : s.length > 40 ? s.slice(0, 40) + "…" : s;
};

function objectTest(shape: Shape, skip?: string): Test {
  return (v, p) => {
    if (kind(v) !== "object") return `${p}: expected an object, got ${got(v)}`;
    const o = v as Record<string, unknown>;
    for (const k of Object.keys(o)) if (k !== skip && !has(shape, k)) return `${p}.${k}: not declared`;
    for (const k of Object.keys(shape)) {
      const s = shape[k];
      if (o[k] === undefined) { if (s.isOptional) continue; return `${p}.${k}: required, got nothing`; }
      const e = s.test(o[k], `${p}.${k}`); if (e) return e;
    }
    return null;
  };
}
function objectJSON(shape: Shape): JSONSchema {
  const required = Object.keys(shape).filter(k => !shape[k].isOptional);
  const json: JSONSchema = { type: "object", properties: Object.fromEntries(Object.entries(shape).map(([k, s]) => [k, s.json])), additionalProperties: false };
  if (required.length) json.required = required;
  return json;
}

export const t = {
  string: () => new Type<string>({ type: "string" }, (v, p) => (typeof v === "string" ? null : `${p}: expected a string, got ${got(v)}`)),
  integer: () => new Type<number>({ type: "integer" }, (v, p) => (Number.isInteger(v) ? null : `${p}: expected an integer, got ${got(v)}`)),
  number: () => new Type<number>({ type: "number" }, (v, p) => (typeof v === "number" && isFinite(v) ? null : `${p}: expected a number, got ${got(v)}`)),
  boolean: () => new Type<boolean>({ type: "boolean" }, (v, p) => (typeof v === "boolean" ? null : `${p}: expected true or false, got ${got(v)}`)),
  null: () => new Type<null>({ type: "null" }, (v, p) => (v === null ? null : `${p}: expected null, got ${got(v)}`)),
  /** A file that prepare wrote: a path relative to the item folder, with no "..". cue checks that it exists. */
  file: () => new Type<string>({ type: "string", format: "file" }, (v, p) =>
    typeof v !== "string" ? `${p}: expected a file path, got ${got(v)}`
      : v === "" || v.startsWith("/") || v.split("/").includes("..") ? `${p}: expected a path inside the item folder, got ${got(v)}` : null),
  enum: <const V extends readonly [string, ...string[]]>(...values: V) =>
    new Type<V[number]>({ type: "string", enum: values }, (v, p) =>
      values.includes(v as string) ? null : `${p}: expected ${values.map(x => JSON.stringify(x)).join(" | ")}, got ${got(v)}`),
  array: <T>(of: Type<T>) =>
    new Type<T[]>({ type: "array", items: of.json }, (v, p) => {
      if (!Array.isArray(v)) return `${p}: expected an array, got ${got(v)}`;
      for (let i = 0; i < v.length; i++) { const e = of.test(v[i], `${p}[${i}]`); if (e) return e; }
      return null;
    }),
  /** An object with string keys that you choose, all of one type. */
  record: <T>(of: Type<T>) =>
    new Type<Record<string, T>>({ type: "object", additionalProperties: of.json }, (v, p) => {
      if (kind(v) !== "object") return `${p}: expected an object, got ${got(v)}`;
      for (const [k, x] of Object.entries(v as object)) { const e = of.test(x, `${p}[${JSON.stringify(k)}]`); if (e) return e; }
      return null;
    }),
  object: <S extends Shape>(shape: S): ObjectType<ObjectOf<S>, S> =>
    new Type<ObjectOf<S>>(objectJSON(shape), objectTest(shape), false, shape) as ObjectType<ObjectOf<S>, S>,
  /** One of several object shapes, told apart by the string field `tag`, which the variants do not declare:
   *  t.union("kind", { review: t.object({...}), rereview: t.object({...}) }) */
  union: <const Tag extends string, const M extends Record<string, ObjectType<any>>>(tag: Tag, variants: M) => {
    const names = Object.keys(variants);
    if (!names.length) throw new Error("t.union: no variants");
    for (const n of names) {
      const s = (variants as M)[n].shape;
      if (!s) throw new Error(`t.union: variant "${n}" is not a t.object(...)`);
      if (has(s, tag)) throw new Error(`t.union: variant "${n}" declares the tag "${tag}"; leave it out`);
    }
    const json: JSONSchema = {
      oneOf: names.map(n => {
        const j = (variants as M)[n].json;
        return { ...j, properties: { [tag]: { type: "string", const: n }, ...j.properties }, required: [tag, ...(j.required ?? [])] };
      }),
    };
    return new Type<{ [K in keyof M & string]: Flat<{ [P in Tag]: K } & Infer<M[K]>> }[keyof M & string]>(json, (v, p) => {
      if (kind(v) !== "object") return `${p}: expected an object, got ${got(v)}`;
      const n = (v as any)[tag];
      if (typeof n !== "string" || !has(variants, n)) return `${p}.${tag}: expected ${names.map(x => JSON.stringify(x)).join(" | ")}, got ${got(n)}`;
      return objectTest((variants as M)[n].shape, tag)(v, p);
    });
  },
};

// ------------------------------------------------------------------ hook contexts

export type Result = { stdout: string; stderr: string; code: number; json<T = unknown>(): T; lines(): string[] };
type Run = (parts: TemplateStringsArray, ...args: Arg[]) => Promise<Result>;
export type Arg = string | number | boolean | readonly (string | number)[];
export type Sh = Run & {
  /** Same as sh, but does not throw when the command exits non-zero. */
  try: Run;
};
export type Status = "ready" | "preparing" | "in_flight" | "started" | "waiting" | "unsure" | "stuck";
/** Why `ended` runs: the item is terminal, a reopen replaced this generation, or prepare used up its attempts. */
export type EndReason = "done" | "gone" | "dismissed" | "reopened" | "stuck";

export type Tools = {
  /** Runs one command, no shell. Each ${value} is one argument; an array is one argument per element. Throws on a non-zero exit. */
  sh: Sh;
  fetch: typeof fetch;
  now: Date;
  /** A line in the gate log (stderr). cue removes secret values from it. */
  log: (msg: string) => void;
  /** The secrets named in the job's gate.env, and nothing else. */
  env: Record<string, string>;
};
export type Open<D, P> = { id: string; uid: string; gen: number; key: string; status: Status; data: D; prepared: P | null };
/** An open item written with older types, or by a protocol 1 gate. Its data is not checked. Report it gone, or leave it. */
export type Stale = { id: string; uid: string; gen: number; key: string; status: Status; data: unknown };
export type NewItem<D> = { id: string; title: string; key?: string; data: D; reopen?: boolean };
export type Trigger = { kind: "interval" | "cron" | "manual" | "webhook"; at: string; events?: { delivery?: string; event?: string; at: string; payload: unknown }[] };

export type CheckCtx<V, C, D, P> = Tools & {
  job: string; vars: V; cursor: C | null; open: Open<D, P>[]; stale: Stale[]; trigger: Trigger;
  /** Types a new item where it is written: items.push(item({ id, title, data })). */
  item: (i: NewItem<D>) => NewItem<D>;
};
export type CheckOut<C, D> = { items?: NewItem<D>[]; gone?: string[]; cursor?: C; summary?: string; cost?: number };
export type ItemRef<D> = { id: string; uid: string; gen: number; key: string; data: D };
export type PrepareCtx<V, D> = Tools & { job: string; vars: V; item: ItemRef<D>; dir: string; attempt: number };
export type EndedItem<D, P> = (ItemRef<D> & { stale: false; prepared: P | null }) | (ItemRef<unknown> & { stale: true; prepared: unknown });
export type EndedCtx<V, D, P> = Tools & { job: string; vars: V; item: EndedItem<D, P>; reason: EndReason; dir: string; attempt: number };
export type MigrateCtx<V> = Tools & { job: string; vars: V };

export type Hooks<V, C, D, P> = {
  check: (ctx: CheckCtx<V, C, D, P>) => Promise<CheckOut<C, D>> | CheckOut<C, D>;
  prepare?: (ctx: PrepareCtx<V, D>) => Promise<P> | P;
  ended?: (ctx: EndedCtx<V, D, P>) => Promise<void> | void;
  /** Runs before check when the stored cursor is null or does not match `cursor`. Returns a cursor, or null to start empty. */
  migrate?: (old: unknown, ctx: MigrateCtx<V>) => Promise<C | null> | C | null;
};

export type Gate<V, C, D, P> = Hooks<V, C, D, P> & {
  types: { vars: Type<V>; cursor: Type<C>; data: Type<D>; prepared: Type<P> | null };
  hash: string;
  describe(): { version: 2; kit: number; hooks: string[]; migrate: boolean; types: Record<string, JSONSchema>; hash: string };
};
export type DataOf<G> = G extends Gate<any, any, infer D, any> ? D : never;

type NoPrepared = { "declare `prepared: t.object({...})` to use a prepare hook": never };

// ------------------------------------------------------------------ gate(types).hooks(hooks)

/** Declares the gate's types. The hooks come second, so TypeScript checks them against fixed types. */
export function gate<D, V = {}, C = null, P = NoPrepared>(
  decl: { data: Type<D>; vars?: Type<V>; cursor?: Type<C>; prepared?: Type<P> },
): { hooks(h: Hooks<V, C, D, P>): Gate<V, C, D, P> } {
  const types = {
    vars: (decl.vars ?? t.object({})) as Type<any>,
    cursor: (decl.cursor ?? t.null()) as Type<any>,
    data: decl.data as Type<any>,
    prepared: (decl.prepared ?? null) as Type<any> | null,
  };
  for (const k of ["vars", "cursor", "data"] as const) if (hasFile(types[k].json)) throw new Error(`gate: t.file() belongs in prepared, not in ${k}`);
  const schema = { vars: types.vars.json, cursor: types.cursor.json, data: types.data.json, ...(types.prepared ? { prepared: types.prepared.json } : {}) };
  const hash = createHash("sha256").update(JSON.stringify(schema)).digest("hex").slice(0, 16);
  return {
    hooks(h) {
      if (typeof h?.check !== "function") throw new Error("gate: hooks need a check function");
      if (h.prepare && !decl.prepared) throw new Error("gate: a prepare hook needs a `prepared` type");
      return {
        ...h, types, hash,
        describe: () => ({ version: 2 as const, kit: KIT, hooks: ["check", ...(h.prepare ? ["prepare"] : []), ...(h.ended ? ["ended"] : [])], migrate: !!h.migrate, types: schema, hash }),
      } as Gate<V, C, D, P>;
    },
  };
}

// ------------------------------------------------------------------ run(): the one code path for cue and for tests

// cue sends the names in gate.env as `env` in the request and their values in the process environment.
function envFrom(names: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (Array.isArray(names)) for (const n of names) if (typeof n === "string" && process.env[n] !== undefined) out[n] = process.env[n]!;
  return out;
}

/** Reads a file that the run wrote to <dir>/out/. It refuses links, hard links, other file types, and files over 1 MiB. */
export async function readOut(dir: string, name: string): Promise<string> {
  const { open, lstat } = await import("node:fs/promises");
  const { constants } = await import("node:fs");
  if (!name || name.includes("/") || name === "." || name === "..") throw new GateError(`readOut: ${JSON.stringify(name)} is not a file name`);
  const out = `${dir}/out`;
  const o = await lstat(out);
  if (!o.isDirectory()) throw new GateError(`readOut: ${out} is not a folder`);
  const fh = await open(`${out}/${name}`, constants.O_RDONLY | constants.O_NOFOLLOW);
  try {
    const st = await fh.stat();
    if (!st.isFile()) throw new GateError(`readOut: ${name} is not a regular file`);
    if (st.nlink !== 1) throw new GateError(`readOut: ${name} has ${st.nlink} links`);
    if (st.size > 1024 * 1024) throw new GateError(`readOut: ${name} is larger than 1 MiB`);
    return await fh.readFile("utf8");
  } finally { await fh.close(); }
}

// Checks each t.file() field of a prepare result: a regular file inside dir, with one link and no symlink on the way.
async function checkFiles(schema: JSONSchema, value: any, dir: string, path: string): Promise<void> {
  const { lstat } = await import("node:fs/promises");
  if (schema.format === "file" && typeof value === "string") {
    let cur = dir;
    for (const part of value.split("/")) {
      cur = `${cur}/${part}`;
      const st = await lstat(cur).catch(() => null);
      if (!st) throw new GateError(`prepare: ${path}: ${value} does not exist in the item folder`);
      if (st.isSymbolicLink()) throw new GateError(`prepare: ${path}: ${value} goes through a symlink`);
    }
    const st = await lstat(cur);
    if (!st.isFile() || st.nlink !== 1) throw new GateError(`prepare: ${path}: ${value} is not a regular file with one link`);
    return;
  }
  if (schema.properties && value && typeof value === "object")
    for (const [k, s] of Object.entries(schema.properties)) if (value[k] !== undefined) await checkFiles(s, value[k], dir, `${path}.${k}`);
}

function hasFile(j: JSONSchema): boolean {
  return j.format === "file" || Object.values(j.properties ?? {}).some(hasFile) || (!!j.items && hasFile(j.items))
    || (typeof j.additionalProperties === "object" && hasFile(j.additionalProperties)) || (j.oneOf ?? []).some(hasFile);
}

export class GateError extends Error {}

export const LIMITS = { item: 16 * 1024, cursor: 64 * 1024, items: 500, title: 200, summary: 200, id: 256 };
const HOOKS = ["check", "prepare", "ended"] as const;

// In a request, `types` is the hash that the item was written with. cue always sends it
// ("" for a protocol 1 item). A test may leave it out; then the item has the current types.
type OpenIn<D, P> = { id: string; data: D } & Partial<Omit<Open<D, P>, "id" | "data">> & { types?: string };
type CheckIn<V, D, P> = { vars?: V; cursor?: unknown; open?: OpenIn<D, P>[]; trigger?: Trigger; job?: string };
type ItemIn<D> = { id: string; data: D } & Partial<Omit<ItemRef<D>, "id" | "data">> & { types?: string };
type PrepareIn<V, D> = { vars?: V; item: ItemIn<D>; dir?: string; attempt?: number; job?: string };
type EndedIn<V, D, P> = { vars?: V; item: ItemIn<D> & { prepared?: P | null }; reason?: EndReason; dir?: string; attempt?: number; job?: string };
export type CheckReply<C, D> = { version: 2; types: string; items: NewItem<D>[]; gone: string[]; cursor?: C | null; summary: string; cost: number };

export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "check", req: CheckIn<V, D, P>, tools?: Partial<Tools>): Promise<CheckReply<C, D>>;
export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "prepare", req: PrepareIn<V, D>, tools?: Partial<Tools>): Promise<{ version: 2; types: string; prepared: P }>;
export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "ended", req: EndedIn<V, D, P>, tools?: Partial<Tools>): Promise<{ version: 2; types: string }>;
export async function run(g: Gate<any, any, any, any>, hook: string, req: any, tools: Partial<Tools> = {}): Promise<any> {
  if (!HOOKS.includes(hook as any)) throw new GateError(`unknown hook ${JSON.stringify(hook)}; expected check, prepare, or ended`);
  const T = g.types;
  const tl: Tools = { sh: tools.sh ?? realSh, fetch: tools.fetch ?? fetch, now: tools.now ?? new Date(), log: tools.log ?? (m => process.stderr.write(m + "\n")),
                      env: tools.env ?? envFrom(req.env) };
  const must = (ty: Type<any>, v: unknown, path: string) => { const e = ty.test(v, `${hook}: ${path}`); if (e) throw new GateError(e); };
  const size = (v: unknown, max: number, path: string) => { if (JSON.stringify(v).length > max) throw new GateError(`${hook}: ${path}: larger than ${max / 1024} KiB`); };
  const isStale = (x: { types?: string }) => x.types !== undefined && x.types !== g.hash;
  const vars = req.vars ?? {};
  must(T.vars, vars, "vars");
  const job = req.job ?? "test";
  const ref = (it: any) => { const { types: _, ...rest } = it; return { uid: "test", gen: 1, key: it.id, ...rest }; };

  if (hook === "check") {
    let cursor = req.cursor ?? null;
    let migrated = false;
    if (cursor === null || T.cursor.test(cursor, "") !== null) {
      if (g.migrate) { cursor = await g.migrate(cursor, { ...tl, job, vars }); migrated = true; }
      if (cursor !== null) must(T.cursor, cursor, migrated ? "migrate: result" : "cursor");
    }
    const open: Open<any, any>[] = [], stale: Stale[] = [];
    for (const [i, o] of ((req.open ?? []) as OpenIn<any, any>[]).entries()) {
      const full = { status: "ready" as Status, prepared: null, ...ref(o) };
      if (isStale(o)) { const { prepared: _, ...s } = full; stale.push(s); continue; }
      must(T.data, full.data, `open[${i}].data`);
      if (T.prepared && full.prepared != null) must(T.prepared, full.prepared, `open[${i}].prepared`);
      open.push(full);
    }
    const r = (await g.check({ ...tl, job, vars, cursor, open, stale, trigger: req.trigger ?? { kind: "manual", at: tl.now.toISOString() }, item: i => i })) ?? {};
    const items = r.items ?? [];
    if (items.length > LIMITS.items) throw new GateError(`check: ${items.length} items; the limit is ${LIMITS.items}`);
    const seen = new Set<string>();
    items.forEach((it, i) => {
      if (typeof it.id !== "string" || !it.id.trim()) throw new GateError(`check: items[${i}].id: required`);
      if (it.id.length > LIMITS.id) throw new GateError(`check: items[${i}].id: longer than ${LIMITS.id} characters`);
      if (seen.has(it.id)) throw new GateError(`check: items[${i}].id: ${it.id} appears twice`);
      seen.add(it.id);
      if (typeof it.title !== "string" || !it.title.trim()) throw new GateError(`check: items[${i}].title: required`);
      must(T.data, it.data, `items[${i}].data`);
      size(it.data, LIMITS.item, `items[${i}].data`);
    });
    const gone = r.gone ?? [];
    gone.forEach((id, i) => { if (typeof id !== "string") throw new GateError(`check: gone[${i}]: expected a string, got ${got(id)}`); });
    const out: CheckReply<any, any> = {
      version: 2, types: g.hash,
      items: items.map(it => ({ id: it.id, title: it.title.slice(0, LIMITS.title), ...(it.key ? { key: it.key } : {}), data: it.data, ...(it.reopen ? { reopen: true } : {}) })),
      gone, summary: (r.summary ?? "").slice(0, LIMITS.summary), cost: r.cost ?? 0,
    };
    if (r.cursor !== undefined) { must(T.cursor, r.cursor, "cursor"); size(r.cursor, LIMITS.cursor, "cursor"); out.cursor = r.cursor; }
    else if (migrated) out.cursor = cursor;
    return out;
  }

  const attempt = req.attempt ?? 1;
  if (hook === "prepare") {
    if (!g.prepare) throw new GateError("prepare: this gate has no prepare hook");
    if (isStale(req.item)) throw new GateError("prepare: the item was written with older types");
    must(T.data, req.item?.data, "item.data");
    const p = await g.prepare({ ...tl, job, vars, item: ref(req.item), dir: req.dir ?? ".", attempt });
    must(T.prepared!, p, "result");
    size(p, LIMITS.item, "result");
    if (req.dir) await checkFiles(T.prepared!.json, p, req.dir, "result");
    return { version: 2, types: g.hash, prepared: p };
  }
  if (g.ended) {
    let item: EndedItem<any, any>;
    if (isStale(req.item)) item = { prepared: null, ...ref(req.item), stale: true };
    else {
      must(T.data, req.item?.data, "item.data");
      if (T.prepared && req.item.prepared != null) must(T.prepared, req.item.prepared, "item.prepared");
      item = { prepared: null, ...ref(req.item), stale: false };
    }
    await g.ended({ ...tl, job, vars, item, reason: req.reason ?? "done", dir: req.dir ?? ".", attempt });
  }
  return { version: 2, types: g.hash };
}

/** Answers one hook request from cue. `.cue/run.ts` calls it. */
export async function serve(g: Gate<any, any, any, any>) {
  if (process.argv.includes("--describe")) { process.stdout.write(JSON.stringify(g.describe()) + "\n"); return; }
  let raw = "";
  for await (const c of process.stdin) raw += c;
  try {
    let req: any;
    try { req = JSON.parse(raw); } catch { throw new GateError(`the request on stdin is not JSON: ${got(raw)}`); }
    if (req?.version !== 2) throw new GateError(`cue sent protocol version ${req?.version}; this kit speaks 2`);
    process.stdout.write(JSON.stringify(await (run as any)(g, req.hook, req)) + "\n");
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
    if (/["'\\]/.test(part)) throw new GateError(`sh: quotes and backslashes are literal here; pass the value as \${…}: ${part.trim()}`);
    for (const w of part.split(/(\s+)/)) { if (/^\s+$/.test(w)) flush(); else if (w) cur = (cur ?? "") + w; }
    if (i < args.length) {
      const a = args[i];
      if (a == null || typeof a === "function" || (typeof a === "object" && !Array.isArray(a)))
        throw new GateError(`sh: argument ${i + 1} is ${a === null ? "null" : typeof a}; pass a string, number, boolean, or array`);
      if (typeof a === "number" && !isFinite(a)) throw new GateError(`sh: argument ${i + 1} is ${a}`);
      if (Array.isArray(a)) {
        if (cur !== null || /^\S/.test(parts[i + 1] ?? "")) throw new GateError(`sh: argument ${i + 1} is an array; it must be a word of its own`);
        a.forEach((x, j) => {
          if (typeof x !== "string" && !(typeof x === "number" && isFinite(x)))
            throw new GateError(`sh: argument ${i + 1}[${j}] is ${x === null ? "null" : typeof x === "number" ? x : typeof x}; pass strings or numbers`);
          argv.push(String(x));
        });
        if (i === 0 && parts[0].trim() === "" && a.length === 0) throw new GateError("sh: no command (the first argument is an empty array)");
      } else cur = (cur ?? "") + String(a);
    }
  });
  flush();
  if (!argv.length || argv[0] === "") throw new GateError("sh: no command");
  return argv;
}

export function result(stdout: string, stderr = "", code = 0): Result {
  return { stdout, stderr, code, json: () => JSON.parse(stdout), lines: () => stdout.split("\n").filter(Boolean) };
}

function makeSh(exec: (argv: string[]) => Promise<Result>): Sh {
  const go = (strict: boolean): Run => async (parts, ...args) => {
    const argv = argvOf(parts, args);
    const r = await exec(argv);
    if (strict && r.code !== 0) throw new ShError(argv, r);
    return r;
  };
  return Object.assign(go(true), { try: go(false) });
}

// Hooks run outside the sandbox and may run git in folders that a run could change, so git
// never runs an fsmonitor command or a hook from them.
export const GIT_SAFE = ["-c", "core.fsmonitor=", "-c", "core.hooksPath=/dev/null"];

function execReal(argv: string[]): Promise<Result> {
  if (argv[0] === "git" || argv[0].endsWith("/git")) argv = [argv[0], ...GIT_SAFE, ...argv.slice(1)];
  return new Promise(resolve => {
    execFile(argv[0], argv.slice(1), { maxBuffer: 64 * 1024 * 1024 }, (err: any, stdout: string, stderr: string) => {
      if (err?.code === "ENOENT") return resolve(result("", `${argv[0]}: not found in PATH=${process.env.PATH ?? ""}`, 127));
      resolve(result(String(stdout), String(stderr), err ? (typeof err.code === "number" ? err.code : 1) : 0));
    });
  });
}
const realSh = makeSh(execReal);

// ------------------------------------------------------------------ fakes for tests

type FakeReply = string | object | Result | ((argv: string[]) => string | object | Result);
export type FetchCall = { url: string; method: string; headers: Record<string, string>; body: any };
type FetchReply = Response | object | string | number | boolean | null | ((req: FetchCall) => Response | object | string | number | boolean | null | Promise<Response | object>);

export const fake = {
  /** A fake sh. Each key is a command, split on spaces; the longest key whose words start the argv answers.
   *  An object reply is sent as JSON. An unknown command fails the test. `calls` lists every argv.
   *  Commands named in `real` (for example ["git"]) run for real. */
  sh(replies: Record<string, FakeReply>, opts: { real?: string[] } = {}): Sh & { calls: string[][] } {
    const calls: string[][] = [];
    const keys = Object.keys(replies).map(k => ({ k, words: k.trim().split(/\s+/) })).sort((a, b) => b.words.length - a.words.length);
    const sh = makeSh(async argv => {
      calls.push(argv);
      const m = keys.find(({ words }) => words.length <= argv.length && words.every((w, i) => w === argv[i]));
      if (m === undefined) {
        if (opts.real?.includes(argv[0])) return execReal(argv);
        throw new Error(`fake.sh: no reply for: ${JSON.stringify(argv)}`);
      }
      let r = replies[m.k];
      if (typeof r === "function") r = r(argv);
      if (typeof r === "string") return result(r);
      if (r && typeof (r as Result).code === "number" && "stdout" in r) return r as Result;
      return result(JSON.stringify(r));
    });
    return Object.assign(sh, { calls });
  },
  fail: (stderr: string, code = 1) => result("", stderr, code),
  /** A fake fetch. Each key is "METHOD url" (or a url for GET). A reply that is not a Response is sent as JSON with status 200.
   *  A JSON request body is parsed for the reply function. An unknown request fails the test. */
  fetch(replies: Record<string, FetchReply>): typeof fetch & { calls: FetchCall[] } {
    const calls: FetchCall[] = [];
    const f = async (input: string | URL | Request, init?: RequestInit) => {
      const req = new Request(input, init);
      const url = req.url, method = req.method.toUpperCase();
      const text = await req.text();
      let body: any = text === "" ? null : text;
      try { body = JSON.parse(text); } catch { /* keep the text */ }
      const headers = Object.fromEntries(req.headers.entries());
      calls.push({ url, method, headers, body });
      const key = has(replies, `${method} ${url}`) ? `${method} ${url}` : method === "GET" && has(replies, url) ? url : undefined;
      if (key === undefined) throw new Error(`fake.fetch: no reply for: ${method} ${url}`);
      let r = replies[key];
      if (typeof r === "function") r = await (r as any)({ url, method, headers, body });
      return r instanceof Response ? r : new Response(JSON.stringify(r), { status: 200, headers: { "content-type": "application/json" } });
    };
    return Object.assign(f as typeof fetch, { calls });
  },
};
