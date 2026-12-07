// Written by cue init (recipe pr-link). It reads the PRs that merge into the branch on
// GitHub, with the GH_READ token, and reports each one that closes no issue, or whose
// issue stays open. The run gets only cleaned text: no token and no network.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { cleanText, github, MAX_BODY, MAX_TITLE } from "./init-lib.ts";

// The most open issues that a run gets to match a PR against.
const MAX_ISSUES = 200;

const QUERY = `query($owner: String!, $name: String!, $base: String!) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: MERGED, baseRefName: $base, first: 50, orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes {
        number title mergedAt
        mergeCommit { oid }
        closingIssuesReferences(first: 10) { nodes { number state repository { nameWithOwner } } }
      }
    }
  }
}`;

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads; this gate reads GitHub instead"),
    repo: t.string().doc("the origin on github.com, owner/name; cue sets it from the origin remote"),
    branch: t.string().doc("the default branch, which PRs merge into"),
    unit: t.string().doc("the unit: repo"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ since: t.string().doc("the merge time of the newest PR that the gate read") }),
  data: t.object({
    number: t.integer().doc("the PR number"),
    title: t.string().doc("the PR title, cleaned and cut at 80 characters"),
    merged_at: t.string().doc("when the PR merged"),
    open: t.array(t.integer()).doc("the issues that the PR closes and that are still open; empty when it closes none"),
  }),
  prepared: t.object({
    pr: t.file().doc("the PR's title and body, cleaned and cut at 4000 characters"),
    issues: t.file().doc("the open issues, one per line: #number and the cleaned title"),
  }),
}).hooks({
  async check({ vars, cursor, fetch, env, item, now }) {
    const [owner, name] = vars.repo.split("/");
    const out = await github(fetch, env, vars.repo, "graphql", { query: QUERY, variables: { owner, name, base: vars.branch } });
    const prs: any[] = out.data?.repository?.pullRequests?.nodes ?? [];
    // GitHub writes times without milliseconds; the cursor does too, so the two compare as text.
    if (!cursor) return { cursor: { since: now.toISOString().replace(/\.\d{3}Z$/, "Z") }, summary: "starts now" };
    let since = cursor.since;
    const items = [];
    for (const pr of prs) {
      if (typeof pr.mergedAt !== "string" || pr.mergedAt <= cursor.since || !Number.isInteger(pr.number)) continue;
      if (pr.mergedAt > since) since = pr.mergedAt;
      const refs = (pr.closingIssuesReferences?.nodes ?? []).filter((i: any) => i.repository?.nameWithOwner === vars.repo && Number.isInteger(i.number));
      const open = refs.filter((i: any) => i.state === "OPEN").map((i: any) => i.number as number);
      if (refs.length > 0 && open.length === 0) continue;
      const oid = typeof pr.mergeCommit?.oid === "string" ? pr.mergeCommit.oid.slice(0, 12) : "unknown";
      const title = cleanText(String(pr.title ?? ""), MAX_TITLE, false);
      items.push(item({ id: `pr:${pr.number}@${oid}`, key: `pr:${pr.number}`, title: `#${pr.number} ${title}`,
        data: { number: pr.number, title, merged_at: pr.mergedAt, open } }));
    }
    return { items, cursor: { since }, summary: `${items.length} to link` };
  },

  async prepare({ vars, item, dir, fetch, env }) {
    const pr = await github(fetch, env, vars.repo, `pulls/${item.data.number}`);
    const body = `#${item.data.number} ${cleanText(String(pr.title ?? ""), MAX_TITLE, false)}\n\n${cleanText(String(pr.body ?? ""), MAX_BODY, true)}\n`;
    await writeFile(join(dir, "pr.md"), body);
    await writeFile(join(dir, "issues.txt"), (await openIssues(fetch, env, vars.repo)).join("\n") + "\n");
    return { pr: "pr.md", issues: "issues.txt" };
  },
});

// openIssues lists the repository's open issues, without PRs, as "#number title".
async function openIssues(fetch: typeof globalThis.fetch, env: Record<string, string>, repo: string): Promise<string[]> {
  const out: string[] = [];
  for (let page = 1; page <= 2 && out.length < MAX_ISSUES; page++) {
    const list: any[] = await github(fetch, env, repo, `issues?state=open&per_page=100&page=${page}`);
    for (const i of list) {
      if (i.pull_request || !Number.isInteger(i.number)) continue;
      out.push(`#${i.number} ${cleanText(String(i.title ?? ""), MAX_TITLE, false)}`);
    }
    if (list.length < 100) break;
  }
  return out.slice(0, MAX_ISSUES);
}
