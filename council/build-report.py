#!/usr/bin/env python3
"""Builds council/report.html from council/reports and council/shots."""
import html, json, os, re, sys

ROOT = os.path.dirname(os.path.abspath(__file__))
PEOPLE = [("mara", "Mara", "Information architect"), ("theo", "Theo", "Terminal typographer"), ("ines", "Ines", "Colour and iconography")]
KEY_SHOTS = ["00-start", "01-jobs-first-open", "02-jobs-review-prs-selected", "04-job-items", "06-run-detail", "07-jobs-invalid-selected",
             "09-inbox", "12-reply-form", "14-inbox-filtered", "15-delete-form", "17-jobs-narrow-80x24", "18b-inbox-narrow-80x24", "20-after-reply"]


def read(p):
    try:
        with open(p) as f:
            return f.read()
    except OSError:
        return None


def rounds():
    out = []
    for n in range(1, 6):
        d = os.path.join(ROOT, "reports", f"round-{n}")
        if not os.path.isdir(d):
            continue
        r = {"n": n, "people": {}, "changes": read(os.path.join(d, "changes.md"))}
        for key, _, _ in PEOPLE:
            t = read(os.path.join(d, key + ".md"))
            if t:
                m = re.search(r"SCORE:\s*(\d+(?:\.\d+)?)", t)
                r["people"][key] = {"score": float(m.group(1)) if m else None, "text": t}
        out.append(r)
    return out


def shots():
    """{shot name: {round: html}} for every shot captured in any round."""
    out = {}
    d = os.path.join(ROOT, "shots")
    for rd in sorted(os.listdir(d)):
        m = re.match(r"round-(\d+)$", rd)
        if not m:
            continue
        n = int(m.group(1))
        for f in sorted(os.listdir(os.path.join(d, rd))):
            if f.endswith(".html"):
                out.setdefault(f[:-5], {})[n] = read(os.path.join(d, rd, f))
    return out


def text_html(t):
    """A report as paragraphs; numbered findings become a list; ```blocks``` stay monospace."""
    t = t.strip()
    parts, out = re.split(r"```\w*\n?", t), []
    for i, p in enumerate(parts):
        if i % 2:
            out.append(f'<pre class="mock">{html.escape(p.rstrip())}</pre>')
            continue
        for para in re.split(r"\n\s*\n", p.strip()):
            if not para.strip():
                continue
            lines = [l for l in para.split("\n")]
            items = [re.sub(r"^\s*(?:\d+[.)]|[-*])\s+", "", l) for l in lines]
            is_list = all(re.match(r"^\s*(?:\d+[.)]|[-*])\s+", l) or l.startswith("   ") for l in lines) and len(lines) > 1
            esc = lambda s: re.sub(r"\*\*(.+?)\*\*", r"<strong>\1</strong>", re.sub(r"`([^`]+)`", r"<code>\1</code>", html.escape(s)))
            if is_list:
                out.append("<ul>" + "".join(f"<li>{esc(x)}</li>" for x in items) + "</ul>")
            else:
                out.append("<p>" + "<br>".join(esc(l) for l in lines) + "</p>")
    return "\n".join(out)


def score_cell(v):
    return "—" if v is None else (f"{v:.0f}" if v == int(v) else f"{v}")


def main():
    rs, sh = rounds(), shots()
    nshots = max((n for s in sh.values() for n in s), default=1)
    # Score table and chart data.
    series = {k: [r["people"].get(k, {}).get("score") for r in rs] for k, _, _ in PEOPLE}
    table = "<table class='scores'><thead><tr><th>Round</th>" + "".join(f"<th>{n}</th>" for _, n, _ in PEOPLE) + "<th>Mean</th></tr></thead><tbody>"
    for i, r in enumerate(rs):
        vals = [series[k][i] for k, _, _ in PEOPLE]
        got = [v for v in vals if v is not None]
        mean = sum(got) / len(got) if got else None
        table += f"<tr><td>Round {r['n']}</td>" + "".join(f"<td class='num'>{score_cell(v)}</td>" for v in vals) + f"<td class='num mean'>{'—' if mean is None else f'{mean:.1f}'}</td></tr>"
    table += "</tbody></table>"

    # Chart: one line per designer over the rounds, scale 0-10.
    W, H, pl, pr, pt, pb = 420, 200, 34, 70, 14, 28
    xs = lambda i: pl + (W - pl - pr) * (i / max(len(rs) - 1, 1)) if len(rs) > 1 else pl + (W - pl - pr) / 2
    ys = lambda v: pt + (H - pt - pb) * (1 - v / 10)
    svg = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="Scores per round">']
    for v in (0, 5, 10):
        svg.append(f'<line x1="{pl}" x2="{W-pr}" y1="{ys(v)}" y2="{ys(v)}" class="grid"/><text x="{pl-8}" y="{ys(v)+4}" class="tick" text-anchor="end">{v}</text>')
    for i, r in enumerate(rs):
        svg.append(f'<text x="{xs(i)}" y="{H-8}" class="tick" text-anchor="middle">R{r["n"]}</text>')
    for ci, (k, name, _) in enumerate(PEOPLE):
        pts = [(xs(i), ys(v)) for i, v in enumerate(series[k]) if v is not None]
        if not pts:
            continue
        svg.append(f'<polyline class="s{ci}" fill="none" points="{" ".join(f"{x:.1f},{y:.1f}" for x, y in pts)}"/>')
        for x, y in pts:
            svg.append(f'<circle class="d{ci}" cx="{x:.1f}" cy="{y:.1f}" r="3.5"/>')
        lx, ly = pts[-1]
        svg.append(f'<text x="{lx+8}" y="{ly+4 + (ci-1)*11}" class="lab l{ci}">{name}</text>')
    svg.append("</svg>")

    # Rounds.
    sections = []
    for r in rs:
        cards = []
        for ci, (k, name, role) in enumerate(PEOPLE):
            p = r["people"].get(k)
            if not p:
                cards.append(f"<article class='card pending'><header><h4>{name}</h4><span class='role'>{role}</span></header><p class='muted'>Review in progress.</p></article>")
                continue
            body = re.sub(r"^SCORE:[^\n]*\n?", "", p["text"].strip())
            first = re.match(r"SCORE:\s*[\d.]+(?:/10)?\.?\s*(.*)", p["text"].strip())
            why = html.escape(first.group(1).split("\n")[0]) if first else ""
            cards.append(f"<article class='card'><header><h4><span class='dot d{ci}'></span>{name}</h4><span class='role'>{role}</span><span class='score'>{score_cell(p['score'])}<small>/10</small></span></header>"
                         f"<p class='why'>{why}</p><div class='body'>{text_html(body)}</div></article>")
        head = "Recommended next" if r["changes"] and r["changes"].startswith("Not changed") else f"What changed after round {r['n']}"
        changes = f"<div class='changes'><h4>{head}</h4>{text_html(r['changes'])}</div>" if r["changes"] else ""
        gallery = ""
        if r["n"] in {n for s in sh.values() for n in s}:
            tiles = "".join(f"<figure><figcaption>{html.escape(s)}</figcaption><pre class='term'>{sh[s][r['n']]}</pre></figure>" for s in KEY_SHOTS if s in sh and r["n"] in sh[s])
            gallery = f"<details class='gallery'><summary>Screens the council reviewed in round {r['n']}</summary><div class='tiles'>{tiles}</div></details>"
        sections.append(f"<section class='round' id='round-{r['n']}'><h3>Round {r['n']}</h3><div class='cards'>{''.join(cards)}</div>{changes}{gallery}</section>")

    # Evolution: one screen across all rounds.
    evo = {s: {str(n): v for n, v in sh[s].items()} for s in sh}
    names = sorted(evo)
    options = "".join(f"<option value='{html.escape(s)}'{' selected' if s == '09-inbox' else ''}>{html.escape(s)}</option>" for s in names)

    page = TEMPLATE.replace("{{TABLE}}", table).replace("{{CHART}}", "".join(svg)).replace("{{ROUNDS}}", "".join(sections)) \
        .replace("{{OPTIONS}}", options).replace("{{EVO}}", json.dumps(evo).replace("</", "<\\/")).replace("{{NROUNDS}}", str(len(rs)))
    with open(os.path.join(ROOT, "report.html"), "w") as f:
        f.write(page)


TEMPLATE = """<title>cue Design Council</title>
<meta name="claude:viewport-fit-sides" content="cover">
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Sans:wght@400;500;600&family=IBM+Plex+Mono:wght@400;600&display=swap">
<style>
/* Layout: a single reading column; terminal panes are the subject, so they stay dark in both themes. */
:root {
  --bg: #f4f5f2; --panel: #ffffff; --fg: #1d2420; --muted: #5d6b63; --line: #d9ded8; --accent: #2f6f5a;
  --term-bg: #16191a; --term-fg: #d0d3d0;
  --s0: #2f6f5a; --s1: #9a6a12; --s2: #8a4fb0;
  --sans: "IBM Plex Sans", system-ui, sans-serif; --mono: "IBM Plex Mono", ui-monospace, Menlo, monospace;
}
@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) {
  --bg: #121514; --panel: #1a1e1c; --fg: #e3e7e4; --muted: #94a39a; --line: #2c322f; --accent: #7cc4a8;
  --s0: #7cc4a8; --s1: #e0b35c; --s2: #c49be0; color-scheme: dark } }
:root[data-theme="dark"] {
  --bg: #121514; --panel: #1a1e1c; --fg: #e3e7e4; --muted: #94a39a; --line: #2c322f; --accent: #7cc4a8;
  --s0: #7cc4a8; --s1: #e0b35c; --s2: #c49be0; color-scheme: dark }
body { background: var(--bg); color: var(--fg); font: 15px/1.55 var(--sans); }
main { max-width: 1180px; margin: 0 auto; padding-block: 32px 64px;
  padding-left: max(16px, env(safe-area-inset-left, 0px)); padding-right: max(16px, env(safe-area-inset-right, 0px)); display: grid; gap: 40px; }
h1 { font: 600 30px/1.2 var(--sans); margin: 0; text-wrap: balance; }
h2 { font: 600 20px/1.3 var(--sans); margin: 0 0 14px; }
h3 { font: 600 18px/1.3 var(--sans); margin: 0 0 14px; }
h4 { font: 600 15px/1.3 var(--sans); margin: 0; display: flex; align-items: center; gap: 8px; }
.lede { color: var(--muted); max-width: 70ch; margin: 8px 0 0; }
.eyebrow { font: 500 12px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: var(--accent); }
.summary { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr); gap: 24px; align-items: start; }
@media (max-width: 760px) { .summary { grid-template-columns: 1fr; } }
.panel { background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 18px; min-width: 0; }
table.scores { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
.scores th, .scores td { text-align: left; padding: 7px 8px; border-bottom: 1px solid var(--line); }
.scores th { font: 500 12px var(--mono); color: var(--muted); text-transform: uppercase; letter-spacing: .05em; }
.scores .num { text-align: right; font-family: var(--mono); } .scores th:not(:first-child) { text-align: right; }
.scores .mean { font-weight: 600; }
svg { width: 100%; height: auto; display: block; }
svg .grid { stroke: var(--line); } svg .tick { fill: var(--muted); font: 11px var(--mono); }
svg .s0 { stroke: var(--s0); stroke-width: 2.2 } svg .s1 { stroke: var(--s1); stroke-width: 2.2 } svg .s2 { stroke: var(--s2); stroke-width: 2.2 }
svg .d0, .dot.d0 { fill: var(--s0); background: var(--s0) } svg .d1, .dot.d1 { fill: var(--s1); background: var(--s1) } svg .d2, .dot.d2 { fill: var(--s2); background: var(--s2) }
svg .lab { font: 600 12px var(--sans); } svg .l0 { fill: var(--s0) } svg .l1 { fill: var(--s1) } svg .l2 { fill: var(--s2) }
.dot { width: 9px; height: 9px; border-radius: 50%; display: inline-block; }
.round { display: grid; gap: 16px; border-top: 1px solid var(--line); padding-top: 24px; }
.cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
@media (max-width: 980px) { .cards { grid-template-columns: 1fr; } }
.card { background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 16px; min-width: 0; font-size: 14px; }
.card header { display: grid; grid-template-columns: 1fr auto; align-items: baseline; gap: 2px 8px; }
.card .role { grid-column: 1; color: var(--muted); font-size: 13px; }
.card .score { grid-column: 2; grid-row: 1 / span 2; font: 600 28px var(--mono); }
.card .score small { font-size: 13px; color: var(--muted); font-weight: 400; }
.card .why { font-weight: 500; margin: 10px 0; }
.card .body p, .card .body ul { margin: 0 0 10px; } .card .body ul { padding-left: 18px; } .card li { margin-bottom: 6px; }
.card.pending { opacity: .6; }
code { font: 12.5px var(--mono); background: color-mix(in srgb, var(--line) 55%, transparent); padding: 1px 4px; border-radius: 3px; }
pre.mock { font: 12px/1.4 var(--mono); background: var(--term-bg); color: var(--term-fg); padding: 10px 12px; border-radius: 6px; overflow-x: auto; }
.changes { background: color-mix(in srgb, var(--accent) 9%, var(--panel)); border: 1px solid var(--line); border-radius: 8px; padding: 16px; font-size: 14px; }
.changes h4 { margin-bottom: 8px; } .changes ul { margin: 0; padding-left: 18px; }
.gallery summary { cursor: pointer; font-weight: 500; color: var(--accent); }
.gallery summary:focus-visible, select:focus-visible, button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 520px), 1fr)); gap: 14px; margin-top: 14px; }
figure { margin: 0; min-width: 0; }
figcaption { font: 12px var(--mono); color: var(--muted); margin-bottom: 4px; }
pre.term { background: var(--term-bg); color: var(--term-fg); font: 10.5px/1.25 var(--mono); padding: 10px; border-radius: 6px; overflow-x: auto; margin: 0; }
.evo-controls { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; margin-bottom: 14px; }
select, button { font: 14px var(--sans); color: var(--fg); background: var(--panel); border: 1px solid var(--line); border-radius: 6px; padding: 6px 10px; }
button[aria-pressed="true"] { background: var(--accent); color: var(--panel); border-color: var(--accent); }
.evo { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(min(100%, 560px), 1fr); gap: 14px; overflow-x: auto; padding-bottom: 8px; }
.evo.single { grid-auto-flow: row; grid-auto-columns: auto; }
.muted { color: var(--muted); }
</style>
<main>
  <header>
    <div class="eyebrow">cue TUI · design council</div>
    <h1>cue Design Council</h1>
    <p class="lede">Three designers reviewed the live cue TUI over five rounds. Each round ran the app against a sample daemon, captured the same flows, and scored the screens out of 10. These scores measure the five values: show only what is needed, show details when you select or open something, keep few clear actions, align the information so it reads easily, and use colour and glyphs consistently. After each round the team changed the TUI, and the next round reviewed the result.</p>
  </header>
  <section class="summary">
    <div class="panel"><h2>Scores</h2>{{TABLE}}</div>
    <div class="panel"><h2>Scores per round</h2>{{CHART}}</div>
  </section>
  <section>
    <h2>One screen across the rounds</h2>
    <div class="evo-controls">
      <label for="shot">Screen</label>
      <select id="shot">{{OPTIONS}}</select>
      <button id="all" type="button" aria-pressed="true">All rounds side by side</button>
    </div>
    <div class="evo" id="evo"></div>
    <p class="muted">The panes show the TUI at 110×32 or 80×24, with the colours that it renders in a terminal. Round 1 is the TUI before the council.</p>
  </section>
  <section><h2>Rounds</h2>{{ROUNDS}}</section>
</main>
<script>
const EVO = {{EVO}};
const sel = document.getElementById('shot'), box = document.getElementById('evo'), all = document.getElementById('all');
function render() {
  const s = EVO[sel.value] || {}; const rounds = Object.keys(s).sort((a, b) => a - b);
  const show = all.getAttribute('aria-pressed') === 'true' ? rounds : rounds.slice(-1);
  box.className = 'evo' + (show.length === 1 ? ' single' : '');
  box.innerHTML = show.map(r => `<figure><figcaption>Round ${r}${r === '1' ? ' · before' : ''}</figcaption><pre class="term">${s[r]}</pre></figure>`).join('');
}
sel.addEventListener('change', render);
all.addEventListener('click', () => { all.setAttribute('aria-pressed', all.getAttribute('aria-pressed') === 'true' ? 'false' : 'true'); render(); });
render();
</script>
"""

if __name__ == "__main__":
    main()
