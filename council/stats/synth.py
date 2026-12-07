#!/usr/bin/env python3
"""Adds six weeks of sample history to a copy of the cue database: council/stats/synth.py <cue.db>.

Every sample item has a key that starts with "sample:", and every sample run ID starts with
"s", so the sample is never mistaken for real work. The numbers follow the real runs: groom
about $0.01, build $0.20-0.37, review $0.15-0.27, 30-50k start-up tokens a run.
"""
import json, random, sqlite3, sys, time

random.seed(7)
db = sqlite3.connect(sys.argv[1])
now = int(time.time())
ALPHA = "abcdefghijkmnpqrstuvwxyz23456789"
used = set(r[0] for r in db.execute("SELECT id FROM runs"))


def rid(prefix):
    while True:
        x = prefix + "".join(random.choice(ALPHA) for _ in range(4))
        if x not in used:
            used.add(x)
            return x


TITLES = ["Archive cards older than a week", "Search cards by title", "Show the column counts in the header",
          "Colour the card by its cue state", "Undo the last move", "Keyboard help overlay", "Sort cards by age",
          "Filter cards by label", "Show the run cost on each card", "Export the board as Markdown",
          "Persist the selection across reloads", "Wrap long card titles", "Show who moved a card",
          "Confirm before deleting a card", "Group cards by epic", "Mouse support for moving cards",
          "Show a spinner while a run works", "Link a card to its pull request", "Due dates on cards",
          "Highlight cards that wait for an answer", "Collapse empty columns", "Theme for light terminals",
          "Count the open questions per column", "Show the build log of a card", "Pin a card to the top",
          "Rename a column", "Split the board by owner", "Show the review verdict on the card",
          "Daily summary of moved cards", "Command palette", "Fuzzy jump to a card", "Card templates",
          "Attach screenshots to a card", "Limit the work in progress per column", "Show blocked cards"]

FAILS = ["go test failed: board_test.go:41: want 4 columns, got 3", "git commit stopped: the guard denied the signing agent",
         "the build broke: undefined: board.Move", "go vet: main.go:88: unreachable code"]

DENIED = [("Bash", {"command": "git commit -S -m 'card done'"}), ("Bash", {"command": "gofmt -w ."}),
          ("Bash", {"command": "curl -s https://proxy.golang.org/github.com/charmbracelet/bubbletea/@v/list"}),
          ("Bash", {"command": "rm -rf .wt/old"}), ("Write", {"file_path": "~/.zshrc"}),
          ("Bash", {"command": "ls -a . .wt 2>&1; cat go.mod"}), ("WebFetch", {"url": "https://pkg.go.dev/github.com/charmbracelet/lipgloss"})]


def run(job, key, start, kind="run", parent="", status="done", cost=None, model="claude-sonnet-5-5", startup=None,
        refused=0, item=""):
    i = rid("s" if kind == "run" else ("s" if kind == "reply" else "a"))
    if startup is None:
        startup = random.randint(30000, 50000) if kind == "run" else random.randint(300, 6000)
    write = startup + random.randint(2000, 15000) if kind == "run" else startup + random.randint(0, 3000)
    out = random.randint(4000, 6500) if job != "board-groom" else random.randint(400, 900)
    turns = random.randint(8, 24) if job != "board-groom" else random.randint(3, 6)
    tools = turns + random.randint(-2, 4)
    read = write * random.randint(4, 9)
    rate_w, rate_o, rate_r = (4e-6, 10e-6, 0.1e-6) if "sonnet" in model else (0.2e-6, 0.5e-6, 0.01e-6)
    if cost is None:
        cost = write * rate_w + out * rate_o + read * rate_r
    if status == "failed":
        out, turns, tools, read = out // 10, 2, 1, 0
        cost = startup * rate_w + out * rate_o
    took = int(cost * 300) + random.randint(10, 40) if kind != "attach" else random.randint(30, 400)
    if kind == "attach":
        turns, tools, out, read = random.randint(1, 5), random.randint(0, 4), random.randint(300, 1500), write * 3
        cost = write * rate_w + out * rate_o + read * rate_r
    session = "sample-" + i
    failure, reason = ("item", random.choice(FAILS)) if status == "failed" else ("", "")
    db.execute("INSERT INTO runs(id,job,key,kind,status,failure,reason,prompt,session,parent,cost,summary,started,ended,probe) "
               "VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,1)",
               (i, job, key, kind, status, failure, reason, "/" + job, session, parent, round(cost, 6), "sample run",
                start, start + took))
    db.execute("INSERT INTO run_usage(run,input,cache_write,cache_read,output,turns,tools,startup,startup_cost,cost,model,source) "
               "VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",
               (i, turns * 2, write, read, out, turns, max(tools, 0), startup, startup * rate_w, round(cost, 6), model, "sample"))
    for n in range(refused):
        tool, inp = random.choice(DENIED)
        db.execute("INSERT INTO egress_log(run,item,at,tool,input,decision,rule,reason) VALUES(?,?,?,?,?,?,?,?)",
                   (i, item, start + 5 + n, tool, json.dumps(inp), "deny", "", "no rule allows it"))
    for n in range(max(tools - refused, 0)):
        db.execute("INSERT INTO egress_log(run,item,at,tool,input,decision,rule,reason) VALUES(?,?,?,?,?,?,?,?)",
                   (i, item, start + 2 + n, "Bash", json.dumps({"command": "go test ./..."}), "allow", "commands", ""))
    db.execute("INSERT INTO costs(job,day,cost) VALUES(?,date(?,'unixepoch','localtime'),?) "
               "ON CONFLICT(job,day) DO UPDATE SET cost=cost+excluded.cost", (job, start, cost))
    return i, start + took


def item(job, key, title, status, attempts, created, ended, run_id):
    iid = rid("i")
    col = {"board-groom": "inbox#0", "board-build": "ready#1", "board-review": "review#2"}[job]
    db.execute("INSERT INTO items(id,job,source_id,key,title,status,attempts,run_id,created,updated,ended) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
               (iid, job, key + "@" + col, key, title, status, attempts, run_id, created, ended or created, ended))
    return iid


DAY = 86400
t0 = now - 42 * DAY
n = 100
day = 0
while day < 41:
    # Work days have more cards; a few days have none.
    start_of_day = t0 + day * DAY + 9 * 3600
    wd = time.localtime(start_of_day).tm_wday
    cards = 0 if wd >= 5 and random.random() < 0.7 else random.choice([0, 1, 1, 2, 2, 3])
    if day == 27:
        cards = 5  # a busy day with trouble
    for c in range(cards):
        n += 1
        key, title = f"sample:{n:04d}", TITLES[n % len(TITLES)]
        t = start_of_day + c * 5400 + random.randint(0, 1800)
        bad = day == 27 and c < 3
        # groom
        r, t = run("board-groom", key, t, model="claude-haiku-5-5", refused=random.choice([0, 0, 0, 1, 2]))
        item("board-groom", key, title, "done", 0, t - 40, t, r)
        t += random.randint(30, 600)
        # build, sometimes a failed try first; later weeks cost a little more
        drift = 1 + day / 80
        attempts = 0
        created = t
        if bad or random.random() < 0.12:
            r, t = run("board-build", key, t, status="failed", refused=random.randint(2, 5))
            attempts += 1
            t += random.randint(60, 900)
        r, t = run("board-build", key, t, cost=random.uniform(0.20, 0.37) * drift, refused=random.choice([0, 0, 1, 1, 2]) + (3 if bad else 0))
        if random.random() < 0.2:
            a, t = run("board-build", key, t + 60, kind="attach", parent=r)
        item("board-build", key, title, "done", attempts, created, t, r)
        t += random.randint(30, 600)
        # review, sometimes with a reply
        created = t
        r, t = run("board-review", key, t, cost=random.uniform(0.15, 0.27) * drift, refused=random.choice([0, 0, 0, 1]))
        if random.random() < 0.3:
            r, t = run("board-review", key, t + random.randint(120, 3600), kind="reply", parent=r)
        last = day >= 39 and c == cards - 1
        status = random.choice(["waiting", "stuck"]) if last else "done"
        item("board-review", key, title, status, 0, created, 0 if last else t, r)
    day += 1
# An attach whose session transcript is gone: cue has no record of its token use.
t = now - 3 * 3600
db.execute("INSERT INTO runs(id,job,key,kind,status,started,ended,probe) VALUES(?,?,?,?,?,?,?,1)",
           (rid("a"), "board-build", f"sample:{n:04d}", "attach", "done", t, t + 31))
db.commit()
print(f"added sample history: {n - 100} items")
