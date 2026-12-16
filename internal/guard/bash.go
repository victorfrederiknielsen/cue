package guard

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// Commands that read no files and send nothing.
var safeBuiltins = map[string]bool{"echo": true, "true": true, "false": true, "pwd": true, "date": true, "sleep": true}

// Flags whose value is a file that the command writes.
var writeFlags = map[string]bool{"-o": true, "--output": true, "--output-file": true, "--output-document": true, "-O": true, "--log-file": true}

// Flags that look like a write flag but write nothing for this command, by base name.
var notWriteFlags = map[string]map[string]bool{
	"grep": {"-o": true, "-O": true},
}

// Flags that an egress command may never take: they read local files, write files, run a
// program (-e of rsync and wget, --receive-pack of git, -S of scp), or send the request
// somewhere else (--url, --proxy). An egress command of a program with a flag table
// (egressTables) takes only the flags of its table.
var egressRefusedFlags = map[string]bool{"-K": true, "--config": true, "--unix-socket": true, "--abstract-unix-socket": true,
	"-T": true, "--upload-file": true, "-o": true, "--output": true, "-x": true, "--proxy": true, "--connect-to": true,
	"--resolve": true, "--data-binary": true, "--data-urlencode": true, "-F": true, "--form": true, "--hostname": true,
	"-e": true, "--rsh": true, "--rsync-path": true, "--receive-pack": true, "--upload-pack": true, "--exec": true,
	"--execute": true, "-S": true, "-i": true, "--url": true, "--next": true, "-:": true}

// egressFlagRefused reports whether an egress command may not take a flag: a flag of
// egressRefusedFlags, or a long flag of 4 or more characters that starts one of them. GNU
// programs read a unique start of a long flag as the flag (--rsync-p is --rsync-path).
func egressFlagRefused(flag string) bool {
	if egressRefusedFlags[flag] {
		return true
	}
	return longPrefixOf(flag, egressRefusedFlags)
}

// longPrefixOf reports whether a long flag of 4 or more characters starts a long flag of set.
func longPrefixOf(flag string, set map[string]bool) bool {
	if !strings.HasPrefix(flag, "--") || len(flag) < 4 {
		return false
	}
	for f := range set {
		if strings.HasPrefix(f, "--") && strings.HasPrefix(f, flag) {
			return true
		}
	}
	return false
}

// writeTarget finds the file that a flag word writes, in every form: -o file, -ofile,
// -o=file, a group of short flags that holds o (-uo file, -uofile), --output file, --output=file,
// and a unique start of a long write flag (--out=file). next is true when the file is the
// next word. ok is false when the word writes no file for this command.
func writeTarget(bin, a string, args []string, i int) (target string, next, ok bool) {
	nextWord := func() (string, bool, bool) {
		if i+1 < len(args) {
			return args[i+1], true, true
		}
		return "", false, true
	}
	if strings.HasPrefix(a, "--") {
		name, val, hasVal := strings.Cut(a, "=")
		if !writeFlags[name] && !longPrefixOf(name, writeFlags) {
			return "", false, false
		}
		if hasVal {
			return val, false, true
		}
		return nextWord()
	}
	// In a group of short flags, the first flag that takes a value takes the rest of the word,
	// or the next word when it is the last letter. The guard does not know which letters take
	// a value, so it reads the first write letter after letters only as that flag.
	letters := a[1:]
	for k := 0; k < len(letters); k++ {
		c := letters[k]
		if f := "-" + string(c); writeFlags[f] && !notWriteFlags[bin][f] {
			if k == len(letters)-1 {
				return nextWord()
			}
			return strings.TrimPrefix(letters[k+1:], "="), false, true
		}
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return "", false, false
		}
	}
	return "", false, false
}

func decideBash(cmd string, ctx *Context) Decision {
	if strings.TrimSpace(cmd) == "" {
		return deny("bash", "empty command")
	}
	segs, err := SplitCommand(cmd)
	if err != nil {
		return deny("bash", "%v", err)
	}
	var egressRule *job.EgressRule
	probe := false
	for _, s := range segs {
		for _, r := range s.Redirects {
			if r.Target == "/dev/null" {
				continue
			}
			if r.Write {
				if d := decidePath(r.Target, ctx.Policy.Write, "write", ctx, false); !d.Allow {
					return deny("bash", "redirect to %s: %s", r.Target, d.Reason)
				}
			} else if d := decidePath(r.Target, readGlobs(ctx), "read", ctx, true); !d.Allow {
				return deny("bash", "redirect from %s: %s", r.Target, d.Reason)
			}
		}
		w := s.Words
		bin := filepath.Base(w[0])
		if (w[0] == "cue" || (ctx.CueBin != "" && w[0] == ctx.CueBin)) && len(w) > 1 && w[1] == "report" {
			if len(w) > 2 && w[2] == "probe" {
				probe = true
			}
			continue
		}
		if bin == "cue" || bin == "cue-exec" {
			return deny("bash", "cue commands other than cue report are refused")
		}
		if safeBuiltins[w[0]] && (w[0] != "date" || dateArgsSafe(w[1:])) {
			continue
		}
		if job.IsRefusedCommand(w[0]) || job.IsRefusedCommand(bin) {
			return deny("bash", "%s is a shell, interpreter, or agent; it is refused", w[0])
		}
		if w[0] == "go" && len(w) > 1 && w[1] == "test" {
			// A job with policy.test may run go test in the sandbox, through cue exec --test.
			return decideTest(cmd, segs, ctx)
		}
		if bin == "go" {
			// go test, go run, and the like run code that the guard cannot see into.
			gw := append([]string{bin}, w[1:]...)
			if r := job.RefusedGo(gw); r != "" {
				return deny("bash", "%s", r)
			}
			if r := job.CheckGoArgs(gw); r != "" {
				return deny("bash", "%s", r)
			}
		}
		if bin == "grep" {
			if r := grepRunFlag(w[1:]); r != "" {
				return deny("bash", "%s", r)
			}
		}
		matched := ""
		var rule *job.EgressRule
		for _, c := range ctx.Policy.Commands {
			if hasPrefixWords(w, c) {
				matched = c
				break
			}
		}
		if matched == "" {
			for i := range ctx.Policy.Egress {
				e := &ctx.Policy.Egress[i]
				if e.Command != "" && hasPrefixWords(w, e.Command) {
					if len(segs) > 1 {
						return deny("egress", "an egress command must be the only command in the call")
					}
					rule, matched = e, e.Command
					break
				}
			}
		}
		if matched == "" {
			// A job with policy.spike may run one script that the model wrote. The call
			// must be that script and nothing else.
			if ctx.Policy.Spike != nil && bin == "run.sh" {
				// A trailing & ends no segment, but it is more than the script's path.
				if len(segs) == 1 && strings.TrimSpace(cmd) != segs[0].Raw {
					return deny("spike", "a spike call is the path of run.sh and nothing else")
				}
				return decideSpike(segs, ctx)
			}
			if job.IsEgressCommand(strings.Join(w, " ")) {
				return deny("egress", "%q sends data off this machine and is not in policy.egress", strings.Join(firstN(w, 3), " "))
			}
			return deny("commands", "%q is not in policy.commands", strings.Join(firstN(w, 3), " "))
		}
		rest := w[len(strings.Fields(matched)):]
		if bin == "git" && len(w) > 1 && w[1] == "grep" {
			if r := gitGrepPager(w[2:]); r != "" {
				return deny("bash", "%s", r)
			}
		}
		if t, _ := egressTable(w); rule != nil && t != nil {
			// curl, wget, git push, and gh api take only the flags of their table.
			if d := checkEgressTable(w, len(strings.Fields(matched)), ctx); !d.Allow {
				return d
			}
		} else if d := checkArgs(bin, rest, ctx, rule != nil, w[0] == "gh", bin == "git" && rule == nil); !d.Allow {
			// git ends its options at "--" in every subcommand; other commands keep the strict reading.
			return d
		}
		if w[0] == "gh" {
			if d := checkRepo(w, len(strings.Fields(matched)), ctx); !d.Allow {
				return d
			}
		}
		if rule != nil {
			egressRule = rule
		}
	}
	if egressRule != nil {
		d := countEgress(allow("egress: "+egressRule.Command), ctx)
		if !d.Allow {
			return d
		}
		if egressRule.Secret != "" {
			id := ctx.NewGrantID()
			d.Grant = &Grant{ID: id, Secret: egressRule.Secret, Command: cmd}
			bin := ctx.CueBin
			if bin == "" {
				bin = "cue"
			}
			d.Rewrite = map[string]any{"command": shellQuote(bin) + " exec --grant " + id + " -- " + cmd}
		}
		return d
	}
	d := allow("commands")
	d.Probe = probe
	return d
}

// dateArgsSafe reports whether date reads no file with these arguments: each one is a
// +format, a flag that sets the output format or UTC, or a date to print (-d and --date on
// Linux, -j and -v on macOS). Other flags are not safe, such as -f (a file of dates on
// Linux) and -r (the time of a file): date then needs an entry in policy.commands, and its
// arguments get the path checks.
func dateArgsSafe(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "+"):
		case a == "-u" || a == "--utc" || a == "--universal" || a == "-R" || a == "--rfc-email" || a == "-j" || a == "-n":
		case a == "-I" || a == "--iso-8601" || strings.HasPrefix(a, "--iso-8601=") || strings.HasPrefix(a, "--rfc-3339="):
		case len(a) > 2 && strings.HasPrefix(a, "-I") && strings.Trim(a[2:], "abcdefghijklmnopqrstuvwxyz") == "":
		case len(a) > 2 && strings.HasPrefix(a, "-v"), strings.HasPrefix(a, "--date="):
		case (a == "-d" || a == "--date") && i+1 < len(args):
			i++
		default:
			return false
		}
	}
	return true
}

// gitGrepPager returns a refusal when the arguments of git grep hold -O or
// --open-files-in-pager, in any form: git runs the pager through a shell. It checks the
// grouped short flags (-iOsh) and every unique prefix of the long flag (--op and longer).
// It stops at "--": what follows is a pattern or a path.
func gitGrepPager(args []string) string {
	const long = "--open-files-in-pager"
	const why = "git grep -O and --open-files-in-pager run a program; they are refused"
	for _, a := range args {
		if a == "--" {
			return ""
		}
		if strings.HasPrefix(a, "--") {
			name, _, _ := strings.Cut(a, "=")
			if len(name) >= 4 && strings.HasPrefix(long, name) {
				return why
			}
			continue
		}
		if strings.HasPrefix(a, "-") && strings.Contains(a[1:], "O") {
			return why
		}
	}
	return ""
}

// grepRunFlag returns a refusal when the arguments of grep hold a ugrep flag that runs a
// program or reads or writes a configuration: --filter, --pager, --view, --query, --config,
// --save-config (and every prefix of 4 or more characters), ---, and -Q (also in a group).
// It stops at "--": what follows is a pattern or a path. A "--" that can be the value of an
// option is a pattern, and the scan goes on after it. That is a "--" after an option that
// takes a value, such as -e or --regexp, and after every long option without "=", because
// ugrep has long options with a value (--and, --not, --exclude-fs) that no list holds.
func grepRunFlag(args []string) string {
	longs := []string{"--filter", "--pager", "--view", "--query", "--config", "--save-config"}
	const why = "grep flags that run a program or read a configuration are refused"
	for i, a := range args {
		if a == "--" {
			if i > 0 && (grepTakesValue(args[i-1]) || strings.HasPrefix(args[i-1], "--") && !strings.Contains(args[i-1], "=")) {
				continue
			}
			return ""
		}
		if strings.HasPrefix(a, "---") {
			return why
		}
		if strings.HasPrefix(a, "--") {
			name, _, _ := strings.Cut(a, "=")
			if len(name) >= 4 {
				for _, l := range longs {
					if strings.HasPrefix(l, name) {
						return why
					}
				}
			}
			continue
		}
		if strings.HasPrefix(a, "-") && strings.Contains(a[1:], "Q") {
			return why
		}
	}
	return ""
}

// grepTakesValue reports whether the argument is a grep option that reads its value from
// the next argument. It over-reports on purpose: a wrong "true" only makes the scan longer.
func grepTakesValue(a string) bool {
	if strings.HasPrefix(a, "--") {
		if strings.Contains(a, "=") || len(a) < 5 {
			return false
		}
		for _, l := range []string{"--regexp", "--file", "--after-context", "--before-context",
			"--context", "--max-count", "--include", "--exclude", "--glob", "--type",
			"--devices", "--directories", "--max-depth", "--label", "--encoding",
			"--file-type", "--file-extension", "--file-magic", "--ignore-files",
			"--exclude-dir", "--include-dir", "--exclude-from", "--include-from",
			"--max-files", "--tag", "--colors", "--hexdump", "--sort", "--format"} {
			if strings.HasPrefix(l, a) {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(a, "-") && len(a) > 1 {
		return strings.ContainsRune("efABCmdDgtTJKNMZOY", rune(a[len(a)-1]))
	}
	return false
}

func readGlobs(ctx *Context) []string {
	if len(ctx.Policy.Read) == 0 {
		return []string{"./**"}
	}
	return ctx.Policy.Read
}

var urlRe = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://`)

// checkArgs checks the arguments after the matched command words: every path must be
// readable by the policy, files a flag writes must be writable, and an egress command
// takes no extra URLs and no file or proxy flags. With endOpts, an argument after "--" is
// an operand, not a flag: only for a command that always honors "--", such as git. An
// operand still gets the read check.
func checkArgs(bin string, args []string, ctx *Context, egress, gh, endOpts bool) Decision {
	operands := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, val := a, ""
		if endOpts && !operands && a == "--" {
			operands = true
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" && !operands {
			if k, v, ok := strings.Cut(a, "="); ok {
				flag, val = k, v
			}
			if egress {
				if !strings.HasPrefix(a, "--") && len(a) > 2 && !(gh && strings.HasPrefix(a, "-R")) {
					return deny("egress", "short flags with more letters or an attached value are refused on an egress command (%s); write each flag and its value as separate words", a)
				}
				if egressFlagRefused(flag) {
					return deny("egress", "flag %s is refused on an egress command", flag)
				}
			}
			if target, next, ok := writeTarget(bin, a, args, i); ok {
				if next {
					i++
				}
				if d := decidePath(target, ctx.Policy.Write, "write", ctx, false); !d.Allow {
					return deny("bash", "%s %s: %s", a, target, d.Reason)
				}
				continue
			}
			if val == "" {
				continue
			}
			a = val
		}
		if strings.HasPrefix(a, "@") {
			if egress {
				return deny("egress", "%s reads a local file into an egress call", a)
			}
			a = a[1:]
		}
		if egress && !gh && looksLikeURL(a) {
			return deny("egress", "an egress command may not take another URL: %s", a)
		}
		if urlRe.MatchString(a) {
			continue
		}
		if pathLike(a, ctx) {
			if d := decidePath(a, readGlobs(ctx), "read", ctx, true); !d.Allow {
				return deny("bash", "argument %s: %s", a, d.Reason)
			}
		}
	}
	return allow("args")
}

// sensitiveNames are file names that are denied wherever they appear.
var sensitiveNames = []string{".env", ".ssh", ".aws", ".netrc", ".gnupg", "id_rsa", "id_ed25519", ".git-credentials", "credentials.json", ".npmrc", ".pypirc"}

// pathLike reports whether an argument names a file: an explicit path, a sensitive name,
// or a relative name that exists in the working directory.
func pathLike(a string, ctx *Context) bool {
	if a == "" || a == "-" {
		return false
	}
	if strings.HasPrefix(a, "/") || strings.HasPrefix(a, "./") || strings.HasPrefix(a, "../") || strings.HasPrefix(a, "~/") || a == "." || a == ".." || a == "~" {
		return true
	}
	base, fa := foldPath(filepath.Base(a)), foldPath(a)
	for _, n := range sensitiveNames {
		n = foldPath(n)
		if base == n || strings.HasPrefix(base, n+".") || strings.Contains(fa, n+"/") {
			return true
		}
	}
	if strings.Contains(a, "..") {
		return true
	}
	if _, err := os.Lstat(filepath.Join(ctx.Cwd, a)); err == nil {
		return true
	}
	return false
}

var repoShaped = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// checkRepo finds every repository that a gh call names, in any form, and requires each
// one to match an entry of policy.repos (job.RepoMatch). An owner/* entry matches every
// valid name of the owner; a name such as owner/.. or owner/* matches nothing. prefixLen is
// the number of words of the matched rule.
//
// gh api takes one endpoint, which must start with repos/<owner>/<name>. Another gh command
// names its repository with --repo or -R, a github.com URL, or an owner/name operand. A
// --repo after a flag that can take a value is refused, because gh can read it as that
// value. A URL that the github.com pattern does not explain in full is refused. A URL inside
// other text, such as a body, names no repository.
func checkRepo(w []string, prefixLen int, ctx *Context) Decision {
	repos := ctx.Policy.Repos
	for _, a := range w {
		if a == "--hostname" || strings.HasPrefix(a, "--hostname=") {
			return deny("repos", "--hostname is refused")
		}
	}
	if len(w) > 1 && w[1] == "api" {
		r, why := ghAPIRepo(w, prefixLen)
		if why != "" {
			return deny("repos", "%s", why)
		}
		if !repoAllowed(r, repos) {
			return deny("repos", "repo %s is not in policy.repos", r)
		}
		return allow("repos")
	}
	var found []string
	for i := 1; i < len(w); i++ {
		a := w[i]
		if a == "--" {
			return deny("repos", "gh calls may not hold --")
		}
		if r, n := ghRepoFlag(w, i); n > 0 {
			if p := w[i-1]; strings.HasPrefix(p, "-") && len(p) > 1 && !strings.Contains(p, "=") && !ghBoolFlags[p] {
				return deny("repos", "%s follows %s, which can take it as its value; put --repo before the other flags", a, p)
			}
			found = append(found, r)
			i += n - 1
			continue
		}
		if !strings.HasPrefix(a, "--") && strings.HasPrefix(a, "-") && len(a) > 2 && strings.Contains(a[2:], "R") {
			return deny("repos", "%s can hold -R in a group of short flags; write -R <repo> as separate words", a)
		}
		if strings.HasPrefix(a, "-") {
			_, v, ok := strings.Cut(a, "=")
			if !ok {
				continue
			}
			a = v
		}
		switch {
		case urlRe.MatchString(a) || hostPath.MatchString(a):
			r, ok := githubRepo(a)
			if !ok {
				return deny("repos", "%s is not a github.com URL of a repository", a)
			}
			found = append(found, r)
		case repoShaped.MatchString(a) && !strings.HasPrefix(a, "."):
			if _, err := os.Lstat(filepath.Join(ctx.Cwd, a)); err != nil {
				found = append(found, a)
			}
		}
	}
	if len(found) == 0 {
		return deny("repos", "gh calls need an explicit --repo or a full GitHub URL")
	}
	for _, r := range found {
		if !repoAllowed(r, repos) {
			return deny("repos", "repo %s is not in policy.repos", strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git"))
		}
	}
	return allow("repos")
}

// Input keys that name where an MCP call sends its message.
var channelKeys = []string{"channel", "channel_id", "channelId", "conversation", "conversation_id", "user", "user_id", "users", "recipient"}

func decideMCP(tool string, in map[string]any, ctx *Context) Decision {
	for _, e := range ctx.Policy.Egress {
		if e.MCP != "" && mcpMatch(tool, e.MCP) {
			if e.Channel != "" {
				seen := false
				for _, k := range channelKeys {
					v, ok := in[k]
					if !ok {
						continue
					}
					s, isStr := v.(string)
					if !isStr || s != e.Channel {
						return deny("egress", "%s %v is not %s", k, v, e.Channel)
					}
					seen = true
				}
				if !seen {
					return deny("egress", "the call names no channel; the rule allows only %s", e.Channel)
				}
			}
			return countEgress(allow("egress: "+e.MCP), ctx)
		}
	}
	for _, m := range ctx.Policy.MCP {
		if mcpMatch(tool, m) {
			return allow("mcp: " + m)
		}
	}
	return deny("mcp", "MCP tool %s is not in the policy", tool)
}

// mcpMatch matches a full tool name against a policy entry: the full name
// (mcp__server__tool), or server.tool.
func mcpMatch(tool, entry string) bool {
	if strings.EqualFold(tool, entry) {
		return true
	}
	if server, name, ok := strings.Cut(entry, "."); ok && !strings.HasPrefix(entry, "mcp__") {
		return strings.EqualFold(tool, "mcp__"+server+"__"+name)
	}
	return false
}

func skillAllowed(s string, skills []string) bool {
	for _, k := range skills {
		if s == k {
			return true
		}
	}
	return false
}

// searchSensitive returns the first Grep or Glob pattern that targets sensitive files: a
// pattern that holds a sensitive name, or that has a part between slashes that matches one
// as a glob (.e*, .e[n]v, ?env). A part of wildcards only (*, **) selects no name, and is
// the same as no pattern. Letter case does not count.
func searchSensitive(patterns ...string) string {
	for _, p := range patterns {
		fp := foldPath(p)
		for _, n := range sensitiveNames {
			if strings.Contains(fp, foldPath(n)) {
				return p
			}
		}
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if strings.Trim(part, "*?") == "" {
				continue
			}
			re, err := regexp.Compile("(?i)^" + searchGlobRegexp(part) + "$")
			for _, n := range sensitiveNames {
				if err != nil || re.MatchString(n) || re.MatchString(n+".local") {
					return p
				}
			}
		}
	}
	return ""
}

// searchGlobRegexp converts one part of a search glob to a regular expression: * and ?,
// [...] and [!...], {a,b}, and \ escapes.
func searchGlobRegexp(part string) string {
	var b strings.Builder
	depth := 0
	rs := []rune(part)
	for i := 0; i < len(rs); i++ {
		switch c := rs[i]; {
		case c == '\\' && i+1 < len(rs):
			i++
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		case c == '*':
			b.WriteString(".*")
		case c == '?':
			b.WriteString(".")
		case c == '[':
			j := i + 1
			if j < len(rs) && (rs[j] == '!' || rs[j] == '^') {
				j++
			}
			if j < len(rs) && rs[j] == ']' {
				j++
			}
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j >= len(rs) {
				b.WriteString(`\[`)
				continue
			}
			class := string(rs[i+1 : j])
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i = j
		case c == '{':
			depth++
			b.WriteString("(?:")
		case c == '}' && depth > 0:
			depth--
			b.WriteString(")")
		case c == ',' && depth > 0:
			b.WriteString("|")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	for ; depth > 0; depth-- {
		b.WriteString(")")
	}
	return b.String()
}

// AlwaysDeniedWrites are never writable by a run: files that make other programs run
// code, and cue's and Claude Code's own configuration. The list lives in the job package,
// so that the harness builds the sandbox's denyWrite list from the same entries.
var AlwaysDeniedWrites = job.AlwaysDeniedWrites
