#!/usr/bin/env python3
"""Builds report.html from the council files: brief, problem, meeting reports, and votes."""
import json, os, re, sys

ROOT = os.path.dirname(os.path.abspath(__file__))
REPORTS = os.path.join(ROOT, "reports")

MEMBERS = [
    {"id": "priya", "name": "Priya", "angle": "Delivery lifecycle"},
    {"id": "kenji", "name": "Kenji", "angle": "The auditing agent"},
    {"id": "ada", "name": "Ada", "angle": "Security and containment"},
    {"id": "mara", "name": "Mara", "angle": "The developer who selects"},
    {"id": "rosa", "name": "Rosa", "angle": "cue maintainer and operator"},
]
CATEGORIES = [
    {"key": "coverage", "label": "Lifecycle coverage"},
    {"key": "quality", "label": "Suggestion quality"},
    {"key": "control", "label": "User control"},
    {"key": "safety", "label": "Safety"},
    {"key": "cost", "label": "Build and run cost"},
]
TITLES = {
    "m0-frame": ("Meeting 0", "Framing the problem"),
    "m0-ratify": ("Meeting 0", "Ratifying the problem"),
    "story": ("Story", "Independent designs"),
    "feedback": ("Feedback", "Feedback on the designs"),
    "vote": ("Vote", "Votes and scores"),
}


def read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except FileNotFoundError:
        return None


def parse_vote(text):
    blocks = re.findall(r"```json\s*(\{.*?\})\s*```", text, re.S)
    if not blocks:
        return None
    try:
        return json.loads(blocks[-1])
    except json.JSONDecodeError:
        return None


def meeting_order(name):
    if name.startswith("m0-"):
        return (0, 0 if name == "m0-frame" else 1)
    m = re.match(r"i(\d+)-(story|feedback|vote)$", name)
    if not m:
        return (99, 0)
    return (int(m.group(1)), {"story": 0, "feedback": 1, "vote": 2}[m.group(2)])


def main():
    meetings, results = [], []
    names = sorted((d for d in os.listdir(REPORTS) if os.path.isdir(os.path.join(REPORTS, d))), key=meeting_order)
    for name in names:
        d = os.path.join(REPORTS, name)
        entries = {}
        for m in MEMBERS:
            t = read(os.path.join(d, m["id"] + ".md"))
            if t:
                entries[m["id"]] = t
        if not entries:
            continue
        it = meeting_order(name)[0]
        kind = name if name.startswith("m0-") else name.split("-", 1)[1]
        label, title = TITLES.get(kind, (name, name))
        if it > 0:
            label = f"Iteration {it} · {label}"
        meetings.append({
            "id": name, "iteration": it, "kind": kind, "label": label, "title": title,
            "chair": read(os.path.join(d, "_chair.md")) or "", "entries": entries,
        })
        if kind == "vote":
            votes, scores = {}, {}
            for mid, text in entries.items():
                v = parse_vote(text)
                if not v:
                    continue
                votes[mid] = v.get("vote")
                scores[mid] = v.get("scores", {})
            results.append({"iteration": it, "votes": votes, "scores": scores,
                            "note": read(os.path.join(ROOT, "reports", f"i{it}-result.md")) or ""})
    data = {
        "members": MEMBERS, "categories": CATEGORIES,
        "problem": read(os.path.join(ROOT, "problem.md")),
        "status": (read(os.path.join(ROOT, "status.md")) or "").strip(),
        "meetings": meetings, "results": results,
    }
    tpl = read(os.path.join(ROOT, "report.template.html"))
    blob = json.dumps(data, ensure_ascii=False).replace("</", "<\\/")
    out = tpl.replace("/*DATA*/null", blob)
    with open(os.path.join(ROOT, "report.html"), "w", encoding="utf-8") as f:
        f.write(out)
    print(f"report.html: {len(meetings)} meetings, {len(results)} votes", file=sys.stderr)


if __name__ == "__main__":
    main()
