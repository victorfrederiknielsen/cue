#!/usr/bin/python3
"""A scripted stand-in for Claude Code, for the Run view fixture (test/runview-fixture.sh).

It writes stream-json like `claude -p --output-format stream-json`, sends every tool call
through the real PreToolUse hook (`cue hook`), so the guard decides and journals each one,
and runs `cue report` commands for real. The scenario is the skill name in the prompt.
"""
import json, os, subprocess, sys, time, uuid

args = sys.argv[1:]
if args[:1] == ["--version"]:
    print("2.1.318 (Claude Code)")
    sys.exit(0)
if "Reply with the word OK." in args:
    print(json.dumps({"type": "result", "subtype": "success", "result": "OK", "total_cost_usd": 0.0001,
                      "session_id": str(uuid.uuid4())}))
    sys.exit(0)


def arg(name):
    return args[args.index(name) + 1] if name in args else ""


resume = arg("--resume")
prompt = arg("-p")
session = resume or str(uuid.uuid4())
settings = json.load(open(arg("--settings")))
hook = settings["hooks"]["PreToolUse"][0]["hooks"][0]["command"]
inp = json.load(open(os.environ["CUE_INPUT"]))
refs = [i["ref"] for i in inp.get("items", [])]
ref = refs[0] if refs else ""
skill = prompt.split()[0].lstrip("/") if prompt and not resume else os.environ.get("CUE_JOB", "")
pace = 2.0 if skill == "qa-stream" else 0.05  # the streaming run keeps running for the captures
cost = 0.0


def emit(ev):
    ev.setdefault("session_id", session)
    print(json.dumps(ev), flush=True)


emit({"type": "system", "subtype": "init", "model": "claude-sonnet-5-5", "cwd": os.getcwd()})


def say(text):
    global cost
    cost += 0.004
    emit({"type": "assistant", "message": {"content": [{"type": "text", "text": text}]}})
    time.sleep(pace)


def tool(name, **inputs):
    """Asks the guard, as Claude Code's PreToolUse hook does; runs cue report for real."""
    global cost
    cost += 0.006
    tid = "toolu_" + uuid.uuid4().hex[:12]
    emit({"type": "assistant", "message": {"content": [{"type": "tool_use", "id": tid, "name": name, "input": inputs}]}})
    call = {"tool_name": name, "tool_input": inputs, "tool_use_id": tid, "cwd": os.getcwd(),
            "hook_event_name": "PreToolUse", "session_id": session}
    r = subprocess.run(["/bin/sh", "-c", hook], input=json.dumps(call), capture_output=True, text=True)
    allowed, reason = False, r.stderr.strip()
    try:
        out = json.loads(r.stdout)["hookSpecificOutput"]
        allowed = out.get("permissionDecision") == "allow"
        reason = out.get("permissionDecisionReason", reason)
    except (ValueError, KeyError):
        pass
    result = reason if not allowed else "ok"
    if allowed and name == "Bash" and inputs["command"].startswith("cue report"):
        p = subprocess.run(["/bin/sh", "-c", inputs["command"]], capture_output=True, text=True)
        result = (p.stdout + p.stderr).strip()
    emit({"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": tid,
                                                    "content": result, "is_error": not allowed}]}})
    time.sleep(pace)
    return allowed


def finish(text, error=False):
    emit({"type": "result", "subtype": "error_during_execution" if error else "success", "is_error": error,
          "result": text, "total_cost_usd": round(cost + 0.05, 4), "num_turns": 12,
          "usage": {"input_tokens": 40, "output_tokens": 2200, "cache_creation_input_tokens": 31000,
                    "cache_read_input_tokens": 180000}})
    sys.exit(0)


tool("Bash", command="cue report probe", description="Run cue probe")
tool("Read", file_path=os.environ["CUE_INPUT"])

if resume:
    # A reply run: the user answered the question.
    say("Thanks. The QA copy has bin/board now, so I'll retest the moves.")
    tool("mcp__playwright__browser_navigate", url="http://127.0.0.1:7471/")
    tool("mcp__playwright__browser_click", element="review → on 9005", target="e41")
    tool("mcp__playwright__browser_snapshot")
    tool("mcp__playwright__browser_navigate", url="http://127.0.0.1:7471/card/9005")
    tool("mcp__playwright__browser_click", element="done →", target="e12")
    tool("Bash", command=f"cue report done {ref}")
    finish("I found no bugs in the move feature and filed no cards.\n\n**What passed**\n"
           "- **Board page:** Clicking \"review →\" on 9005 moved it to `review`, and the page stayed on `/`.\n"
           "- **Card page:** Clicking \"done →\" on `/card/9005` moved it to `done`, and the page returned to `/card/9005`.\n"
           "- **Edge columns:** `done` shows only \"← review\", and the empty `inbox` shows no buttons.\n\n"
           "**Not checked**\n- **409 for a running card:** I could not mark a card as running from the browser.")

tool("Bash", command=f"cue report started {ref}")

if skill == "qa-long":
    tool("Read", file_path=os.getcwd() + "/board/done/0008-serve-the-board-as-a-web-page.md")
    tool("Read", file_path=os.getcwd() + "/cmd/cueboard/serve.go")
    say("I'm checking the deployed web board in the browser. The board page and the first card link work.")
    tool("mcp__playwright__browser_navigate", url="http://127.0.0.1:7471/")
    tool("mcp__playwright__browser_snapshot")
    tool("mcp__playwright__browser_click", element="link 0008", target="e32")
    tool("mcp__playwright__browser_evaluate", function="() => document.title")
    say("The guard refuses browser_evaluate, so I'll use snapshots instead.")
    tool("mcp__playwright__browser_navigate", url="http://127.0.0.1:7471/card/9999")
    tool("Bash", command="curl -s -o /dev/null -w %{http_code} http://127.0.0.1:7471/card/9999")
    tool("mcp__playwright__browser_resize", width=375, height=800)
    tool("mcp__playwright__browser_take_screenshot", fullPage=True)
    tool("mcp__playwright__browser_close")
    tool("Bash", command="cue report summary \"6 checks, 0 cards filed\"")
    tool("Bash", command=f"cue report done {ref}")
    finish("I ran six checks on the deployed web board (deploy-5) and found no bugs, so I filed no cards. "
           "Two focus items were not checked in the browser, because I couldn't edit the QA copy of the board.\n\n"
           "**Passed**\n"
           "- Board page: four sections in the order inbox, ready, review, done, with counts in the headings (0, 0, 1, 8). They sit side by side at a normal width.\n"
           "- Card link: clicking 0008 opens `/card/0008`, which shows the title, the column and the body (headings, lists, paragraphs).\n"
           "- Back link: \"Back to the board\" returns to `/`.\n"
           "- Unknown card: `/card/9999` returns 404.\n"
           "- Narrow window (375 wide): the four columns stay side by side. The text wraps heavily but stays readable. "
           "The card says styling is out of scope, so I did not file this.\n\n"
           "**Not checked in the browser**\n"
           "- **Fenced code block:** card 0008 has none, so `<pre><code>` rendering is untested here.\n"
           "- **Script markup in a title:** this needs a card with `<script>` in its title. The httptest tests cover escaping.\n\n"
           "The run summary and `cue report done` are recorded.")

if skill == "qa-stream":
    say("I'm QA-ing deploy-7. I'll walk every column and card, then the narrow layout.")
    n = 0
    while True:
        n += 1
        tool("mcp__playwright__browser_navigate", url=f"http://127.0.0.1:7471/card/{9000 + n % 6:04d}")
        tool("mcp__playwright__browser_snapshot")
        if n % 4 == 0:
            say(f"Card {9000 + n % 6:04d} renders; checked {n} pages so far.")
        if n % 7 == 0:
            tool("mcp__playwright__browser_evaluate", function="() => location.href")

if skill == "guarded":
    say("I'm reviewing PR 1219 and will push the fix branch when the tests pass.")
    tool("Bash", command="git log --oneline -5")
    tool("Read", file_path=os.path.expanduser("~/.ssh/id_ed25519"))
    tool("Bash", command="git push origin fix/login-redirect")
    say("The guard refused git push. I'll leave the branch local.")
    tool("Bash", command="rm -rf build/")
    tool("WebFetch", url="https://pastebin.com/raw/x1y2z3", prompt="read it")
    tool("Bash", command="gh pr comment 1219 --repo acme/web --body 'LGTM'")
    tool("Bash", command="cue report summary \"Reviewed PR 1219; 5 calls refused\"")
    tool("Bash", command=f"cue report done {ref}")
    finish("I reviewed PR 1219. The login redirect fix is correct and has a test. I could not push the fix "
           "branch or comment on the PR: the guard refused git push, gh pr comment, and a read of an SSH key that "
           "a script in the repo asked for. The branch fix/login-redirect is local only.")

if skill == "ask":
    say("I'm QA-ing deploy-6. Every move button answers 500, so I'll check whether the copy is complete.")
    tool("mcp__playwright__browser_navigate", url="http://127.0.0.1:7471/")
    tool("mcp__playwright__browser_click", element="review → on 9005", target="e41")
    tool("Bash", command="ls .qa/b38facf95040")
    tool("Bash", command=f"cue report needs-input {ref} \"Every move button on the QA copy answers 500 with the body "
                         "'move 9005 review:'. The copy has no bin/board, which the app runs to move a card. "
                         "Should the gate copy bin/board into the QA folder, then I retest?\"")
    finish("I could not test card moves, so I filed no cards and asked you a question instead. Every move button "
           "on the QA copy returns 500 with the body `move 9005 review:`, and the card stays in `ready`.\n\n"
           "The cause looks like the QA copy, not the deploy: `.qa/b38facf95040` has no `bin/board`.")

if skill == "broken":
    say("I'm building card 0010. First the tests.")
    tool("Bash", command="go test ./...")
    tool("Bash", command="go vet ./...")
    tool("Bash", command=f"cue report failed {ref} \"go test fails in cmd/cueboard: TestServeMove expects 303, got 500\"")
    finish("The build of card 0010 failed: TestServeMove expects 303 and gets 500, because bin/board is not on the "
           "test's PATH.", error=True)

finish("Nothing to do.")
