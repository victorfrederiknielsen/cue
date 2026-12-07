// A cue gate with one item per Linear issue that is assigned to you and has a label.
//
// An item is gone when its issue is closed (completed or canceled), loses the label, or is
// no longer assigned to you. An issue that comes back (the label is added again, or the
// issue is opened again) is reported with reopen.
//
// prepare writes the issue description and its comments to issue.md in the item folder.
//
// Hooks get no cue secrets, so the gate reads the API key from the login keychain:
//   security add-generic-password -s cue-linear -a "$USER" -w <key>
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t, type Sh, type Tools } from "./.cue/gate.ts";

const API = "https://api.linear.app/graphql";

async function apiKey(sh: Sh, service: string): Promise<string> {
  const key = (await sh`security find-generic-password -s ${service} -w`).stdout.trim();
  if (!key) throw new Error(`the keychain item ${service} is empty`);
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
    keychain: t.string().doc("the keychain service that holds the Linear API key"),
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
    issue: t.string().doc("issue.md: the title, the description, and every comment, oldest first"),
    comments: t.integer().doc("the number of comments in issue.md"),
  }),

  async check({ vars, cursor, open, stale, sh, fetch, item }) {
    const key = await apiKey(sh, vars.keychain);
    const found: Issue[] = [];
    for (let after: string | null = null; ;) {
      const d: { viewer: { assignedIssues: Page<Issue> } } = await gql(fetch, key, ASSIGNED, { label: vars.label, after });
      found.push(...d.viewer.assignedIssues.nodes);
      if (!d.viewer.assignedIssues.pageInfo.hasNextPage) break;
      after = d.viewer.assignedIssues.pageInfo.endCursor;
    }

    // The first check has no cursor: reopen nothing, so a done issue does not start again.
    // An item that is still open needs no reopen.
    const seen = new Set(cursor?.seen ?? found.map(i => i.id));
    const isOpen = new Set(open.map(o => o.id));
    const items = found.map(i => item({
      id: `linear:${i.id}`, key: `linear:${i.id}`, title: `${i.identifier}: ${i.title}`,
      reopen: !seen.has(i.id) && !isOpen.has(`linear:${i.id}`),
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

  async prepare({ vars, item, dir, sh, fetch }) {
    const key = await apiKey(sh, vars.keychain);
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
    const file = join(dir, "issue.md");
    await writeFile(file, md);
    return { issue: file, comments: comments.length };
  },
});
