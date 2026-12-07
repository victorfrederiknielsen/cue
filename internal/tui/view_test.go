package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

func fixture() model {
	now := time.Now().Unix()
	m := newModel(nil, nil)
	m.w, m.h = 120, 36
	m.data = dataMsg{
		status: map[string]any{"runs": 1.0, "max_runs": 4.0},
		jobs: []daemon.JobView{
			{Name: "listen-team-review", Loaded: true, Trigger: "every 3m", Gate: "command", Mode: "auto", Egress: 3,
				State: store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}}, Running: []string{"r7f3a"}, CostToday: 0.41, DailyCost: 5},
			{Name: "review-prs", Loaded: true, Trigger: "manual", Gate: "none", Mode: "auto", Egress: 1, Manual: true,
				State: store.JobState{Paused: true, Holds: map[string]string{"harness": "HTTP 429"}, Conditions: map[string]string{}}},
			{Name: "broken", Error: "broken.yaml: version must be 1", State: store.JobState{Holds: map[string]string{}, Conditions: map[string]string{"invalid": "x"}}},
		},
		inbox:  []daemon.InboxRow{{Kind: "needs_you", Ref: "run:r7f3a", Job: "listen-team-review", Detail: "1 waiting · context#47: \"reason codes?\""}},
		checks: []store.GateCheck{{At: now, Result: "items", Summary: "2 new"}, {At: now - 180, Result: "quiet", Summary: "0 items"}},
		runs:   []store.Run{{ID: "r7f3a", Kind: "run", Status: store.RunDone, Started: now - 60, Ended: now, Cost: 0.31}, {ID: "r6d20", Kind: "run", Status: store.RunRunning, Started: now - 30}},
		items:  []store.Item{{ID: "i4k2q", Status: store.Waiting, SourceID: "reply:acmecorp/context#47:c-1", Key: "C0A", RunID: "r7f3a"}, {ID: "i8s1d", Status: store.Done, SourceID: "pr:acmecorp/mono#1626:opened", Key: "C0A"}},
		run: &runDetail{Run: store.Run{ID: "r7f3a", Job: "listen-team-review", Kind: "run", Status: store.RunDone, NeedsYou: true, Probe: true, Prompt: "/dev:listen-tick C0A headless"},
			Items: []store.Item{{ID: "i4k2q", Status: store.Waiting, SourceID: "reply:acmecorp/context#47:c-1", Question: "reason codes?"}},
			Audit: []store.Egress{{ID: 1, At: now, Decision: "deny", Tool: "Bash", Input: `{"command":"curl -s https://example.com"}`, Reason: "sends data off"}}},
		events: []string{"→ Bash cue report probe", "  Reviewed mono#1632."},
	}
	m.job = "listen-team-review"
	return m
}

func TestScreens(t *testing.T) {
	m := fixture()
	check := func(name string, view string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(view, w) {
				t.Errorf("%s: view does not contain %q", name, w)
			}
		}
		if os.Getenv("SHOW") != "" {
			t.Logf("\n%s", view)
		}
	}
	check("jobs", m.View(), "listen-team-review", "every 3m", "harness hold", "◆ 1 in inbox", "STATE", "2 new", "[n] run now")
	m.screen = scJob
	// The run list has no ID column: the selected run's ID is in the dock.
	check("job runs", m.View(), "[Runs]", "WHAT", "STATUS", "run r7f3a", "running")
	m.tab = tabItems
	check("job items", m.View(), "i4k2q", "question", "C0A", "[r] reply")
	m.screen = scRun
	check("run", m.View(), "run r7f3a", "waits for you", "? reason codes?", "[Message]", "Tools 1 · 1 refused", "[r] reply", "tab tools")
	m.runTab = runTools
	check("run tools", m.View(), "[Tools 1 · 1 refused]", "curl -s https://example.com", "✗ refused", "sends data off", "tab message")
	m.runTab = runMessage
	m.screen = scInbox
	check("inbox", m.View(), "question", "AGE", "[r] reply")
	m.screen = scJobs
	m.data.jobs = nil
	check("empty", m.View(), "No jobs yet", "[N]")
	m.err = os.ErrNotExist
	check("no daemon", m.View(), "daemon is not running", "cue daemon install", "background service")
	if strings.Contains(m.View(), "launchd") {
		t.Error("no daemon: the screen names launchd")
	}
}

func TestKeys(t *testing.T) {
	m := fixture()
	press := func(m model, k string) model {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		nm, _ := m.Update(msg)
		return nm.(model)
	}
	m = press(m, "j")
	if m.cur() != 1 {
		t.Fatalf("j did not move: %d", m.cur())
	}
	m = press(m, "k")
	m = press(m, "enter")
	if m.screen != scJob {
		t.Fatalf("enter did not open the job: %v", m.screen)
	}
	m = press(m, "tab")
	if m.tab != tabItems {
		t.Fatalf("tab did not switch tabs")
	}
	m = press(m, "esc")
	if m.screen != scJobs {
		t.Fatalf("esc did not go back")
	}
	m = press(m, "i")
	if m.screen != scInbox {
		t.Fatalf("i did not open the inbox")
	}
	m = press(m, "?")
	if !m.help || !strings.Contains(m.View(), "one thing on every screen") {
		t.Fatalf("help did not open")
	}
}

func TestDeleteKeyAsksForTheName(t *testing.T) {
	m := fixture()
	m.c = &client.Client{}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	m = nm.(model)
	if m.form == nil || !strings.Contains(m.form.title, "Delete job listen-team-review?") {
		t.Fatalf("D did not open the delete form")
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if nm.(model).form != nil {
		t.Fatal("esc did not close the form")
	}
}

func TestTooltip(t *testing.T) {
	m := fixture()
	if tip := m.tooltip(); tip != "" && !strings.Contains(tip, "\x1b") {
		t.Fatalf("an active job needs no tooltip: %q", tip)
	}
	m.cursor[scJobs] = 1
	if tip := m.tooltip(); !strings.Contains(tip, "clearing the hold keeps your own pause") {
		t.Fatalf("held job tooltip = %q", tip)
	}
	m.cursor[scJobs] = 0
	m.screen = scJob
	m.tab = tabItems
	m.cursor[scJob] = 1
	if tip := m.tooltip(); !strings.Contains(tip, "does not retry") && tip != "" {
		t.Fatalf("items tooltip = %q", tip)
	}
	m.cursor[scJob] = 0
	m.setFlash("paused job:x")
	if tip := m.tooltip(); !strings.Contains(tip, "paused job:x") {
		t.Fatalf("flash = %q", tip)
	}
	if keys := strings.Join(m.footer(), " "); !strings.Contains(keys, "[r] reply") || strings.Contains(keys, "[n] run") {
		t.Fatalf("the keys hide behind the message: %q", keys)
	}
}

// No screen may cut a column into an ellipsis at the common terminal widths.
func TestNoPhantomColumns(t *testing.T) {
	for _, w := range []int{80, 64, 110} {
		m := fixture()
		m.w, m.h = w, 24
		for _, scr := range []screen{scJobs, scInbox} {
			m.screen = scr
			for _, l := range strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n") {
				if strings.HasSuffix(strings.TrimRight(l, " "), "…") && !strings.Contains(l, "?") {
					t.Errorf("w=%d screen=%d: a line ends in an ellipsis: %q", w, scr, l)
				}
			}
		}
	}
}

// At every height the selected row stays in view, and the counts of hidden rows add up.
func TestWindowKeepsTheSelection(t *testing.T) {
	var rows []string
	for i := 0; i < 10; i++ {
		rows = append(rows, fmt.Sprintf("row %d", i))
	}
	for sel := 0; sel < 10; sel++ {
		for n := 1; n <= 11; n++ {
			rs := append([]string(nil), rows...)
			rs[sel] = "▌" + rs[sel]
			out := window(rs, n)
			if len(out) > n {
				t.Fatalf("sel=%d n=%d: %d lines", sel, n, len(out))
			}
			shown, hidden := 0, 0
			found := false
			for _, l := range out {
				l = ansiRe.ReplaceAllString(l, "")
				if t := strings.TrimSpace(l); strings.HasSuffix(t, " more") {
					for _, f := range strings.Fields(t) {
						var k int
						if _, err := fmt.Sscanf(f, "%d", &k); err == nil {
							hidden += k
						}
					}
					continue
				}
				shown++
				found = found || strings.HasPrefix(l, "▌")
			}
			if !found || (n > 1 && shown+hidden != 10) {
				t.Fatalf("sel=%d n=%d: selected shown=%v, %d shown + %d hidden", sel, n, found, shown, hidden)
			}
		}
	}
}

// A short screen drops the detail meta line before the reason.
func TestDetailGivesWayInOrder(t *testing.T) {
	d := block(80, "Login button misaligned", "10s ago · 1 try · item ics5p", "! the run ended without reporting this item", "  last output: x")
	out := layout([]string{"title", listMark, "row 1", "row 2", "row 3"}, d, 6)
	text := strings.Join(out, "\n")
	if strings.Contains(text, "1 try") || strings.Contains(text, "last output") || !strings.Contains(text, "the run ended") {
		t.Fatalf("the detail kept the wrong lines:\n%s", text)
	}
}

// The job detail shows the description, and a short screen drops it before a hold.
func TestJobDetailShowsTheDescription(t *testing.T) {
	m := fixture()
	j := m.data.jobs[1]
	j.Description = "Reviews a PR when you run it."
	d := m.jobDetail(j)
	if text := ansiRe.ReplaceAllString(strings.Join(d, "\n"), ""); !strings.Contains(text, "Reviews a PR when you run it.") || !strings.Contains(text, "harness hold: HTTP 429") {
		t.Fatalf("detail = %s", text)
	}
	out := layout([]string{"title", listMark, "row 1", "row 2", "row 3"}, d, 6)
	text := ansiRe.ReplaceAllString(strings.Join(out, "\n"), "")
	if strings.Contains(text, "Reviews a PR") || !strings.Contains(text, "harness hold: HTTP 429") {
		t.Fatalf("the detail kept the wrong lines:\n%s", text)
	}
	// Without a description, the block has no line for it.
	if n := len(m.jobDetail(m.data.jobs[1])); n != len(d)-1 {
		t.Fatalf("a job without a description has %d lines, with one %d", n, len(d))
	}
}

func TestTakeOverAsksFirst(t *testing.T) {
	m := fixture()
	m.c = &client.Client{}
	m.screen = scJob
	m.cursor[scJob] = 1 // r6d20 is running; the list keeps the daemon's order, newest first
	if keys := strings.Join(m.footer(), " "); !strings.Contains(keys, "[T] take over") {
		t.Fatalf("a running run does not offer T: %q", keys)
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	if f := nm.(model).form; f == nil || !f.confirm || !strings.Contains(f.title, "Take over run r6d20") {
		t.Fatalf("T did not ask: %+v", f)
	}
	m.cursor[scJob] = 0 // r7f3a is done
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	if nm.(model).form != nil {
		t.Fatal("T asked to take over a run that has ended")
	}
}

func TestQueueIsShown(t *testing.T) {
	now := time.Now().Unix()
	m := fixture()
	m.data.queue = &daemon.QueueView{Running: 2, Slots: 4, Queued: 7, Entries: []daemon.QueueEntry{
		{Pos: 1, Kind: daemon.QRun, Job: "deploys", Key: "web", Item: "i1", Items: 3, Since: now - 60, Why: "machine full (4/4)"},
	}}
	m.data.jobs = append(m.data.jobs, daemon.JobView{Name: "deploys", Loaded: true, Trigger: "every 30m", Gate: "command", Mode: "auto",
		Priority: "high", MaxQueue: 50, Queued: 3, QueuePos: 1, QueueWhy: "machine full (4/4)",
		State: store.JobState{Holds: map[string]string{}, Conditions: map[string]string{}, NextCheck: now + 4*60 + 20}})
	view := m.View()
	for _, w := range []string{"2/4 running · 7 queued", "3 queued · next in 4m"} {
		if !strings.Contains(ansiRe.ReplaceAllString(view, ""), w) {
			t.Errorf("jobs: view does not contain %q", w)
		}
	}
	// The detail of the selected job says why its items wait.
	m.job = "deploys"
	m.cursor[scJobs] = 3
	detail := ansiRe.ReplaceAllString(strings.Join(m.jobDetail(m.data.jobs[3]), "\n"), "")
	for _, w := range []string{"3 queued · next at position 1: machine full (4/4)", "high priority"} {
		if !strings.Contains(detail, w) {
			t.Errorf("detail does not contain %q:\n%s", w, detail)
		}
	}
	// A full queue explains the skipped gate check.
	j := m.data.jobs[3]
	j.GateNote = daemon.WhyGateSkip
	if d := ansiRe.ReplaceAllString(strings.Join(m.jobDetail(j), "\n"), ""); !strings.Contains(d, "gate skipped: queue full (limit.max_queue 50)") {
		t.Errorf("detail = %s", d)
	}
	// A ready item in the Items tab says where it waits.
	m.screen, m.tab = scJob, tabItems
	m.data.items = []store.Item{{ID: "i1", Job: "deploys", Key: "web", Status: store.Ready, SourceID: "deploy:web"}}
	m.cursor[scJob] = 0
	if v := ansiRe.ReplaceAllString(m.View(), ""); !strings.Contains(v, "queued at position 1: machine full (4/4)") {
		t.Errorf("items tab does not say why the item waits:\n%s", v)
	}
	// An attach that borrows a slot shows above the limit; no queue, no count.
	m.screen = scJobs
	m.data.queue = &daemon.QueueView{Running: 5, Slots: 4, Borrowed: 1}
	if h := ansiRe.ReplaceAllString(m.header(), ""); !strings.Contains(h, "5/4 running") || strings.Contains(h, "queued") {
		t.Errorf("header = %q", h)
	}
	// No line is wider than the screen.
	for _, w := range []int{64, 80} {
		m.w = w
		m.data.queue.Queued = 12
		for _, l := range strings.Split(m.View(), "\n") {
			if lw := lipgloss.Width(l); lw > w {
				t.Errorf("w=%d: line is %d wide: %q", w, lw, ansiRe.ReplaceAllString(l, ""))
			}
		}
	}
}

// whyFixture is the fixture with the answer of GET /why for the paused job review-prs.
func whyFixture() model {
	m := fixture()
	m.data.why = &daemon.Why{Ref: "job:review-prs", Cause: daemon.CauseModelLimit,
		Text:     "the model's usage limit holds the harness of job:review-prs",
		Evidence: []string{"hold: You've hit your 5-hour limit"},
		Action:   "wait for the limit to reset"}
	return m
}

// The job detail shows the lines of the Why in place of the hold lines.
func TestJobDetailShowsTheWhyLines(t *testing.T) {
	m := whyFixture()
	d := ansiRe.ReplaceAllString(strings.Join(m.jobDetail(m.data.jobs[1]), "\n"), "")
	for _, w := range []string{"cause   model_limit", "usage limit holds the harness", "hold: You've hit your 5-hour limit", "action  wait for the limit to reset"} {
		if !strings.Contains(d, w) {
			t.Errorf("detail does not contain %q:\n%s", w, d)
		}
	}
	if strings.Contains(d, "harness hold: HTTP 429") {
		t.Errorf("the detail lists the hold twice:\n%s", d)
	}
	// An answer for another job is not shown: the block is as it was.
	m.data.why.Ref = "job:other"
	d = ansiRe.ReplaceAllString(strings.Join(m.jobDetail(m.data.jobs[1]), "\n"), "")
	if strings.Contains(d, "cause ") || !strings.Contains(d, "harness hold: HTTP 429") {
		t.Errorf("a late answer for another row shows:\n%s", d)
	}
	m.data.why = nil
	if d := ansiRe.ReplaceAllString(strings.Join(m.jobDetail(m.data.jobs[1]), "\n"), ""); !strings.Contains(d, "harness hold: HTTP 429") {
		t.Errorf("without an answer the block changed:\n%s", d)
	}
}

// The item detail appends the Why lines after the question, and drops the plain error line
// when the evidence holds the same text.
func TestItemDetailShowsTheWhyLines(t *testing.T) {
	it := store.Item{ID: "i1", Status: store.Unsure, Error: "the run ended without reporting this item", Attempts: 2}
	why := &daemon.Why{Ref: "item:i1", Cause: daemon.CausePerson, Text: "the item is unsure",
		Evidence: []string{"error: the run ended without reporting this item", "2 attempts, 0 requeues"}, Action: "cue retry item:i1"}
	d := ansiRe.ReplaceAllString(strings.Join(itemDetail(it, 80, why), "\n"), "")
	for _, w := range []string{"cause   person", "action  cue retry item:i1", "2 attempts, 0 requeues"} {
		if !strings.Contains(d, w) {
			t.Errorf("detail does not contain %q:\n%s", w, d)
		}
	}
	if strings.Contains(d, "! the run ended") {
		t.Errorf("the plain error line stays:\n%s", d)
	}
	d = ansiRe.ReplaceAllString(strings.Join(itemDetail(it, 80, nil), "\n"), "")
	if !strings.Contains(d, "! the run ended without reporting this item") || strings.Contains(d, "cause ") {
		t.Errorf("without an answer the block changed:\n%s", d)
	}
}

// On a short screen the evidence lines go before the cause line, and no line is wider than
// the screen.
func TestWhyEvidenceGivesWayBeforeTheCause(t *testing.T) {
	m := whyFixture()
	m.data.why.Evidence = []string{"hold: " + strings.Repeat("a long reason ", 12), "a second line of evidence"}
	m.data.jobs[1].Description = ""
	d := m.jobDetail(m.data.jobs[1])
	out := layout([]string{"title", listMark, "row 1", "row 2", "row 3"}, d, 8)
	text := ansiRe.ReplaceAllString(strings.Join(out, "\n"), "")
	if !strings.Contains(text, "cause   model_limit") || strings.Contains(text, "a second line of evidence") {
		t.Fatalf("the detail kept the wrong lines:\n%s", text)
	}
	m.w, m.h = 80, 24
	m.screen = scJobs
	m.cursor[scJobs] = 1
	for _, l := range strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n") {
		if lipgloss.Width(l) > 80 {
			t.Errorf("a line is %d wide: %q", lipgloss.Width(l), l)
		}
	}
}

// A gate's reason of 200 bytes, with a control character, makes no line wider than the screen
// and shows no escape character.
func TestWhyReasonOf200BytesFitsTheScreen(t *testing.T) {
	m := whyFixture()
	reason := "PR #12: \x1b[2J" + strings.Repeat("w", 200)
	w := daemon.Why{Ref: "job:review-prs", Cause: daemon.CauseUnlisted, Text: "1 tasks wait", Action: "cue check job:review-prs",
		Evidence: []string{"CUE-9:review@abc: " + reason}}
	m.data.why = &w
	m.w, m.h = 80, 24
	m.screen = scJobs
	m.cursor[scJobs] = 1
	view := m.View()
	if strings.ContainsRune(ansiRe.ReplaceAllString(view, ""), 0x1b) {
		t.Errorf("an escape character reaches the screen")
	}
	for _, l := range strings.Split(ansiRe.ReplaceAllString(view, ""), "\n") {
		if lipgloss.Width(l) > 80 {
			t.Errorf("a line is %d wide: %q", lipgloss.Width(l), l)
		}
	}
}

func TestSpecTab(t *testing.T) {
	m := fixture()
	m.screen, m.tab = scJob, tabSpec
	m.data.spec = &job.Job{Name: "listen-team-review", File: "/x/listen-team-review.yaml", Skill: "dev:listen-tick", Harness: "claude-code",
		Permission: "auto", Model: "sonnet", Trigger: job.Trigger{Every: job.Duration(3 * time.Minute)},
		Gate:   &job.Gate{Command: []string{"./gate.py", "ready"}, Timeout: job.Duration(20 * time.Second)},
		Policy: job.Policy{Commands: []string{"git status"}, Write: []string{"~/code/x/**"}, Egress: []job.EgressRule{{Command: "gh pr comment", Secret: "GH_TOKEN"}}},
		Limit:  job.Limit{MaxRuns: 2, MaxItems: 1, MaxAttempts: 2, Timeout: job.Duration(40 * time.Minute), MaxCost: 3, DailyCost: 20, Priority: "normal", MaxQueue: 50}}
	v := ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"[Spec]", "Run", "/dev:listen-tick", "every 3m", "./gate.py ready", "2 at a time", "$3.00 a run", "priority normal",
		"git status · cue report", "gh pr comment", "secret GH_TOKEN", "[e] edit the file"} {
		if !strings.Contains(v, want) {
			t.Errorf("the spec tab does not show %q", want)
		}
	}
	m.data.spec, m.data.specErr = nil, fmt.Errorf("x.yaml: trigger.every must be at least 30s; policy.commands \"curl\" sends data off this machine (move it to policy.egress)")
	v = ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"does not validate", "trigger.every must be at least 30s", "→ move it to policy.egress"} {
		if !strings.Contains(v, want) {
			t.Errorf("the invalid spec does not show %q", want)
		}
	}
	// tab goes round all four tabs.
	m.tab = tabRuns
	for i := 0; i < 4; i++ {
		nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m = nm.(model)
	}
	if m.tab != tabRuns {
		t.Fatalf("tab did not come back to Runs: %v", m.tab)
	}
}

func TestWebhookInSpecAndGateLog(t *testing.T) {
	t.Setenv("CUE_CONFIG", t.TempDir())
	m := fixture()
	m.h = 60
	m.screen, m.tab = scJob, tabSpec
	m.data.spec = &job.Job{Name: "pr-review", File: "/x/pr-review.yaml", Skill: "review", Harness: "claude-code", Permission: "auto",
		Trigger: job.Trigger{Every: job.Duration(10 * time.Minute), Webhook: &job.Webhook{Secret: "github-hook", Signature: job.SignatureGitHub,
			Events: []string{"pull_request"}, When: map[string][]job.Scalar{"action": {"opened", "synchronize"}, "pull_request.draft": {"false"}},
			Params: map[string]string{"pr": "pull_request.number"}}},
		Params: map[string]job.Param{"pr": {Required: true, Pattern: `^\d+$`}}, ItemID: "pr:{pr}",
		Policy: job.Policy{Commands: []string{"git status"}, Repos: []string{"o/r"}, Env: []string{"T"}, Egress: []job.EgressRule{{Command: "gh pr comment", Secret: "T"}}},
		Limit:  job.Limit{MaxRuns: 1, MaxItems: 1, Priority: "normal", MaxQueue: 50}}
	v := ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"every 10m · on a webhook", "POST /hooks/pr-review", "github · secret github-hook", "pull_request",
		"action is opened or synchronize · pull_request.draft is false", "pr ← pull_request.number", "untrusted payloads"} {
		if !strings.Contains(v, want) {
			t.Errorf("the spec tab does not show %q", want)
		}
	}
	m.tab = tabChecks
	now := time.Now().Unix()
	m.data.hooks = []store.Delivery{
		{At: now + 1, Source: "webhook", Status: store.DeliveryAccepted, Event: "pull_request", Detail: "new item", Item: "i9x2k", Delivery: "72d3162e-cc78-11e3-81ab-4c9367dc0958", Code: 202},
		{At: now - 60, Source: "fire", Status: store.DeliveryFiltered, Event: "push", Detail: "event push is not in events", Code: 200},
	}
	v = ansiRe.ReplaceAllString(m.View(), "")
	for _, want := range []string{"FROM", "webhook", "accepted", "item i9x2k", "72d3162e…", "fire", "filtered", "gate", "2 new", "made item i9x2k; the sender got 202"} {
		if !strings.Contains(v, want) {
			t.Errorf("the gate log does not show %q", want)
		}
	}
	if n := m.listLen(); n != 4 {
		t.Errorf("gate log rows = %d, want 4", n)
	}
}

// A trackpad or a Magic Mouse sends dozens of arrow keys in one swipe. The cursor moves on
// each one, but the screen loads once, when the cursor rests: a load per key queued up and
// froze the screen.
func TestScrollBurstLoadsOnce(t *testing.T) {
	m := fixture()
	m.screen = scJobs
	down := tea.KeyMsg{Type: tea.KeyDown}
	for i := 0; i < 30; i++ {
		nm, cmd := m.Update(down)
		m = nm.(model)
		if cmd == nil {
			t.Fatalf("key %d: no settle tick", i)
		}
	}
	if m.cur() != 2 || m.job != "broken" {
		t.Fatalf("the cursor did not move at once: row %d, job %q", m.cur(), m.job)
	}
	if m.navSeq != 30 {
		t.Fatalf("navSeq = %d, want 30", m.navSeq)
	}
	// The ticks of earlier keys load nothing; only the last one loads.
	for seq := 1; seq < 30; seq++ {
		if _, cmd := m.Update(settledMsg{seq}); cmd != nil {
			t.Fatalf("the tick of key %d loads", seq)
		}
	}
	if _, cmd := m.Update(settledMsg{30}); cmd == nil {
		t.Fatal("the last tick does not load")
	}
	// The same on the inbox; a screen that loads nothing on a move gets no tick.
	m.screen = scInbox
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyUp}); cmd == nil {
		t.Fatal("inbox: no settle tick")
	}
	m.screen = scRun
	if _, cmd := m.Update(down); cmd != nil {
		t.Fatal("run: a move that needs no load returned a command")
	}
}

// A run opens on its newest message, follows new ones while the cursor is on the last
// line, and stays put once the user scrolls up.
func TestRunOpensAtNewestMessage(t *testing.T) {
	m := fixture()
	notes := func(n int) runEvents {
		var ev runEvents
		for i := 1; i <= n; i++ {
			ev.Notes = append(ev.Notes, fmt.Sprintf("note %d", i))
		}
		return ev
	}
	data := m.data
	data.msg = notes(60)
	m = m.open(scRun)
	nm, _ := m.Update(data)
	m = nm.(model)
	if last := m.listLen() - 1; last < 1 || m.cur() != last {
		t.Fatalf("the run opened on row %d, want the last, %d", m.cur(), m.listLen()-1)
	}
	if v := m.View(); !strings.Contains(v, "note 60") || !strings.Contains(v, "more lines") {
		t.Fatalf("the newest note is not in view:\n%s", v)
	}
	// New notes arrive: the view follows them.
	data.msg = notes(70)
	nm, _ = m.Update(data)
	m = nm.(model)
	if m.cur() != m.listLen()-1 || !strings.Contains(m.View(), "note 70") {
		t.Fatalf("the view did not follow new notes: row %d of %d", m.cur(), m.listLen())
	}
	// Scrolled up, it stays where the user put it.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = nm.(model)
	row := m.cur()
	data.msg = notes(80)
	nm, _ = m.Update(data)
	m = nm.(model)
	if m.msgFollow || m.cur() != row {
		t.Fatalf("scrolled up, the view moved: row %d, want %d", m.cur(), row)
	}
	// Back on the last line, it follows again.
	for m.cur() < m.listLen()-1 {
		nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = nm.(model)
	}
	data.msg = notes(90)
	nm, _ = m.Update(data)
	m = nm.(model)
	if !m.msgFollow || m.cur() != m.listLen()-1 {
		t.Fatalf("back at the end, the view does not follow: row %d of %d", m.cur(), m.listLen())
	}
	// Switching back to the Message tab opens it on its newest lines too.
	m.cursor[scRun] = 0
	m.runTab = runTools
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(model)
	if m.runTab != runMessage {
		for m.runTab != runMessage {
			nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
			m = nm.(model)
		}
	}
	if m.cur() != m.listLen()-1 {
		t.Fatalf("the Message tab opened on row %d, want %d", m.cur(), m.listLen()-1)
	}
}
