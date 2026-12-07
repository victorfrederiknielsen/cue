// cue gate kit 12, protocol version 2. No dependencies, Node 22.18 or later.
// `cue gate init` writes this file to <gate dir>/.cue/gate.ts, and github.ts (git and GitHub,
// for a gate that needs them) and output.ts (a run's files, for a gate that commits them) next to it.
// Do not edit them.
//
// A gate file:   export default gate({ data, ... }).hooks({ check, ... })
// A job source:  export default job({ version: 1, ..., vars, env, data }).hooks({ check, ... })   (the job and its gate in one file)
// cue runs it:   node .cue/run.ts <gate>.ts             (one hook request on stdin, one reply on stdout)
//                node .cue/run.ts <gate>.ts --describe  (the declared types as JSON Schema)
//                node .cue/run.ts <job>.job.ts --render (cue job render: the default export as JSON)
// A test runs:   await run(g, "check", { ... }, { sh: fake.sh({ ... }) })
// A jev test:    await run(g, "check", { ... }, { fetch: fake.fetch({ [`POST ${JEV_URL}`]: { model: JEV_MODEL, answers: { ... }, usage: { input_tokens: 10, output_tokens: 1 } } }),
//                                                 env: { TYPESAFE_API_KEY: "test-key" } })

import { execFile } from "node:child_process";
import { createHash } from "node:crypto";

export const KIT = 12;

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
  /** On a file field: the run gets the file text in its first message. */
  context?: true;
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
  /**
   * On t.file() only: mark the file as context. cue puts the text of the file in the run's
   * first message, when the file is at most 32 KiB. A larger file gets a stub with its path.
   * A cue binary that does not know this keyword refuses the gate, so update cue first.
   */
  context(): this {
    if (this.json.format !== "file") throw new Error(`context() belongs on t.file(), not on a ${JSON.stringify(this.json.type)} type`);
    return new Type<T>({ ...this.json, context: true }, this.test, this.isOptional, this.shape) as this;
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
/** A counter that a new or reopened item raises by 1: scope matches ^[A-Za-z0-9._#:@-]{1,100}$, name ^[a-z][a-z0-9_]{0,31}$. */
export type CountRef = { scope: string; name: string };
/** count: at most 4 counters, all with one scope. cue raises each when it stores the item as new or reopened. */
export type NewItem<D> = { id: string; title: string; key?: string; data: D; reopen?: boolean; count?: CountRef[] };
/** The counters of the job, read-only. get returns 0 for a counter that cue does not have. */
export type Counters = { get(scope: string, name: string): number };
export type Trigger = { kind: "interval" | "cron" | "manual" | "webhook" | "resync"; at: string; events?: { delivery?: string; event?: string; at: string; payload: unknown }[] };

export type CheckCtx<V, C, D, P> = Tools & {
  job: string; vars: V; cursor: C | null; open: Open<D, P>[]; stale: Stale[]; trigger: Trigger;
  /** true for a dry check (cue check): cue stores nothing from it. A gate that changes anything
   *  outside cue in check, such as a comment or a merge, must not do it when dry is true. */
  dry: boolean;
  /** Every counter of the job. A new item raises one through its count. */
  counters: Counters;
  /** limit.counters of the job file: the limit of each counter name. */
  limits: Record<string, number>;
  /** Types a new item where it is written: items.push(item({ id, title, data })). */
  item: (i: NewItem<D>) => NewItem<D>;
  /** Types a waiting entry where it is written: waiting.push(wait({ id, reason, on })). */
  wait: (w: Waiting) => Waiting;
};
/** Work that the gate saw and did not list. id is the source ID that the work would have, reason is one
 *  line for a person, and on is the ID of the item or task that it waits for. */
export type Waiting = { id: string; reason: string; on?: string };
/** waiting: leave it out to keep the list that cue holds, return [] to clear it, or return a list to replace it. */
export type CheckOut<C, D> = { items?: NewItem<D>[]; gone?: string[]; cursor?: C; summary?: string; cost?: number; waiting?: Waiting[] };
export type ItemRef<D> = { id: string; uid: string; gen: number; key: string; data: D };
export type PrepareCtx<V, D> = Tools & { job: string; vars: V; item: ItemRef<D>; dir: string; attempt: number };
export type EndedItem<D, P> = (ItemRef<D> & { stale: false; prepared: P | null }) | (ItemRef<unknown> & { stale: true; prepared: unknown });
/** The run of the item, its attempts limit, and the PR link that an earlier progress hook gave ("" for none). */
export type RunInfo = { run: string; max_attempts: number; pr_link: string };
/** runs: the item's runs in the current generation, oldest first. */
export type EndedCtx<V, D, P> = Tools & RunInfo & { job: string; vars: V; item: EndedItem<D, P>; reason: EndReason; dir: string; attempt: number; runs: EndedRun[] };
/** One `cue report progress --step` text of the run. */
export type ProgressStep = { seq: number; text: string; at: string };
/** What the run reported: the newest text, the steps that cue did not send yet, and the item's newest status change.
 *  question is set for waiting, reason for a failed attempt or stuck, next_at for ready after a failed attempt. */
export type ProgressInfo = { text: string; at: string; steps: ProgressStep[]; question: string; reason: string; next_at: string };
export type ProgressCtx<V, D, P> = Tools & RunInfo & {
  job: string; vars: V; item: EndedItem<D, P> & { status: Status }; dir: string; attempt: number; progress: ProgressInfo;
};
/** link: the PR's https URL, which cue keeps for the next hooks. gone: the item's work no longer exists. */
export type ProgressOut = { link?: string; gone?: boolean };
/** One run of the item, in the current generation. cost is the run's cost in USD, not
 *  the item's share of it: a run with many items has one cost. null: cue does not know it.
 *  outcome: the text that the run gave with `cue report summary`, "" when it gave none. */
export type EndedRun = { id: string; status: "done" | "failed" | "canceled"; cost: number | null; outcome: string };

/** The sum of the runs' costs. null when a run's cost is null. 0 for no runs. */
export function totalCost(runs: EndedRun[]): number | null {
  let sum = 0;
  for (const r of runs) {
    if (r.cost === null) return null;
    sum += r.cost;
  }
  return sum;
}
export type MigrateCtx<V> = Tools & { job: string; vars: V };

/** The card of a gate: what cue cannot read from the job file. `cue show job:x` and the TUI print it. */
export type Card = {
  /** One entry for each kind of item that check reports. */
  kinds: { name: string; match: string; starts: string }[];
  /** One entry for each reason that ended refuses a result. */
  refuses: { id: string; prefix: string; text: string }[];
};

export type Hooks<V, C, D, P> = {
  /** The kinds of item and the refusals of this gate, as data. check fails for an item that matches no kind. */
  card?: Card;
  check: (ctx: CheckCtx<V, C, D, P>) => Promise<CheckOut<C, D>> | CheckOut<C, D>;
  prepare?: (ctx: PrepareCtx<V, D>) => Promise<P> | P;
  ended?: (ctx: EndedCtx<V, D, P>) => Promise<void> | void;
  /** Runs while a run works on the item, at most once a minute: after `cue report progress` and after a status change. */
  progress?: (ctx: ProgressCtx<V, D, P>) => Promise<ProgressOut | void> | ProgressOut | void;
  /** Runs before check when the stored cursor is null or does not match `cursor`. Returns a cursor, or null to start empty. */
  migrate?: (old: unknown, ctx: MigrateCtx<V>) => Promise<C | null> | C | null;
};

export type Gate<V, C, D, P> = Hooks<V, C, D, P> & {
  types: { vars: Type<V>; cursor: Type<C>; data: Type<D>; prepared: Type<P> | null };
  /** The names that a hook may read from `env`. A gate that job() builds sets it; run() then refuses any other name. */
  env?: readonly string[];
  hash: string;
  describe(): { version: 2; kit: number; hooks: string[]; migrate: boolean; types: Record<string, JSONSchema>; hash: string; card?: Card };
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
        describe: () => ({ version: 2 as const, kit: KIT, hooks: ["check", ...(h.prepare ? ["prepare"] : []), ...(h.ended ? ["ended"] : []), ...(h.progress ? ["progress"] : [])], migrate: !!h.migrate, types: schema, hash, ...(h.card ? { card: h.card } : {}) }),
      } as Gate<V, C, D, P>;
    },
  };
}

// ------------------------------------------------------------------ job(decl).hooks(hooks)

type Loose = Record<string, unknown>;
/** A literal list of names. A list typed string[] has no literal names, so this is never and tsc refuses it. */
export type EnvList<E extends readonly string[]> = string extends E[number] ? never : E;
/** A hook context whose env holds only the names in the job's env list. */
export type WithEnv<Ctx, E extends string> = Omit<Ctx, "env"> & { env: Record<E, string> };

/** The job fields. A render writes them unchanged; cue checks them as it checks a YAML job file. */
export type JobFields<PE extends readonly string[] = readonly string[]> = {
  version?: number; description?: string; skill?: string; args?: unknown; params?: unknown; item_id?: string; cwd?: string;
  trigger?: Loose; harness?: string; command?: unknown; model?: string; permission?: string;
  policy?: Loose & { env?: PE & EnvList<PE> };
  limit?: Loose; mcp_servers?: unknown;
};
export type JobGate = { file?: string; timeout?: string; hook_timeout?: string; runtime?: string; protocol?: number };
/** What a person passes to job(). `gate.env` is not a key: the top-level `env` owns it. */
export type JobDecl<V, D, C, P, E extends readonly string[], PE extends readonly string[] = readonly string[]> = JobFields<PE> & {
  gate?: JobGate;
  vars?: { type: Type<V>; value: V };
  env?: E & EnvList<E>;
  data?: Type<D>; cursor?: Type<C>; prepared?: Type<P>;
};
export type JobHooks<V, C, D, P, E extends string> = {
  card?: Card;
  check: (ctx: WithEnv<CheckCtx<V, C, D, P>, E>) => Promise<CheckOut<C, D>> | CheckOut<C, D>;
  prepare?: (ctx: WithEnv<PrepareCtx<V, D>, E>) => Promise<P> | P;
  ended?: (ctx: WithEnv<EndedCtx<V, D, P>, E>) => Promise<void> | void;
  progress?: (ctx: WithEnv<ProgressCtx<V, D, P>, E>) => Promise<ProgressOut | void> | ProgressOut | void;
  migrate?: (old: unknown, ctx: WithEnv<MigrateCtx<V>, E>) => Promise<C | null> | C | null;
};
/** In a render, the job data. Outside a render, `.hooks(h)` builds the gate. */
export type JobSource<V, D, C, P, E extends readonly string[]> = {
  /** In a render, returns the job data and calls no hook. Outside a render, returns the gate. */
  hooks(h: JobHooks<V, C, D, P, E[number]>): Gate<V, C, D, P>;
};

const RENDER = Symbol.for("cue.render");
const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;
const JOB_ONLY = new Set(["gate", "vars", "env", "data", "cursor", "prepared"]);
const baseName = (p: string) => p.split("/").pop() ?? p;

/** Declares a job and its gate in one call. `.hooks(h)` takes the hooks, so TypeScript fixes the types first.
 *  In a render (`cue job render`), the result is the job data and no hook runs. In a gate run, it is the gate. */
export function job<V = {}, D = unknown, C = null, P = NoPrepared, const E extends readonly string[] = [], const PE extends readonly string[] = readonly string[]>(
  decl: JobDecl<V, D, C, P, E, PE>,
): JobSource<V, D, C, P, E> {
  const d = decl as unknown as Record<string, any>;
  const render = (globalThis as any)[RENDER] as { source: string } | undefined;
  const src = render ? baseName(String(render.source)) : "job()";
  const env: string[] = Array.isArray(d.env) ? [...d.env] : [];
  const data: Record<string, unknown> = {};
  if (render) {
    const bad = (msg: string): never => { throw new GateError(`${src}: ${msg}`); };
    if (d.env !== undefined && !Array.isArray(d.env)) bad("env: expected a list of names");
    for (const n of env) if (typeof n !== "string" || !ENV_NAME.test(n)) bad(`env: ${JSON.stringify(n)} is not an environment variable name. Use letters, digits, and "_".`);
    if (d.gate !== undefined && (d.gate === null || typeof d.gate !== "object" || Array.isArray(d.gate))) bad("gate: expected an object");
    if (d.gate && has(d.gate, "env")) bad("gate.env: set env at the top level of job(); the render writes gate.env from it.");
    if (d.vars !== undefined) {
      const ty = d.vars?.type as Type<unknown> | undefined;
      if (!ty || !ty.shape) bad("vars.type: use t.object({ ... }) to declare the vars.");
      const e = ty!.test(d.vars.value, "vars");
      if (e) {
        if (e.endsWith(": not declared")) bad(`${e}; the declared keys are ${Object.keys(ty!.shape!).join(", ") || "none"}. Fix the key in vars.value, or add it to vars.type.`);
        if (e.endsWith(": required, got nothing")) bad(`${e}. Add it to vars.value.`);
        bad(`${e}. Fix the value in vars.value.`);
      }
    }
  }
  // The job data: the job fields in the order written, then vars, then gate.
  for (const k of Object.keys(d)) if (!JOB_ONLY.has(k)) data[k] = d[k];
  if (d.vars !== undefined) data.vars = d.vars?.value;
  if (d.gate !== undefined || env.length) data.gate = { ...(d.gate ?? {}), ...(env.length ? { env } : {}) };

  const out: Record<string, unknown> = { ...data };
  Object.defineProperty(out, "hooks", {
    enumerable: false,
    value(h: Hooks<any, any, any, any>) {
      if (typeof h?.check !== "function") throw new GateError("job: hooks need a check function");
      if (render) {
        const file = d.gate?.file;
        if (typeof file !== "string" || baseName(file) !== baseName(String(render.source)))
          throw new GateError(`${src}: gate.file: a job with hooks needs gate.file to name this file, such as "~/.config/cue/jobs/${src}".`);
        return { ...data };
      }
      if (!d.data) throw new GateError("job: hooks need a `data` type");
      const g = gate({ data: d.data, vars: d.vars?.type, cursor: d.cursor, prepared: d.prepared }).hooks(h);
      g.env = env;
      return g;
    },
  });
  return out as unknown as JobSource<V, D, C, P, E>;
}

// ------------------------------------------------------------------ run(): the one code path for cue and for tests

// cue sends the names in gate.env as `env` in the request and their values in the process environment.
function envFrom(names: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (Array.isArray(names)) for (const n of names) if (typeof n === "string" && process.env[n] !== undefined) out[n] = process.env[n]!;
  return out;
}

// The name that an env error shows: the job source when cue runs one (`run.ts x.job.ts`), else the job.
function sourceName(job: string): string {
  const f = process.argv[2];
  return typeof f === "string" && f.endsWith(".job.ts") ? baseName(f) : job;
}

// The env object of a gate that job() builds. A name in the list returns its value (or undefined when no
// secret is behind it). Any other string key throws. Symbol keys, then, toJSON, and constructor return
// undefined, so await, JSON.stringify, and a logger do not throw. The target holds only the listed names.
function listedEnv(values: Record<string, string>, names: readonly string[], where: string): Record<string, string> {
  const allowed = new Set(names);
  const target: Record<string, string> = {};
  for (const n of allowed) if (has(values, n) && typeof values[n] === "string") target[n] = values[n];
  return new Proxy(target, {
    get(o, key) {
      if (typeof key === "symbol" || key === "then" || key === "toJSON" || key === "constructor") return undefined;
      if (allowed.has(key)) return has(o, key) ? o[key] : undefined;
      throw new GateError(`${where}: env.${key}: not in the env list of job() (${names.join(", ")}). Add it to env, then run cue job render.`);
    },
    has: (o, key) => typeof key === "string" && has(o, key),
  });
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

export const LIMITS = { item: 16 * 1024, cursor: 64 * 1024, items: 500, title: 200, summary: 200, id: 256, waiting: 100, reason: 200, count: 4 };
const COUNT_SCOPE = /^[A-Za-z0-9._#:@-]{1,100}$/;
const COUNT_NAME = /^[a-z][a-z0-9_]{0,31}$/;
export const HOOKS = ["check", "prepare", "ended", "progress"] as const;

// In a request, `types` is the hash that the item was written with. cue always sends it
// ("" for a protocol 1 item). A test may leave it out; then the item has the current types.
type OpenIn<D, P> = { id: string; data: D } & Partial<Omit<Open<D, P>, "id" | "data">> & { types?: string };
type CheckIn<V, D, P> = { vars?: V; cursor?: unknown; open?: OpenIn<D, P>[]; trigger?: Trigger; job?: string; dry?: boolean;
  counters?: Record<string, Record<string, number>>; limits?: Record<string, number> };
type ItemIn<D> = { id: string; data: D } & Partial<Omit<ItemRef<D>, "id" | "data">> & { types?: string };
type PrepareIn<V, D> = { vars?: V; item: ItemIn<D>; dir?: string; attempt?: number; job?: string };
type RunIn = { run?: string; max_attempts?: number };
type EndedIn<V, D, P> = RunIn & { vars?: V; item: ItemIn<D> & { prepared?: P | null; pr_link?: string }; reason?: EndReason; dir?: string; attempt?: number; job?: string; runs?: EndedRun[] };
type ProgressIn<V, D, P> = RunIn & {
  vars?: V; item: ItemIn<D> & { prepared?: P | null; pr_link?: string; status?: Status }; dir?: string; attempt?: number; job?: string;
  progress?: Partial<ProgressInfo>;
};
export type ProgressReply = { version: 2; types: string; link?: string; gone?: string[] };
export type CheckReply<C, D> = { version: 2; types: string; items: NewItem<D>[]; gone: string[]; cursor?: C | null; summary: string; cost: number; waiting?: Waiting[] };

export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "check", req: CheckIn<V, D, P>, tools?: Partial<Tools>): Promise<CheckReply<C, D>>;
export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "prepare", req: PrepareIn<V, D>, tools?: Partial<Tools>): Promise<{ version: 2; types: string; prepared: P }>;
export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "ended", req: EndedIn<V, D, P>, tools?: Partial<Tools>): Promise<{ version: 2; types: string }>;
export function run<V, C, D, P>(g: Gate<V, C, D, P>, hook: "progress", req: ProgressIn<V, D, P>, tools?: Partial<Tools>): Promise<ProgressReply>;
export async function run(g: Gate<any, any, any, any>, hook: string, req: any, tools: Partial<Tools> = {}): Promise<any> {
  if (!HOOKS.includes(hook as any)) throw new GateError(`unknown hook ${JSON.stringify(hook)}; expected check, prepare, ended, or progress`);
  const T = g.types;
  const envValues = tools.env ?? envFrom(req.env);
  const tl: Tools = { sh: tools.sh ?? realSh, fetch: tools.fetch ?? fetch, now: tools.now ?? new Date(), log: tools.log ?? (m => process.stderr.write(m + "\n")),
                      env: g.env ? listedEnv(envValues, g.env, sourceName(req.job ?? "test")) : envValues };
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
    const known: Record<string, Record<string, number>> = req.counters ?? {};
    const counters: Counters = { get: (scope, name) => (Object.hasOwn(known, scope) && Object.hasOwn(known[scope], name) ? known[scope][name] : 0) };
    const r = (await g.check({ ...tl, job, vars, cursor, open, stale, trigger: req.trigger ?? { kind: "manual", at: tl.now.toISOString() }, dry: req.dry === true,
                               counters, limits: req.limits ?? {}, item: i => i, wait: w => w })) ?? {};
    const items = r.items ?? [];
    if (items.length > LIMITS.items) throw new GateError(`check: ${items.length} items; the limit is ${LIMITS.items}`);
    const seen = new Set<string>();
    // A gate that declares a card must declare a kind for each item that it reports.
    const kindRes = g.card ? g.card.kinds.map(k => new RegExp(k.match)) : null;
    items.forEach((it, i) => {
      if (kindRes && typeof it.id === "string" && !kindRes.some(re => re.test(it.id))) throw new GateError(`item ${it.id} matches no declared kind in card.kinds`);
      if (typeof it.id !== "string" || !it.id.trim()) throw new GateError(`check: items[${i}].id: required`);
      if (it.id.length > LIMITS.id) throw new GateError(`check: items[${i}].id: longer than ${LIMITS.id} characters`);
      if (seen.has(it.id)) throw new GateError(`check: items[${i}].id: ${it.id} appears twice`);
      seen.add(it.id);
      if (typeof it.title !== "string" || !it.title.trim()) throw new GateError(`check: items[${i}].title: required`);
      must(T.data, it.data, `items[${i}].data`);
      size(it.data, LIMITS.item, `items[${i}].data`);
      if (it.count !== undefined) {
        if (!Array.isArray(it.count) || it.count.length > LIMITS.count) throw new GateError(`check: items[${i}].count: expected at most ${LIMITS.count} entries`);
        it.count.forEach((c, k) => {
          if (typeof c?.scope !== "string" || !COUNT_SCOPE.test(c.scope)) throw new GateError(`check: items[${i}].count[${k}].scope: must match ${COUNT_SCOPE}`);
          if (typeof c.name !== "string" || !COUNT_NAME.test(c.name)) throw new GateError(`check: items[${i}].count[${k}].name: must match ${COUNT_NAME}`);
          if (c.scope !== it.count![0].scope) throw new GateError(`check: items[${i}].count[${k}].scope: all entries of one item need the same scope`);
        });
      }
    });
    const gone = r.gone ?? [];
    gone.forEach((id, i) => { if (typeof id !== "string") throw new GateError(`check: gone[${i}]: expected a string, got ${got(id)}`); });
    const waiting = r.waiting;
    if (waiting !== undefined) {
      if (waiting.length > LIMITS.waiting) throw new GateError(`check: ${waiting.length} waiting entries; the limit is ${LIMITS.waiting}`);
      const seenW = new Set<string>();
      waiting.forEach((w, i) => {
        if (typeof w.id !== "string" || !w.id.trim()) throw new GateError(`check: waiting[${i}].id: required`);
        if (w.id.length > LIMITS.id) throw new GateError(`check: waiting[${i}].id: longer than ${LIMITS.id} characters`);
        if (seenW.has(w.id)) throw new GateError(`check: waiting[${i}].id: ${w.id} appears twice`);
        seenW.add(w.id);
        if (typeof w.reason !== "string" || !w.reason.trim()) throw new GateError(`check: waiting[${i}].reason: required`);
        if (w.on !== undefined && (typeof w.on !== "string" || w.on.length > LIMITS.id)) throw new GateError(`check: waiting[${i}].on: longer than ${LIMITS.id} characters`);
      });
    }
    const out: CheckReply<any, any> = {
      version: 2, types: g.hash,
      items: items.map(it => ({ id: it.id, title: it.title.slice(0, LIMITS.title), ...(it.key ? { key: it.key } : {}), data: it.data, ...(it.reopen ? { reopen: true } : {}),
                          ...(it.count?.length ? { count: it.count.map(c => ({ scope: c.scope, name: c.name })) } : {}) })),
      gone, summary: (r.summary ?? "").slice(0, LIMITS.summary), cost: r.cost ?? 0,
    };
    if (waiting !== undefined) out.waiting = waiting.map(w => ({ id: w.id, reason: w.reason.slice(0, LIMITS.reason), ...(w.on ? { on: w.on } : {}) }));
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
  // ended and progress get the item as it is, also one written with older types.
  const endedItem = (): EndedItem<any, any> => {
    if (isStale(req.item)) return { prepared: null, ...ref(req.item), stale: true };
    must(T.data, req.item?.data, "item.data");
    if (T.prepared && req.item.prepared != null) must(T.prepared, req.item.prepared, "item.prepared");
    return { prepared: null, ...ref(req.item), stale: false };
  };
  const runInfo: RunInfo = { run: req.run ?? "", max_attempts: req.max_attempts ?? 1, pr_link: req.item?.pr_link ?? "" };
  if (hook === "progress") {
    if (!g.progress) throw new GateError("progress: this gate has no progress hook");
    const item = { status: "started" as Status, ...endedItem() };
    const progress: ProgressInfo = { text: "", at: "", steps: [], question: "", reason: "", next_at: "", ...(req.progress ?? {}) };
    const r = (await g.progress({ ...tl, ...runInfo, job, vars, item, dir: req.dir ?? ".", attempt, progress })) ?? {};
    const out: ProgressReply = { version: 2, types: g.hash };
    if (r.link !== undefined && r.link !== "") {
      if (typeof r.link !== "string" || !r.link.startsWith("https://")) throw new GateError(`progress: link: expected an https:// URL, got ${got(r.link)}`);
      out.link = r.link;
    }
    if (r.gone) out.gone = [req.item.id];
    return out;
  }
  if (g.ended) {
    const item = endedItem();
    const runs = endedRuns(req.runs);
    await g.ended({ ...tl, ...runInfo, job, vars, item, reason: req.reason ?? "done", dir: req.dir ?? ".", attempt, runs });
  }
  return { version: 2, types: g.hash };
}

// Checks the runs of an ended request. An older cue sends none: then the list is empty.
// Any status string passes, so a new run status in cue does not break a gate.
function endedRuns(v: unknown): EndedRun[] {
  if (v === undefined || v === null) return [];
  if (!Array.isArray(v)) throw new GateError(`ended: runs: expected an array, got ${got(v)}`);
  return v.map((r, i) => {
    if (!r || typeof r !== "object" || Array.isArray(r)) throw new GateError(`ended: runs[${i}]: expected an object, got ${got(r)}`);
    if (typeof r.id !== "string") throw new GateError(`ended: runs[${i}].id: expected a string, got ${got(r.id)}`);
    if (typeof r.status !== "string") throw new GateError(`ended: runs[${i}].status: expected a string, got ${got(r.status)}`);
    if (r.cost !== null && (typeof r.cost !== "number" || !isFinite(r.cost))) throw new GateError(`ended: runs[${i}].cost: expected a number or null, got ${got(r.cost)}`);
    if (r.outcome !== undefined && r.outcome !== null && typeof r.outcome !== "string") throw new GateError(`ended: runs[${i}].outcome: expected a string, got ${got(r.outcome)}`);
    return { id: r.id, status: r.status, cost: r.cost, outcome: r.outcome ?? "" };
  });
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
    process.stderr.write(`${failure(e)}\n`);
    process.exitCode = 1;
  }
}

/** The stderr text for an error that a hook throws. cue keeps its last line as the reason,
 * so a stack ends with one more line that holds the error's name and message. */
export function failure(e: unknown): string {
  if (e instanceof GateError || e instanceof ShError) return e.message;
  const stack = (e as Error)?.stack;
  const text = oneLine(e instanceof Error ? `${e.name}: ${e.message}` : String(e));
  return stack ? `${stack}\n${text}` : text;
}

/** Replaces each run of newlines and spaces with one space. */
function oneLine(s: string): string {
  return s.replace(/[\s]+/g, " ").trim();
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

// ------------------------------------------------------------------ jev: typed questions for a model service

// The TypeSafe API, as its documentation (https://docs.typesafe.ai) and a trial on 2026-11-06 give it:
//   POST https://api.typesafe.ai/v1/systemone
//   Headers: Authorization: Bearer <key>, Content-Type: application/json.
//   Request:  { model, state: <string | array>, questions: { <name>: { type: "noul" | "choice" | "score", instructions, criteria } } }
//     noul:   criteria { true: <text>, false: <text> }, optional.
//     choice: criteria maps 1 to 255 option names to texts.
//     score:  criteria is a list of 1 to 10 level texts; a level's position is its score, from 0.
//   Reply 200: { model, answers: { <name>: { type: "noul", noul }
//                                | { type: "choice", choice, confidence, probabilities: { <option>: p } }
//                                | { type: "score", score, confidence, legend, probabilities } },
//                usage: { input_tokens, output_tokens } }
//   The reply has no cost field. Cost = input_tokens * 0.042 / 1,000,000 USD. Output tokens are free.
//   Errors: 400, 401 (bad key), 413, 415, 422, 429 (rate limit), 529 (overloaded). A failed call is a failed check.
// The data rule: the request holds only the state, the questions, and the pinned model name.

/** The only endpoint that jev() calls. A caller cannot change it. */
export const JEV_URL = "https://api.typesafe.ai/v1/systemone";
/** The pinned model. An alias such as jev-latest can change answers when a release ships. */
export const JEV_MODEL = "jev-1.14.0";
/** The limits that jev() enforces before it sends anything, and on the reply. */
export const JEV_LIMITS = { states: 50, stateChars: 2000, bodyBytes: 32 * 1024, replyChars: 64 * 1024, timeoutMs: 10_000 };
const JEV_USD_PER_INPUT_TOKEN = 0.042 / 1_000_000;

/** A question for jev(). `key` names the answer; `ask` is the question text. Write it in the gate file, never from a message. */
export type JevQuestion =
  /** A yes/no question. The answer is a number from 0 to 1. */
  | { key: string; kind: "noul"; ask: string; true?: string; false?: string }
  /** One of the listed options. `options` maps each option name to its description. The answer is an option name. */
  | { key: string; kind: "choice"; ask: string; options: Record<string, string> }
  /** A level on a scale. `levels` lists 1 to 10 level descriptions. The answer is a number from 0 to levels.length - 1. */
  | { key: string; kind: "score"; ask: string; levels: string[] };
export type JevAnswers = Record<string, number | string>;

/** Asks the model service typed questions about `state`. Returns one range-checked answer per key, and the cost in USD.
 *  Add the cost to `cost` in the check reply. Every failure throws GateError, so the check fails: no failure gives an answer.
 *  The job needs TYPESAFE_API_KEY in gate.env. */
export async function jev(tools: Tools, req: { state: string | string[]; questions: JevQuestion[] }): Promise<{ answers: JevAnswers; cost: number }> {
  const L = JEV_LIMITS;
  const fail = (msg: string): never => { throw new GateError(`jev: ${msg}`); };
  const key = tools.env.TYPESAFE_API_KEY;
  if (!key) fail("TYPESAFE_API_KEY is not set; name it in gate.env and give it a source in config.yaml secrets");

  const states = typeof req.state === "string" ? [req.state] : req.state;
  if (!Array.isArray(states) || states.length === 0 || states.some(s => typeof s !== "string")) fail("state: expected a string or a list of strings");
  if (states.length > L.states) fail(`state: ${states.length} states; the limit is ${L.states}`);
  states.forEach((s, i) => { if (s.length > L.stateChars) fail(`state[${i}]: ${s.length} characters; the limit is ${L.stateChars}`); });

  if (!Array.isArray(req.questions) || req.questions.length === 0) fail("questions: expected a list with at least one question");
  const questions: Record<string, unknown> = {};
  for (const q of req.questions) {
    if (!q || typeof q.key !== "string" || q.key === "") fail("questions: each question needs a key");
    if (has(questions, q.key)) fail(`questions: the key ${JSON.stringify(q.key)} appears twice`);
    if (typeof q.ask !== "string" || q.ask === "") fail(`questions.${q.key}: ask is required`);
    if (q.kind === "noul") {
      questions[q.key] = { type: "noul", instructions: q.ask, ...(q.true !== undefined || q.false !== undefined ? { criteria: { true: q.true ?? "", false: q.false ?? "" } } : {}) };
    } else if (q.kind === "choice") {
      const n = Object.keys(q.options ?? {}).length;
      if (n < 1 || n > 255) fail(`questions.${q.key}: a choice needs 1 to 255 options, got ${n}`);
      questions[q.key] = { type: "choice", instructions: q.ask, criteria: q.options };
    } else if (q.kind === "score") {
      if (!Array.isArray(q.levels) || q.levels.length < 1 || q.levels.length > 10) fail(`questions.${q.key}: a score needs 1 to 10 levels`);
      questions[q.key] = { type: "score", instructions: q.ask, criteria: q.levels };
    } else fail(`questions.${q.key}: kind must be noul, choice, or score`);
  }

  const body = JSON.stringify({ model: JEV_MODEL, state: typeof req.state === "string" ? req.state : states, questions });
  if (Buffer.byteLength(body) > L.bodyBytes) fail(`the request is ${Buffer.byteLength(body)} bytes; the limit is ${L.bodyBytes}`);

  const t0 = Date.now();
  let res: Response, text: string;
  try {
    res = await tools.fetch(JEV_URL, {
      method: "POST", body, signal: AbortSignal.timeout(L.timeoutMs),
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${key}` },
    });
    text = await res.text();
  } catch (e) {
    const name = (e as Error)?.name;
    return fail(name === "TimeoutError" || name === "AbortError" ? `TypeSafe did not answer within ${L.timeoutMs / 1000} s` : `the call to TypeSafe failed (${name ?? "error"})`);
  }
  if (res.status === 401) fail("TypeSafe rejected the key");
  if (res.status < 200 || res.status > 299) fail(`TypeSafe answered HTTP ${res.status}`);
  if (text === "") fail("TypeSafe sent an empty reply");
  if (text.length > L.replyChars) fail(`the reply is larger than ${L.replyChars / 1024} KiB`);
  let reply: any;
  try { reply = JSON.parse(text); } catch { return fail("the reply is not JSON"); }

  const isObj = (v: unknown): v is Record<string, unknown> => kind(v) === "object";
  const only = (o: Record<string, unknown>, allowed: string[], where: string) => {
    for (const k of Object.keys(o)) if (!allowed.includes(k)) fail(`${where}: unexpected field ${JSON.stringify(k)}`);
  };
  if (!isObj(reply)) fail("the reply is not an object");
  only(reply, ["model", "answers", "usage"], "reply");
  if (reply.model !== JEV_MODEL) fail(`the reply is from model ${got(reply.model)}, not ${JEV_MODEL}`);
  if (!isObj(reply.answers)) fail("the reply has no answers");
  if (!isObj(reply.usage) || typeof reply.usage.input_tokens !== "number" || !isFinite(reply.usage.input_tokens) || reply.usage.input_tokens < 0) fail("the reply has no valid usage.input_tokens");
  const tokens = reply.usage.input_tokens as number;
  const cost = tokens * JEV_USD_PER_INPUT_TOKEN;

  const answers: JevAnswers = {};
  const given = reply.answers as Record<string, unknown>;
  for (const k of Object.keys(given)) if (!has(questions, k)) fail(`the reply answers ${JSON.stringify(k)}, which was not asked`);
  for (const q of req.questions) {
    const a = given[q.key];
    if (!isObj(a)) fail(`no answer for ${JSON.stringify(q.key)}`);
    const A = a as Record<string, unknown>;
    if (A.type !== q.kind) fail(`${q.key}: expected a ${q.kind} answer, got type ${got(A.type)}`);
    if (q.kind === "noul") {
      only(A, ["type", "noul"], q.key);
      const v = A.noul;
      if (typeof v !== "number" || !isFinite(v) || v < 0 || v > 1) fail(`${q.key}: a noul must be a number from 0 to 1, got ${got(v)}`);
      answers[q.key] = v as number;
    } else if (q.kind === "choice") {
      only(A, ["type", "choice", "confidence", "probabilities"], q.key);
      const v = A.choice;
      if (typeof v !== "string" || !has(q.options, v)) fail(`${q.key}: the choice ${got(v)} is not one of the options`);
      answers[q.key] = v as string;
    } else {
      only(A, ["type", "score", "confidence", "legend", "probabilities"], q.key);
      const v = A.score;
      if (typeof v !== "number" || !isFinite(v) || v < 0 || v > q.levels.length - 1) fail(`${q.key}: a score must be a number from 0 to ${q.levels.length - 1}, got ${got(v)}`);
      answers[q.key] = v as number;
    }
  }
  tools.log(`jev: model ${JEV_MODEL}, reply model ${reply.model}, ${states.length} states, ${tokens} input tokens, cost $${cost.toFixed(6)}, ${Date.now() - t0} ms`);
  return { answers, cost };
}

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
