// cue gate runner, protocol version 2. cue runs: node .cue/run.ts <gate file> [--describe]
// cue job render runs: node run.ts <job source> --render
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";
import * as nodeModule from "node:module";

const file = process.argv[2];
if (!file) { process.stderr.write("usage: node .cue/run.ts <gate file> [--describe | --render]\n"); process.exit(2); }

if (process.argv.includes("--render")) {
  await render(file);
} else {
  const { serve } = await import("./gate.ts");
  const mod = await import(pathToFileURL(resolve(file)).href);
  if (!mod.default?.types) { process.stderr.write(`${file}: the default export is not a gate(...)\n`); process.exit(2); }
  await serve(mod.default);
}

// render imports a job source and prints its default export as one line of JSON. It
// prints each module that the import loaded as a stderr line "cue-render-module <path>".
// The clock, the random numbers, the user, the host name, and the network are stubbed: two
// renders of one source must print the same line. The pass number in CUE_RENDER_PASS gives
// each render its own clock, seed, user, and host name, so a source that depends on one of
// them prints another line on the next pass. cue sets HOME, USER, and LOGNAME for each pass.
async function render(source: string) {
  const pass = Number(process.env.CUE_RENDER_PASS ?? "0") || 0;
  const RealDate = Date;
  // Each pass moves the clock by 400 days, 5 hours, 7 minutes, 11 seconds, and 13 ms, so
  // that the year, the month, the day, the weekday, and each smaller part change.
  const epoch = 1_000_000_000_000 + pass * (400 * 86_400_000 + 5 * 3_600_000 + 7 * 60_000 + 11_000 + 13);
  class StubDate extends RealDate {
    constructor(...args: any[]) { super(...(args.length ? (args as [any]) : [epoch])); }
    static now() { return epoch; }
  }
  globalThis.Date = StubDate as unknown as DateConstructor;
  let seed = 12345 + pass * 7919;
  Math.random = () => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed / 2147483648; };
  const refuse = (what: string) => () => { throw new Error(`${what} is not allowed in a render`); };
  globalThis.fetch = refuse("fetch") as unknown as typeof fetch;
  const net = await import("node:net");
  (net.Socket.prototype as any).connect = refuse("a network connection");
  // DNS lookups and UDP sockets also leave the machine. Replace every function of dns,
  // dns.promises, and dgram, then copy the new values to the named exports of the builtins.
  const dns: any = (await import("node:dns")).default;
  for (const target of [dns, dns.promises]) {
    for (const key of Object.keys(target)) {
      if (typeof target[key] === "function") target[key] = refuse("a DNS lookup");
    }
  }
  const dgram: any = (await import("node:dgram")).default;
  dgram.createSocket = refuse("a UDP socket");
  if (dgram.Socket) for (const m of ["bind", "connect", "send"]) dgram.Socket.prototype[m] = refuse("a UDP socket");
  const os: any = (await import("node:os")).default;
  const user = `cue-render-${pass}`;
  os.userInfo = () => ({ uid: -1, gid: -1, username: user, homedir: process.env.HOME ?? "", shell: null });
  os.hostname = () => user;
  nodeModule.syncBuiltinESMExports();

  const modules = new Set<string>();
  (nodeModule as any).registerHooks?.({
    resolve(specifier: string, context: unknown, next: (s: string, c: unknown) => { url: string }) {
      const r = next(specifier, context);
      if (r.url.startsWith("file:")) modules.add(new URL(r.url).pathname);
      return r;
    },
  });
  const href = pathToFileURL(resolve(source)).href;
  modules.add(new URL(href).pathname);
  // job() in the source reads this symbol to know that it runs in a render. The source imports its own
  // copy of gate.ts, so a module flag would not reach it; a symbol on globalThis does.
  (globalThis as any)[Symbol.for("cue.render")] = { source: resolve(source) };
  let mod: any;
  try {
    mod = await import(href);
  } catch (e) {
    // A job() check error is one line that names the source, the key, and the fix: print it with no stack.
    if ((e as Error)?.constructor?.name === "GateError") {
      process.stderr.write(`${(e as Error).message}\n`);
      process.exit(2);
    }
    throw e;
  }
  const job = mod.default;
  if (job === null || typeof job !== "object" || Array.isArray(job)) {
    process.stderr.write(`${source}: the default export must be an object\n`);
    process.exit(2);
  }
  const text = JSON.stringify(job);
  if (text === undefined) { process.stderr.write(`${source}: the default export is not JSON data\n`); process.exit(2); }
  for (const m of modules) process.stderr.write(`cue-render-module ${m}\n`);
  process.stdout.write(text + "\n");
}
