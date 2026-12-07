// Package cli implements the cue command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
	usagepkg "github.com/victorfrederiknielsen/cue/internal/usage"
)

// TUI is set by the tui package, so the CLI does not import it.
var TUI func() int

const usage = `cue starts skills on events.

Usage:
  cue                                   open the TUI
  cue daemon [install|uninstall|status] run or manage the daemon
  cue version                           print the version of this binary
  cue doctor [--canaries]               check the installation
  cue init <name> [--manual]            write an example job (paused)
  cue validate [job:<name>]             check job files
  cue validate job:<name> --gate <file> read a new gate's types against the job's open items
  cue gate init <file>.ts [--force]     write the TypeScript gate kit, and a template gate
  cue job render <file>.job.ts [--trust-source]
                                        run a job source and write its job file (<file>.yaml);
                                        --trust-source: no permission grant; use it only for a
                                        source that you trust
  cue validate --render [<file>.job.ts ...]
                                        render again and compare with the job file; runs the
                                        source, so render only a source that you trust
  cue jobs [--wide]                     list jobs; --wide adds the description
  cue check job:<name>                  run the gate once; store nothing
  cue run job:<name> [--param k=v] [--no-gate] [--force] [--once]
  cue fire job:<name> --data <json>|@<file>|- [--event <name>] [--delivery <id>]
                                        send a webhook delivery, without a signature
  cue webhook forward status            the state of each gh webhook forward process
  cue pause|resume job:<name> | lifecycle:<name> | --all
  cue install lifecycle:<name> [--from <dir>]
                                        write a lifecycle, its jobs, gates, and skills; all or none
  cue update [--commit <sha>]           build origin/main in a temporary worktree, install the daemon,
                                        and install each lifecycle of this checkout; a stale checkout
                                        is refused; it applies to the next run
  cue remove lifecycle:<name> [--yes]   delete the lifecycle file; the jobs stay
  cue hold clear job:<name> <hold>
  cue runs [job:<name>] [--status s] [--needs-you] [--follow]
  cue show <ref> [--full]               job:<name> starts with its card; --full prints every line
                                        lifecycle:<name> draws the graph; its counts leave out work that waits for a merge
  cue why item:<id> | job:<name>         why it does not move: one cause, the evidence, the action
  cue reply run:<id> [--answer item:<id>=<text> ...] [--message <text>] [--wait]
  cue attach run:<id> [--new-window] [--take-over]   --take-over stops a running run first
  cue cancel run:<id>
  cue retry item:<id> | run:<id>
  cue dismiss <ref> ...
  cue items [job:<name>] [--status s]
  cue item clean item:<id>              remove the folder of an item whose ended hook fails
  cue clean [--older-than <dur>] [--yes]   list the run and item folders that cue can delete, then delete them
  cue queue [job:<name>]              what waits for a slot, in start order, and why
  cue inbox [--count]
  cue board [lifecycle:<name>] [--all] [--wide]
                                        the tasks of a lifecycle, and what waits for you
  cue audit [job:<name> | run:<id>]
  cue stats [job:<name>] [item:<key>] [--since 30d] [--by run|item|job|day] [--wide] [--csv]
  cue logs <ref>                        run:<id> its output; item:<id> its hooks' output
  cue guard test job:<name> -- <command> | --tool <name> --input <json>
  cue cursor reset job:<name>
  cue rm job:<name> [--yes]             cancel its runs, dismiss its items, delete its file
  cue harness status|probe [name]
  cue watchdog

Inside a run:
  cue report probe|started|done|failed|needs-input|summary ...
  cue report summary <first line> [--result <link>] [--not-done <text>] [--waits <text>]
  cue exec --grant <id> -- <command>

Limits and the queue:
  max_runs (config, 4) counts every Claude session that cue starts: runs, replies,
  manual runs, and model gate checks (at most max_gates, 2). Command gates are free.
  An attach never waits; it may borrow a slot above the limit. What does not fit
  waits in the queue: queued replies first, then manual runs, then the rest by job
  priority (limit.priority), in turns across jobs. A job keeps at most
  limit.max_queue (50) ready items; then cue skips its gate check.

Every command takes --json.
`

// Main runs the command line and returns the exit code.
func Main(args []string) int {
	if len(args) == 0 {
		if TUI != nil {
			return TUI()
		}
		fmt.Print(usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	asJSON := false
	var filtered []string
	for _, a := range rest {
		if a == "--json" {
			asJSON = true
			continue
		}
		filtered = append(filtered, a)
	}
	rest = filtered
	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return 0
	case "version", "--version":
		return cmdVersion(asJSON)
	case "hook":
		return cmdHook(rest)
	case "canary-dial": // hidden: the sandbox canaries of cue doctor call it
		return cmdCanaryDial(rest)
	case "shot": // hidden: the gate of a council job renders screen images with it
		return cmdShot(rest)
	case "report":
		return cmdReport(rest)
	case "exec":
		return cmdExec(rest)
	case "shim":
		return cmdShim(rest)
	case "daemon":
		return cmdDaemon(rest)
	case "watchdog":
		return cmdWatchdog(rest)
	case "harness":
		if len(rest) > 0 && (rest[0] == "install" || rest[0] == "upgrade") {
			return cmdHarnessInstall(rest[1:])
		}
	case "validate":
		return cmdValidate(rest, asJSON)
	case "init":
		if len(rest) > 0 && isRepoArg(rest[0]) {
			return cmdInitRepo(rest, asJSON)
		}
		return cmdInit(rest)
	case "mark":
		return cmdMark(rest)
	case "gate":
		return cmdGate(rest)
	case "job":
		return cmdJob(rest)
	case "doctor":
		return cmdDoctor(rest)
	}
	c, err := client.New()
	if err != nil {
		return fail(err)
	}
	o := &out{json: asJSON}
	var e error
	switch cmd {
	case "jobs", "ls":
		e = cmdJobs(c, o, rest)
	case "check":
		e = cmdCheck(c, o, rest)
	case "run":
		e = cmdRun(c, o, rest)
	case "fire":
		e = cmdFire(c, o, rest)
	case "webhook":
		e = cmdWebhook(c, o, rest)
	case "pause", "resume":
		e = cmdPause(c, o, cmd, rest)
	case "hold":
		e = cmdHold(c, o, rest)
	case "runs":
		e = cmdRuns(c, o, rest)
	case "show":
		e = cmdShow(c, o, rest)
	case "why":
		e = cmdWhy(c, o, rest)
	case "reply":
		e = cmdReply(c, o, rest)
	case "attach":
		return cmdAttach(c, rest)
	case "cancel":
		e = postRef(c, o, rest, "run", "/runs/%s/cancel", "canceling %s")
	case "retry":
		e = cmdRetry(c, o, rest)
	case "dismiss":
		e = cmdDismiss(c, o, rest)
	case "items":
		e = cmdItems(c, o, rest)
	case "item":
		e = cmdItem(c, o, rest)
	case "clean":
		e = cmdClean(c, o, rest)
	case "queue":
		e = cmdQueue(c, o, rest)
	case "inbox":
		e = cmdInbox(c, o, rest)
	case "board":
		e = cmdBoard(c, o, rest)
	case "audit":
		e = cmdAudit(c, o, rest)
	case "stats":
		e = cmdStats(c, o, rest)
	case "logs":
		e = cmdLogs(c, o, rest)
	case "guard":
		e = cmdGuard(c, o, rest)
	case "cursor":
		e = cmdCursor(c, o, rest)
	case "harness":
		e = cmdHarness(c, o, rest)
	case "rm", "remove":
		e = cmdRemove(c, o, rest)
	case "install":
		e = cmdInstall(c, o, rest)
	case "update":
		e = cmdUpdate(c, o, rest)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if e == errReported {
		return 1
	}
	if e != nil {
		return fail(e)
	}
	return 0
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "cue: "+err.Error())
	return 1
}

type out struct{ json bool }

func (o *out) print(v any, text func()) {
	if o.json {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
		return
	}
	text()
}

func table() *tabwriter.Writer { return tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0) }

// ref splits "job:x" into the kind and the name. A bare name gets the default kind.
func ref(s, def string) (string, string) {
	if k, v, ok := strings.Cut(s, ":"); ok && (k == "job" || k == "run" || k == "item" || k == "harness" || k == "lifecycle") {
		return k, v
	}
	return def, s
}

func needArg(args []string, what string) (string, error) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a, nil
		}
	}
	return "", fmt.Errorf("give %s", what)
}

// progressLines are the progress and pr lines of `cue show item:<id>`. It leaves out a
// line that has no value.
func progressLines(it store.Item) []string {
	var out []string
	if p := it.Progress; p != nil && p.Text != "" {
		out = append(out, fmt.Sprintf("progress  %s (%s ago)", p.Text, ago(p.At)))
	}
	if it.PRLink != "" {
		var notes []string
		// The gate marks the PR ready for review in the ended hook.
		if !store.Terminal(it.Status) {
			notes = append(notes, "draft")
		}
		if it.PRAt > 0 {
			notes = append(notes, "updated "+ago(it.PRAt)+" ago")
		}
		l := "pr        " + it.PRLink
		if len(notes) > 0 {
			l += " (" + strings.Join(notes, ", ") + ")"
		}
		out = append(out, l)
	}
	return out
}

func ago(ts int64) string {
	if ts == 0 {
		return "—"
	}
	d := time.Since(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func clock(ts int64) string {
	if ts == 0 {
		return "—"
	}
	return time.Unix(ts, 0).Format("15:04")
}

// JobState is a job's state as one short text.
func JobState(v daemon.JobView) string {
	if !v.Loaded {
		return "invalid"
	}
	var parts []string
	if v.State.Paused {
		parts = append(parts, "paused")
	}
	var holds []string
	for h := range v.State.Holds {
		holds = append(holds, h)
	}
	sort.Strings(holds)
	for _, h := range holds {
		parts = append(parts, "▲"+h)
	}
	for c := range v.State.Conditions {
		parts = append(parts, "△"+c)
	}
	if len(parts) == 0 {
		return "active"
	}
	return strings.Join(parts, " ")
}

// jobsArgs parses the arguments of cue jobs and returns whether --wide is set.
func jobsArgs(args []string) (wide bool, err error) {
	for _, a := range args {
		if a != "--wide" {
			return false, fmt.Errorf("jobs: unknown argument %q (cue jobs [--wide] [--json])", a)
		}
		wide = true
	}
	return wide, nil
}

func cmdJobs(c *client.Client, o *out, args []string) error {
	wide, err := jobsArgs(args)
	if err != nil {
		return err
	}
	var jobs []daemon.JobView
	if err := c.Get("/jobs", &jobs); err != nil {
		return err
	}
	var lcs []daemon.LifecycleView
	if !o.json {
		lcs, err = getLifecycles(c)
		if err != nil {
			return err
		}
	}
	o.print(jobs, func() {
		if len(jobs) == 0 {
			fmt.Println("No jobs yet. Write one with: cue init <name>")
			return
		}
		writeJobsGrouped(os.Stdout, jobs, lcs, wide)
	})
	return nil
}

// getLifecycles reads GET /lifecycles. An older daemon answers 404 before it restarts: the
// list is then empty.
func getLifecycles(c *client.Client) ([]daemon.LifecycleView, error) {
	var lcs []daemon.LifecycleView
	if err := c.Get("/lifecycles", &lcs); err != nil {
		if strings.HasPrefix(err.Error(), "404") {
			return nil, nil
		}
		return nil, err
	}
	return lcs, nil
}

// writeJobs writes the table of cue jobs. With wide, the last column is the description.
func writeJobs(dst io.Writer, jobs []daemon.JobView, wide bool) {
	writeJobTable(dst, jobs, wide, nil, false)
}

// writeJobTable writes one table of jobs. With a lifecycle, the JOB cell has the stage
// number. With next, the table has the NEXT column, after TODAY.
func writeJobTable(dst io.Writer, jobs []daemon.JobView, wide bool, lc *daemon.LifecycleView, next bool) {
	w := tabwriter.NewWriter(dst, 2, 4, 2, ' ', 0)
	header := "JOB\tTRIGGER\tGATE\tMODE\tSTATE\tRUNNING\tQUEUED\tTODAY"
	if next {
		header += "\tNEXT"
	}
	if wide {
		header += "\tDESCRIPTION"
	}
	fmt.Fprintln(w, header)
	for _, j := range jobs {
		running := "—"
		if len(j.Running) > 0 {
			running = "run:" + strings.Join(j.Running, ",")
		}
		queued := "—"
		if j.Queued > 0 {
			queued = fmt.Sprint(j.Queued)
		}
		name := j.Name
		if lc != nil {
			name = fmt.Sprintf("%d %s", j.Stage, j.Name)
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s·%d↗\t%s\t%s\t%s\t$%.2f/%.0f", name, j.Trigger, j.Gate, j.Mode, j.Egress, JobState(j), running, queued, j.CostToday, j.DailyCost)
		if next {
			line += "\t" + nextCell(lc, j.Name)
		}
		if wide {
			desc := "—"
			if j.Description != "" {
				desc = j.Description
			}
			line += "\t" + desc
		}
		fmt.Fprintln(w, line)
	}
	w.Flush()
}

func cmdCheck(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "job:<name>")
	if err != nil {
		return err
	}
	_, name := ref(a, "job")
	var res daemon.CheckResult
	if err := c.Post("/jobs/"+name+"/check", nil, &res); err != nil {
		return err
	}
	o.print(res, func() {
		fmt.Printf("check job:%s · dry run: no items, no cursor stored\n", name)
		fmt.Printf("input   cursor %s · %d open\n", string(res.Input.Cursor), len(res.Input.Open))
		if res.Error != "" {
			fmt.Printf("error   %s\n", res.Error)
			if res.Stderr != "" {
				fmt.Printf("stderr  %s\n", strings.ReplaceAll(res.Stderr, "\n", "\n        "))
			}
			return
		}
		for _, it := range res.Output.Items {
			st := "new"
			if s, ok := res.Known[it.ID]; ok {
				st = "known (" + s + ")"
			}
			fmt.Printf("item    %-14s %s  %s\n", st, it.ID, it.Title)
		}
		for _, g := range res.Output.Gone {
			fmt.Printf("gone    %s\n", g)
		}
		fmt.Printf("cursor  %s\n", string(res.Output.Cursor))
		fmt.Printf("prompt  %s\n", res.Prompt)
		fmt.Printf("cost    $%.4f\n", res.Output.Cost)
	})
	return nil
}

type kv map[string]string

func (k kv) String() string { return fmt.Sprint(map[string]string(k)) }
func (k kv) Set(s string) error {
	a, b, ok := strings.Cut(s, "=")
	if !ok {
		return errors.New("use k=v")
	}
	k[a] = b
	return nil
}

func cmdRun(c *client.Client, o *out, args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	params := kv{}
	fs.Var(params, "param", "a param, k=v")
	noGate := fs.Bool("no-gate", false, "skip the gate")
	force := fs.Bool("force", false, "run a done item again")
	once := fs.Bool("once", false, "run a paused job once")
	a, err := needArg(args, "job:<name>")
	if err != nil {
		return err
	}
	if err := fs.Parse(without(args, a)); err != nil {
		return err
	}
	_, name := ref(a, "job")
	var res map[string]any
	if err := c.Post("/jobs/"+name+"/run", map[string]any{"params": params, "skip_gate": *noGate, "force": *force, "once": *once}, &res); err != nil {
		return err
	}
	o.print(res, func() {
		if m, ok := res["message"]; ok {
			fmt.Println(m)
			return
		}
		if r, ok := res["run"].(string); ok && r != "" {
			fmt.Printf("run:%s started · follow it with: cue show run:%s\n", r, r)
			return
		}
		if ch, ok := res["check"].(map[string]any); ok {
			if cm, ok := ch["commit"].(map[string]any); ok {
				fmt.Printf("checked: %v new, %v known, %v gone", cm["New"], cm["Ignored"], cm["Gone"])
				if n, _ := cm["Deferred"].(float64); n > 0 {
					fmt.Printf(", %v deferred (queue full; the cursor stays)", cm["Deferred"])
				}
				fmt.Println()
				if q, ok := res["queued"].([]any); ok && len(q) > 0 {
					fmt.Printf("%d waiting in the queue · see them with: cue queue job:%s\n", len(q), name)
				}
				return
			}
		}
		fmt.Println("nothing to run")
	})
	return nil
}

func without(args []string, x string) []string {
	var out []string
	for _, a := range args {
		if a != x {
			out = append(out, a)
		}
	}
	return out
}

func cmdPause(c *client.Client, o *out, verb string, args []string) error {
	path := ""
	for _, a := range args {
		if a == "--all" {
			path = "/" + verb + "-all"
		}
	}
	q := ""
	for _, a := range args {
		if a == "--over-budget" {
			q = "?over_budget=1"
		}
	}
	target, targetErr := needArg(args, "lifecycle:<name>, job:<name>, or --all")
	if path != "" && targetErr == nil {
		return errors.New("give lifecycle:<name>, job:<name>, or --all, not both")
	}
	if path == "" {
		if targetErr != nil {
			return targetErr
		}
		kind, name := ref(target, "job")
		if kind == "lifecycle" {
			return cmdLifecycleVerb(c, o, verb, name, q != "")
		}
		path = "/jobs/" + name + "/" + verb + q
	}
	if err := c.Post(path, nil, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Println(verb + "d") })
	return nil
}

func cmdHold(c *client.Client, o *out, args []string) error {
	if len(args) < 3 || args[0] != "clear" {
		return errors.New("usage: cue hold clear job:<name> <harness|budget|failures>")
	}
	_, name := ref(args[1], "job")
	if err := c.Post("/jobs/"+name+"/holds/"+args[2]+"/clear", nil, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Printf("cleared the %s hold of job:%s\n", args[2], name) })
	return nil
}

func cmdRuns(c *client.Client, o *out, args []string) error {
	job, status, follow, needsYou := "", "", false, false
	for i, a := range args {
		switch {
		case strings.HasPrefix(a, "job:"):
			job = strings.TrimPrefix(a, "job:")
		case a == "--status" && i+1 < len(args):
			status = args[i+1]
		case a == "--follow":
			follow = true
		case a == "--needs-you":
			needsYou = true
		}
	}
	show := func() error {
		var runs []store.Run
		if err := c.Get(fmt.Sprintf("/runs?job=%s&status=%s&limit=50", job, status), &runs); err != nil {
			return err
		}
		if needsYou {
			var f []store.Run
			for _, r := range runs {
				if r.NeedsYou {
					f = append(f, r)
				}
			}
			runs = f
		}
		o.print(runs, func() {
			w := table()
			fmt.Fprintln(w, "RUN\tJOB\tKIND\tSTATUS\tFLAGS\tSTART\tCOST\tREASON")
			for _, r := range runs {
				flags := []string{}
				if r.NeedsYou {
					flags = append(flags, "needs-you")
				}
				if r.Leaked {
					flags = append(flags, "leaked")
				}
				fmt.Fprintf(w, "run:%s\t%s\t%s\t%s\t%s\t%s\t$%.2f\t%s\n", r.ID, r.Job, r.Kind, r.Status, strings.Join(flags, ","), clock(r.Started), r.Cost, short(r.Reason, 60))
			}
			w.Flush()
		})
		return nil
	}
	if err := show(); err != nil || !follow {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return c.Events(ctx, func(ev string) bool {
		if strings.HasPrefix(ev, "run") {
			fmt.Printf("— %s %s\n", time.Now().Format("15:04:05"), ev)
			show()
		}
		return true
	})
}

func short(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

type runDetail struct {
	Run       store.Run       `json:"run"`
	Items     []store.Item    `json:"items"`
	Chain     []store.Run     `json:"chain"`
	Audit     []store.Egress  `json:"audit"`
	Processes []store.Process `json:"processes"`
	Dir       string          `json:"dir"`
	Usage     *usagepkg.Usage `json:"usage"`
}

// startupLine is the cue show line for the start-up size of a run, or "" when the run has
// no usage yet or no start-up tokens.
func startupLine(u *usagepkg.Usage) string {
	if u == nil || u.Startup <= 0 {
		return ""
	}
	pct := 0
	if u.Cost > 0 {
		pct = int(math.Round(u.StartupCost / u.Cost * 100))
	}
	return fmt.Sprintf("startup  %s tokens · $%.4f of $%.4f (%d%%)", groupDigits(u.Startup), u.StartupCost, u.Cost, pct)
}

// groupDigits writes n with a comma between each group of three digits.
func groupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, s[i])
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func cmdShow(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "a ref, such as run:<id>")
	if err != nil {
		return err
	}
	kind, id := ref(a, "")
	if kind == "" {
		switch {
		case strings.HasPrefix(id, "r"), strings.HasPrefix(id, "a"):
			kind = "run"
		case strings.HasPrefix(id, "i"):
			kind = "item"
		default:
			kind = "job"
		}
	}
	switch kind {
	case "item":
		var it store.Item
		if err := c.Get("/items/"+id, &it); err != nil {
			return err
		}
		o.print(it, func() {
			fmt.Printf("item:%s  %s  (%s)\n", it.ID, it.Status, it.Job)
			fmt.Printf("source    %s\ntitle     %s\nkey       %s\ntries     %d attempts, %d requeues\n", it.SourceID, it.Title, it.Key, it.Attempts, it.Requeues)
			if it.RunID != "" {
				fmt.Printf("run       run:%s\n", it.RunID)
			}
			for _, l := range progressLines(it) {
				fmt.Println(l)
			}
			for _, l := range it.CounterLines() {
				fmt.Printf("counter   %s\n", l)
			}
			if it.Question != "" {
				fmt.Printf("question  %s\n", it.Question)
			}
			if it.Answer != "" {
				fmt.Printf("answer    %s\n", it.Answer)
			}
			if it.Error != "" {
				fmt.Printf("error     %s\n", it.Error)
			}
			if it.Gone {
				fmt.Println("gone      the gate says this work no longer exists")
			}
			fmt.Printf("data      %s\n", string(it.Data))
		})
	case "job":
		var v daemon.JobView
		if err := c.Get("/jobs/"+id, &v); err != nil {
			return err
		}
		var checks []store.GateCheck
		c.Get("/jobs/"+id+"/checks?limit=10", &checks)
		var lcs []daemon.LifecycleView
		if v.Lifecycle != "" && !o.json {
			if lcs, err = getLifecycles(c); err != nil {
				return err
			}
		}
		full := slices.Contains(args, "--full")
		o.print(map[string]any{"job": v, "checks": checks}, func() {
			writeCard(os.Stdout, v, full)
			fmt.Printf("job:%s  %s\n", v.Name, JobState(v))
			if v.Description != "" {
				fmt.Printf("about    %s\n", v.Description)
			}
			if v.Error != "" {
				fmt.Printf("error    %s\n", v.Error)
			}
			fmt.Printf("trigger  %s · gate %s · %s %s · $%.2f of $%.2f today\n", v.Trigger, v.Gate, v.Harness, v.Mode, v.CostToday, v.DailyCost)
			writeLifecycleLine(os.Stdout, v, lcs)
			for h, why := range v.State.Holds {
				fmt.Printf("hold     %s: %s\n", h, why)
			}
			for cnd, why := range v.State.Conditions {
				fmt.Printf("cond     %s: %s\n", cnd, why)
			}
			fmt.Printf("items    %v\n", v.Counts)
			writeSourceLines(os.Stdout, v)
			fmt.Println("gate log")
			for _, ch := range checks {
				msg := ch.Summary
				if ch.Error != "" {
					msg = ch.Error
				}
				fmt.Printf("  %s  %-6s %s\n", clock(ch.At), ch.Result, short(msg, 100))
			}
		})
	case "lifecycle":
		lcs, err := getLifecycles(c)
		if err != nil {
			return err
		}
		lc, err := findLifecycle(lcs, id)
		if err != nil {
			return err
		}
		// The counts of the graph come from the jobs. JSON output has no graph.
		var jobs []daemon.JobView
		if !o.json && lc.Error == "" && len(lc.Problems) == 0 {
			if err := c.Get("/jobs", &jobs); err != nil {
				return err
			}
		}
		// The board line is extra: a daemon with no board, or an error, prints none.
		var line string
		if !o.json && lc.Error == "" {
			if b, ok, err := getBoard(c, lc.Name, false); err == nil && ok {
				line = boardLine(b, lc.Name)
			}
		}
		o.print(lc, func() {
			writeLifecycle(os.Stdout, lc, jobs)
			if line != "" {
				fmt.Println(line)
			}
		})
	default:
		var d runDetail
		if err := c.Get("/runs/"+id, &d); err != nil {
			return err
		}
		o.print(d, func() { printRun(d) })
	}
	return nil
}

func printRun(d runDetail) {
	r := d.Run
	flags := ""
	if r.NeedsYou {
		flags += " · needs you"
	}
	if r.Leaked {
		flags += " · leaked"
	}
	fmt.Printf("run:%s  %s %s%s  (job:%s, key %s)\n", r.ID, r.Kind, r.Status, flags, r.Job, r.Key)
	if r.Failure != "" || r.Reason != "" {
		fmt.Printf("ended    %s: %s\n", r.Failure, r.Reason)
	}
	fmt.Printf("started  %s · cost $%.4f · session %s · %s\n", time.Unix(r.Started, 0).Format("2006-01-02 15:04:05"), r.Cost, r.Session, r.HarnessVersion)
	if l := startupLine(d.Usage); l != "" {
		fmt.Println(l)
	}
	if r.Prompt != "" {
		fmt.Printf("prompt   %s\n", r.Prompt)
	}
	if r.Parent != "" {
		fmt.Printf("parent   run:%s\n", r.Parent)
	}
	if line := store.OutcomeLine(r.Summary); line != "" {
		fmt.Printf("summary  %s\n", line)
	}
	fmt.Printf("probe    %v\n", r.Probe)
	fmt.Println("items")
	for _, it := range d.Items {
		extra := ""
		if it.Question != "" {
			extra = " · " + it.Question
		}
		if it.Error != "" {
			extra = " · " + it.Error
		}
		fmt.Printf("  item:%s  %-9s %s%s\n", it.ID, it.Status, it.SourceID, extra)
	}
	if len(d.Chain) > 0 {
		fmt.Println("continued by")
		for _, cr := range d.Chain {
			fmt.Printf("  run:%s  %s %s\n", cr.ID, cr.Kind, cr.Status)
		}
	}
	if len(d.Audit) > 0 {
		fmt.Println("guard decisions")
		for i := len(d.Audit) - 1; i >= 0; i-- {
			e := d.Audit[i]
			fmt.Printf("  %s  %-12s %-10s %s %s\n", clock(e.At), e.Decision, e.Tool, short(e.Input, 70), short(e.Reason, 60))
		}
	}
	fmt.Printf("files    %s\n", d.Dir)
}

func cmdReply(c *client.Client, o *out, args []string) error {
	fs := flag.NewFlagSet("reply", flag.ContinueOnError)
	answers := kv{}
	fs.Var(answers, "answer", "item:<id>=<text>")
	msg := fs.String("message", "", "a message for the run")
	wait := fs.Bool("wait", false, "wait for a busy key")
	a, err := needArg(args, "run:<id>")
	if err != nil {
		return err
	}
	if err := fs.Parse(without(args, a)); err != nil {
		return err
	}
	_, id := ref(a, "run")
	var res map[string]string
	if err := c.Post("/runs/"+id+"/reply", map[string]any{"answers": answers, "message": *msg, "wait": *wait}, &res); err != nil {
		return err
	}
	o.print(res, func() {
		if res["run"] == "queued" {
			fmt.Println("the reply is queued: its key is busy or every slot is taken; queued replies start first")
			return
		}
		fmt.Printf("run:%s resumes the session · follow it with: cue show run:%s\n", res["run"], res["run"])
	})
	return nil
}

// cmdAttach starts the attach shim in this terminal and registers it.
func cmdAttach(c *client.Client, args []string) int {
	a, err := needArg(args, "run:<id>")
	if err != nil {
		return fail(err)
	}
	_, id := ref(a, "run")
	newWindow, takeOver := false, false
	for _, x := range args {
		switch x {
		case "--new-window":
			newWindow = true
		case "--take-over":
			takeOver = true
		}
	}
	if takeOver {
		if err := takeOverRun(c, id); err != nil {
			return fail(err)
		}
	}
	if newWindow {
		self, _ := os.Executable()
		script := fmt.Sprintf("%s attach run:%s", shellQuote(self), id)
		if err := exec.Command("open", "-na", "Ghostty", "--args", "-e", "/bin/zsh", "-lc", script).Run(); err != nil {
			return fail(err)
		}
		return 0
	}
	var res map[string]string
	if err := c.Post("/runs/"+id+"/attach", nil, &res); err != nil {
		return fail(err)
	}
	self, _ := os.Executable()
	cmd := exec.Command(self, "shim", res["dir"])
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "CUE_HOME="+paths.Root(), "CUE_CONFIG="+paths.ConfigDir())
	signal.Ignore(syscall.SIGINT)
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	if err := c.Post("/attaches/"+res["attach"]+"/register", map[string]int{"pid": cmd.Process.Pid}, nil); err != nil {
		cmd.Process.Kill()
		return fail(err)
	}
	cmd.Wait()
	fmt.Printf("\nattach %s ended; the key is free\n", res["attach"])
	return 0
}

// takeOverRun cancels a running run and waits until it has ended, so that its session
// can be attached. Started items become unsure; the rest go back to ready.
func takeOverRun(c *client.Client, id string) error {
	var rd struct {
		Run store.Run `json:"run"`
	}
	if err := c.Get("/runs/"+id, &rd); err != nil {
		return err
	}
	if rd.Run.Status != store.RunRunning {
		return nil
	}
	fmt.Printf("stopping run:%s to take over its session …\n", id)
	if err := c.Post("/runs/"+id+"/cancel", nil, nil); err != nil {
		return err
	}
	for i := 0; i < 120; i++ {
		time.Sleep(250 * time.Millisecond)
		if err := c.Get("/runs/"+id, &rd); err != nil {
			return err
		}
		if rd.Run.Status != store.RunRunning {
			return nil
		}
	}
	return fmt.Errorf("run:%s did not stop within 30 seconds", id)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func postRef(c *client.Client, o *out, args []string, kind, pathFmt, msgFmt string) error {
	a, err := needArg(args, kind+":<id>")
	if err != nil {
		return err
	}
	_, id := ref(a, kind)
	if err := c.Post(fmt.Sprintf(pathFmt, id), nil, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Printf(msgFmt+"\n", kind+":"+id) })
	return nil
}

func cmdRetry(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "item:<id> or run:<id>")
	if err != nil {
		return err
	}
	if err := c.Post("/retry", map[string]string{"Ref": a}, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Printf("%s is ready again\n", a) })
	return nil
}

func cmdItem(c *client.Client, o *out, args []string) error {
	if len(args) != 2 || args[0] != "clean" {
		return errors.New("usage: cue item clean item:<id>")
	}
	if err := c.Post("/clean", map[string]string{"Ref": args[1]}, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Printf("%s: folder removed; cue did not run the ended hook\n", args[1]) })
	return nil
}

func cmdDismiss(c *client.Client, o *out, args []string) error {
	if len(args) == 0 {
		return errors.New("give one or more refs")
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return errors.New("use: cue dismiss <ref> ..., such as cue dismiss item:iiczx")
		}
	}
	if err := c.Post("/dismiss", map[string]any{"refs": args}, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Println("dismissed") })
	return nil
}

func cmdItems(c *client.Client, o *out, args []string) error {
	job, status := "", ""
	for i, a := range args {
		if strings.HasPrefix(a, "job:") {
			job = strings.TrimPrefix(a, "job:")
		}
		if a == "--status" && i+1 < len(args) {
			status = args[i+1]
		}
	}
	var items []store.Item
	if err := c.Get(fmt.Sprintf("/items?job=%s&status=%s", job, status), &items); err != nil {
		return err
	}
	o.print(items, func() {
		w := table()
		fmt.Fprintln(w, "ITEM\tJOB\tSTATUS\tSOURCE ID\tKEY\tRUN\tTRIES")
		for _, it := range items {
			run := "—"
			if it.RunID != "" {
				run = "run:" + it.RunID
			}
			fmt.Fprintf(w, "item:%s\t%s\t%s\t%s\t%s\t%s\t%d/%d\n", it.ID, it.Job, it.Status, short(it.SourceID, 48), short(it.Key, 24), run, it.Attempts, it.Requeues)
		}
		w.Flush()
	})
	return nil
}

func cmdInbox(c *client.Client, o *out, args []string) error {
	var rows []daemon.InboxRow
	if err := c.Get("/inbox", &rows); err != nil {
		for _, a := range args {
			if a == "--count" {
				fmt.Println("!")
				return nil
			}
		}
		return err
	}
	for _, a := range args {
		if a == "--count" {
			stale := heartbeatStale()
			o.print(map[string]any{"count": len(rows), "daemon_stale": stale}, func() {
				if stale {
					fmt.Printf("%d!\n", len(rows))
				} else {
					fmt.Println(len(rows))
				}
			})
			return nil
		}
	}
	o.print(rows, func() {
		if len(rows) == 0 {
			fmt.Println("Nothing needs you.")
			return
		}
		w := table()
		fmt.Fprintln(w, "KIND\tREF\tJOB\tDETAIL")
		for _, r := range rows {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Kind, r.Ref, r.Job, short(r.Detail, 90))
		}
		w.Flush()
	})
	return nil
}

func cmdAudit(c *client.Client, o *out, args []string) error {
	q := ""
	for _, a := range args {
		k, v := ref(a, "job")
		q += "&" + k + "=" + v
	}
	var es []store.Egress
	if err := c.Get("/audit?limit=200"+q, &es); err != nil {
		return err
	}
	o.print(es, func() {
		w := table()
		fmt.Fprintln(w, "TIME\tRUN\tITEM\tDECISION\tTOOL\tINPUT\tRULE / REASON")
		for _, e := range es {
			fmt.Fprintf(w, "%s\trun:%s\t%s\t%s\t%s\t%s\t%s\n", time.Unix(e.At, 0).Format("01-02 15:04"), e.Run, e.Item, e.Decision, e.Tool, short(e.Input, 50), short(e.Rule+" "+e.Reason, 60))
		}
		w.Flush()
	})
	return nil
}

func cmdLogs(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "a ref")
	if err != nil {
		return err
	}
	kind, id := ref(a, "run")
	if kind == "job" {
		return cmdShow(c, o, []string{"job:" + id})
	}
	if kind == "item" {
		return itemLogs(c, o, id)
	}
	dir := paths.RunDir(id)
	for _, f := range []string{protocol.EventsFile(dir), protocol.StderrFile(dir), protocol.ShimLog(dir)} {
		b, err := os.ReadFile(f)
		if err != nil || len(b) == 0 {
			continue
		}
		fmt.Printf("== %s\n", filepath.Base(f))
		if strings.HasSuffix(f, "events.jsonl") && !o.json {
			printEvents(b)
			continue
		}
		os.Stdout.Write(b)
	}
	return nil
}

// itemLogs prints the gate log rows of an item's hooks, oldest first, with the full
// error and stderr tail of each.
func itemLogs(c *client.Client, o *out, id string) error {
	var cs []store.GateCheck
	if err := c.Get("/items/"+id+"/checks", &cs); err != nil {
		return err
	}
	o.print(cs, func() { printItemChecks(os.Stdout, id, cs) })
	return nil
}

// printItemChecks writes each gate log row: a line with the time, the hook, and the
// result, then the full error, or the summary when there is no error.
func printItemChecks(w io.Writer, id string, cs []store.GateCheck) {
	if len(cs) == 0 {
		fmt.Fprintf(w, "no hook output for item:%s\n", id)
		return
	}
	for _, ch := range cs {
		fmt.Fprintf(w, "== %s %s %s\n", time.Unix(ch.At, 0).Format("15:04:05"), ch.Hook, ch.Result)
		text := ch.Error
		if text == "" {
			text = ch.Summary
		}
		if text != "" {
			fmt.Fprintln(w, store.Clean(text))
		}
	}
}

// printEvents prints the text and tool calls of a stream-json file.
func printEvents(b []byte) {
	for _, line := range strings.Split(string(b), "\n") {
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type  string          `json:"type"`
					Text  string          `json:"text"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"content"`
			} `json:"message"`
			Result string `json:"result"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			if strings.TrimSpace(line) != "" {
				fmt.Println(store.Clean(line))
			}
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				switch c.Type {
				case "text":
					fmt.Println(store.Clean(c.Text))
				case "tool_use":
					fmt.Printf("→ %s %s\n", c.Name, short(store.Clean(string(c.Input)), 160))
				}
			}
		case "result":
			fmt.Printf("= result: %s\n", short(store.Clean(ev.Result), 400))
		}
	}
}

func cmdGuard(c *client.Client, o *out, args []string) error {
	if len(args) < 2 || args[0] != "test" {
		return errors.New("usage: cue guard test job:<name> -- <command> | --tool <name> --input <json>")
	}
	_, name := ref(args[1], "job")
	call := guard.Call{}
	rest := args[2:]
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--":
			call.Tool = "Bash"
			call.Input = map[string]any{"command": strings.Join(rest[i+1:], " ")}
			i = len(rest)
		case "--tool":
			if i+1 < len(rest) {
				call.Tool = rest[i+1]
				i++
			}
		case "--input":
			if i+1 < len(rest) {
				json.Unmarshal([]byte(rest[i+1]), &call.Input)
				i++
			}
		}
	}
	if call.Tool == "" {
		return errors.New("give -- <command> or --tool <name>")
	}
	var d guard.Decision
	if err := c.Post("/jobs/"+name+"/guard-test", call, &d); err != nil {
		return err
	}
	o.print(d, func() {
		verdict := "denied"
		if d.Allow {
			verdict = "allowed"
		}
		fmt.Printf("%s · rule %s", verdict, d.Rule)
		if d.Reason != "" {
			fmt.Printf(" · %s", d.Reason)
		}
		fmt.Println()
		if d.Egress {
			fmt.Println("counts as an outbound call")
		}
		if cmd, ok := d.Rewrite["command"]; ok {
			fmt.Printf("rewritten to: %v\n", cmd)
		}
	})
	return nil
}

func cmdCursor(c *client.Client, o *out, args []string) error {
	if len(args) < 2 || args[0] != "reset" {
		return errors.New("usage: cue cursor reset job:<name>")
	}
	_, name := ref(args[1], "job")
	if err := c.Post("/jobs/"+name+"/cursor/reset", nil, nil); err != nil {
		return err
	}
	o.print(map[string]bool{"ok": true}, func() { fmt.Println("cursor reset") })
	return nil
}

func cmdHarness(c *client.Client, o *out, args []string) error {
	if len(args) > 0 && args[0] == "probe" {
		name := "claude-code"
		if len(args) > 1 {
			_, name = ref(args[1], "harness")
		}
		return c.Post("/harnesses/"+name+"/probe", nil, nil)
	}
	var holds map[string]string
	if err := c.Get("/harnesses", &holds); err != nil {
		return err
	}
	o.print(holds, func() {
		cfg := config.Load()
		bin := cfg.Binary("claude-code")
		pin := cfg.Harnesses["claude-code"].Version
		if pin == "" {
			pin = "not pinned; pin it with: cue harness install claude-code <version>"
		}
		fmt.Printf("claude-code  %s (%s) · pinned: %s\n", harness.ClaudeCode{}.Version(bin), bin, pin)
		if len(holds) == 0 {
			fmt.Println("all harnesses healthy")
		}
		for n, why := range holds {
			fmt.Printf("harness:%s unhealthy: %s\n", n, why)
		}
	})
	return nil
}

func heartbeatStale() bool {
	b, err := os.ReadFile(paths.Heartbeat())
	if err != nil {
		return true
	}
	var ts int64
	fmt.Sscan(strings.TrimSpace(string(b)), &ts)
	return time.Since(time.Unix(ts, 0)) > 2*time.Minute
}

// cmdValidate checks job files without the daemon.
func cmdValidate(args []string, asJSON bool) int {
	if i := slices.Index(args, "--render"); i >= 0 {
		return validateRender(slices.Delete(slices.Clone(args), i, i+1))
	}
	for i, a := range args {
		if a == "--gate" {
			if len(args) != 3 || i != 1 {
				fmt.Fprintln(os.Stderr, "usage: cue validate job:<name> --gate <file>.ts")
				return 2
			}
			_, n := ref(args[0], "job")
			return validateGate(n, args[2])
		}
	}
	names := []string{}
	var lifecycles []string
	for _, a := range args {
		k, n := ref(a, "job")
		if k == "lifecycle" {
			lifecycles = append(lifecycles, n)
			continue
		}
		names = append(names, n)
	}
	lcs := job.LoadLifecycles(paths.JobsDir())
	if len(args) == 0 {
		entries, _ := os.ReadDir(paths.JobsDir())
		for _, e := range entries {
			switch {
			case job.IsLifecycleFile(e.Name()):
				lifecycles = append(lifecycles, job.LifecycleName(e.Name()))
			case strings.HasSuffix(e.Name(), ".yaml"):
				names = append(names, strings.TrimSuffix(e.Name(), ".yaml"))
			}
		}
		warnUnrendered()
	}
	if len(names) == 0 && len(lifecycles) == 0 {
		fmt.Println("No job files in " + paths.JobsDir())
		return 0
	}
	bad := 0
	cfg := config.Load()
	var entryRepos []string
	for _, f := range cfg.Webhooks.Forward {
		if job.ValidRepo(f.Repo) == nil {
			entryRepos = append(entryRepos, f.Repo)
		}
	}
	for _, n := range lifecycles {
		bad += validateLifecycle(n, lcs, cfg)
	}
	for _, n := range names {
		path := filepath.Join(paths.JobsDir(), n+".yaml")
		var j *job.Job
		var err error
		if lc, cause := lcs.Broken(n); cause != nil {
			err = fmt.Errorf("%s.yaml: lifecycle:%s is broken: %v", n, lc, cause)
		} else {
			j, err = job.LoadFileIn(path, lcs.For(n))
		}
		if err != nil {
			bad++
			fmt.Printf("✗ job:%s is invalid\n", n)
			msg := err.Error()
			if _, after, ok := strings.Cut(msg, ": "); ok {
				msg = after
			}
			for _, p := range strings.Split(msg, "; ") {
				fmt.Printf("    %s\n", p)
			}
			continue
		}
		// A job file that cue job render wrote lists its sources. Hashing them starts no process.
		if _, changed, _ := job.SourceChanged(path); changed != "" {
			bad++
			fmt.Printf("✗ job:%s is stale\n    %s changed; run cue job render\n", n, changed)
			continue
		}
		if j.Gate.ProtocolVersion() == 2 {
			if err := printGateCheck(n, j); err != nil {
				bad++
				continue
			}
		}
		secretBad := false
		for _, err := range config.CheckJobSecrets(j, cfg.Secrets) {
			if !secretBad {
				fmt.Printf("✗ job:%s is invalid\n", n)
				secretBad = true
			}
			fmt.Printf("    %s\n", err)
		}
		if secretBad {
			bad++
			continue
		}
		fmt.Printf("✓ job:%s is valid\n", n)
		if j.Description != "" {
			fmt.Printf("    about     %s\n", j.Description)
		}
		prompt, perr := j.Prompt(nil)
		if perr != nil && len(j.Params) > 0 {
			prompt = "/" + j.Skill + " " + j.Args + "   (params are filled in at run time)"
		}
		fmt.Printf("    prompt    %s\n", prompt)
		fmt.Printf("    harness   %s, permission %s\n", j.Harness, j.Permission)
		if j.Gate.ProtocolVersion() == 2 {
			printGate2(j)
		}
		if j.Harness == "claude-code" {
			fmt.Printf("    reads     %s\n", strings.Join(orDefault(j.Policy.Read, []string{"./**"}), ", "))
			fmt.Printf("    commands  %s, + cue report\n", strings.Join(j.Policy.Commands, ", "))
			for _, e := range j.Policy.Egress {
				what := e.Command + e.MCP
				if e.Secret != "" {
					what += " (secret " + e.Secret + " via cue exec)"
				}
				if e.Channel != "" {
					what += " (channel " + e.Channel + ")"
				}
				fmt.Printf("    egress    %s\n", what)
			}
			fmt.Printf("    repos     %s\n", strings.Join(j.Policy.Repos, ", "))
			fmt.Printf("    network   %s\n", strings.Join(j.Policy.Hosts, ", "))
			if j.Policy.SystemTLS {
				fmt.Printf("    tls       the macOS trust service is open to Bash (policy.system_tls): weaker network isolation\n")
			}
			for _, note := range job.PolicyNotes(j.Policy) {
				fmt.Printf("    note      %s\n", note)
			}
			fmt.Printf("    mcp       %s\n", mcpServersText(j))
			if home, _ := os.UserHomeDir(); home != "" {
				if ps, err := j.ResolvePlugins(home); err == nil && len(ps) > 0 {
					names := make([]string, len(ps))
					for i, p := range ps {
						names[i] = p.String()
					}
					fmt.Printf("    plugins   %s\n", strings.Join(names, ", "))
				}
			}
			fmt.Printf("    secrets   %s (not in the agent's environment)\n", strings.Join(j.Policy.Env, ", "))
		} else {
			fmt.Printf("    command   %s (no guard: trusted scripts only)\n", strings.Join(j.Command, " "))
		}
		fmt.Printf("    limits    key %s · %d attempts · %d requeues · timeout %s · $%.2f per run · $%.2f per day\n",
			j.KeyFor(nil), j.Limit.MaxAttempts, j.Limit.MaxRequeues, j.Limit.Timeout.D(), j.Limit.MaxCost, j.Limit.DailyCost)
		fmt.Printf("    queue     priority %s · %d runs at once · %d items per run · at most %d ready items\n",
			j.Limit.Priority, j.Limit.MaxRuns, j.Limit.MaxItems, j.Limit.MaxQueue)
		if w := j.Trigger.Webhook; w != nil {
			fmt.Printf("    webhook   POST /hooks/%s · signature %s · secret %s\n", n, w.Signature, w.Secret)
		}
		for _, w := range j.Warnings() {
			fmt.Println("    warning   " + w)
		}
		for _, w := range j.RepoWarnings(entryRepos) {
			fmt.Println("    warning   " + w)
		}
	}
	if bad > 0 {
		return 1
	}
	return 0
}

func orDefault(xs, def []string) []string {
	if len(xs) == 0 {
		return def
	}
	return xs
}

const exampleJob = `# yaml-language-server: $schema=https://raw.githubusercontent.com/victorfrederiknielsen/cue/main/schema/job.v1.json
# A cue job runs a skill when its trigger fires and its gate reports work items.
# This job starts paused. Check it with: cue check job:%[1]s, then: cue resume job:%[1]s
version: 1

# One line that says what the job does, at most 200 characters. cue shows it in
# cue show, cue validate, cue jobs --wide, and the TUI.
description: Reviews a GitHub PR when you run it with the PR's URL.

# The skill to run, and its arguments. Templates can name vars and params only.
skill: dev:review
args: "{pr}"

# A manual job takes params when you run it: cue run job:%[1]s --param pr=<url>
params:
  pr: { required: true, pattern: "^https://github.com/.+/pull/\\d+$" }
# The item that a manual run makes. A second run of the same PR asks first.
item_id: "manual:{pr}"

# Where the run starts.
cwd: ~/

# The agent CLI that runs the skill.
harness: claude-code
# auto: the guard decides every call. plan: read-only planning mode.
permission: auto

# What the run may do. The guard denies everything else.
policy:
  read: ["./**"]                 # paths the run may read (cwd by default)
  write: []                      # paths the run may write
  commands: ["gh pr view", "gh pr diff"]   # each verb, no wildcards
  skills: [dev:review]
  agents: [general-purpose]      # subagent types
  repos: ["your-org/your-repo"]  # every gh call needs one of these, reads included
  egress:                        # calls that send data off this machine
    - command: "gh pr review"
      secret: GH_TOKEN           # given to this call only, never in the agent's env
  hosts: [api.github.com]        # network for Bash commands
  max_egress: 3                  # outbound calls per item
  env: [GH_TOKEN]                # %[2]s

limit:
  max_attempts: 3
  timeout: 20m
  max_cost: 1.00                 # USD per run
  daily_cost: 5.00               # USD per day
# mcp_servers:                   # the only MCP servers a run gets; policy.mcp names their tools
#   playwright: { command: npx, args: [-y, "@playwright/mcp@0.0.83", --headless, --isolated] }
`

func cmdInit(args []string) int {
	name, err := needArg(args, "a job name")
	if err != nil {
		return fail(err)
	}
	if err := paths.EnsureDirs(); err != nil {
		return fail(err)
	}
	path := filepath.Join(paths.JobsDir(), name+".yaml")
	if _, err := os.Stat(path); err == nil {
		return fail(fmt.Errorf("%s exists", path))
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf(exampleJob, name, secretsHint)), 0o644); err != nil {
		return fail(err)
	}
	fmt.Printf("Wrote %s. Every field has a comment. The job starts paused.\n", path)
	fmt.Printf("Next: edit it, then run: cue validate job:%s\n", name)
	return 0
}

// cmdRemove deletes a job: it cancels its runs, dismisses its open items, and removes
// its file. It asks first unless --yes is given.
func cmdRemove(c *client.Client, o *out, args []string) error {
	a, err := needArg(args, "job:<name> or lifecycle:<name>")
	if err != nil {
		return err
	}
	kind, name := ref(a, "job")
	yes := false
	for _, x := range args {
		if x == "--yes" || x == "-y" {
			yes = true
		}
	}
	if kind == "lifecycle" {
		return cmdRemoveLifecycle(c, o, name, yes)
	}
	if !yes {
		var v daemon.JobView
		if err := c.Get("/jobs/"+name, &v); err != nil {
			return err
		}
		open := v.Counts["ready"] + v.Counts["waiting"] + v.Counts["unsure"] + v.Counts["stuck"]
		fmt.Printf("Remove job:%s?\n", name)
		fmt.Printf("  file          %s\n", v.File)
		fmt.Printf("  runs canceled %d\n", len(v.Running))
		fmt.Printf("  items dismissed %d (ready, waiting, unsure, stuck)\n", open)
		fmt.Println("  Its run history stays. A new job file with this name starts fresh and paused.")
		if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
			return errors.New("not removed: run it in a terminal to confirm, or pass --yes")
		}
		fmt.Print("Type the job name to confirm: ")
		var answer string
		fmt.Scanln(&answer)
		if strings.TrimSpace(answer) != name {
			return errors.New("not removed")
		}
	}
	var res daemon.RemoveResult
	if err := c.Post("/jobs/"+name+"/remove", nil, &res); err != nil {
		return err
	}
	o.print(res, func() {
		fmt.Printf("Removed job:%s: %d runs canceled, %d items dismissed, %s deleted.\n", name, len(res.Canceled), res.Dismissed, res.File)
	})
	return nil
}

// mcpServersText says which MCP servers a run of the job gets.
func mcpServersText(j *job.Job) string {
	if len(j.MCPServers) == 0 {
		if j.UsesMCP() {
			return "the servers of your Claude Code setup; the guard allows " + strings.Join(j.Policy.MCP, ", ")
		}
		return "no servers"
	}
	var names []string
	for n := range j.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	return "only " + strings.Join(names, ", ") + " (mcp_servers)"
}
