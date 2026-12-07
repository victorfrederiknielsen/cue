#!/usr/bin/env python3
"""Builds report.html in the council folder from council.json, problem.md, status.md, and reports/."""
import json
import os
import re
import sys

ROOT = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__))
REPORTS = os.path.join(ROOT, "reports")
KINDS = {
    "frame": (0, "Framing the problem"),
    "ratify": (1, "Ratifying the problem"),
    "story": (0, "Independent designs"),
    "feedback": (1, "Feedback on the designs"),
    "vote": (2, "Votes and scores"),
    "revise": (0, "The editor's draft"),
    "review": (1, "Reviews of the draft"),
    "score": (2, "Scores and verdicts"),
}


def read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except FileNotFoundError:
        return None


def last_json(text):
    blocks = re.findall(r"```json\s*(\{.*?\})\s*```", text, re.S)
    if not blocks:
        return None
    try:
        return json.loads(blocks[-1])
    except json.JSONDecodeError:
        return None


def parse_name(name):
    m = re.match(r"(?:m0|i(\d+))-(\w+)$", name)
    if not m or m.group(2) not in KINDS:
        return None
    return (int(m.group(1) or 0), m.group(2))


def main():
    council = json.loads(read(os.path.join(ROOT, "council.json")))
    ids = [m["id"] for m in council["members"]]
    meetings, results = [], []
    dirs = []
    if os.path.isdir(REPORTS):
        for d in os.listdir(REPORTS):
            p = parse_name(d)
            if p and os.path.isdir(os.path.join(REPORTS, d)):
                dirs.append((p[0], KINDS[p[1]][0], d, p[1]))
    for it, _, name, kind in sorted(dirs):
        d = os.path.join(REPORTS, name)
        entries = {i: t for i in ids if (t := read(os.path.join(d, i + ".md")))}
        if not entries:
            continue
        label = "Meeting 0" if it == 0 else f"Iteration {it} · {kind.capitalize()}"
        meetings.append({"id": name, "iteration": it, "kind": kind, "label": label,
                         "title": KINDS[kind][1], "chair": read(os.path.join(d, "_chair.md")) or "",
                         "entries": entries})
        if kind in ("vote", "score"):
            blocks = {i: b for i, t in entries.items() if (b := last_json(t))}
            note = read(os.path.join(REPORTS, f"i{it}-result.md")) or ""
            if kind == "vote":
                results.append({"type": "vote", "iteration": it, "note": note,
                                "votes": {i: b.get("vote") for i, b in blocks.items()},
                                "scores": {i: b.get("scores", {}) for i, b in blocks.items()}})
            else:
                editor = next(iter(read_dir_ids(os.path.join(REPORTS, f"i{it}-revise"), ids)), None)
                results.append({"type": "score", "iteration": it, "note": note, "editor": editor,
                                "verdicts": {i: b.get("verdict") for i, b in blocks.items()},
                                "scores": {i: b.get("scores", {}) for i, b in blocks.items()}})
    data = {
        "title": council.get("title", "Council"), "lede": council.get("lede", ""),
        "members": council["members"], "categories": council["categories"],
        "problem": read(os.path.join(ROOT, "problem.md")),
        "status": (read(os.path.join(ROOT, "status.md")) or "").strip(),
        "meetings": meetings, "results": results,
    }
    tpl = read(os.path.join(ROOT, "report.template.html"))
    title = data["title"].replace("<", "").replace(">", "")
    out = tpl.replace("<title>Council</title>", f"<title>{title}</title>", 1)
    out = out.replace("/*DATA*/null", json.dumps(data, ensure_ascii=False).replace("</", "<\\/"))
    with open(os.path.join(ROOT, "report.html"), "w", encoding="utf-8") as f:
        f.write(out)
    print(f"report.html: {len(meetings)} meetings, {len(results)} tallies", file=sys.stderr)


def read_dir_ids(d, ids):
    return [i for i in ids if os.path.exists(os.path.join(d, i + ".md"))]


if __name__ == "__main__":
    main()
