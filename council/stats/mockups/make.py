#!/usr/bin/env python3
"""Writes the round-0 ASCII mockups of the stats page and the stats CLI."""
import os

D = os.path.dirname(os.path.abspath(__file__))
SPARK = "▁▂▃▄▅▆▇█"
DAILY = [0.4, 0.9, 0.0, 1.2, 2.1, 1.8, 0.7, 0.3, 0.0, 1.1, 2.6, 3.4, 2.2, 1.3, 0.8, 0.2, 0.9, 1.7, 2.0, 1.2,
         0.8, 0.1, 1.3, 1.6, 2.4, 2.1, 1.4, 0.9, 1.9, 1.5]


def spark(vals):
    hi = max(vals)
    return "".join(" " if v == 0 else SPARK[min(7, int(v / hi * 7.99))] for v in vals)


def bar(v, hi, w):
    eighths = "▏▎▍▌▋▊▉█"
    n = v / hi * w
    full = int(n)
    rest = int((n - full) * 8)
    return "█" * full + (eighths[rest - 1] if rest else "")


def r(s, w):
    return s.rjust(w)


def l(s, w):
    return (s[: w - 1] + "…") if len(s) > w else s.ljust(w)


def frame(name, w, h, title_right, body, keys):
    lines = [l("cue  3 jobs", w - len(title_right)) + title_right, "─" * w]
    body = body.strip("\n").split("\n")
    room = h - 4 - len(keys)
    if len(body) > room:
        print(f"{name}: body has {len(body)} lines, room {room}")
    body = (body + [""] * room)[:room]
    for b in body:
        if len(b) > w:
            print(f"{name}: line too wide ({len(b)}): {b}")
        lines.append(b[:w])
    lines += ["", "─" * w] + keys
    with open(os.path.join(D, name + ".txt"), "w") as f:
        f.write("\n".join(lines) + "\n")


JOBS = [("board-build", 71, 5, 22.10, 0.31, 40.2, 21), ("board-review", 68, 3, 15.60, 0.23, 38.9, 12),
        ("board-groom", 73, 1, 3.57, 0.05, 35.1, 5)]
RUNS = [("r9t2d", "board-build", "card:0001", "2h ago", "54s", 0.31, "50.1k", "348.8k", "7.8k", 19, 23, 1, "done"),
        ("rv4yw", "board-build", "card:0001", "2h ago", "22s", 0.20, "41.0k", "180.2k", "4.1k", 11, 13, 0, "done"),
        ("r3fnj", "board-review", "card:0001", "2h ago", "19s", 0.18, "38.2k", "160.4k", "3.9k", 9, 10, 0, "done"),
        ("rqyuf", "board-review", "card:0001", "2h ago", "13s", 0.22, "12.4k", "301.0k", "5.0k", 7, 5, 0, "reply"),
        ("rzhbe", "board-build", "card:0002", "2h ago", "1m", 0.37, "52.3k", "420.1k", "8.8k", 24, 24, 1, "done"),
        ("axb5w", "board-build", "card:0002", "2h ago", "44s", 0.09, "4.1k", "210.7k", "1.2k", 4, 3, 0, "attach"),
        ("rh3s7", "board-review", "card:0002", "2h ago", "19s", 0.17, "37.9k", "150.9k", "3.6k", 8, 7, 0, "done"),
        ("s4k2m", "board-build", "card:0019", "1d ago", "2m", 0.00, "38.0k", "0", "0.4k", 2, 1, 3, "failed"),
        ("s7p3q", "board-groom", "card:0020", "1d ago", "31s", 0.01, "35.4k", "12.0k", "0.6k", 3, 11, 2, "done"),
        ("s8n2x", "board-review", "card:0018", "2d ago", "24s", 0.21, "39.0k", "190.2k", "4.4k", 10, 9, 0, "done"),
        ("s2m9c", "board-build", "card:0018", "2d ago", "1m", 0.33, "48.7k", "380.5k", "7.1k", 21, 22, 0, "done"),
        ("s6h4w", "board-groom", "card:0019", "2d ago", "28s", 0.01, "35.1k", "10.2k", "0.5k", 3, 12, 1, "done")]
CARDS = [("card:0002", "Move cards between columns with keys", 6, 2, 0.71, "open", 2),
         ("card:0001", "Board TUI lists the columns and their cards", 7, 1, 1.12, "26m", 1),
         ("card:0019", "Archive cards older than a week", 5, 3, 0.94, "open", 6),
         ("card:0018", "Search cards by title", 3, 0, 0.55, "4h", 0),
         ("card:0017", "Show the column counts in the header", 3, 0, 0.49, "2h", 0)]


def tui_a(w, h):
    hi = max(j[3] for j in JOBS)
    if w >= 100:
        body = f"""
 Stats  last 30 days

 $41.27 in 212 runs · $1.38 a day · 9 failed · 38 refusals
 cost a day   {spark(DAILY)}   most $3.40 on 16 Oct
 start-up     8.1M tokens written to the cache before any work · 34% of the cost

 {l('JOB', 16)}{r('RUNS', 6)}{r('FAILED', 8)}{r('COST', 9)}{r('PER RUN', 9)}{r('START-UP', 10)}{r('REFUSED', 9)}  SHARE
"""
        for j in JOBS:
            body += f" {l(j[0], 16)}{r(str(j[1]), 6)}{r(str(j[2]), 8)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 9)}{r(f'{j[5]}k', 10)}{r(str(j[6]), 9)}  {bar(j[3], hi, 24)}\n"
        body += f"\n {l('RUN', 7)}{l('JOB', 14)}{l('KEY', 11)}{l('STARTED', 9)}{r('TOOK', 5)}{r('COST', 8)}{r('CACHE W', 9)}{r('CACHE R', 9)}{r('OUT', 7)}{r('TURNS', 7)}{r('TOOLS', 7)}{r('REFUSED', 9)}\n"
        for i, x in enumerate(RUNS[:7]):
            body += ("▌" if i == 0 else " ") + f"{l(x[0], 7)}{l(x[1], 14)}{l(x[2], 11)}{l(x[3], 9)}{r(x[4], 5)}{r(f'${x[5]:.2f}', 8)}{r(x[6], 9)}{r(x[7], 9)}{r(x[8], 7)}{r(str(x[9]), 7)}{r(str(x[10]), 7)}{r(str(x[11]), 9)}\n"
        body += "   ↓ 205 more\n\n"
        body += " Board TUI lists the columns and their cards\n run r9t2d · board-build · card:0001 · done · 54s · start-up 37.7k\n   ✗ 1 refusal: Bash ls -a . .wt 2>&1; cat go.mod\n"
        keys = ["[⏎] open run  [/] filter  [f] last 7 days     esc jobs  ? keys"]
    else:
        body = f"""
 Stats  last 30 days

 $41.27 in 212 runs · $1.38 a day · 9 failed
 cost a day  {spark(DAILY)}
 start-up    8.1M cache tokens · 34% of cost

 {l('JOB', 14)}{r('RUNS', 5)}{r('COST', 9)}{r('PER RUN', 9)}  SHARE
"""
        for j in JOBS:
            body += f" {l(j[0], 14)}{r(str(j[1]), 5)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 9)}  {bar(j[3], hi, 20)}\n"
        body += f"\n {l('RUN', 7)}{l('JOB', 14)}{l('KEY', 11)}{r('COST', 7)}{r('CACHE W', 9)}{r('OUT', 7)}{r('REF', 5)}\n"
        for i, x in enumerate(RUNS[:4]):
            body += ("▌" if i == 0 else " ") + f"{l(x[0], 7)}{l(x[1], 14)}{l(x[2], 11)}{r(f'${x[5]:.2f}', 7)}{r(x[6], 9)}{r(x[8], 7)}{r(str(x[11]), 5)}\n"
        body += "   ↓ 208 more\n\n run r9t2d · done · 54s · start-up 37.7k\n"
        keys = ["[⏎] open run  [/] filter     esc jobs  ? keys"]
    return body, keys


def chart(vals, rows, label_w):
    hi = max(vals)
    out = []
    for row in range(rows, 0, -1):
        line = ""
        for v in vals:
            n = v / hi * rows
            if n >= row:
                line += "█"
            elif n > row - 1:
                line += SPARK[max(0, int((n - (row - 1)) * 8) - 1)] if n - (row - 1) > 0.06 else " "
            else:
                line += " "
        out.append(line)
    return out


def tui_b(w, h):
    tabs = " Stats   [Overview]   Jobs    Cards    Runs"
    if w >= 100:
        rows = chart(DAILY, 6, 8)
        body = l(tabs, 76) + r("last 30 days · all jobs", 33) + "\n\n"
        body += f" COST A DAY{'':<30}$41.27 in 30 days · $1.38 a day\n"
        labels = ["  $3.40 ┤", "        │", "        │", "  $1.70 ┤", "        │", "     $0 ┤"]
        for lab, row in zip(labels, rows):
            body += lab + " " + "  ".join(row) + "\n"
        body += "        └" + "─" * 89 + "\n"
        body += "          5 Oct" + " " * 31 + "19 Oct" + " " * 32 + "3 Nov\n\n"
        body += f" {l('RUNS', 12)}{r('212', 7)}   {spark([max(1, d * 3) for d in DAILY])}\n"
        body += f" {l('FAILED', 12)}{r('9', 7)}   {spark([0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 2, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 3, 1, 0, 0, 0, 0])}   4% of the runs\n"
        body += f" {l('REFUSALS', 12)}{r('38', 7)}   {spark([0, 1, 0, 2, 3, 1, 0, 0, 0, 2, 4, 5, 2, 1, 0, 0, 1, 2, 3, 1, 0, 0, 1, 2, 3, 2, 1, 0, 1, 1])}   0.2 a run\n"
        body += f" {l('START-UP', 12)}{r('8.1M', 7)}   {spark([max(1, d * 3) for d in DAILY])}   cache tokens before any work · 34% of the cost\n"
        keys = ["[tab] Jobs  [f] last 7 days     esc jobs  ? keys"]
    else:
        rows = chart(DAILY, 5, 8)
        body = " Stats [Overview] Jobs  Cards  Runs   30 days\n\n"
        body += " COST A DAY        $41.27 · $1.38 a day\n"
        labels = [" $3.40 ┤", "       │", "       │", "       │", "    $0 ┤"]
        for lab, row in zip(labels, rows):
            body += lab + " " + " ".join(row) + "\n"
        body += "       └" + "─" * 60 + "\n"
        body += "         5 Oct" + " " * 23 + "19 Oct" + " " * 15 + "3 Nov\n\n"
        body += f" {l('RUNS', 10)}{r('212', 6)}  {spark([max(1, d * 3) for d in DAILY])}\n"
        body += f" {l('FAILED', 10)}{r('9', 6)}  {spark([0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 2, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 3, 1, 0, 0, 0, 0])}  4%\n"
        body += f" {l('REFUSALS', 10)}{r('38', 6)}  {spark([0, 1, 0, 2, 3, 1, 0, 0, 0, 2, 4, 5, 2, 1, 0, 0, 1, 2, 3, 1, 0, 0, 1, 2, 3, 2, 1, 0, 1, 1])}\n"
        body += f" {l('START-UP', 10)}{r('8.1M', 6)}  {spark([max(1, d * 3) for d in DAILY])}  34% of cost\n"
        keys = ["[tab] Jobs  [f] 7 days     esc jobs  ? keys"]
    return body, keys


def tui_b_cards(w, h):
    body = " Stats    Overview    Jobs   [Cards]   Runs" + " " * 33 + r("last 30 days · all jobs", 33) + "\n\n"
    body += f" {l('', 2)}{l('KEY', 11)}{l('TITLE', 40)}{r('RUNS', 5)}{r('TRIES', 6)}{r('COST', 8)}{r('TO DONE', 9)}{r('REFUSED', 9)}  RUN COST\n"
    for i, c in enumerate(CARDS):
        g = "○" if c[5] == "open" else "✓"
        body += ("▌" if i == 0 else " ") + f"{g} {l(c[0], 11)}{l(c[1], 40)}{r(str(c[2]), 5)}{r(str(c[3]), 6)}{r(f'${c[4]:.2f}', 8)}{r(c[5], 9)}{r(str(c[6]), 9)}  {spark([0.01, 0.31, 0.2, 0.18, 0.22, 0.37, 0.17][:c[2]])}\n"
    body += "   ↓ 38 more\n\n"
    body += " Move cards between columns with keys\n card:0002 · first check 3 Nov 14:06 · not done · 2 tries · 2 refusals\n"
    body += "   groom $0.01 ✓ · build $0.37 ✓ · attach $0.09 · review $0.17 → reply $0.27 · review ready\n"
    keys = ["[⏎] runs of the card  [/] filter  [tab] Runs     esc jobs  ? keys"]
    return body, keys


def tui_c(w, h):
    hi = max(j[3] for j in JOBS)
    if w >= 100:
        body = " Stats  by [job] card day run" + " " * 47 + r("last 30 days · $41.27 · 212 runs", 33) + "\n\n"
        body += f" {l('', 2)}{l('JOB', 16)}{r('RUNS', 6)}{r('COST', 9)}{r('PER RUN', 9)}{r('START-UP', 10)}{r('FAILED', 8)}{r('REFUSED', 9)}  {l('COST A DAY', 28)}SHARE\n"
        for i, j in enumerate(JOBS):
            body += ("▌" if i == 0 else " ") + f"  {l(j[0], 16)}{r(str(j[1]), 6)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 9)}{r(f'{j[5]}k', 10)}{r(str(j[2]), 8)}{r(str(j[6]), 9)}  {spark([d * (1 + i) % 3.4 for d in DAILY[-26:]])}  {bar(j[3], hi, 8)}\n"
        body += "\n" * 12
        body += " board-build · 71 runs · $22.10\n"
        body += "   start-up 40.2k cache tokens a run is 38% of its cost · 5 failed cost $0.02 · 21 refusals\n"
        body += "   most refused: Bash git commit (9), Bash gofmt -w (6)\n"
        keys = ["[⏎] cards of board-build  [tab] by card  [/] filter     esc jobs  ? keys"]
    else:
        body = " Stats  by [job] card day run    30 days $41.27\n\n"
        body += f" {l('', 2)}{l('JOB', 14)}{r('RUNS', 5)}{r('COST', 9)}{r('PER RUN', 9)}{r('START', 7)}  COST A DAY\n"
        for i, j in enumerate(JOBS):
            body += ("▌" if i == 0 else " ") + f"  {l(j[0], 14)}{r(str(j[1]), 5)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 9)}{r(f'{j[5]}k', 7)}  {spark([d * (1 + i) % 3.4 for d in DAILY[-28:]])}\n"
        body += "\n" * 6
        body += " board-build · 71 runs · $22.10\n   start-up is 38% of its cost · 5 failed · 21 refusals\n"
        keys = ["[⏎] cards  [tab] by card  [/] filter     esc jobs  ? keys"]
    return body, keys


def tui_c_card(w, h):
    body = " Stats  by job [card] day run   job board-build" + " " * 30 + r("last 30 days · $22.10 · 71 runs", 33) + "\n\n"
    body += f" {l('', 2)}{l('KEY', 11)}{l('TITLE', 38)}{r('RUNS', 5)}{r('TRIES', 6)}{r('COST', 8)}{r('TO DONE', 9)}{r('REFUSED', 9)}  RUN COST\n"
    for i, c in enumerate(CARDS):
        g = "○" if c[5] == "open" else "✓"
        body += ("▌" if i == 0 else " ") + f"{g} {l(c[0], 11)}{l(c[1], 38)}{r(str(c[2]), 5)}{r(str(c[3]), 6)}{r(f'${c[4]:.2f}', 8)}{r(c[5], 9)}{r(str(c[6]), 9)}  {spark([0.01, 0.31, 0.2, 0.18, 0.22, 0.37, 0.17][:c[2]])}\n"
    body += "\n" * 9
    body += " Move cards between columns with keys\n card:0002 · first check 3 Nov 14:06 · not done · 2 tries\n"
    body += "   groom $0.01 ✓ · build $0.37 ✓ · attach $0.09 · review $0.17 → reply $0.27\n"
    keys = ["[⏎] runs of card:0002  [tab] by day  [/] filter     esc all jobs  ? keys"]
    return body, keys


def cli_a():
    out = f"$ cue stats --since 30d\n{l('RUN', 7)}{l('JOB', 14)}{l('KIND', 7)}{l('STATUS', 9)}{l('KEY', 11)}{l('STARTED', 13)}{r('TOOK', 5)}{r('COST', 8)}{r('CACHE_W', 9)}{r('CACHE_R', 9)}{r('OUT', 7)}{r('TURNS', 6)}{r('TOOLS', 6)}{r('REFUSED', 8)}\n"
    for x in RUNS:
        kind = x[12] if x[12] in ("reply", "attach") else "run"
        st = "failed" if x[12] == "failed" else "done"
        out += f"{l(x[0], 7)}{l(x[1], 14)}{l(kind, 7)}{l(st, 9)}{l(x[2], 11)}{l('Nov 03 14:06', 13)}{r(x[4], 5)}{r(f'${x[5]:.2f}', 8)}{r(x[6], 9)}{r(x[7], 9)}{r(x[8], 7)}{r(str(x[9]), 6)}{r(str(x[10]), 6)}{r(str(x[11]), 8)}\n"
    out += "…\n212 runs · $41.27 · 9 failed · 38 refusals · start-up 8.1M cache tokens (34% of the cost)\n\n"
    out += f"$ cue stats --by item job:board-build\n{l('KEY', 11)}{l('TITLE', 40)}{r('RUNS', 5)}{r('TRIES', 6)}{r('COST', 8)}{r('TO_DONE', 9)}{r('REFUSED', 8)}\n"
    for c in CARDS:
        out += f"{l(c[0], 11)}{l(c[1], 40)}{r(str(c[2]), 5)}{r(str(c[3]), 6)}{r(f'${c[4]:.2f}', 8)}{r(c[5], 9)}{r(str(c[6]), 8)}\n"
    out += "\n$ cue stats --by job\n"
    out += f"{l('JOB', 14)}{r('RUNS', 5)}{r('FAILED', 7)}{r('COST', 9)}{r('PER_RUN', 8)}{r('START-UP', 9)}{r('REFUSED', 8)}\n"
    for j in JOBS:
        out += f"{l(j[0], 14)}{r(str(j[1]), 5)}{r(str(j[2]), 7)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 8)}{r(f'{j[5]}k', 9)}{r(str(j[6]), 8)}\n"
    out += "\n$ cue stats --by day --since 7d\nDAY     RUNS  FAILED    COST  REFUSED\nOct 28    11       0   $2.40        3\n…\n"
    out += "\n$ cue stats --json | head -1\n{\"run\":\"r9t2d\",\"job\":\"board-build\",\"kind\":\"run\",\"status\":\"done\",\"key\":\"card:0001\",\"started\":\"2026-11-03T14:06:49+01:00\",\"seconds\":54,\"cost\":0.3137,\"cache_write\":50099,\"cache_read\":348822,\"output\":7836,\"turns\":19,\"tools\":23,\"refusals\":1}\n"
    with open(os.path.join(D, "cli-A.txt"), "w") as f:
        f.write(out)


def cli_b():
    hi = max(j[3] for j in JOBS)
    out = "$ cue stats\nlast 30 days · $41.27 in 212 runs · $1.38 a day · 9 failed · 38 refusals\n"
    out += f"cost a day  {spark(DAILY)}  most $3.40 on Oct 16\n"
    out += "start-up    8.1M cache tokens before any work · 34% of the cost\n\n"
    out += f"{l('JOB', 14)}{r('RUNS', 5)}{r('FAILED', 7)}{r('COST', 9)}{r('PER RUN', 9)}{r('START-UP', 9)}{r('REFUSED', 8)}  SHARE\n"
    for j in JOBS:
        out += f"{l(j[0], 14)}{r(str(j[1]), 5)}{r(str(j[2]), 7)}{r(f'${j[3]:.2f}', 9)}{r(f'${j[4]:.2f}', 9)}{r(f'{j[5]}k', 9)}{r(str(j[6]), 8)}  {bar(j[3], hi, 20)}\n"
    out += "\nmost expensive items\n"
    for c in CARDS[:3]:
        out += f"{l(c[0], 11)}{l(c[1], 40)}{r(f'${c[4]:.2f}', 7)}{r(str(c[2]), 4)} runs\n"
    out += "\ncue stats runs · cue stats items · --json · --csv\n\n"
    out += "$ cue stats runs job:board-build --since 7d\n"
    out += f"{l('RUN', 7)}{l('KEY', 11)}{l('STARTED', 9)}{r('TOOK', 5)}{r('COST', 8)}{r('CACHE W', 9)}{r('CACHE R', 9)}{r('OUT', 7)}{r('TURNS', 6)}{r('TOOLS', 6)}{r('REFUSED', 8)}\n"
    for x in RUNS:
        if x[1] != "board-build":
            continue
        out += f"{l(x[0], 7)}{l(x[2], 11)}{l(x[3], 9)}{r(x[4], 5)}{r(f'${x[5]:.2f}', 8)}{r(x[6], 9)}{r(x[7], 9)}{r(x[8], 7)}{r(str(x[9]), 6)}{r(str(x[10]), 6)}{r(str(x[11]), 8)}\n"
    with open(os.path.join(D, "cli-B.txt"), "w") as f:
        f.write(out)


for name, fn in [("tui-A", tui_a), ("tui-B", tui_b), ("tui-C", tui_c)]:
    for w, h in [(110, 32), (80, 24)]:
        body, keys = fn(w, h)
        frame(f"{name}-{w}x{h}", w, h, "inbox empty", body, keys)
body, keys = tui_b_cards(110, 32)
frame("tui-B-cards-110x32", 110, 32, "inbox empty", body, keys)
body, keys = tui_c_card(110, 32)
frame("tui-C-drill-card-110x32", 110, 32, "inbox empty", body, keys)
cli_a()
cli_b()
