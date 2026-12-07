// Written by cue init (recipe issue-intake). It reads the issues that open on GitHub, with
// the GH_READ token, and gives each run one new issue and the other open issues. The run
// gets only cleaned text: no token and no network.
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { gate, t } from "./.cue/gate.ts";
import { cleanText, github, MAX_BODY, MAX_TITLE } from "./init-lib.ts";

// The most open issues that a run gets to find a duplicate among.
const MAX_ISSUES = 200;

export default gate({
  vars: t.object({
    src: t.string().doc("the git folder that cue reads; this gate reads GitHub instead"),
    repo: t.string().doc("the origin on github.com, owner/name; cue sets it from the origin remote"),
    unit: t.string().doc("the unit: repo"),
    marks: t.string().doc("the deploy marks file of the repository"),
  }),
  cursor: t.object({ after: t.integer().doc("the highest issue number that the gate read") }),
  data: t.object({
    number: t.integer().doc("the issue number"),
    title: t.string().doc("the issue title, cleaned and cut at 80 characters"),
  }),
  prepared: t.object({
    issue: t.file().doc("the issue's title and body, cleaned and cut at 4000 characters"),
    issues: t.file().doc("the other open issues, one per line: #number and the cleaned title"),
  }),
}).hooks({
  async check({ vars, cursor, fetch, env, item }) {
    const list: any[] = await github(fetch, env, vars.repo, "issues?state=all&sort=created&direction=desc&per_page=50");
    const issues = list.filter(i => !i.pull_request && Number.isInteger(i.number));
    const top = Math.max(cursor?.after ?? 0, ...issues.map(i => i.number as number));
    if (!cursor) return { cursor: { after: top }, summary: `starts after #${top}` };
    const items = issues
      .filter(i => i.number > cursor.after && i.state === "open")
      .sort((a, b) => a.number - b.number)
      .map(i => {
        const title = cleanText(String(i.title ?? ""), MAX_TITLE, false);
        return item({ id: `issue:${i.number}`, key: `issue:${i.number}`, title: `#${i.number} ${title}`, data: { number: i.number, title } });
      });
    return { items, cursor: { after: top }, summary: `${items.length} new` };
  },

  async prepare({ vars, item, dir, fetch, env }) {
    const i = await github(fetch, env, vars.repo, `issues/${item.data.number}`);
    const body = `#${item.data.number} ${cleanText(String(i.title ?? ""), MAX_TITLE, false)}\n\n${cleanText(String(i.body ?? ""), MAX_BODY, true)}\n`;
    await writeFile(join(dir, "issue.md"), body);
    const others: string[] = [];
    for (let page = 1; page <= 2 && others.length < MAX_ISSUES; page++) {
      const list: any[] = await github(fetch, env, vars.repo, `issues?state=open&per_page=100&page=${page}`);
      for (const o of list) {
        if (o.pull_request || !Number.isInteger(o.number) || o.number === item.data.number) continue;
        others.push(`#${o.number} ${cleanText(String(o.title ?? ""), MAX_TITLE, false)}`);
      }
      if (list.length < 100) break;
    }
    await writeFile(join(dir, "issues.txt"), others.slice(0, MAX_ISSUES).join("\n") + "\n");
    return { issue: "issue.md", issues: "issues.txt" };
  },
});
