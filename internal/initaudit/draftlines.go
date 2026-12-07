package initaudit

import (
	"fmt"
	"sort"
	"strings"
)

// DraftLines describe a draft for you to read before cue writes it: what the job does,
// when it fires, what it reads and refuses, its evidence, every file it writes, and the
// job file. cue init --show prints them, and the TUI's review shows them.
func DraftLines(d *Draft, r Record, prev Choice) []string {
	rc := d.Recipe
	var out []string
	add := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	add("%s   job:%s", d.Key, d.Job)
	add("  does      %s", rc.Does)
	add("  hand-off  %s → %s", rc.From, rc.To)
	add("  fires     %s", rc.Fires)
	switch d.Source.Kind {
	case "clone":
		add("  code      your clone, %s (the daemon can read it)", d.Source.Git)
	case "mirror":
		add("  code      cue's mirror, %s, filled by a git hook in your clone", d.Source.Git)
	}
	add("  touches   reads only the files of each item; cat, grep, ls; no network; no secrets")
	if rc.Tracker {
		add("  github    the gate reads the origin at api.github.com with the secret %s; the run never sees it", TrackerSecret)
		add("            set %s in config.yaml: a fine-grained token with Issues and Pull requests read only", TrackerSecret)
		add("            ticket text reaches the run cleaned: no invisible characters, titles cut at %d, bodies at %d", MaxTitle, MaxBody)
	}
	var prod []string
	for _, c := range d.Refuses {
		if strings.Contains(c, "deploy") || strings.Contains(c, "--remote") || strings.Contains(c, "push") || strings.Contains(c, "workflow") || strings.Contains(c, "publish") {
			prod = append(prod, c)
		}
	}
	add("  refuses   %s (+%d more, all tested with the guard)", strings.Join(prod, ", "), len(d.Refuses)-len(prod))
	if len(d.Allowed) > 0 {
		add("  ✗ ALLOWS  %s: cue will not write this job", strings.Join(d.Allowed, ", "))
	}
	for _, e := range r.Evidence {
		add("  evidence  %s:%d %q", e.Path, e.Line, e.Quote)
	}
	if prev.Decision != "" {
		s := fmt.Sprintf("  before    %s %s", prev.Decision, prev.At.Format("2006-01-02"))
		if ed := prev.Edited(); len(ed) > 0 {
			s += fmt.Sprintf("; you edited %s, so cue leaves it alone", strings.Join(ed, ", "))
		}
		out = append(out, s)
	}
	paths := make([]string, 0, len(d.Files))
	for p := range d.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	add("  writes")
	for _, p := range paths {
		add("    %s", p)
	}
	if d.Hook != nil {
		if d.Hook.Blocked != "" {
			add("  hook      none: %s; cue prints the line to add", d.Hook.Blocked)
		} else {
			add("  hook      %s/{post-commit,post-merge,post-rewrite}:", d.Hook.Dir)
			for _, c := range d.Hook.Files {
				for _, l := range strings.Split(strings.TrimSpace(c), "\n") {
					add("    | %s", l)
				}
				break
			}
		}
	}
	out = append(out, "")
	return append(out, strings.Split(strings.TrimRight(d.Files[d.JobFile()], "\n"), "\n")...)
}
