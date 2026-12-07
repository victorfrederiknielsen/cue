// cue gate runner, protocol version 2. cue runs: node .cue/run.ts <gate file> [--describe]
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";
import { serve } from "./gate.ts";

const file = process.argv[2];
if (!file) { process.stderr.write("usage: node .cue/run.ts <gate file> [--describe]\n"); process.exit(2); }
const mod = await import(pathToFileURL(resolve(file)).href);
if (!mod.default?.types) { process.stderr.write(`${file}: the default export is not a gate(...)\n`); process.exit(2); }
await serve(mod.default);
