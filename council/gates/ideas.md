# Five ideas for a common gate format

All five share one core, so that the ideas differ only in how a gate is written:

- **Hooks.** The daemon calls a gate for one of three hooks. `check` finds work (today's
  gate). `prepare` sets up one new item outside the sandbox before its first run.
  `ended` runs once after an item reaches a terminal state, to remove what `prepare` made.
- **Declared types.** A gate declares the type of its cursor, of its item data, and of
  its params. The daemon stores the types as JSON Schema, validates every output against
  them, gives them to the skill as a typed document, and shows the fields in the TUI and
  in `cue check`.
- **Open items with data.** `open` carries the data of each open item, not bare IDs.

The `listen-gate` sketches below are cut down to show the shape.

---

## 1. Protocol first: JSON Schema in the job file, any language

The job file holds the types. A gate is any program. `cue gate types --lang ts|go|py`
writes type definitions from the job file.

```yaml
gate:
  command: [listen-gate]
  hooks: [check, prepare, ended]
  types:
    cursor: { since: string, pending: [{ ts: string, repo: string, number: integer }] }
    data:   { kind: { enum: [review, rereview] }, repo: string, number: integer, head_sha: string }
```

stdin: `{"version":2,"hook":"prepare","item":{"id":..., "data":{...}}}`.

- For: no runtime choice; Python gates keep working; the smallest daemon change.
- Against: the types live away from the code; a type shorthand is a new mini-language;
  generated types go stale.

## 2. TypeScript on Node 24, with a schema builder that infers types

A gate is one `.ts` file. Node 24 runs TypeScript without a build (type stripping). cue
ships a small, dependency-free module, `cue:gate`, that it writes next to the gate.

```ts
import { gate, t } from "./.cue/gate.ts";

export default gate({
  cursor: t.object({ since: t.string(), pending: t.array(t.object({ ts: t.string(), url: t.string() })) }),
  data:   t.object({ kind: t.enum("review", "rereview"), url: t.string(), head_sha: t.string(),
                     worktree: t.string().optional() }),

  async check({ cursor, open, vars, sh }) {          // cursor and open[i].data are typed
    const prs = await findPRs(cursor.since, vars.channel, sh);
    return { items: prs.map(pr => ({ id: `review:${pr.url}`, key: `pr:${pr.url}`, title: pr.title,
                                      data: { kind: "review", url: pr.url, head_sha: pr.head } })),
             cursor: { since: newest(prs), pending: [] } };
  },
  async prepare({ item, dir, sh }) { await sh`git worktree add --detach ${dir}/wt ${item.data.head_sha}`;
                                     return { worktree: `${dir}/wt` }; },   // merged into data
  async ended({ dir, sh }) { await sh`git worktree remove --force ${dir}/wt`; },
});
```

`node gate.ts --describe` prints the JSON Schema. `cue gate test` runs a hook against a
fixture.

- For: types inferred from one declaration; agents write TS well; the user's language;
  Node is common.
- Against: needs Node 24; a schema builder to maintain; no type check without `tsc`.

## 3. Go, with a generic gate kit

A gate is a Go `main` package that imports `cue/gatekit`. cue builds it with `go build` and
caches the binary.

```go
type Cursor struct{ Since string `json:"since"` }
type Data struct {
    Kind    string `json:"kind" enum:"review,rereview"`
    URL     string `json:"url"`
    HeadSHA string `json:"head_sha"`
}
func main() {
    gatekit.Main(gatekit.Gate[Cursor, Data]{
        Check:   func(c *gatekit.Check[Cursor, Data]) error { ...; c.Item(id, title, Data{...}); return nil },
        Prepare: func(p *gatekit.Prepare[Data]) error { ... },
        Ended:   func(e *gatekit.Ended[Data]) error { ... },
    })
}
```

- For: the daemon's language; real static types; one binary; the schema comes from the
  structs by reflection.
- Against: a build step; more ceremony for a 20-line gate; `go` must be installed; the user
  writes TS.

## 4. Starlark inside the daemon

The daemon embeds a Starlark interpreter. A gate is a `.star` file with `check`, `prepare`,
and `ended` functions. The daemon gives it builtins (`gh`, `git`, `http`, `slack`) that it
checks against the job policy, so a gate does no I/O of its own.

```python
def check(ctx):
    for pr in gh.search_prs(repo = ctx.vars.repos, review_requested = ctx.vars.github_user):
        ctx.item(id = "review:" + pr.url, key = "pr:" + pr.url, title = pr.title,
                 data = {"kind": "review", "url": pr.url, "head_sha": pr.head_sha})
```

- For: no runtime to install; the daemon controls every effect; deterministic; easy to
  test inside the daemon.
- Against: dynamic types only (the types come from a YAML schema, as in idea 1); a new
  dependency; every external service needs a builtin; agents know Starlark less well.

## 5. Declarative sources and CEL expressions

The job file names a source, and typed CEL expressions turn its records into items. A
`command` gate stays as the escape hatch.

```yaml
gate:
  source: github.search_prs
  with: { query: "review-requested:{github_user} is:open" }
  item:
    id:    '"review:" + r.url'
    key:   '"pr:" + r.repo + "#" + string(r.number)'
    title: 'r.title'
    data:  '{"kind": "review", "url": r.url, "head_sha": r.head_sha}'
  prepare: { worktree: { repo: 'item.data.repo', ref: 'item.data.head_sha' } }
```

- For: the shortest gates; CEL is typed and type-checked against the source's schema;
  safe; easy to show.
- Against: only the sources that cue builds; `listen-gate` (Slack plus GitHub state
  across checks) does not fit and falls back to a command; a new dependency (cel-go).
