// Runs the gate library's ticket-text filter on the cases that initaudit.CleanText passes
// in Go, so both sides strip the same characters.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { cleanText } from "./init-lib.ts";

type Case = { name: string; in: string; max: number; body: boolean; want: string };
const cases: Case[] = JSON.parse(readFileSync("clean.json", "utf8"));

test("cleanText passes every case of clean.json", () => {
  for (const c of cases) assert.equal(cleanText(c.in, c.max, c.body), c.want, c.name);
});

test("cleanText removes a lone surrogate", () => {
  assert.equal(cleanText("a\ud800b", 80, false), "ab");
});
