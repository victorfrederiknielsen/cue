package cli

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/stats"
)

// column is one column of a stats table: its header, whether it is a number (right
// aligned), whether only --wide shows it, the text a person reads, and the value that
// --json and --csv write.
type column[T any] struct {
	name  string
	field string // the --json and --csv name, when the header does not say it
	num   bool
	wide  bool
	text  func(T) string
	value func(T) any
}

func iso(ts int64) any {
	if ts == 0 {
		return nil
	}
	return time.Unix(ts, 0).Format(time.RFC3339)
}

// recorded reports whether cue has a record of the run's token use.
func recorded(r stats.Run) bool { return r.Source != "" && r.Source != "none" }

// use is the text of a recorded value, or n/a.
func use(r stats.Run, s string) string {
	if !recorded(r) {
		return "n/a"
	}
	return s
}

// useValue is a recorded value, or null.
func useValue(r stats.Run, v any) any {
	if !recorded(r) {
		return nil
	}
	return v
}

func runColumns(now time.Time) []column[stats.Run] {
	return []column[stats.Run]{
		{name: "RUN", text: func(r stats.Run) string { return r.ID }, value: func(r stats.Run) any { return r.ID }},
		{name: "JOB", text: func(r stats.Run) string { return r.Job }, value: func(r stats.Run) any { return r.Job }},
		{name: "KEY", text: func(r stats.Run) string { return keyText(r.Key, r.Job) }, value: func(r stats.Run) any { return r.Key }},
		{name: "STARTED", text: func(r stats.Run) string { return time.Unix(r.Started, 0).Format("_2 Jan 15:04") }, value: func(r stats.Run) any { return iso(r.Started) }},
		{name: "KIND", text: func(r stats.Run) string { return r.Kind }, value: func(r stats.Run) any { return r.Kind }},
		{name: "STATUS", text: func(r stats.Run) string { return r.Status }, value: func(r stats.Run) any { return r.Status }},
		{name: "TOOK", num: true, text: func(r stats.Run) string { return stats.Duration(r.Seconds) }, value: func(r stats.Run) any { return r.Seconds }},
		{name: "COST", num: true, text: func(r stats.Run) string { return use(r, stats.Money(r.Cost)) }, value: func(r stats.Run) any { return useValue(r, round(r.Cost)) }},
		{name: "START-UP", num: true, wide: true, text: func(r stats.Run) string { return use(r, stats.Tokens(r.Startup)) }, value: func(r stats.Run) any { return useValue(r, r.Startup) }},
		{name: "CACHE W", num: true, wide: true, text: func(r stats.Run) string { return use(r, stats.Tokens(r.CacheWrite)) }, value: func(r stats.Run) any { return useValue(r, r.CacheWrite) }},
		{name: "CACHE R", num: true, wide: true, text: func(r stats.Run) string { return use(r, stats.Tokens(r.CacheRead)) }, value: func(r stats.Run) any { return useValue(r, r.CacheRead) }},
		{name: "OUTPUT", num: true, wide: true, text: func(r stats.Run) string { return use(r, stats.Tokens(r.Output)) }, value: func(r stats.Run) any { return useValue(r, r.Output) }},
		{name: "TURNS", num: true, wide: true, text: func(r stats.Run) string { return use(r, fmt.Sprint(r.Turns)) }, value: func(r stats.Run) any { return useValue(r, r.Turns) }},
		{name: "TOOLS", num: true, wide: true, text: func(r stats.Run) string { return use(r, fmt.Sprint(r.Tools)) }, value: func(r stats.Run) any { return useValue(r, r.Tools) }},
		{name: "REFUSED", num: true, text: func(r stats.Run) string { return fmt.Sprint(r.Refused) }, value: func(r stats.Run) any { return r.Refused }},
	}
}

func itemColumns(now time.Time) []column[stats.Item] {
	return []column[stats.Item]{
		{name: "KEY", text: func(i stats.Item) string { return i.Key }, value: func(i stats.Item) any { return i.Key }},
		{name: "TITLE", text: func(i stats.Item) string { return i.Title }, value: func(i stats.Item) any { return i.Title }},
		{name: "RUNS", num: true, text: func(i stats.Item) string { return fmt.Sprint(i.Runs) }, value: func(i stats.Item) any { return i.Runs }},
		{name: "RETRIES", num: true, text: func(i stats.Item) string { return fmt.Sprint(i.Retries) }, value: func(i stats.Item) any { return i.Retries }},
		{name: "COST", num: true, text: func(i stats.Item) string { return stats.Money(i.Cost) }, value: func(i stats.Item) any { return round(i.Cost) }},
		{name: "TO DONE", num: true, text: func(i stats.Item) string { return toDone(i) }, value: func(i stats.Item) any {
			if i.Done == 0 {
				return nil
			}
			return i.Done - i.First
		}},
		{name: "REFUSED", num: true, text: func(i stats.Item) string { return fmt.Sprint(i.Refused) }, value: func(i stats.Item) any { return i.Refused }},
		{name: "STATUS", wide: true, text: func(i stats.Item) string { return itemWord(i.Status) }, value: func(i stats.Item) any { return itemWord(i.Status) }},
		{name: "FIRST", wide: true, text: func(i stats.Item) string { return stats.Date(i.First) }, value: func(i stats.Item) any { return iso(i.First) }},
	}
}

func jobColumns(total float64) []column[stats.Job] {
	return []column[stats.Job]{
		{name: "JOB", text: func(j stats.Job) string { return j.Job }, value: func(j stats.Job) any { return j.Job }},
		{name: "RUNS", num: true, text: func(j stats.Job) string { return fmt.Sprint(j.Runs) }, value: func(j stats.Job) any { return j.Runs }},
		{name: "FAILED", num: true, text: func(j stats.Job) string { return fmt.Sprint(j.Failed) }, value: func(j stats.Job) any { return j.Failed }},
		{name: "COST", num: true, text: func(j stats.Job) string { return stats.Money(j.Cost) }, value: func(j stats.Job) any { return round(j.Cost) }},
		{name: "PER RUN", num: true, text: func(j stats.Job) string { return stats.Money(j.Cost / float64(max(j.Runs, 1))) }, value: func(j stats.Job) any { return round(j.Cost / float64(max(j.Runs, 1))) }},
		{name: "START-UP", field: "startup_cost", num: true, text: func(j stats.Job) string { return stats.Percent(j.StartupCost, j.Cost) }, value: func(j stats.Job) any { return round(j.StartupCost) }},
		{name: "REFUSED", num: true, text: func(j stats.Job) string { return fmt.Sprint(j.Refused) }, value: func(j stats.Job) any { return j.Refused }},
		{name: "SHARE", text: func(j stats.Job) string {
			share := j.Cost / max(total, 1e-9)
			if share < 0.005 {
				return fmt.Sprintf("%3s", stats.Percent(j.Cost, total))
			}
			return fmt.Sprintf("%3s %s", stats.Percent(j.Cost, total), stats.Bar(share, 8))
		}, value: func(j stats.Job) any { return round(j.Cost / max(total, 1e-9)) }},
	}
}

func dayColumns(hi float64) []column[stats.Day] {
	return []column[stats.Day]{
		{name: "DAY", text: func(d stats.Day) string { return time.Unix(d.Start, 0).Format("Mon _2 Jan") }, value: func(d stats.Day) any { return d.Day }},
		{name: "RUNS", num: true, text: func(d stats.Day) string { return fmt.Sprint(d.Runs) }, value: func(d stats.Day) any { return d.Runs }},
		{name: "FAILED", num: true, text: func(d stats.Day) string { return fmt.Sprint(d.Failed) }, value: func(d stats.Day) any { return d.Failed }},
		{name: "COST", num: true, text: func(d stats.Day) string { return stats.Money(d.Cost) }, value: func(d stats.Day) any { return round(d.Cost) }},
		{name: "START-UP", field: "startup_cost", num: true, text: func(d stats.Day) string { return stats.Percent(d.StartupCost, d.Cost) }, value: func(d stats.Day) any { return round(d.StartupCost) }},
		{name: "REFUSED", num: true, text: func(d stats.Day) string { return fmt.Sprint(d.Refused) }, value: func(d stats.Day) any { return d.Refused }},
	}
}

// fieldNames are the --json and --csv names of the columns whose header is short.
var fieldNames = map[string]string{"TOOK": "seconds", "CACHE W": "cache_write", "CACHE R": "cache_read", "START-UP": "startup",
	"TO DONE": "seconds_to_done", "PER RUN": "cost_per_run", "SHARE": "share_of_cost"}

// itemWord is an item status in the words the TUI uses.
func itemWord(s string) string {
	if s == "waiting" {
		return "question"
	}
	return strings.ReplaceAll(s, "_", " ")
}

func round(f float64) float64 { return float64(int64(f*10000+0.5)) / 10000 }

func toDone(i stats.Item) string {
	if i.Done == 0 {
		return "open"
	}
	return stats.Duration(i.Done - i.First)
}

// keyText is the key of a run, or "—" for a job whose runs have no item key.
func keyText(key, job string) string {
	if key == job {
		return "—"
	}
	return key
}

// printTable writes rows as aligned columns. A text column takes what is left of 80
// columns, or its full width with --wide.
func printTable[T any](w io.Writer, cols []column[T], rows []T, wide bool) {
	var shown []column[T]
	for _, c := range cols {
		if wide || !c.wide {
			shown = append(shown, c)
		}
	}
	widths := make([]int, len(shown))
	cells := make([][]string, len(rows))
	for i, c := range shown {
		widths[i] = utf8.RuneCountInString(c.name)
	}
	for r, row := range rows {
		cells[r] = make([]string, len(shown))
		for i, c := range shown {
			cells[r][i] = c.text(row)
			widths[i] = max(widths[i], utf8.RuneCountInString(cells[r][i]))
		}
	}
	// A TITLE column gives way so that the table fits 80 columns.
	if !wide {
		total := 0
		for _, n := range widths {
			total += n + 2
		}
		for i, c := range shown {
			if c.name == "TITLE" && total > 80 {
				widths[i] = max(12, widths[i]-(total-80))
			}
		}
	}
	line := func(vals []string, head bool) {
		var b strings.Builder
		for i, v := range vals {
			if utf8.RuneCountInString(v) > widths[i] {
				v = string([]rune(v)[:widths[i]-1]) + "…"
			}
			pad := strings.Repeat(" ", widths[i]-utf8.RuneCountInString(v))
			switch {
			case shown[i].num:
				b.WriteString(pad + v)
			case i == len(vals)-1:
				b.WriteString(v)
			default:
				b.WriteString(v + pad)
			}
			if i < len(vals)-1 {
				b.WriteString("  ")
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
	names := make([]string, len(shown))
	for i, c := range shown {
		names[i] = c.name
	}
	line(names, true)
	for _, r := range cells {
		line(r, false)
	}
}

// printRecords writes rows as JSON lines or as CSV, with every column that has a value.
func printRecords[T any](w io.Writer, cols []column[T], rows []T, asCSV bool) error {
	var keep []column[T]
	for _, c := range cols {
		if c.value != nil && c.name != "" {
			keep = append(keep, c)
		}
	}
	field := func(c column[T]) string {
		name := c.name
		if c.field != "" {
			return c.field
		}
		if f, ok := fieldNames[name]; ok {
			return f
		}
		return strings.ToLower(strings.NewReplacer(" ", "_", "-", "").Replace(name))
	}
	if asCSV {
		cw := csv.NewWriter(w)
		var head []string
		for _, c := range keep {
			head = append(head, field(c))
		}
		cw.Write(head)
		for _, r := range rows {
			var rec []string
			for _, c := range keep {
				v := c.value(r)
				if v == nil {
					rec = append(rec, "")
				} else {
					rec = append(rec, fmt.Sprint(v))
				}
			}
			cw.Write(rec)
		}
		cw.Flush()
		return cw.Error()
	}
	for _, r := range rows {
		var b strings.Builder
		b.WriteString("{")
		for i, c := range keep {
			k, _ := json.Marshal(field(c))
			v, _ := json.Marshal(c.value(r))
			if i > 0 {
				b.WriteString(",")
			}
			b.Write(k)
			b.WriteString(":")
			b.Write(v)
		}
		b.WriteString("}")
		fmt.Fprintln(w, b.String())
	}
	return nil
}

func cmdStats(c *client.Client, o *out, args []string) error {
	q := url.Values{}
	since, by, wide, asCSV := "30d", "", false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "job:"):
			q.Set("job", strings.TrimPrefix(a, "job:"))
		case strings.HasPrefix(a, "item:"):
			q.Set("item", strings.TrimPrefix(a, "item:"))
		case a == "--since" && i+1 < len(args):
			since = args[i+1]
			i++
		case strings.HasPrefix(a, "--since="):
			since = strings.TrimPrefix(a, "--since=")
		case a == "--by" && i+1 < len(args):
			by = args[i+1]
			i++
		case strings.HasPrefix(a, "--by="):
			by = strings.TrimPrefix(a, "--by=")
		case a == "--wide":
			wide = true
		case a == "--csv":
			asCSV = true
		default:
			return fmt.Errorf("stats: unknown argument %q (cue stats [job:<name>] [item:<key>] [--since 30d] [--by run|item|job|day] [--wide] [--json|--csv])", a)
		}
	}
	d, err := stats.ParseSince(since)
	if err != nil {
		return fmt.Errorf("stats: --since %q: use a period such as 7d, 12h, or all", since)
	}
	q.Set("since", since)
	switch by {
	case "", "run", "item", "job", "day":
	case "runs", "items", "jobs", "days":
		by = strings.TrimSuffix(by, "s")
	default:
		return fmt.Errorf("stats: --by %q: use run, item, job, or day", by)
	}
	var rep stats.Report
	if err := c.Get("/stats?"+q.Encode(), &rep); err != nil {
		return err
	}
	now := time.Now()
	w := os.Stdout
	if o.json || asCSV {
		switch by {
		case "item":
			return printRecords(w, itemColumns(now), rep.Items, asCSV)
		case "job":
			return printRecords(w, jobColumns(rep.Total.Cost), rep.Jobs, asCSV)
		case "day":
			return printRecords(w, dayColumns(0), rep.Days, asCSV)
		}
		return printRecords(w, runColumns(now), rep.Runs, asCSV)
	}
	switch by {
	case "run":
		printTable(w, runColumns(now), rep.Runs, wide)
	case "item":
		printTable(w, itemColumns(now), rep.Items, wide)
	case "job":
		printTable(w, jobColumns(rep.Total.Cost), rep.Jobs, wide)
	case "day":
		hi := 0.0
		for _, d := range rep.Days {
			hi = max(hi, d.Cost)
		}
		printTable(w, dayColumns(hi), rep.Days, wide)
	default:
		printSummary(w, rep, d)
	}
	return nil
}

// printSummary is the answer first: the totals, the cost a day, the start-up share, the
// jobs, and the items that cost the most.
func printSummary(w io.Writer, rep stats.Report, since time.Duration) {
	t := rep.Total
	scope := stats.Since(since)
	if rep.Filter.Job != "" {
		scope += " · job " + rep.Filter.Job
	}
	if rep.Filter.Item != "" {
		scope += " · item " + rep.Filter.Item
	}
	if t.Runs == 0 {
		fmt.Fprintf(w, "%s · no runs\n", scope)
		printChecks(w, rep)
		return
	}
	perDay := t.Cost / float64(max(len(rep.Daily), 1))
	fmt.Fprintf(w, "%s · %s in %s · %s a day · %d failed · %d refused\n", scope, stats.Money(t.Cost), plural(t.Runs, "run"), stats.Money(perDay), t.Failed, t.Refused)
	daily := rep.Daily
	if len(daily) > 60 {
		daily = daily[len(daily)-60:]
	}
	hi, at := stats.Max(daily)
	if at >= 0 {
		day := time.Unix(rep.From, 0).AddDate(0, 0, at+len(rep.Daily)-len(daily))
		fmt.Fprintf(w, "cost a day  %s  max %s · %s\n", string(stats.Spark(daily, hi)), stats.Money(hi), day.Format("2 Jan"))
	}
	fmt.Fprintf(w, "start-up    %s of the cost: %s tokens written to the cache before any work\n\n",
		stats.Percent(t.StartupCost, t.Cost), stats.Tokens(t.Startup))
	printTable(w, jobColumns(t.Cost), rep.Jobs, false)
	printChecks(w, rep)
	if len(rep.Items) > 0 {
		fmt.Fprintln(w)
		items := rep.Items
		if len(items) > 5 {
			items = items[:5]
		}
		cols := itemColumns(time.Now())
		printTable(w, []column[stats.Item]{cols[0], cols[1], cols[4], cols[2], cols[5]}, items, false)
		if n := len(rep.Items) - len(items); n > 0 {
			fmt.Fprintf(w, "and %d more items\n", n)
		}
	}
	fmt.Fprintln(w, "\n--by run|item|job|day · --wide · --json · --csv")
}

// printChecks writes one block for each job that has gate checks in the period.
func printChecks(w io.Writer, rep stats.Report) {
	if len(rep.Checks) == 0 {
		return
	}
	fmt.Fprintln(w, "\ngate checks")
	for _, c := range rep.Checks {
		fmt.Fprintln(w, stats.CheckBlock(c))
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
