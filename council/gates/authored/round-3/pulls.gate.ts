// A cue gate with one item per open PR against main, in vars.repos, with the label
// needs-agent. GitHub sends pull_request deliveries; an hourly sweep catches missed ones.
//
//   trigger: { every: 1h, webhook: { secret: github-hook, signature: github, events: [pull_request] } }
//
// An item is gone when its PR is closed or loses the label. A PR that gets the label again,
// or opens again, is reported with reopen. prepare writes the PR diff to diff.patch.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";

const LABEL = "needs-agent";
const BASE = "main";

/** The pull_request fields that the gate reads, from a delivery or from gh pr list. */
type PR = { number: number; title: string; url: string; state: string; base: string; labels: string[]; author: string };
type Hook = { action: string; label?: { name: string };
              pull_request: { number: number; title: string; html_url: string; state: string; base: { ref: string };
                              labels: { name: string }[]; user: { login: string } };
              repository: { full_name: string } };
type Listed = { number: number; title: string; url: string; state: string; baseRefName: string;
                labels: { name: string }[]; author: { login: string } };

const wanted = (p: PR) => p.state.toLowerCase() === "open" && p.base === BASE && p.labels.includes(LABEL);
const idOf = (repo: string, n: number) => `pr:${repo}#${n}`;

export default gate({
  vars: t.object({ repos: t.array(t.string()).doc("owner/name of each repo to watch") }),
  data: t.object({
    repo: t.string().doc("owner/name"),
    number: t.integer().doc("the PR number"),
    url: t.string().doc("the PR URL"),
    author: t.string().doc("the PR author's GitHub login"),
  }),
  prepared: t.object({
    head_sha: t.string().doc("the head commit when prepare ran; the diff is of this commit"),
    diff: t.file().doc("the PR diff against main"),
  }),
}).hooks({
  async check({ vars, open, stale, trigger, sh, item }) {
    const repos = new Map(vars.repos.map(r => [r.toLowerCase(), r]));
    const seen = new Map<string, { repo: string; pr: PR; back: boolean }>();

    // Deliveries come oldest first, so a later one for the same PR wins.
    for (const e of trigger.events ?? []) {
      if (e.event !== "pull_request") continue;
      const h = e.payload as Hook;
      const repo = repos.get(h.repository?.full_name?.toLowerCase() ?? "");
      if (!repo || !h.pull_request) continue;
      const p = h.pull_request;
      const back = h.action === "reopened" || (h.action === "labeled" && h.label?.name === LABEL);
      seen.set(idOf(repo, p.number), { repo, back, pr: { number: p.number, title: p.title, url: p.html_url, state: p.state,
        base: p.base.ref, labels: p.labels.map(l => l.name), author: p.user.login } });
    }

    // The sweep lists every open PR with the label; an open item that it does not list is gone.
    const sweep = trigger.kind !== "webhook";
    if (sweep)
      for (const repo of vars.repos) {
        const list = (await sh`gh pr list -R ${repo} --base ${BASE} --label ${LABEL} --state open --limit 200 --json number,title,url,state,baseRefName,labels,author`).json<Listed[]>();
        for (const p of list) {
          const id = idOf(repo, p.number);
          if (seen.has(id)) continue;   // a delivery in this check is newer
          seen.set(id, { repo, back: false, pr: { number: p.number, title: p.title, url: p.url, state: p.state,
            base: p.baseRefName, labels: p.labels.map(l => l.name), author: p.author.login } });
        }
      }

    const items = [];
    for (const [id, { repo, pr, back }] of seen)
      if (wanted(pr))
        items.push(item({ id, key: id, title: `${repo.split("/")[1]}#${pr.number}: ${pr.title}`, ...(back ? { reopen: true } : {}),
                          data: { repo, number: pr.number, url: pr.url, author: pr.author } }));
    const live = new Set(items.map(i => i.id));
    const gone = [...open, ...stale].map(o => o.id).filter(id => !live.has(id) && (sweep || seen.has(id)));
    return { items, gone, summary: `${items.length} with ${LABEL}` + (gone.length ? `; ${gone.length} gone` : "") };
  },

  async prepare({ item, dir, sh }) {
    const { url } = item.data;
    const head = (await sh`gh pr view ${url} --json headRefOid`).json<{ headRefOid: string }>().headRefOid;
    await writeFile(join(dir, "diff.patch"), (await sh`gh pr diff ${url}`).stdout);
    return { head_sha: head, diff: "diff.patch" };
  },
});
