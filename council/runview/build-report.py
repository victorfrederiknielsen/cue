#!/usr/bin/env python3
"""Builds council/runview/report.html from council/runview/reports, shots and mockups."""
import html, os, re

ROOT = os.path.dirname(os.path.abspath(__file__))
PEOPLE = [("mara", "Mara", "Information architect"), ("theo", "Theo", "Terminal typographer"), ("ines", "Ines", "Colour and iconography")]
ROUNDS = range(0, 4)


def read(p):
    try:
        with open(p) as f:
            return f.read()
    except OSError:
        return None


def score_of(t):
    m = re.search(r"^SCORE:\s*(\d+(?:\.\d+)?)", t, re.M)
    return float(m.group(1)) if m else None


def rounds():
    out = []
    for n in ROUNDS:
        d = os.path.join(ROOT, "reports", f"round-{n}")
        if not os.path.isdir(d):
            continue
        r = {"n": n, "people": {}, "changes": read(os.path.join(d, "changes.md"))}
        for key, _, _ in PEOPLE:
            t = read(os.path.join(d, key + ".md"))
            if t:
                r["people"][key] = {"score": score_of(t), "text": t}
        out.append(r)
    return out


def body_html(t):
    """A review as text blocks; ``` fences become monospace blocks."""
    parts, out = re.split(r"```\w*\n?", t.strip()), []
    for i, p in enumerate(parts):
        if i % 2:
            out.append(f'<pre class="mock">{html.escape(p.rstrip())}</pre>')
        elif p.strip():
            out.append(f'<div class="txt">{html.escape(p.strip())}</div>')
    return "".join(out)


def term(name, cols, inner, caption):
    return (f'<figure class="shot"><figcaption>{html.escape(caption)}</figcaption>'
            f'<div class="wrap"><pre class="term" style="--cols:{cols}">{inner}</pre></div></figure>')


def round_screens(n):
    """The screens of a round: TUI shots from index.txt with their sizes, then the CLI output."""
    d = os.path.join(ROOT, "shots", f"round-{n}")
    out = []
    idx = read(os.path.join(d, "index.txt")) or ""
    for line in idx.splitlines():
        m = re.match(r"(\S+) \((\d+)x(\d+)\)", line)
        if not m:
            continue
        name, w, h = m.group(1), int(m.group(2)), int(m.group(3))
        inner = read(os.path.join(d, name + ".html"))
        if inner:
            out.append(term(name, w, inner, f"{name} · {w}×{h}"))
    for f in sorted(os.listdir(d)) if os.path.isdir(d) else []:
        if f.startswith("cli-") and f.endswith(".txt"):
            t = read(os.path.join(d, f))
            cols = max(len(l) for l in t.splitlines()) if t.strip() else 80
            out.append(term(f, max(cols, 60), html.escape(t), f[:-4]))
    return out


def mockups():
    d = os.path.join(ROOT, "mockups")
    out = []
    for f in sorted(os.listdir(d)):
        if not f.endswith(".txt"):
            continue
        t = read(os.path.join(d, f))
        m = re.search(r"(\d+)x(\d+)", f)
        cols = int(m.group(1)) if m else max(len(l) for l in t.splitlines())
        out.append(term(f, cols, html.escape(t), f[:-4]))
    return out


def chart(rs):
    W, H, pl, pr, pt, pb = 440, 210, 34, 74, 14, 30
    n = len(rs)
    xs = lambda i: pl + (W - pl - pr) * (i / max(n - 1, 1)) if n > 1 else pl + (W - pl - pr) / 2
    ys = lambda v: pt + (H - pt - pb) * (1 - v / 10)
    svg = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="Scores per round, 0 to 10">']
    for v in (0, 5, 10):
        svg.append(f'<line x1="{pl}" x2="{W-pr}" y1="{ys(v)}" y2="{ys(v)}" class="grid"/><text x="{pl-8}" y="{ys(v)+4}" class="tick" text-anchor="end">{v}</text>')
    for i, r in enumerate(rs):
        svg.append(f'<text x="{xs(i):.1f}" y="{H-9}" class="tick" text-anchor="middle">R{r["n"]}</text>')
    ends = []
    for ci, (k, name, _) in enumerate(PEOPLE):
        pts = [(xs(i), ys(r["people"][k]["score"])) for i, r in enumerate(rs) if k in r["people"] and r["people"][k]["score"] is not None]
        if not pts:
            continue
        svg.append(f'<polyline class="s{ci}" fill="none" points="{" ".join(f"{x:.1f},{y:.1f}" for x, y in pts)}"/>')
        for x, y in pts:
            svg.append(f'<circle class="d{ci}" cx="{x:.1f}" cy="{y:.1f}" r="3.5"/>')
        ends.append([pts[-1][0], pts[-1][1], ci, name])
    ends.sort(key=lambda e: e[1])
    for i in range(1, len(ends)):
        ends[i][1] = max(ends[i][1], ends[i - 1][1] + 13)
    for x, y, ci, name in ends:
        svg.append(f'<text x="{x+8:.1f}" y="{y+4:.1f}" class="lab l{ci}">{name}</text>')
    svg.append("</svg>")
    return "".join(svg)


def latest_built(rs):
    built = [r["n"] for r in rs if r["n"] > 0 and os.path.isdir(os.path.join(ROOT, "shots", f"round-{r['n']}"))]
    return built[-1] if built else None


def index_sizes(d):
    out = {}
    for line in (read(os.path.join(d, "index.txt")) or "").splitlines():
        m = re.match(r"(\S+) \((\d+)x(\d+)\)", line)
        if m:
            out[m.group(1)] = int(m.group(2))
    return out


def before_after(rs):
    """Each case as it was before round 0, then as it is after the newest built round."""
    last = latest_built(rs)
    if last is None:
        return ""
    before, after = os.path.join(ROOT, "shots", "round-0"), os.path.join(ROOT, "shots", f"round-{last}")
    bs, as_ = index_sizes(before), index_sizes(after)
    rows = []
    for name in as_:
        b, a = read(os.path.join(before, name + ".html")), read(os.path.join(after, name + ".html"))
        if b and a:
            rows.append(f"<div class='pair'><h4>{html.escape(name)}</h4>"
                        + term(name, bs.get(name, 110), b, "before · round 0")
                        + term(name, as_[name], a, f"after · round {last}") + "</div>")
    return (f"<section class='round' id='before-after'><h3>Before and after, per case</h3>"
            f"<p class='muted'>Each case as the current TUI drew it, then as round {last} draws it.</p>"
            f"<details class='gallery' open><summary>{len(rows)} cases</summary><div class='shots'>{''.join(rows)}</div></details></section>")


def main():
    rs = rounds()
    table = "<table class='scores'><thead><tr><th>Round</th>" + "".join(f"<th>{n}</th>" for _, n, _ in PEOPLE) + "<th>Mean</th></tr></thead><tbody>"
    for r in rs:
        vals = [r["people"].get(k, {}).get("score") for k, _, _ in PEOPLE]
        got = [v for v in vals if v is not None]
        mean = f"{sum(got)/len(got):.1f}" if got else "—"
        label = "Round 0 · the current view" if r["n"] == 0 else f"Round {r['n']}"
        table += f"<tr><td>{label}</td>" + "".join(f"<td class='num'>{'—' if v is None else f'{v:g}'}</td>" for v in vals) + f"<td class='num mean'>{mean}</td></tr>"
    table += "</tbody></table>"

    sections = []
    latest = rs[-1]["n"] if rs else 0
    for r in rs:
        cards = []
        for ci, (k, name, role) in enumerate(PEOPLE):
            p = r["people"].get(k)
            if not p:
                cards.append(f"<article class='card pending'><header><h4>{name}</h4><span class='role'>{role}</span></header><p class='muted'>Review in progress.</p></article>")
                continue
            sc = '—' if p["score"] is None else f'{p["score"]:g}'
            cards.append(f"<article class='card'><header><h4><span class='dot d{ci}'></span>{name}</h4><span class='role'>{role}</span>"
                         f"<span class='score'>{sc}<small>/10</small></span></header><div class='body'>{body_html(p['text'])}</div></article>")
        head = "The design the council agreed on" if r["n"] == 0 else f"Changes made after round {r['n']}"
        changes = f"<div class='changes'><h4>{head}</h4>{body_html(r['changes'])}</div>" if r["changes"] else ""
        galleries = ""
        if r["n"] == 0:
            cur, mock = round_screens(0), mockups()
            if cur:
                galleries += (f"<details class='gallery'{' open' if latest == 0 else ''}><summary>The current Run view the council reviewed ({len(cur)})</summary>"
                              f"<div class='shots'>{''.join(cur)}</div></details>")
            if mock:
                galleries += (f"<details class='gallery'{' open' if latest == 0 else ''}><summary>The ASCII mockups of the agreed design ({len(mock)})</summary>"
                              f"<div class='shots'>{''.join(mock)}</div></details>")
        else:
            scr = round_screens(r["n"])
            if scr:
                galleries = (f"<details class='gallery'{' open' if r['n'] == latest else ''}><summary>The screens the council reviewed in round {r['n']} ({len(scr)})</summary>"
                             f"<div class='shots'>{''.join(scr)}</div></details>")
        title = "Round 0 · discussion and design" if r["n"] == 0 else f"Round {r['n']} · the built view"
        sections.append(f"<section class='round' id='round-{r['n']}'><h3>{title}</h3><div class='cards'>{''.join(cards)}</div>{changes}{galleries}</section>")

    final = round_screens("final")
    if final:
        sections.append(f"<section class='round' id='final'><h3>Final screens</h3><p class='muted'>The view after the changes made after round 3. No council member has reviewed these.</p>"
                        f"<details class='gallery' open><summary>Final screens ({len(final)})</summary><div class='shots'>{''.join(final)}</div></details></section>")
    page = (TEMPLATE.replace("{{TABLE}}", table).replace("{{CHART}}", chart(rs))
            .replace("{{ROUNDS}}", "".join(reversed(sections))).replace("{{COMPARE}}", before_after(rs)))
    with open(os.path.join(ROOT, "report.html"), "w") as f:
        f.write(page)


TEMPLATE = """<title>Run View Council</title>
<meta name="claude:viewport-fit-sides" content="cover">
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Sans:wght@400;500;600&family=IBM+Plex+Mono:wght@400;600&display=swap">
<style>
/* Layout: one reading column; terminal panes are the subject, so they stay dark in both themes and fill the column. */
:root {
  --bg: #f3f4f1; --panel: #ffffff; --fg: #1c2320; --muted: #5a6860; --line: #d7ddd7; --accent: #2d6b57;
  --term-bg: #151819; --term-fg: #d0d3d0;
  --s0: #2d6b57; --s1: #94650f; --s2: #8549ab;
  --sans: "IBM Plex Sans", system-ui, sans-serif; --mono: "IBM Plex Mono", ui-monospace, Menlo, monospace;
}
@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) {
  --bg: #111413; --panel: #191d1b; --fg: #e2e7e3; --muted: #93a299; --line: #2b322e; --accent: #7cc4a8;
  --s0: #7cc4a8; --s1: #e0b35c; --s2: #c49be0; color-scheme: dark } }
:root[data-theme="dark"] {
  --bg: #111413; --panel: #191d1b; --fg: #e2e7e3; --muted: #93a299; --line: #2b322e; --accent: #7cc4a8;
  --s0: #7cc4a8; --s1: #e0b35c; --s2: #c49be0; color-scheme: dark }
body { background: var(--bg); color: var(--fg); font: 15px/1.55 var(--sans); }
main { max-width: 1180px; margin: 0 auto; padding-block: 32px 64px;
  padding-left: max(16px, env(safe-area-inset-left, 0px)); padding-right: max(16px, env(safe-area-inset-right, 0px)); display: grid; gap: 40px; }
main > * { min-width: 0; }
h1 { font: 600 30px/1.2 var(--sans); margin: 0; text-wrap: balance; }
h2 { font: 600 20px/1.3 var(--sans); margin: 0 0 14px; }
h3 { font: 600 18px/1.3 var(--sans); margin: 0; }
h4 { font: 600 15px/1.3 var(--sans); margin: 0; display: flex; align-items: center; gap: 8px; }
.lede { color: var(--muted); max-width: 72ch; margin: 8px 0 0; }
.eyebrow { font: 500 12px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: var(--accent); }
.summary { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.1fr); gap: 24px; align-items: start; }
@media (max-width: 760px) { .summary { grid-template-columns: 1fr; } }
.panel { background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 18px; min-width: 0; overflow-x: auto; }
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
.round { display: grid; gap: 16px; border-top: 1px solid var(--line); padding-top: 24px; min-width: 0; }
.cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
@media (max-width: 980px) { .cards { grid-template-columns: 1fr; } }
.card { background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 16px; min-width: 0; font-size: 13.5px; }
.card header { display: grid; grid-template-columns: 1fr auto; align-items: baseline; gap: 2px 8px; margin-bottom: 10px; }
.card .role { grid-column: 1; color: var(--muted); font-size: 13px; }
.card .score { grid-column: 2; grid-row: 1 / span 2; font: 600 28px var(--mono); }
.card .score small { font-size: 13px; color: var(--muted); font-weight: 400; }
.card.pending { opacity: .6; }
.txt { white-space: pre-wrap; overflow-wrap: anywhere; margin-bottom: 8px; }
pre.mock { font: 11.5px/1.35 var(--mono); background: var(--term-bg); color: var(--term-fg); padding: 8px 10px; border-radius: 6px; overflow-x: auto; margin: 0 0 8px; }
.changes { background: color-mix(in srgb, var(--accent) 9%, var(--panel)); border: 1px solid var(--line); border-radius: 8px; padding: 16px; font-size: 14px; min-width: 0; }
.changes h4 { margin-bottom: 8px; }
.gallery summary { cursor: pointer; font-weight: 500; color: var(--accent); }
.gallery summary:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
/* One screen a row, full width. The font scales so that the whole screen fits the row. */
.shots { display: grid; grid-template-columns: minmax(0, 1fr); gap: 18px; margin-top: 14px; }
.shot { margin: 0; min-width: 0; }
.shot figcaption { font: 12px var(--mono); color: var(--muted); margin-bottom: 4px; }
.shot .wrap { container-type: inline-size; background: var(--term-bg); border-radius: 6px; }
pre.term { margin: 0; padding: 12px; color: var(--term-fg); white-space: pre; overflow: hidden;
  font-family: var(--mono); font-size: min(12px, calc((100cqi - 24px) / (0.6 * var(--cols)))); line-height: 1.25; }
.muted { color: var(--muted); }
.pair { display: grid; gap: 8px; min-width: 0; } .pair h4 { font: 600 13px var(--mono); }
</style>
<main>
  <header>
    <div class="eyebrow">cue · TUI · design council</div>
    <h1>Run View Council</h1>
    <p class="lede">Three designers redesign the Run view of the cue TUI: the screen for one run. The brief: a clear view of the agent’s message that does not move while the run streams, a separate view for tool calls and guard decisions, and a decision on what else to keep or drop. In round 0 the council reviewed the current screen and agreed on a design with ASCII mockups. In rounds 1 to 3 the design is built, captured from the real TUI against a sample daemon whose runs have real event streams and guard decisions, reviewed, and changed. One agent writes all three reviews, each from its own angle. Scores are out of 10, against five values: only what is needed, details on selection, few clear actions, aligned information, and consistent colour and glyphs.</p>
  </header>
  <section class="summary">
    <div class="panel"><h2>Scores</h2>{{TABLE}}</div>
    <div class="panel"><h2>Scores per round</h2>{{CHART}}</div>
  </section>
  {{COMPARE}}
  <section style="display:grid;gap:32px;min-width:0"><h2 style="margin:0">Rounds, newest first</h2>{{ROUNDS}}</section>
</main>
"""

if __name__ == "__main__":
    main()
