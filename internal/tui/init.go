package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/initaudit"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// The Init screen audits a repository and shows the audit's findings while they arrive: a
// grid of each unit's steps from idea to production, and the suggestions, which you
// review, write, decline, restore, or delete.

type initPhase int

const (
	initConfirm initPhase = iota // the snapshot is ready; ⏎ starts the audit
	initRunning
	initDone
	initStopped // the run ended without done: canceled or failed
)

// auditBudget is the cost cap of the audit job, in USD.
const auditBudget = 1.50

type initState struct {
	w       *initaudit.Workspace
	phase   initPhase
	run     string
	status  string // the run's status, when a run exists
	started time.Time
	ended   time.Time
	cost    float64
	board   initaudit.Board
	choices initaudit.Choices
	// review is the key of the draft on the screen, and lines describe it.
	review string
	lines  []string
	// read maps a key to the sum of the draft that you reviewed. w writes only that draft.
	read map[string]string
	// asked is why cue could not ask GitHub before the audit.
	asked string
}

// initQuestion is the key of the row that asks which tracker the repository uses.
const initQuestion = "Which tracker?"

type initPreparedMsg struct {
	w   *initaudit.Workspace
	err error
}
type initStartedMsg struct {
	run string
	err error
	// asked is why cue could not ask GitHub, or "" when it asked or had nothing to ask.
	asked string
}
type initDataMsg struct {
	board   initaudit.Board
	choices initaudit.Choices
	status  string
	cost    float64
	started int64
	ended   int64
}
type initDraftMsg struct {
	key, sum string
	lines    []string
	err      error
}

// initPrepare takes the snapshot of a repository: it runs before the confirmation.
func initPrepare(repo string) tea.Cmd {
	return func() tea.Msg {
		w, err := initaudit.Prepare(repo, paths.InitDir())
		return initPreparedMsg{w: w, err: err}
	}
}

// initAskRepo opens the form that asks which repository to audit.
func (m model) initAskRepo() model {
	def := ""
	if m.ini != nil {
		def = m.ini.w.Repo
	} else if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, ".git")); err == nil {
			def = wd
		}
	}
	m.form = newForm("Audit a repository: its folder", []string{"folder"}, nil, []string{def}, func(v []string) tea.Cmd {
		repo := strings.TrimSpace(v[0])
		if strings.HasPrefix(repo, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				repo = filepath.Join(home, repo[2:])
			}
		}
		return initPrepare(repo)
	})
	m.form.verb = "snapshot"
	return m
}

func (m model) initStart() tea.Cmd {
	w, c := m.ini.w, m.c
	return func() tea.Msg {
		asked := ""
		if w.Facts.GitHubRepo() != "" {
			if err := w.AskGitHub(context.Background(), initaudit.GhRunner); err != nil {
				asked = err.Error()
			}
		}
		if canned := os.Getenv("CUE_INIT_FINDINGS"); canned != "" {
			return initStartedMsg{err: w.UseCanned(canned), asked: asked}
		}
		if c == nil {
			return initStartedMsg{err: fmt.Errorf("the daemon is not running: start it with cue daemon")}
		}
		if err := initaudit.InstallAuditJob(paths.InitDir(), paths.JobsDir()); err != nil {
			return initStartedMsg{err: err}
		}
		run, err := initaudit.StartAudit(c, w)
		return initStartedMsg{run: run, err: err, asked: asked}
	}
}

// initLoad reads the findings so far, the decisions, and the state of the audit run.
func (m model) initLoad() tea.Cmd {
	if m.ini == nil || m.ini.phase == initConfirm {
		return nil
	}
	w, run, c, running := m.ini.w, m.ini.run, m.c, m.ini.phase == initRunning
	return func() tea.Msg {
		var d initDataMsg
		if run != "" && c != nil {
			var rd runDetail
			if err := c.Get("/runs/"+run, &rd); err == nil {
				d.status, d.cost, d.started, d.ended = rd.Run.Status, rd.Run.Cost, rd.Run.Started, rd.Run.Ended
			}
		}
		ch := w.Checker()
		ch.ReadParts(initaudit.FindingParts(w.Out()))
		if running && d.status != "" && d.status != store.RunRunning {
			// The run ended: write the checked findings once, for cue init --show.
			w.Result()
		}
		d.choices, _ = initaudit.LoadChoices(initaudit.RepoDir(paths.ShareDir(), w.Slug))
		d.board = initaudit.NewBoard(&ch.F, d.choices, w.Facts)
		return d
	}
}

// initMsg handles the messages of the Init screen.
func (m model) initMsg(msg tea.Msg) (model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case initPreparedMsg:
		if msg.err != nil {
			m.setErr(msg.err.Error())
			return m, nil, true
		}
		m.ini = &initState{w: msg.w, read: map[string]string{}}
		if m.screen != scInit {
			m = m.open(scInit)
		}
		m.cursor[scInit] = 0
		return m, nil, true
	case initStartedMsg:
		if m.ini == nil {
			return m, nil, true
		}
		if msg.err != nil {
			m.setErr("the audit did not start: " + msg.err.Error())
			return m, nil, true
		}
		m.ini.run, m.ini.started, m.ini.phase, m.ini.asked = msg.run, time.Now(), initRunning, msg.asked
		if msg.run == "" {
			m.ini.phase = initDone // canned findings
		}
		return m, m.initLoad(), true
	case initDataMsg:
		if m.ini == nil {
			return m, nil, true
		}
		in := m.ini
		in.board, in.choices, in.cost = msg.board, msg.choices, msg.cost
		if msg.started > 0 {
			in.started = time.Unix(msg.started, 0)
		}
		if msg.ended > 0 {
			in.ended = time.Unix(msg.ended, 0)
		}
		if msg.status != "" {
			in.status = msg.status
			switch {
			case msg.status == store.RunDone:
				in.phase = initDone
			case msg.status != store.RunRunning:
				in.phase = initStopped
			}
		}
		return m, nil, true
	case initDraftMsg:
		if m.ini == nil {
			return m, nil, true
		}
		if msg.err != nil {
			m.setErr(msg.err.Error())
			return m, nil, true
		}
		m.ini.review, m.ini.lines = msg.key, msg.lines
		m.ini.read[msg.key] = msg.sum
		m.cursor[scInit] = 0
		return m, nil, true
	}
	return m, nil, false
}

// initRows are the rows that the list shows: the tracker question first while it is open,
// then the suggestions. A declined or untracked row, and a row that waits for the tracker
// answer, shows only when the filter matches it, for example "declined".
func (m model) initRows() []initaudit.Row {
	if m.ini == nil {
		return nil
	}
	var out []initaudit.Row
	f := strings.ToLower(m.filter)
	if m.ini.board.Ask && f == "" {
		out = append(out, initaudit.Row{Key: initQuestion, State: "asks you", Record: initaudit.Record{Unit: initaudit.RepoUnit}})
	}
	for _, r := range m.ini.board.Rows {
		text := r.Key + " " + r.State
		switch {
		case f != "" && !strings.Contains(text, f):
		case f == "" && (r.Hidden() || r.State == "waits"):
		default:
			out = append(out, r)
		}
	}
	return out
}

// initAsk opens the two-choice form of the tracker question.
func (m model) initAsk() model {
	repo := m.ini.w.Facts.GitHubRepo()
	m.form = newForm("Which tracker does "+repo+" use?\ngithub: issue-intake and pr-link read it on GitHub with the GH_READ secret.\nnone: cue suggests no tracker recipe.",
		[]string{"github or none"}, nil, []string{"github"}, func(v []string) tea.Cmd {
			answer := strings.ToLower(strings.TrimSpace(v[0]))
			return m.initChange("the tracker of "+repo+" is "+answer+"; no job is written yet", func(ch initaudit.Choices) error {
				return ch.AnswerTracker(answer)
			})
		})
	m.form.verb = "answer"
	return m
}

func (m model) initSel() (initaudit.Row, bool) {
	rows := m.initRows()
	if c := m.cur(); c < len(rows) {
		return rows[c], true
	}
	return initaudit.Row{}, false
}

func (m model) initLen() int {
	if m.ini == nil {
		return 0
	}
	if m.ini.review != "" {
		// The review scrolls by its top line, until its last line is in view. The title,
		// the facts, a blank line, and the review's title take 4 rows; the header, the
		// tooltip, the rules, and one key line take 5.
		return max(len(m.ini.lines)-(m.h-9)+1, 1)
	}
	return len(m.initRows())
}

// draft renders the draft of a row. It writes nothing.
func (m model) initDraft(r initaudit.Row) tea.Cmd {
	w, ch := m.ini.w, m.ini.choices
	return func() tea.Msg {
		d, err := initaudit.Render(w, r.Record, paths.ShareDir(), paths.JobsDir(), w.Taints())
		if err != nil {
			return initDraftMsg{err: err}
		}
		return initDraftMsg{key: r.Key, sum: d.Sum, lines: initaudit.DraftLines(d, r.Record, ch[r.Key])}
	}
}

// initChange applies a decision to the repository's choices and saves them.
func (m model) initChange(done string, apply func(initaudit.Choices) error) tea.Cmd {
	slug := m.ini.w.Slug
	return func() tea.Msg {
		dir := initaudit.RepoDir(paths.ShareDir(), slug)
		ch, err := initaudit.LoadChoices(dir)
		if err != nil {
			return errMsg(err.Error())
		}
		if err := apply(ch); err != nil {
			return errMsg(err.Error())
		}
		if err := ch.Save(dir); err != nil {
			return errMsg(err.Error())
		}
		return flashMsg(done)
	}
}

// initWrite writes the draft that you reviewed. The draft is made again, and cue writes
// it only when it is the same as the one you read.
func (m model) initWrite(r initaudit.Row) tea.Cmd {
	w, sum := m.ini.w, m.ini.read[r.Key]
	job := initaudit.JobName(w.Slug, r.Record.Unit, r.Recipe.ID)
	note := ""
	cmd := m.initChange("", func(ch initaudit.Choices) error {
		d, err := initaudit.Render(w, r.Record, paths.ShareDir(), paths.JobsDir(), w.Taints())
		if err != nil {
			return err
		}
		if d.Sum != sum {
			return fmt.Errorf("the draft of %s changed since you read it: press ⏎ to read it again", r.Key)
		}
		note, err = ch.WriteDraft(w, d, r.Record)
		return err
	})
	return func() tea.Msg {
		if msg, ok := cmd().(errMsg); ok {
			return msg
		}
		if note != "" {
			return flashMsg("wrote job:" + job + " (paused). " + note)
		}
		return flashMsg("wrote job:" + job + " (paused) · cue validate job:" + job + ", then u resumes it")
	}
}

// initDelete asks for the job's name, removes the job through the daemon, and removes
// the files that cue wrote for it. The suggestion goes back to new.
func (m model) initDelete(r initaudit.Row) model {
	name := initaudit.JobName(m.ini.w.Slug, r.Record.Unit, r.Recipe.ID)
	c := m.c
	title := fmt.Sprintf("Delete job %s?\nThis cancels its runs, dismisses its open items, and deletes its file, gate, and skill.\nIts run history stays. The suggestion goes back to new.", name)
	var kept []string
	forget := m.initChange("", func(ch initaudit.Choices) error {
		kept = ch.Forget(r.Key)
		return nil
	})
	m.form = newForm(title, []string{"type " + name + " to confirm"}, nil, nil, func(v []string) tea.Cmd {
		if strings.TrimSpace(v[0]) != name {
			return func() tea.Msg { return errMsg("not deleted: the name did not match") }
		}
		return func() tea.Msg {
			var res daemon.RemoveResult
			if err := c.Post("/jobs/"+name+"/remove", nil, &res); err != nil && !strings.Contains(err.Error(), "no job") {
				return errMsg(err.Error())
			}
			if msg, ok := forget().(errMsg); ok {
				return msg
			}
			done := fmt.Sprintf("deleted job:%s: %d runs canceled, %d items dismissed", name, len(res.Canceled), res.Dismissed)
			if len(kept) > 0 {
				done += "; kept " + strings.Join(kept, ", ") + " because you changed it"
			}
			return flashMsg(done)
		}
	})
	m.form.danger = true
	m.form.confirmText = name
	return m
}

// initKey handles the keys of the Init screen, and I everywhere. ok is false for a key
// that the screen leaves to the other screens' handling.
func (m model) initKey(s string) (model, tea.Cmd, bool) {
	if s == "I" {
		switch {
		case m.ini == nil, m.screen == scInit && m.ini.phase != initRunning:
			return m.initAskRepo(), nil, true
		case m.screen != scInit:
			m = m.open(scInit)
		}
		return m, m.initLoad(), true
	}
	if m.screen != scInit || m.ini == nil {
		return m, nil, false
	}
	in := m.ini
	if in.phase == initConfirm {
		switch s {
		case "enter":
			return m, m.initStart(), true
		case "esc":
			// Nothing started, and esc goes back as on every screen. The snapshot stays on
			// disk until cue init --reset.
			m.ini = nil
			return m, nil, false
		}
		return m, nil, s != "q" && s != "ctrl+c" && s != "?"
	}
	if in.review != "" {
		switch s {
		case "esc":
			key := in.review
			in.review, in.lines = "", nil
			m.cursor[scInit] = m.initIndex(key)
			return m, nil, true
		case "enter":
			return m, nil, true
		}
	}
	r, ok := m.initSel()
	if in.review != "" {
		r, ok = m.initRow(in.review)
	}
	if ok && r.Key == initQuestion {
		switch s {
		case "enter":
			return m.initAsk(), nil, true
		case "w", "d", "z", "D":
			m.setNote("⏎ answers the tracker question")
			return m, nil, true
		}
	}
	switch s {
	case "enter":
		if !ok {
			m.setNote("no suggestion to review yet")
			return m, nil, true
		}
		return m, m.initDraft(r), true
	case "w":
		switch {
		case !ok || (r.State != "new"):
			m.setNote("w writes a new suggestion")
		case in.read[r.Key] == "":
			m.setNote("press ⏎ to read the draft first; w writes only what you read")
		default:
			in.review, in.lines = "", nil
			return m, tea.Batch(m.initWrite(r), m.initLoad()), true
		}
		return m, nil, true
	case "d":
		if !ok || r.State != "new" {
			m.setNote("d declines a new suggestion")
			return m, nil, true
		}
		in.review, in.lines = "", nil
		return m, m.initChange("declined "+r.Key+": z puts it back · / declined shows it", func(ch initaudit.Choices) error {
			ch.Decline(r.Key, r.Recipe)
			return nil
		}), true
	case "z":
		if ok && r.State == "untracked" {
			return m, m.initChange("the tracker question is open again", func(ch initaudit.Choices) error {
				delete(ch, initaudit.TrackerKey)
				return nil
			}), true
		}
		if !ok || r.State != "declined" {
			m.setNote("z restores a declined suggestion · / declined shows them")
			return m, nil, true
		}
		return m, m.initChange("restored "+r.Key+" as new; nothing was written or deleted", func(ch initaudit.Choices) error {
			ch.Restore(r.Key)
			return nil
		}), true
	case "D":
		if !ok || (r.State != "written" && r.State != "edited") {
			m.setNote("D deletes the job of a written suggestion")
			return m, nil, true
		}
		if m.c == nil {
			m.setNote("the daemon is not running")
			return m, nil, true
		}
		return m.initDelete(r), nil, true
	case "x":
		if in.phase != initRunning || in.run == "" || m.c == nil {
			m.setNote("x cancels a running audit")
			return m, nil, true
		}
		run := in.run
		m.form = confirm("Cancel the audit, run:"+run+"? The findings so far stay on the screen.", func() tea.Cmd {
			return m.post("/runs/"+run+"/cancel", nil, "canceling the audit")
		})
		return m, nil, true
	}
	return m, nil, false
}

func (m model) initRow(key string) (initaudit.Row, bool) {
	for _, r := range m.ini.board.Rows {
		if r.Key == key {
			return r, true
		}
	}
	return initaudit.Row{}, false
}

func (m model) initIndex(key string) int {
	for i, r := range m.initRows() {
		if r.Key == key {
			return i
		}
	}
	return m.cursor[scInit]
}

// initKeys are the key bar of the Init screen.
func (m model) initKeys() (acts, nav []key) {
	in := m.ini
	if in == nil {
		return nil, []key{{"I", "audit a repository"}, {"esc", m.escLabel()}}
	}
	if in.phase == initConfirm {
		return []key{{"⏎", "start the audit"}}, []key{{"esc", "cancel"}}
	}
	if in.review != "" {
		r, _ := m.initRow(in.review)
		if r.State == "new" {
			acts = []key{{"w", "write"}, {"d", "decline"}}
		}
		return acts, []key{{"j/k", "scroll"}, {"esc", "list"}, {"?", "keys"}}
	}
	if r, ok := m.initSel(); ok && r.Key == initQuestion {
		acts = []key{{"⏎", "answer"}}
	} else if ok {
		acts = []key{{"⏎", "review"}}
		switch r.State {
		case "new":
			if in.read[r.Key] != "" {
				acts = append(acts, key{"w", "write"})
			}
			acts = append(acts, key{"d", "decline"})
		case "declined":
			acts = append(acts, key{"z", "restore"})
		case "untracked":
			acts = append(acts, key{"z", "ask again"})
		case "written", "edited":
			acts = append(acts, key{"D", "delete job"})
		}
	}
	if in.phase == initRunning {
		acts = append(acts, key{"x", "cancel audit"})
	} else {
		nav = append(nav, key{"I", "new audit"})
	}
	return acts, append(nav, key{"/", "filter"}, key{"esc", m.escLabel()}, key{"?", "keys"})
}

var initGlyph = map[string]string{
	"automated": "●", "assisted": "◐", "partial": "◑", "manual": "○", "missing": "✗",
}

// initCell is the glyph of a step: blank when the audit has not read it yet.
func initCell(unit, step, state string) string {
	switch {
	case !initaudit.OnRow(unit, step):
		return stDim.Render("–")
	case state == "unseen":
		return stDim.Render("·")
	}
	return initGlyph[state]
}

// initLegend explains the glyphs in one line of at most w columns: two spaces between the
// parts when they fit, else one, and the note on blank cells only when it fits.
func initLegend(w int) string {
	parts := []string{"● automated", "◐ assisted", "◑ partial", "○ manual", "✗ missing", "· unseen", "– not on row", "blank: not read"}
	for _, sep := range []string{"  ", " "} {
		for n := len(parts); n >= len(parts)-1; n-- {
			if s := "   " + strings.Join(parts[:n], sep); lipgloss.Width(s) <= w {
				return stDim.Render(s)
			}
		}
	}
	return stDim.Render(fit("   "+strings.Join(parts[:len(parts)-1], " "), w))
}

// initStatus is the right side of the title line: the audit's progress, cost, and result.
func (m model) initStatus() string {
	in := m.ini
	n := len(in.board.Rows)
	switch in.phase {
	case initRunning:
		return stBlue.Render(fmt.Sprintf("%s audit %s · %.2f/%.2f USD", spinner(), short2(time.Since(in.started)), in.cost, auditBudget))
	case initDone:
		if in.run == "" {
			return "● done · canned findings · " + plural(n, "suggestion")
		}
		return fmt.Sprintf("● done · %.2f USD · %s", in.cost, plural(n, "suggestion"))
	case initStopped:
		at := ""
		if !in.ended.IsZero() && !in.started.IsZero() {
			at = " at " + short2(in.ended.Sub(in.started))
		}
		s := fmt.Sprintf("%s%s · %.2f/%.2f USD", in.status, at, in.cost, auditBudget)
		if in.status == store.RunFailed {
			return stRed.Render(s)
		}
		return stDim.Render(s)
	}
	return ""
}

// initFacts is the dim line of what cue found without the model.
func initFacts(w *initaudit.Workspace) string {
	var parts []string
	if f := w.Facts; f != nil {
		switch {
		case f.GitHubRepo() != "":
			parts = append(parts, f.GitHubLine())
		case f.Origin != nil:
			parts = append(parts, "origin "+f.Origin.Host+"/"+f.Origin.Repo+" · no tracker recipes")
		default:
			parts = append(parts, "no origin · no tracker recipes")
		}
		if f.Branch != "" {
			parts = append(parts, f.Branch)
		}
		parts = append(parts, plural(len(f.Workflows), "workflow"))
	}
	return strings.Join(parts, " · ")
}

func (m model) viewInit() string {
	in := m.ini
	if in == nil {
		return "\n  No audit yet. I audits a repository: cue reads a snapshot of it, without\n  the network or secrets, and suggests jobs. You choose which jobs it writes.\n"
	}
	if in.phase == initConfirm {
		return m.viewInitConfirm()
	}
	w := in.w
	var b strings.Builder
	title := fmt.Sprintf(" %s %s @ %s", stBold.Render("Init"), w.Slug, w.Snap.Head[:7])
	st := m.initStatus()
	gap := m.w - lipgloss.Width(title) - lipgloss.Width(st) - 1
	b.WriteString(title + strings.Repeat(" ", max(gap, 2)) + st + "\n")
	b.WriteString(" " + stDim.Render(initFacts(w)) + "\n\n")

	if in.review != "" {
		b.WriteString(" " + stBold.Render("Review "+in.review) + stDim.Render(" · nothing is written until you press w") + "\n")
		off := min(m.cur(), max(len(in.lines)-1, 0))
		for _, l := range in.lines[off:] {
			b.WriteString(" " + l + "\n")
		}
		return b.String()
	}

	// The grid: one row per unit, one column per step, and the unit's suggestion count.
	unitW := 6
	for _, u := range in.board.Units {
		unitW = max(unitW, min(len(u)+2, 16))
	}
	cellW := max((m.w-3-unitW-5)/len(initaudit.Steps), 0)
	widths := make([]int, len(initaudit.Steps))
	for i, s := range initaudit.Steps {
		widths[i] = max(len(s)+2, min(cellW, 10))
	}
	hdr := cell("unit", unitW)
	for i, s := range initaudit.Steps {
		hdr += cell(s, widths[i])
	}
	b.WriteString("  " + head(hdr+"sug") + "\n")
	selUnit := ""
	if r, ok := m.initSel(); ok {
		selUnit = r.Record.Unit
	}
	for _, u := range in.board.Units {
		mark := " "
		if u == selUnit {
			mark = "›"
		}
		line := cell(u, unitW)
		for i, s := range initaudit.Steps {
			line += cell(initCell(u, s, in.board.Cells[u][s]), widths[i])
		}
		if n := in.board.Count(u); n > 0 {
			line += fmt.Sprint(n)
		}
		b.WriteString(" " + mark + " " + line + "\n")
	}
	if len(in.board.Units) == 0 {
		b.WriteString(stDim.Render("   no units yet") + "\n")
	}
	b.WriteString(initLegend(m.w) + "\n")
	if in.phase == initStopped {
		b.WriteString("\n   The audit stopped. Blank cells were not read; · means read and unseen.\n")
		b.WriteString("   I starts a new audit.\n")
	}
	b.WriteString("\n")

	// One summary line, then the suggestions.
	declined, untracked, rows := 0, 0, m.initRows()
	for _, r := range in.board.Rows {
		switch r.State {
		case "declined":
			declined++
		case "untracked":
			untracked++
		}
	}
	var sum []string
	if m.filter != "" {
		sum = append(sum, "filter: "+m.filter)
	}
	if wait := in.board.Waiting(); len(wait) > 0 && m.filter == "" {
		verb := "waits"
		if len(wait) > 1 {
			verb = "wait"
		}
		sum = append(sum, fmt.Sprintf("%s %s for the answer", plural(len(wait), "recipe"), verb))
	}
	if declined > 0 && m.filter == "" {
		sum = append(sum, fmt.Sprintf("%d declined, hidden (/ declined shows them)", declined))
	}
	if untracked > 0 && m.filter == "" {
		sum = append(sum, fmt.Sprintf("%d untracked (/ untracked)", untracked))
	}
	if n := len(in.board.Rejected); n > 0 {
		r := in.board.Rejected[n-1]
		sum = append(sum, fmt.Sprintf("rejected by cue: %d · line %d: %s", n, r.Line, r.Reason))
	}
	if len(sum) > 0 {
		b.WriteString(stDim.Render("   "+strings.Join(sum, " · ")) + "\n")
	}
	keyW := 24
	for _, r := range rows {
		keyW = max(keyW, min(len(r.Key)+2, 34))
	}
	b.WriteString(head(cell("  Suggestions", keyW+2)+cell("hand-off", 18)+"state") + "\n" + listMark + "\n")
	c := m.cur()
	for i, r := range rows {
		if r.Key == initQuestion {
			line := "  " + cell(stAmber.Render(r.Key), keyW) + cell("github or none", 18) + stAmber.Render("asks you")
			b.WriteString(row(i == c, m.w, line) + "\n")
			continue
		}
		state := r.State
		switch {
		case r.Before:
			state = "new · declined before"
		case state == "declined":
			state = stDim.Render(state)
		case state == "edited":
			state = "written · edited by you"
		}
		line := "  " + cell(r.Key, keyW) + cell(r.Recipe.From+" → "+r.Recipe.To, 18) + state
		b.WriteString(row(i == c, m.w, line) + "\n")
	}
	if len(rows) == 0 {
		msg := "   no suggestions yet"
		if in.phase != initRunning {
			msg = "   no suggestions"
		}
		b.WriteString(stDim.Render(msg) + "\n")
	}
	if r, ok := m.initSel(); ok {
		b.WriteString(dock + "\n" + strings.Join(m.initDetail(r), "\n"))
	}
	return b.String()
}

// initDetail is the detail block of a suggestion: what it does, its parameters, its
// evidence, and what it may touch.
func (m model) initDetail(r initaudit.Row) []string {
	if r.Key == initQuestion {
		repo := m.ini.w.Facts.GitHubRepo()
		why := "cue did not ask GitHub."
		if m.ini.asked != "" {
			why = "cue could not ask GitHub: " + m.ini.asked + "."
		}
		return block(m.w, r.Key, "asks you",
			why+" The origin is "+repo+" on github.com.",
			"github: "+strings.Join(m.ini.board.Waiting(), " and ")+" read "+repo+" through a gate, with the GH_READ secret.",
			"none: cue suggests no tracker recipe. z on an untracked row asks again.",
			"cue stores your answer with this repository. It writes no job.")
	}
	meta := "read only · " + r.State
	if r.Recipe.Tracker {
		meta += " · reads GitHub"
	}
	var params []string
	for _, p := range r.Recipe.Params {
		if v := r.Record.Params[p.Name]; v != "" {
			params = append(params, p.Name+" "+v)
		}
	}
	body := []string{r.Recipe.Does}
	switch r.State {
	case "declined":
		body = append(body, fmt.Sprintf("You declined it on %s. z puts it back in the list as new; z writes and deletes nothing.", r.Choice.At.Format("2006-01-02")))
	case "written":
		body = append(body, "job:"+initaudit.JobName(m.ini.w.Slug, r.Record.Unit, r.Recipe.ID)+" is written and paused until you resume it. D deletes it.")
	case "edited":
		body = append(body, "You changed "+strings.Join(r.Choice.Edited(), ", ")+". cue leaves your edits alone.")
	}
	body = append(body, "fills "+r.Recipe.Fills+" · "+strings.Join(params, " · "))
	if len(r.Record.Evidence) > 0 {
		e := r.Record.Evidence[0]
		body = append(body, fmt.Sprintf("evidence %s:%d %q", e.Path, e.Line, e.Quote))
	}
	if r.Recipe.Tracker {
		body = append(body, "the gate reads GitHub with GH_READ · the run reads cleaned text only · no network · no secrets")
	} else {
		body = append(body, "reads the item folder only · writes nothing · no network · no secrets")
	}
	return block(m.w, r.Key, meta, body...)
}

// viewInitConfirm asks before the audit starts: what cue copied, what it left out, and
// what the audit may do.
func (m model) viewInitConfirm() string {
	w := m.ini.w
	var b strings.Builder
	fmt.Fprintf(&b, " %s\n\n", stBold.Render(fmt.Sprintf("Audit %s @ %s (%s)?", w.Slug, w.Snap.Head[:7], w.Snap.Branch)))
	fmt.Fprintf(&b, "   %d commits and %d merges in 30 days.", w.Inv.Commits30d, w.Inv.Merges30d)
	if !w.Inv.FetchedAt.IsZero() {
		fmt.Fprintf(&b, " Last fetch: %s. cue does not fetch.", ago(w.Inv.FetchedAt.Unix()))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "   Snapshot: %d of %d tracked files.", len(w.Snap.Files), len(w.Snap.Files)+len(w.Snap.Removed))
	if len(w.Snap.Removed) > 0 {
		b.WriteString(" Removed:")
	}
	b.WriteString("\n")
	for i, r := range w.Snap.Removed {
		if i == 3 && len(w.Snap.Removed) > 4 {
			fmt.Fprintf(&b, "     and %d more\n", len(w.Snap.Removed)-3)
			break
		}
		fmt.Fprintf(&b, "     %s %s\n", r.Path, stDim.Render("("+r.Reason+")"))
	}
	if f := initFacts(w); f != "" {
		b.WriteString("   " + stDim.Render(f) + "\n")
	}
	b.WriteString(dock + "\n")
	body := []string{fmt.Sprintf("The audit is one run in an empty folder with a copy of the snapshot. It has no network and no secrets, and costs at most %.2f USD.", auditBudget)}
	if repo := w.Facts.GitHubRepo(); repo != "" {
		body = append(body, "Before it starts, cue asks GitHub once about "+repo+", read only, with your gh login: are issues on, and how many merged PRs closed an issue in 30 days.")
	}
	body = append(body, "It writes no job. Only w writes one, after you read it.",
		"x stops the audit at any time; the cost so far stays on the screen. The snapshot stays until cue init --reset.")
	b.WriteString(strings.Join(block(m.w, "start", "", body...), "\n"))
	return b.String()
}
