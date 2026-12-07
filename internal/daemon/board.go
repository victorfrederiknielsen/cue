package daemon

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// boardKeyLabel is the label of the key column. A lifecycle file gives none.
const boardKeyLabel = "TASK"

// boardDoneWindow is how long a done task stays on the board.
const boardDoneWindow = 24 * time.Hour

// Board is the view of the tasks of each lifecycle.
type Board struct {
	Lifecycles []BoardLifecycle `json:"lifecycles"`
}

// BoardLifecycle is the board of one lifecycle: what waits for you, and one row for each task.
type BoardLifecycle struct {
	Name     string      `json:"name"`
	KeyLabel string      `json:"key_label"`
	Keyed    bool        `json:"keyed"`
	Items    int         `json:"items"`           // open and recent items of the lifecycle's jobs
	Jobs     int         `json:"jobs"`            // jobs that have such an item
	Error    string      `json:"error,omitempty"` // a broken lifecycle
	Waits    []BoardWait `json:"waits"`
	Rows     []BoardRow  `json:"rows"`
}

// BoardWait is one thing that waits for you, with its one action.
type BoardWait struct {
	Kind     string `json:"kind"`
	Glyph    string `json:"glyph"`
	Task     string `json:"task"`
	Job      string `json:"job"`
	Stage    string `json:"stage"`
	What     string `json:"what"`
	At       int64  `json:"at"`
	Ref      string `json:"ref"`
	Action   string `json:"action"`
	Key      string `json:"key"`
	Command  string `json:"command"`
	PRLink   string `json:"pr_link"`
	PRSeenAt int64  `json:"pr_seen_at"`
}

// BoardStage is one stage of a task and the status of its item.
type BoardStage struct {
	Job    string `json:"job"`
	Status string `json:"status"`
}

// BoardRow is one task.
type BoardRow struct {
	Task     string       `json:"task"`
	Title    string       `json:"title"`
	Stage    string       `json:"stage"`
	Stages   []BoardStage `json:"stages"`
	Status   string       `json:"status"`
	Run      string       `json:"run"`
	PRLink   string       `json:"pr_link"`
	PRSeenAt int64        `json:"pr_seen_at"`
	At       int64        `json:"at"`
	DoneAt   int64        `json:"done_at"`
}

// Counts gives the numbers of the header: the tasks on the board, what waits for you, the
// tasks in flight, and the tasks done.
func (l BoardLifecycle) Counts() (tasks, waits, flight, done int) {
	seen := map[string]bool{}
	for _, r := range l.Rows {
		seen[r.Task] = true
		if r.Status == "done" {
			done++
		} else {
			flight++
		}
	}
	for _, w := range l.Waits {
		if w.Task != "" {
			seen[w.Task] = true
		}
	}
	return len(seen), len(l.Waits), flight, done
}

// PRNumber returns the number of a pull request link, such as "212" for
// https://github.com/o/r/pull/212, or "" when the link has no /pull/<n>.
func PRNumber(link string) string {
	_, rest, ok := strings.Cut(link, "/pull/")
	if !ok {
		return ""
	}
	n := 0
	for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
		n++
	}
	return rest[:n]
}

// boardClean removes the control characters of a text that came from a gate or a person. A
// line break or a tab becomes a space.
func boardClean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// boardGlyph is the glyph of a wait: the glyph of the inbox row, or "◊" for a merge entry.
// A question that the run asks again gets "↻".
func boardGlyph(r InboxRow) string {
	switch r.Kind {
	case "needs_you":
		for _, q := range r.Questions {
			if q.Answer != "" {
				return "↻"
			}
		}
		return "?"
	case "unsure":
		return "~"
	case "stuck", "leaked", "ended_failed":
		return "!"
	case "invalid", "reply_failed":
		return "✗"
	case "merge":
		return "◊"
	}
	return "▲"
}

// boardColour ranks the kinds of waits: red, then amber, then violet.
func boardColour(kind string) int {
	switch kind {
	case "merge", "needs_you":
		return 1
	case "unsure":
		return 2
	}
	return 0
}

// boardStatus turns an item status into the word of a row.
func boardStatus(s string) string {
	switch s {
	case store.InFlight, store.Started:
		return "running"
	}
	return s
}

// boardAction gives the action of a wait: the name, the key, and the command.
func boardAction(kind, ref, detail, job string) (action, key, command string) {
	switch kind {
	case "needs_you":
		return "reply", "r", "cue reply " + ref
	case "stuck", "unsure", "ended_failed":
		return "retry", "R", "cue retry " + ref
	case "hold":
		hold, _, _ := strings.Cut(detail, ":")
		return "clear hold", "h", "cue hold clear job:" + job + " " + hold
	}
	return "open", "⏎", "cue show " + ref
}

// Board builds the board of one lifecycle, or of each lifecycle when the name is empty. A done
// task stays for 24 hours after its end, or without limit with all. Board reads the store and
// makes no network call.
func (d *Daemon) Board(lifecycle string, all bool, now time.Time) (Board, error) {
	views := d.lifecycleViews()
	if lifecycle != "" {
		found := false
		var known []string
		for _, v := range views {
			known = append(known, v.Name)
			found = found || v.Name == lifecycle
		}
		if !found {
			return Board{}, UnknownLifecycle(lifecycle, known)
		}
	}
	inbox := d.Inbox()
	out := Board{Lifecycles: []BoardLifecycle{}}
	for _, v := range views {
		if lifecycle != "" && v.Name != lifecycle {
			continue
		}
		bl := BoardLifecycle{Name: v.Name, KeyLabel: boardKeyLabel, Waits: []BoardWait{}, Rows: []BoardRow{}}
		if v.Error != "" {
			bl.Error = v.Error
			out.Lifecycles = append(out.Lifecycles, bl)
			continue
		}
		d.fillBoard(&bl, v, inbox, all, now)
		out.Lifecycles = append(out.Lifecycles, bl)
	}
	return out, nil
}

// boardTask holds the counted items of one task.
type boardTask struct {
	key   string
	items map[string]store.Item // the newest item of each job
}

// fillBoard fills the waits and rows of a good lifecycle.
func (d *Daemon) fillBoard(bl *BoardLifecycle, v LifecycleView, inbox []InboxRow, all bool, now time.Time) {
	lc, ok := d.Lifecycle(v.Name)
	if !ok {
		return
	}
	var since int64
	if !all {
		since = now.Add(-boardDoneWindow).Unix()
	}
	jobs := lc.Jobs()
	inLC := map[string]bool{}
	order := map[string]int{}
	for i, j := range jobs {
		inLC[j] = true
		order[j] = i
	}
	// An item has no key of its own when its key is the job name, which is the key of an item
	// made before limit.key was set, or the default key that limit.key renders.
	ownKey := func(it store.Item) bool {
		if it.Key == "" || it.Key == it.Job {
			return false
		}
		if j, ok := d.Job(it.Job); ok && it.Key == j.KeyFor(nil) {
			return false
		}
		return true
	}

	items, _ := d.Store.BoardItems(jobs, 0)
	taskKeys := map[string]bool{}
	seenJobs := map[string]bool{}
	for _, it := range items {
		if ownKey(it) {
			taskKeys[it.Key] = true
		}
		recent := !store.Terminal(it.Status) || all || boardEnded(it) >= since
		if it.Status != store.Gone && it.Status != store.Dismissed && recent {
			bl.Items++
			seenJobs[it.Job] = true
		}
	}
	bl.Jobs = len(seenJobs)
	bl.Keyed = len(taskKeys) > 0

	var keys []string
	for k := range taskKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tasks := map[string]*boardTask{}
	if len(keys) > 0 {
		// Every item of a task counts, so that its earlier stages show. The newest item of
		// a job decides, also when it is gone.
		byKey, _ := d.Store.ItemsByKeys(keys, 0)
		for _, it := range byKey {
			t := boardTaskOf(tasks, it.Key)
			if cur, ok := t.items[it.Job]; !ok || it.Updated > cur.Updated {
				t.items[it.Job] = it
			}
		}
		// A gone or dismissed newest item leaves the job without a stage.
		for _, t := range tasks {
			for j, it := range t.items {
				if it.Status == store.Gone || it.Status == store.Dismissed {
					delete(t.items, j)
				}
			}
		}
	}

	bl.Waits = d.boardWaits(v.Name, lc.Stages, inLC, taskKeys, inbox, tasks)

	hasWait := map[string]bool{}
	for _, w := range bl.Waits {
		if w.Task != "" {
			hasWait[w.Task] = true
		}
	}
	last := map[string]bool{}
	for _, s := range lc.Stages {
		if len(s.Then) == 0 {
			last[s.Job] = true
		}
	}
	for _, k := range keys {
		t := tasks[k]
		if t == nil || len(t.items) == 0 || hasWait[k] {
			continue
		}
		if row, ok := boardRowOf(t, order, last, since, all); ok {
			bl.Rows = append(bl.Rows, row)
		}
	}
	sort.SliceStable(bl.Rows, func(i, k int) bool {
		a, b := bl.Rows[i], bl.Rows[k]
		if (a.Status == "done") != (b.Status == "done") {
			return b.Status == "done"
		}
		ta, tb := a.At, b.At
		if a.Status == "done" {
			ta, tb = a.DoneAt, b.DoneAt
		}
		if ta != tb {
			return ta > tb
		}
		return a.Task < b.Task
	})
}

// boardEnded is the time an item ended, or its last update when it has no end time.
func boardEnded(it store.Item) int64 {
	if it.Ended > 0 {
		return it.Ended
	}
	return it.Updated
}

func boardTaskOf(tasks map[string]*boardTask, key string) *boardTask {
	t := tasks[key]
	if t == nil {
		t = &boardTask{key: key, items: map[string]store.Item{}}
		tasks[key] = t
	}
	return t
}

// boardRowOf builds the row of a task. It reports false when the row is not on the board.
func boardRowOf(t *boardTask, order map[string]int, last map[string]bool, since int64, all bool) (BoardRow, bool) {
	var names []string
	for j := range t.items {
		names = append(names, j)
	}
	sort.Slice(names, func(i, k int) bool {
		oi, iok := order[names[i]]
		ok2, kok := order[names[k]]
		switch {
		case iok && kok:
			return oi < ok2
		case iok != kok:
			return iok
		}
		return names[i] < names[k]
	})
	row := BoardRow{Task: t.key, Stages: []BoardStage{}}
	var open, ended *store.Item
	var lastDone []store.Item
	lastOpen, anyOpen := false, false
	for _, j := range names {
		it := t.items[j]
		row.Stages = append(row.Stages, BoardStage{Job: j, Status: boardStatus(it.Status)})
		if it.Status != store.Done {
			anyOpen = true
			if open == nil {
				c := it
				open = &c
			}
		}
		if last[j] {
			if it.Status == store.Done {
				lastDone = append(lastDone, it)
			} else {
				lastOpen = true
			}
		}
		if it.Status == store.Done && (ended == nil || it.Ended > ended.Ended) {
			c := it
			ended = &c
		}
		if it.PRLink != "" && (row.PRLink == "" || it.PRAt > row.PRSeenAt) {
			row.PRLink, row.PRSeenAt = boardClean(it.PRLink), it.PRAt
		}
	}
	done := len(lastDone) > 0 && !lastOpen && !anyOpen
	stage := open
	if done {
		stage = &lastDone[0]
		for i := range lastDone {
			if lastDone[i].Ended > stage.Ended {
				stage = &lastDone[i]
			}
		}
		row.DoneAt = stage.Ended
		if row.DoneAt == 0 {
			row.DoneAt = stage.Updated
		}
		row.Status = "done"
	} else {
		if stage == nil {
			stage = ended
		}
		row.Status = boardStatus(stage.Status)
		if stage != nil && !anyOpen {
			// Every counted item is done, but the last stage has not finished: the task
			// waits for its next stage, so it is not done.
			row.Status = store.Ready
		}
	}
	if stage == nil {
		return row, false
	}
	row.Stage = stage.Job
	row.At = stage.Updated
	if stage.RunID != "" && (stage.Status == store.InFlight || stage.Status == store.Started) {
		row.Run = stage.RunID
	}
	row.Title = boardTitle(t, names, stage)
	switch {
	case done:
		if !all && row.DoneAt < since {
			return row, false
		}
	case !anyOpen:
		if !all && row.At < since {
			return row, false
		}
	}
	return row, true
}

// boardTitle gives the title of a task: data.title of an item, else the title of the item
// of the stage without its leading key.
func boardTitle(t *boardTask, names []string, stage *store.Item) string {
	for _, j := range append([]string{stage.Job}, names...) {
		var data struct {
			Title any `json:"title"`
		}
		if json.Unmarshal(t.items[j].Data, &data) == nil {
			if s, ok := data.Title.(string); ok && s != "" {
				return boardClean(s)
			}
		}
	}
	return boardClean(strings.TrimPrefix(strings.TrimSpace(stage.Title), t.key+" "))
}

// boardWaits builds the waits of a lifecycle: its inbox rows and its merge entries.
func (d *Daemon) boardWaits(name string, stages []job.Stage, inLC, taskKeys map[string]bool, inbox []InboxRow, tasks map[string]*boardTask) []BoardWait {
	waits := []BoardWait{}
	for _, r := range inbox {
		if r.Job == "" {
			continue
		}
		var it *store.Item
		itemID := ""
		switch {
		case strings.HasPrefix(r.Ref, "item:"):
			itemID = strings.TrimPrefix(r.Ref, "item:")
		case len(r.Questions) > 0:
			itemID = r.Questions[0].Item
		}
		if itemID != "" {
			if x, err := d.Store.Item(itemID); err == nil {
				it = &x
			}
		}
		task := ""
		if it != nil && taskKeys[it.Key] {
			task = it.Key
		}
		if !inLC[r.Job] && task == "" {
			continue
		}
		w := BoardWait{Kind: r.Kind, Glyph: boardGlyph(r), Task: task, Job: r.Job, Stage: r.Job,
			What: boardClean(r.Detail), At: r.At, Ref: r.Ref}
		if r.Kind == "needs_you" && len(r.Questions) > 0 {
			w.What = boardClean(r.Questions[0].Question)
			if n := len(r.Questions); n > 1 {
				w.What += fmt.Sprintf(" (+%d more)", n-1)
			}
		}
		if it != nil {
			w.PRLink, w.PRSeenAt = boardClean(it.PRLink), it.PRAt
		}
		w.Action, w.Key, w.Command = boardAction(r.Kind, r.Ref, r.Detail, r.Job)
		waits = append(waits, w)
	}
	for _, s := range stages {
		if s.Approve != "merge" {
			continue
		}
		var keys []string
		for k, t := range tasks {
			if it, ok := t.items[s.Job]; ok && it.Status == store.Done {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			t := tasks[k]
			if slices.ContainsFunc(s.Then, func(j string) bool { _, ok := t.items[j]; return ok }) {
				continue
			}
			it := t.items[s.Job]
			w := BoardWait{Kind: "merge", Glyph: boardGlyph(InboxRow{Kind: "merge"}), Task: k, Job: s.Job, Stage: s.Job,
				At: it.Ended, Ref: "item:" + it.ID, PRLink: boardClean(it.PRLink), PRSeenAt: it.PRAt}
			if w.At == 0 {
				w.At = it.Updated
			}
			if it.PRLink == "" {
				w.What = "no PR link"
			} else {
				w.Action, w.Key, w.Command = "open PR", "o", w.PRLink
				w.What = "PR ready"
				if n := PRNumber(it.PRLink); n != "" {
					w.What = "PR #" + n + " ready"
				}
			}
			waits = append(waits, w)
		}
	}
	sort.SliceStable(waits, func(i, k int) bool {
		a, b := waits[i], waits[k]
		if ca, cb := boardColour(a.Kind), boardColour(b.Kind); ca != cb {
			return ca < cb
		}
		if (a.At == 0) != (b.At == 0) {
			return b.At == 0
		}
		if a.At != b.At {
			return a.At < b.At
		}
		if a.Task != b.Task {
			return a.Task < b.Task
		}
		return a.Ref < b.Ref
	})
	return waits
}
