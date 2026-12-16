// Tests app-token.sh against a local server that plays GitHub's API.
import { test as nodeTest } from "node:test";
import assert from "node:assert/strict";
import { execFile, execFileSync } from "node:child_process";
import { createServer, type IncomingMessage } from "node:http";
import { generateKeyPairSync, createVerify } from "node:crypto";
import { mkdtempSync, writeFileSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { AddressInfo } from "node:net";

// Every test starts a server on 127.0.0.1. The sandbox of a run refuses to listen, so with
// CUE_TEST_SANDBOX set each test skips and says why. CI never sets it.
const skip = process.env.CUE_TEST_SANDBOX ? "CUE_TEST_SANDBOX is set: the sandbox of a run refuses to listen on 127.0.0.1" : false;
const test = (name: string, fn: () => Promise<void>) => nodeTest(name, { skip }, fn);

const script = join(import.meta.dirname, "app-token.sh");
const { privateKey, publicKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
const dir = mkdtempSync(join(tmpdir(), "app-token-"));
const keyFile = join(dir, "key.pem");
// GitHub hands out PKCS#1 keys ("BEGIN RSA PRIVATE KEY").
writeFileSync(keyFile, privateKey.export({ type: "pkcs1", format: "pem" }));
chmodSync(keyFile, 0o600);

type Seen = { method: string; url: string; auth: string; body: string };
type Reply = (s: Seen) => [number, unknown];

async function run(reply: Reply, env: Record<string, string> = {}, args = ["42", "owner/repo"]) {
  const seen: Seen[] = [];
  const server = createServer((req: IncomingMessage, res) => {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const s = { method: req.method!, url: req.url!, auth: String(req.headers.authorization ?? ""), body };
      seen.push(s);
      const [code, data] = reply(s);
      res.writeHead(code, { "content-type": "application/json" }).end(JSON.stringify(data));
    });
  });
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const port = (server.address() as AddressInfo).port;
  try {
    return await new Promise<{ code: number; stdout: string; stderr: string; seen: Seen[] }>((resolve) => {
      execFile(
        "/bin/sh",
        [script, ...args],
        {
          env: {
            PATH: "/usr/bin:/bin",
            GITHUB_API: `http://127.0.0.1:${port}`,
            CUE_APP_KEY_FILE: keyFile,
            ...env,
          },
          timeout: 10_000,
        },
        (err, stdout, stderr) => resolve({ code: err ? Number(err.code ?? 1) : 0, stdout, stderr, seen }),
      );
    });
  } finally {
    server.close();
  }
}

const github: Reply = (s) => {
  if (s.method === "GET" && s.url === "/repos/owner/repo/installation") return [200, { id: 777 }];
  if (s.method === "POST" && s.url === "/app/installations/777/access_tokens") return [201, { token: "ghs_test" }];
  return [404, { message: "Not Found" }];
};

function b64url(s: string) {
  return Buffer.from(s, "base64url");
}

test("prints the installation token", async () => {
  const r = await run(github);
  assert.equal(r.code, 0, r.stderr);
  assert.equal(r.stdout, "ghs_test\n");
  assert.equal(r.stderr, "");
  assert.deepEqual(
    r.seen.map((s) => `${s.method} ${s.url}`),
    ["GET /repos/owner/repo/installation", "POST /app/installations/777/access_tokens"],
  );
});

test("signs a JWT that GitHub accepts", async () => {
  const r = await run(github);
  const auth = r.seen[0].auth;
  assert.match(auth, /^Bearer [\w-]+\.[\w-]+\.[\w-]+$/);
  const [h, p, sig] = auth.slice(7).split(".");
  assert.deepEqual(JSON.parse(b64url(h).toString()), { alg: "RS256", typ: "JWT" });
  const claims = JSON.parse(b64url(p).toString());
  assert.equal(claims.iss, "42");
  const now = Math.floor(Date.now() / 1000);
  assert.ok(claims.iat <= now && claims.iat >= now - 120, `iat ${claims.iat}`);
  assert.ok(claims.exp - claims.iat <= 600, "GitHub refuses a JWT that lasts more than 10 minutes");
  assert.ok(claims.exp > now);
  const v = createVerify("RSA-SHA256");
  v.update(`${h}.${p}`);
  assert.ok(v.verify(publicKey, b64url(sig)), "the signature does not verify");
});

test("keeps the JWT out of the argument list of every process", async () => {
  // The server reads the process table while curl waits for the answer.
  let ps = "";
  const r = await run((s) => {
    if (!ps) ps = execFileSync("ps", ["-A", "-ww", "-o", "args="], { encoding: "utf8" });
    return github(s);
  });
  assert.equal(r.code, 0, r.stderr);
  assert.match(ps, /\/repos\/owner\/repo\/installation/, "the process table did not show curl");
  const sig = r.seen[0].auth.split(".")[2];
  assert.ok(sig && sig.length > 20, `no JWT in ${r.seen[0].auth}`);
  assert.ok(!ps.includes(sig), "the JWT is in an argument list");
});

test("asks for one repository and only the permissions the jobs need", async () => {
  const r = await run(github);
  assert.deepEqual(JSON.parse(r.seen[1].body), {
    repositories: ["repo"],
    permissions: { contents: "write", pull_requests: "write", checks: "read", actions: "read", metadata: "read" },
  });
  // The jobs set by name is the same.
  const j = await run(github, {}, ["42", "owner/repo", "svc", "jobs"]);
  assert.equal(j.stdout, "ghs_test\n");
  assert.deepEqual(JSON.parse(j.seen[1].body), JSON.parse(r.seen[1].body));
});

test("the review set asks for pull requests write and metadata read, and nothing else", async () => {
  const r = await run(github, {}, ["42", "owner/repo", "svc", "review"]);
  assert.equal(r.code, 0, r.stderr);
  assert.equal(r.stdout, "ghs_test\n");
  assert.deepEqual(JSON.parse(r.seen[1].body), {
    repositories: ["repo"],
    permissions: { pull_requests: "write", metadata: "read" },
  });
});

test("fails with GitHub's message and prints no token", async () => {
  const r = await run(() => [404, { message: "Not Found" }]);
  assert.notEqual(r.code, 0);
  assert.equal(r.stdout, "");
  assert.match(r.stderr, /GET \/repos\/owner\/repo\/installation: HTTP 404: Not Found/);
});

test("fails when GitHub refuses the token request", async () => {
  const r = await run((s) => (s.method === "GET" ? [200, { id: 777 }] : [422, { message: "permissions not granted" }]));
  assert.notEqual(r.code, 0);
  assert.equal(r.stdout, "");
  assert.match(r.stderr, /HTTP 422: permissions not granted/);
});

test("refuses an installation id that is not a number", async () => {
  const r = await run((s) => (s.method === "GET" ? [200, { id: "7/../x" }] : [201, { token: "ghs_test" }]));
  assert.notEqual(r.code, 0);
  assert.equal(r.stdout, "");
  assert.equal(r.seen.length, 1);
});

test("refuses a value that is not a private key", async () => {
  const bad = join(dir, "bad.pem");
  writeFileSync(bad, "not a key");
  const r = await run(github, { CUE_APP_KEY_FILE: bad });
  assert.notEqual(r.code, 0);
  assert.equal(r.seen.length, 0);
  assert.match(r.stderr, /not a base64 private key/);
});

test("fails when no server answers", async () => {
  const r = await run(github, { GITHUB_API: "http://127.0.0.1:1" });
  assert.notEqual(r.code, 0);
  assert.equal(r.stdout, "");
  assert.match(r.stderr, /no answer from GitHub/);
});

test("refuses bad arguments before it calls GitHub", async () => {
  const bad: string[][] = [
    [],
    ["42"],
    ["42", "owner/repo", "svc", "extra"],
    ["42", "owner/repo", "svc", "Review"],
    ["42", "owner/repo", "svc", "review", "extra"],
    ["4x2", "owner/repo"],
    ["", "owner/repo"],
    ["42", "repo"],
    ["42", "owner/repo/x"],
    ["42", "/repo"],
    ["42", "owner/"],
    ["42", "../repo"],
    ["42", "owner/.."],
    ["42", "./repo"],
    ["42", 'owner/re"po'],
    ["42", "owner/re po"],
    ["42", "owner/repo?x=1"],
  ];
  for (const args of bad) {
    const r = await run(github, {}, args);
    assert.notEqual(r.code, 0, JSON.stringify(args));
    assert.equal(r.stdout, "", JSON.stringify(args));
    assert.equal(r.seen.length, 0, JSON.stringify(args));
    assert.match(r.stderr, /^app-token: /, JSON.stringify(args));
  }
});

test("takes a repository name with dots, dashes, and underscores", async () => {
  const r = await run((s) => (s.method === "GET" ? [200, { id: 7 }] : [201, { token: "ghs_x" }]), {}, ["42", "my-org/my_repo.go"]);
  assert.equal(r.code, 0, r.stderr);
  assert.equal(r.seen[0].url, "/repos/my-org/my_repo.go/installation");
  assert.deepEqual(JSON.parse(r.seen[1].body).repositories, ["my_repo.go"]);
});
