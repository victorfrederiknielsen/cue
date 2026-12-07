// A cue gate with one item per Linear issue that is assigned to you and has a label.
//
// An item is gone when its issue is closed (completed or canceled), loses the label, or is
// no longer assigned to you. An issue that comes back (the label is added again, or the
// issue is opened again) is reported with reopen.
//
// prepare writes the issue description and its comments to issue.md in the item folder.
//
// The job file gives the hooks the API key: gate.env: [LINEAR_API_KEY].
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t, type Tools } from "./.cue/gate.ts";

const API = "https://api.linear.app/graphql";

function apiKey(): string {
  const key = process.env.LINEAR_API_KEY;
  if (!key) throw new Error("LINEAR_API_KEY is not set; add it to gate.env in the job file");
  return key;
}

async function gql<T>(f: Tools["fetch"], key: string, query: string, variables: object): Promise<T> {
  const res = await f(API, { method: "POST", headers: { "Content-Type": "application/json", Authorization: key },
                             body: JSON.stringify({ query, variables }) });
  const body = await res.json().catch(() => null) as { data?: T; errors?: { message: string }[] } | null;
  if (!res.ok || !body?.data || body.errors?.length)
    throw new Error(`linear: HTTP ${res.status}: ${body?.errors?.map(e => e.message).join("; ") ?? "no JSON"}`);
  return body.data;
}

type Page<N> = { nodes: N[]; pageInfo: { hasNextPage: boolean; endCursor: string | null } };
type Issue = { id: string; identifier: string; title: string; url: string; state: { name: string }; team: { key: string } };

const ASSIGNED = `query($label: String!, $after: String) {
  viewer { assignedIssues(first: 100, after: $after, filter: {
      labels: { some: { name: { eqIgnoreCase: $label } } },
      state: { type: { nin: ["completed", "canceled"] } } }) {
    nodes { id identifier title url state { name } team { key } }
    pageInfo { hasNextPage endCursor } } } }`;

const DETAIL = `query($id: String!, $after: String) {
  issue(id: $id) { identifier title url description
    comments(first: 100, after: $after) {
      nodes { body createdAt user { name } }
      pageInfo { hasNextPage endCursor } } } }`;

export default gate({
  vars: t.object({
    label: t.string().doc("the label that marks an issue for the agent, for example agent"),
  }),
  cursor: t.object({ seen: t.array(t.string()).doc("the Linear issue IDs that the last check found") }),
  data: t.object({
    issue_id: t.string().doc("the Linear issue ID (a UUID)"),
    identifier: t.string().doc("the issue key, for example ENG-123; it changes when the issue moves team"),
    url: t.string().doc("the issue URL"),
    team: t.string().doc("the team key"),
    state: t.string().doc("the workflow state when the gate found the issue"),
  }),
  prepared: t.object({
    issue: t.file().doc("the title, the description, and every comment, oldest first, as Markdown"),
    comments: t.integer().doc("the number of comments in issue.md"),
  }),
}).hooks({
  async check({ vars, cursor, open, stale, fetch, item }) {
    const key = apiKey();
    const found: Issue[] = [];
    for (let after: string | null = null; ;) {
      const d: { viewer: { assignedIssues: Page<Issue> } } = await gql(fetch, key, ASSIGNED, { label: vars.label, after });
      found.push(...d.viewer.assignedIssues.nodes);
      if (!d.viewer.assignedIssues.pageInfo.hasNextPage) break;
      after = d.viewer.assignedIssues.pageInfo.endCursor;
    }

    // An issue that the last check did not find has come back: reopen it. cue ignores
    // reopen on an open item. The first check has no cursor: reopen nothing.
    const seen = new Set(cursor?.seen ?? found.map(i => i.id));
    const items = found.map(i => item({
      id: `linear:${i.id}`, key: `linear:${i.id}`, title: `${i.identifier}: ${i.title}`,
      reopen: !seen.has(i.id),
      data: { issue_id: i.id, identifier: i.identifier, url: i.url, team: i.team.key, state: i.state.name },
    }));
    // An open item whose issue the query no longer finds is gone. A stale item is judged by its ID.
    const live = new Set(items.map(i => i.id));
    const gone = [...open, ...stale].map(o => o.id).filter(id => !live.has(id));
    const back = items.filter(i => i.reopen).length;
    return {
      items, gone, cursor: { seen: found.map(i => i.id) },
      summary: `${found.length} with ${vars.label}` + (back ? `; ${back} back` : "") + (gone.length ? `; ${gone.length} gone` : ""),
    };
  },

  async prepare({ item, dir, fetch }) {
    const key = apiKey();
    type Detail = { issue: { identifier: string; title: string; url: string; description: string | null;
                             comments: Page<{ body: string; createdAt: string; user: { name: string } | null }> } | null };
    let head: NonNullable<Detail["issue"]> | null = null;
    const comments: { body: string; createdAt: string; user: { name: string } | null }[] = [];
    for (let after: string | null = null; ;) {
      const d: Detail = await gql(fetch, key, DETAIL, { id: item.data.issue_id, after });
      if (!d.issue) throw new Error(`linear: issue ${item.data.identifier} not found`);
      head ??= d.issue;
      comments.push(...d.issue.comments.nodes);
      if (!d.issue.comments.pageInfo.hasNextPage) break;
      after = d.issue.comments.pageInfo.endCursor;
    }
    comments.sort((a, b) => a.createdAt.localeCompare(b.createdAt));
    const md = [
      `# ${head!.identifier}: ${head!.title}`, "", head!.url, "", head!.description?.trim() || "(no description)", "",
      `## Comments (${comments.length})`, "",
      ...comments.flatMap(c => [`### ${c.user?.name ?? "unknown"}, ${c.createdAt}`, "", c.body.trim(), ""]),
    ].join("\n");
    await writeFile(join(dir, "issue.md"), md);
    return { issue: "issue.md", comments: comments.length };
  },
});
