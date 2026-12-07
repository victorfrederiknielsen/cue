package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/flow"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// errReported means the command already printed its output and why it failed. Main exits 1
// for it without a second message.
var errReported = errors.New("reported")

// writeJobsGrouped writes cue jobs with one table for each lifecycle, then the broken
// lifecycle lines, then the jobs outside a good lifecycle. With no lifecycle file, or with no
// job in a lifecycle, it writes the plain table of writeJobs.
func writeJobsGrouped(dst io.Writer, jobs []daemon.JobView, lcs []daemon.LifecycleView, wide bool) {
	grouped := false
	for _, j := range jobs {
		if j.Lifecycle != "" {
			grouped = true
		}
	}
	if len(lcs) == 0 || !grouped {
		writeJobs(dst, jobs, wide)
		return
	}
	inGood := map[string]bool{}
	blocks := 0
	sep := func() {
		if blocks > 0 {
			fmt.Fprintln(dst)
		}
		blocks++
	}
	for i := range lcs {
		lc := &lcs[i]
		if lc.Error != "" {
			continue
		}
		var members []daemon.JobView
		for _, j := range jobs {
			if j.Lifecycle == lc.Name {
				members = append(members, j)
				inGood[j.Name] = true
			}
		}
		sort.SliceStable(members, func(a, b int) bool { return members[a].Stage < members[b].Stage })
		sep()
		fmt.Fprintln(dst, headingLine(lc.Name, members))
		for _, p := range lc.Problems {
			fmt.Fprintf(dst, "▲ lifecycle: %s\n", p)
		}
		writeJobTable(dst, members, wide, lc, len(lc.Problems) == 0)
	}
	first := true
	for _, lc := range lcs {
		if lc.Error == "" {
			continue
		}
		if first {
			sep()
			first = false
		}
		fmt.Fprintf(dst, "lifecycle %s: %s; %d jobs held (△lifecycle)\n", filepath.Base(lc.File), oneLine(lifecycleReason(lc)), len(lc.Jobs))
	}
	var outside []daemon.JobView
	for _, j := range jobs {
		if !inGood[j.Name] {
			outside = append(outside, j)
		}
	}
	if len(outside) > 0 {
		sep()
		writeJobs(dst, outside, wide)
	}
}

// headingLine is the line above the table of a lifecycle. A part with a count of 0 is left out.
func headingLine(name string, members []daemon.JobView) string {
	var holds, paused, queued int
	var cost float64
	for _, j := range members {
		if len(j.State.Holds) > 0 {
			holds++
		}
		if j.State.Paused {
			paused++
		}
		queued += j.Queued
		cost += j.CostToday
	}
	parts := []string{"LIFECYCLE " + name, fmt.Sprintf("%d jobs", len(members))}
	if holds > 0 {
		parts = append(parts, fmt.Sprintf("%d hold", holds))
	}
	if paused > 0 {
		parts = append(parts, fmt.Sprintf("%d paused", paused))
	}
	if queued > 0 {
		parts = append(parts, fmt.Sprintf("%d queued", queued))
	}
	parts = append(parts, fmt.Sprintf("$%.2f today", cost))
	return strings.Join(parts, " · ")
}

// nextCell is the NEXT cell of a job: its approve label, an arrow, and its first target.
func nextCell(lc *daemon.LifecycleView, jobName string) string {
	if lc == nil {
		return "—"
	}
	for _, s := range lc.Stages {
		if s.Job != jobName {
			continue
		}
		cell := s.Approve + " → —"
		if len(s.Then) > 0 {
			cell = s.Approve + " → " + s.Then[0]
			if len(s.Then) > 1 {
				cell += fmt.Sprintf(" +%d", len(s.Then)-1)
			}
		}
		return cell
	}
	return "—"
}

// lifecycleReason is why a lifecycle shows no flow: its load error without the file name, or
// its handover problems. It is "" for a good lifecycle.
func lifecycleReason(lc daemon.LifecycleView) string {
	if lc.Error != "" {
		if _, after, ok := strings.Cut(lc.Error, ": "); ok {
			return after
		}
		return lc.Error
	}
	return strings.Join(lc.Problems, "; ")
}

// oneLine joins the lines of a text.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// writeCard writes the card of `cue show job:<name>`, then a blank line. full writes every
// line of the card. A job view with no card writes nothing.
func writeCard(dst io.Writer, v daemon.JobView, full bool) {
	if v.Card == nil {
		return
	}
	for _, l := range v.Card.Lines(80, full) {
		fmt.Fprintln(dst, l)
	}
	fmt.Fprintln(dst)
}

// writeLifecycleLine writes the lifecycle line of `cue show job:<name>`. A job outside a
// lifecycle gets no line.
func writeLifecycleLine(dst io.Writer, v daemon.JobView, lcs []daemon.LifecycleView) {
	if v.Lifecycle == "" {
		return
	}
	var lc *daemon.LifecycleView
	for i := range lcs {
		if lcs[i].Name == v.Lifecycle {
			lc = &lcs[i]
		}
	}
	switch {
	case lc == nil:
		fmt.Fprintf(dst, "lifecycle %s\n", v.Lifecycle)
	case lc.Error != "":
		fmt.Fprintf(dst, "lifecycle %s · broken: %s\n", lc.Name, oneLine(lifecycleReason(*lc)))
	case len(lc.Problems) > 0:
		fmt.Fprintf(dst, "lifecycle %s · stage %d of %d · ▲ lifecycle: %s\n", lc.Name, v.Stage, len(lc.Jobs), oneLine(lifecycleReason(*lc)))
	default:
		fmt.Fprintf(dst, "lifecycle %s · stage %d of %d · %s\n", lc.Name, v.Stage, len(lc.Jobs), nextCell(lc, v.Name))
	}
}

// fromText says where a value came from.
func fromText(s daemon.Source, lifecycle string) string {
	text := "from job"
	if s.From == "lifecycle" {
		text = "from lifecycle:" + lifecycle
	}
	if s.Hides != "" {
		text += fmt.Sprintf(" (hides lifecycle:%s: %s)", lifecycle, s.Hides)
	}
	return text
}

// writeSourceLines writes the vars, secrets, cwd, and policy lines of `cue show job:<name>`
// for a job of a lifecycle. Secrets show names only.
func writeSourceLines(dst io.Writer, v daemon.JobView) {
	if v.Lifecycle == "" {
		return
	}
	type line struct{ left, from string }
	var lines []line
	if s := v.Sources; s != nil {
		if len(s.Vars) > 0 {
			lines = append(lines, line{left: "vars"})
			nameW := 0
			for _, x := range s.Vars {
				nameW = max(nameW, utf8.RuneCountInString(x.Name))
			}
			for _, x := range s.Vars {
				lines = append(lines, line{"  " + padRight(x.Name, nameW) + "  " + x.Value, fromText(x, v.Lifecycle)})
			}
		}
		if len(s.Secrets) > 0 {
			same := true
			var names []string
			for _, x := range s.Secrets {
				names = append(names, x.Name)
				if x.From != s.Secrets[0].From {
					same = false
				}
			}
			if same {
				lines = append(lines, line{"secrets  " + strings.Join(names, ", "), fromText(s.Secrets[0], v.Lifecycle)})
			} else {
				lines = append(lines, line{left: "secrets"})
				for _, x := range s.Secrets {
					lines = append(lines, line{"  " + x.Name, fromText(x, v.Lifecycle)})
				}
			}
		}
		if s.Cwd != nil {
			lines = append(lines, line{"cwd      " + s.Cwd.Value, fromText(*s.Cwd, v.Lifecycle)})
		}
		if s.Model != nil {
			lines = append(lines, line{"model    " + s.Model.Value, fromText(*s.Model, v.Lifecycle)})
		}
		if len(s.Limit) > 0 {
			lines = append(lines, line{left: "limit"})
		}
		for _, x := range s.Limit {
			lines = append(lines, line{"  " + x.Name + "  " + x.Value, fromText(x, v.Lifecycle)})
		}
	}
	width := 0
	for _, l := range lines {
		if l.from != "" {
			width = max(width, utf8.RuneCountInString(l.left))
		}
	}
	for _, l := range lines {
		if l.from == "" {
			fmt.Fprintln(dst, l.left)
			continue
		}
		fmt.Fprintf(dst, "%s  %s\n", padRight(l.left, width), l.from)
	}
	fmt.Fprintln(dst, "policy   own; a lifecycle never shares policy")
}

// padRight pads s with spaces to n runes.
func padRight(s string, n int) string {
	if k := n - utf8.RuneCountInString(s); k > 0 {
		return s + strings.Repeat(" ", k)
	}
	return s
}

// findLifecycle returns the lifecycle of a name, or an error that lists the known names.
func findLifecycle(lcs []daemon.LifecycleView, name string) (daemon.LifecycleView, error) {
	var known []string
	for _, lc := range lcs {
		if lc.Name == name {
			return lc, nil
		}
		known = append(known, lc.Name)
	}
	return daemon.LifecycleView{}, daemon.UnknownLifecycle(name, known)
}

// plainLifecycleName refuses a lifecycle name that is not a plain file name.
func plainLifecycleName(name string) error {
	if err := lifecycleinstall.PlainName(name); err != nil {
		return fmt.Errorf("lifecycle name %q must be a plain name", name)
	}
	return nil
}

// resultText is the text of a job line of a lifecycle pause or resume.
func resultText(r daemon.JobResult, verb string) string {
	var text string
	switch r.Result {
	case daemon.ResultPaused:
		text = "paused"
	case daemon.ResultAlreadyPaused:
		text = "already paused"
	case daemon.ResultResumed:
		text = "resumed"
	case daemon.ResultNotPaused:
		text = "not paused"
	case daemon.ResultStaysPaused:
		text = fmt.Sprintf("stays paused (paused by %s) · resume it with: cue resume job:%s", r.PausedBy, r.Job)
	case daemon.ResultHeld:
		var marks, cmds []string
		for _, h := range r.Holds {
			marks = append(marks, "▲"+h)
			cmds = append(cmds, fmt.Sprintf("cue hold clear job:%s %s", r.Job, h))
		}
		text = "stays " + strings.Join(marks, ", ") + " · clear it with: " + strings.Join(cmds, "; ")
	case daemon.ResultFailed:
		text = "failed: " + r.Error
	default:
		text = r.Result
	}
	if verb == "pause" {
		for _, id := range r.Running {
			text += fmt.Sprintf(" · run:%s keeps going", id)
		}
	}
	return text
}

// writeLifecycleResult writes the output of `cue pause lifecycle:<name>` and `cue resume
// lifecycle:<name>`. It returns true when a job failed.
func writeLifecycleResult(dst io.Writer, res daemon.LifecycleResult) bool {
	fmt.Fprintf(dst, "%s lifecycle:%s · %d jobs\n", res.Verb, res.Lifecycle, len(res.Jobs))
	nameW := 0
	for _, r := range res.Jobs {
		nameW = max(nameW, utf8.RuneCountInString("job:"+r.Job))
	}
	counts := map[string]int{}
	runs := 0
	for _, r := range res.Jobs {
		fmt.Fprintf(dst, "  %s  %s\n", padRight("job:"+r.Job, nameW), resultText(r, res.Verb))
		counts[r.Result]++
		if res.Verb == "pause" {
			runs += len(r.Running)
		}
	}
	var parts []string
	for _, w := range []struct{ result, text string }{
		{daemon.ResultPaused, "paused"}, {daemon.ResultAlreadyPaused, "already paused"},
		{daemon.ResultResumed, "resumed"}, {daemon.ResultNotPaused, "not paused"},
		{daemon.ResultStaysPaused, "stays paused"}, {daemon.ResultHeld, "held"},
		{daemon.ResultFailed, "failed"},
	} {
		if n := counts[w.result]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, w.text))
		}
	}
	switch {
	case runs == 1:
		parts = append(parts, "1 run keeps going")
	case runs > 1:
		parts = append(parts, fmt.Sprintf("%d runs keep going", runs))
	}
	fmt.Fprintln(dst, strings.Join(parts, " · "))
	if res.Verb == "pause" && counts[daemon.ResultPaused] > 0 {
		fmt.Fprintf(dst, "undo with: cue resume lifecycle:%s\n", res.Lifecycle)
	}
	failed := counts[daemon.ResultFailed] > 0
	if failed {
		fmt.Fprintf(dst, "retry with: cue %s lifecycle:%s\n", res.Verb, res.Lifecycle)
	}
	return failed
}

// cmdLifecycleVerb runs `cue pause lifecycle:<name>` or `cue resume lifecycle:<name>`.
func cmdLifecycleVerb(c *client.Client, o *out, verb, name string, overBudget bool) error {
	if err := plainLifecycleName(name); err != nil {
		return err
	}
	q := ""
	if overBudget && verb == "resume" {
		q = "?over_budget=1"
	}
	var res daemon.LifecycleResult
	if err := c.Post("/lifecycles/"+name+"/"+verb+q, nil, &res); err != nil {
		return err
	}
	failed := false
	o.print(res, func() { failed = writeLifecycleResult(os.Stdout, res) })
	if o.json {
		for _, r := range res.Jobs {
			if r.Result == daemon.ResultFailed {
				failed = true
			}
		}
	}
	if failed {
		return errReported
	}
	return nil
}

// lostValues says which shared values a job loses when its lifecycle file goes away: the
// vars, the cwd, and the secrets whose origin is the lifecycle. It is "" for a job that loses
// nothing.
func lostValues(s *daemon.Sources) string {
	if s == nil {
		return ""
	}
	var parts []string
	var vars, secrets []string
	for _, v := range s.Vars {
		if v.From == "lifecycle" {
			vars = append(vars, v.Name)
		}
	}
	for _, v := range s.Secrets {
		if v.From == "lifecycle" {
			secrets = append(secrets, v.Name)
		}
	}
	if len(vars) > 0 {
		parts = append(parts, "vars "+strings.Join(vars, ", "))
	}
	if s.Cwd != nil && s.Cwd.From == "lifecycle" {
		parts = append(parts, "cwd")
	}
	if s.Model != nil && s.Model.From == "lifecycle" {
		parts = append(parts, "model")
	}
	for _, l := range s.Limit {
		if l.From == "lifecycle" {
			parts = append(parts, l.Name)
		}
	}
	if len(secrets) > 0 {
		parts = append(parts, "secrets "+strings.Join(secrets, ", "))
	}
	return strings.Join(parts, " · ")
}

// removePlan is the text that `cue remove lifecycle:<name>` shows before it asks.
func removePlan(lc daemon.LifecycleView, lost map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Remove lifecycle:%s?\n", lc.Name)
	fmt.Fprintf(&b, "  file    %s\n", lc.File)
	fmt.Fprintln(&b, "  The jobs stay. Each job loses the shared values below, and fails to load if it has no")
	fmt.Fprintln(&b, "  value of its own.")
	nameW := 0
	for _, n := range lc.Jobs {
		nameW = max(nameW, utf8.RuneCountInString("job:"+n))
	}
	for _, n := range lc.Jobs {
		text := lost[n]
		if text == "" {
			text = "loses nothing"
		}
		fmt.Fprintf(&b, "  %s  %s\n", padRight("job:"+n, nameW), text)
	}
	return b.String()
}

// RemoveLifecycleResult is the JSON output of `cue remove lifecycle:<name>`.
type RemoveLifecycleResult struct {
	Lifecycle string            `json:"lifecycle"`
	File      string            `json:"file"`
	Jobs      []string          `json:"jobs"`
	NotLoaded map[string]string `json:"not_loaded,omitempty"`
}

// cmdRemoveLifecycle deletes the file of a lifecycle. The jobs stay. It asks first unless
// --yes is given.
func cmdRemoveLifecycle(c *client.Client, o *out, name string, yes bool) error {
	if err := plainLifecycleName(name); err != nil {
		return err
	}
	var lcs []daemon.LifecycleView
	if err := c.Get("/lifecycles", &lcs); err != nil {
		return err
	}
	lc, err := findLifecycle(lcs, name)
	if err != nil {
		return err
	}
	// The path comes from the daemon's own list. It must be a file in the jobs folder.
	if filepath.Clean(filepath.Dir(lc.File)) != filepath.Clean(paths.JobsDir()) ||
		!strings.HasSuffix(lc.File, job.LifecycleSuffix) {
		return fmt.Errorf("not removed: %s is not in %s", lc.File, paths.JobsDir())
	}
	if !yes {
		lost := map[string]string{}
		for _, n := range lc.Jobs {
			var v daemon.JobView
			if err := c.Get("/jobs/"+n, &v); err != nil {
				return err
			}
			lost[n] = lostValues(v.Sources)
		}
		fmt.Print(removePlan(lc, lost))
		if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
			return errors.New("not removed: run it in a terminal to confirm, or pass --yes")
		}
		fmt.Print("Type the lifecycle name to confirm: ")
		var answer string
		fmt.Scanln(&answer)
		if strings.TrimSpace(answer) != name {
			return errors.New("not removed")
		}
	}
	if err := os.Remove(lc.File); err != nil {
		return err
	}
	// The install record goes with the file. A lifecycle that was installed before the record
	// existed has none.
	if err := os.Remove(lifecycleinstall.RecordFile(paths.InstallsDir(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(lifecycleinstall.SourceFile(paths.InstallsDir(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := c.Post("/reload", nil, nil); err != nil {
		return err
	}
	res := RemoveLifecycleResult{Lifecycle: name, File: lc.File, Jobs: lc.Jobs, NotLoaded: map[string]string{}}
	for _, n := range lc.Jobs {
		var v daemon.JobView
		if err := c.Get("/jobs/"+n, &v); err == nil && !v.Loaded {
			res.NotLoaded[n] = oneLine(v.Error)
		}
	}
	o.print(res, func() {
		fmt.Printf("Removed lifecycle:%s: file deleted, %d jobs stay.\n", name, len(lc.Jobs))
		for _, n := range lc.Jobs {
			if why, bad := res.NotLoaded[n]; bad {
				fmt.Printf("job:%s does not load: %s\n", n, why)
			}
		}
	})
	return nil
}

// graphWidth is the width of the graph in `cue show lifecycle:<name>`. It is fixed, so the
// output is the same on every terminal and in CI.
const graphWidth = 80

// writeLifecycle writes `cue show lifecycle:<name>`. jobs gives the counts of the graph.
func writeLifecycle(dst io.Writer, lc daemon.LifecycleView, jobs []daemon.JobView) {
	title := fmt.Sprintf("lifecycle:%s  %d jobs", lc.Name, len(lc.Jobs))
	handovers := 0
	for _, s := range lc.Stages {
		handovers += len(s.Then)
	}
	if lc.Error == "" && len(lc.Problems) == 0 {
		title += fmt.Sprintf(" · %d handovers", handovers)
	}
	fmt.Fprintln(dst, title)
	if lc.Error != "" {
		fmt.Fprintf(dst, "▲ lifecycle: %s\n", oneLine(lifecycleReason(lc)))
	}
	for _, p := range lc.Problems {
		fmt.Fprintf(dst, "▲ lifecycle: %s\n", p)
	}
	if lc.Description != "" {
		fmt.Fprintf(dst, "about    %s\n", lc.Description)
	}
	fmt.Fprintf(dst, "file     %s\n", lc.File)
	if lc.Drift != nil {
		for _, l := range lc.Drift.Lines() {
			fmt.Fprintf(dst, "         %s\n", l)
		}
	}
	if lc.Error != "" {
		fmt.Fprintf(dst, "jobs     %s\n", strings.Join(lc.Jobs, ", "))
		return
	}
	if len(lc.Problems) > 0 {
		// The problem lines are above. A lifecycle with a problem has no flow to draw.
		fmt.Fprintln(dst, "stages")
		for _, s := range lc.Stages {
			fmt.Fprintf(dst, "  %d %s\n", s.Stage, s.Job)
		}
	} else {
		for _, l := range flow.Graph(lc, jobs, graphWidth) {
			fmt.Fprintln(dst, l.Plain())
		}
	}
	if len(lc.Vars) > 0 {
		fmt.Fprintln(dst, "vars")
		keys := make([]string, 0, len(lc.Vars))
		keyW := 0
		for k := range lc.Vars {
			keys = append(keys, k)
			keyW = max(keyW, utf8.RuneCountInString(k))
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(dst, "  %s  %s\n", padRight(k, keyW), lc.Vars[k])
		}
	}
	if len(lc.Secrets) > 0 {
		fmt.Fprintf(dst, "secrets  %s\n", strings.Join(lc.Secrets, ", "))
	}
	if lc.Cwd != "" {
		fmt.Fprintf(dst, "cwd      %s\n", lc.Cwd)
	}
	if lc.Model != "" {
		fmt.Fprintf(dst, "model    %s\n", lc.Model)
	}
	if len(lc.Limit) > 0 {
		fmt.Fprintln(dst, "limit")
		keys := make([]string, 0, len(lc.Limit))
		keyW := 0
		for k := range lc.Limit {
			keys = append(keys, k)
			keyW = max(keyW, utf8.RuneCountInString(k))
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(dst, "  %s  %s\n", padRight(k, keyW), lc.Limit[k])
		}
	}
}

// validateLifecycle checks one lifecycle file against the jobs in the jobs folder and prints
// the result. It returns the number of problems found: 0 or 1 lifecycle.
func validateLifecycle(name string, lcs *job.Lifecycles, cfg config.Config) int {
	var problems []string
	l := lcs.OK[name]
	switch err, file := lcs.Errs[name], lcs.Files[name]; {
	case file == "":
		problems = []string{"no file " + name + job.LifecycleSuffix + " in " + paths.JobsDir()}
	case err != nil:
		problems = splitProblems(err)
	default:
		jobs := map[string]*job.Job{}
		for _, n := range l.Jobs() {
			if j, err := job.LoadFileIn(filepath.Join(paths.JobsDir(), n+".yaml"), l); err == nil {
				jobs[n] = j
			}
		}
		problems = l.CheckHandovers(jobs)
		for _, s := range l.Secrets {
			if err := config.CheckSource(s, cfg.Secrets[s]); err != nil {
				problems = append(problems, err.Error())
			}
		}
	}
	if len(problems) > 0 {
		fmt.Printf("✗ lifecycle:%s is invalid\n", name)
		for _, p := range problems {
			fmt.Printf("    %s\n", p)
		}
		return 1
	}
	fmt.Printf("✓ lifecycle:%s is valid · %d jobs · %d handovers\n", name, len(l.Stages), l.Handovers())
	if l.Description != "" {
		fmt.Printf("    about     %s\n", l.Description)
	}
	return 0
}

// splitProblems turns a load error "file: a; b" into its problems.
func splitProblems(err error) []string {
	msg := err.Error()
	if _, after, ok := strings.Cut(msg, ": "); ok {
		msg = after
	}
	return strings.Split(msg, "; ")
}
