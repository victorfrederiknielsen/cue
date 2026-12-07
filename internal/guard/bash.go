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

// Flags that an egress command may never take: they read local files, write files, or
// send the request somewhere else.
var egressRefusedFlags = map[string]bool{"-K": true, "--config": true, "--unix-socket": true, "--abstract-unix-socket": true,
	"-T": true, "--upload-file": true, "-o": true, "--output": true, "-x": true, "--proxy": true, "--connect-to": true,
	"--resolve": true, "--data-binary": true, "--data-urlencode": true, "-F": true, "--form": true, "--hostname": true}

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
		if safeBuiltins[w[0]] {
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
		// git ends its options at "--" in every subcommand; other commands keep the strict reading.
		if d := checkArgs(bin, rest, ctx, rule != nil, w[0] == "gh", bin == "git" && rule == nil); !d.Allow {
			return d
		}
		if w[0] == "gh" {
			if d := checkRepo(w, ctx); !d.Allow {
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
		if strings.HasPrefix(a, "-") && !operands {
			if k, v, ok := strings.Cut(a, "="); ok {
				flag, val = k, v
			}
			if egress && egressRefusedFlags[flag] {
				return deny("egress", "flag %s is refused on an egress command", flag)
			}
			if writeFlags[flag] && !notWriteFlags[bin][flag] {
				target := val
				if target == "" && i+1 < len(args) {
					target = args[i+1]
					i++
				}
				if d := decidePath(target, ctx.Policy.Write, "write", ctx, false); !d.Allow {
					return deny("bash", "%s %s: %s", flag, target, d.Reason)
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
		if urlRe.MatchString(a) {
			if egress && !gh {
				return deny("egress", "an egress command may not take another URL: %s", a)
			}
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
	base := filepath.Base(a)
	for _, n := range sensitiveNames {
		if base == n || strings.HasPrefix(base, n+".") || strings.Contains(a, n+"/") {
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

var (
	ghURL      = regexp.MustCompile(`(?i)https?://(?:www\.)?github\.com/([\w.-]+/[\w.-]+)`)
	apiRepo    = regexp.MustCompile(`(?:^|/)repos/([\w.-]+/[\w.-]+)`)
	repoShaped = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
)

// checkRepo finds every repository that a gh call names, in any form, and requires each
// one to match an entry of policy.repos (job.RepoMatch). An owner/* entry matches every
// valid name of the owner; a name such as owner/.. or owner/* matches nothing.
func checkRepo(w []string, ctx *Context) Decision {
	repos := ctx.Policy.Repos
	if len(w) > 2 && w[1] == "api" && (w[2] == "graphql" || strings.HasPrefix(w[2], "graphql")) {
		return deny("repos", "gh api graphql is refused: it can reach any repository")
	}
	var found []string
	for i := 1; i < len(w); i++ {
		a := w[i]
		switch {
		case a == "--hostname" || strings.HasPrefix(a, "--hostname="):
			return deny("repos", "--hostname is refused")
		case a == "-R" || a == "--repo":
			if i+1 < len(w) {
				found = append(found, w[i+1])
				i++
			}
			continue
		case strings.HasPrefix(a, "--repo="):
			found = append(found, strings.TrimPrefix(a, "--repo="))
			continue
		case strings.HasPrefix(a, "-R"):
			found = append(found, strings.TrimPrefix(strings.TrimPrefix(a, "-R"), "="))
			continue
		}
		for _, m := range ghURL.FindAllStringSubmatch(a, -1) {
			found = append(found, m[1])
		}
		if m := apiRepo.FindStringSubmatch(a); m != nil {
			found = append(found, m[1])
		} else if repoShaped.MatchString(a) && !strings.HasPrefix(a, ".") {
			if _, err := os.Lstat(filepath.Join(ctx.Cwd, a)); err != nil {
				found = append(found, a)
			}
		}
	}
	if len(found) == 0 {
		return deny("repos", "gh calls need an explicit --repo or a full GitHub URL")
	}
	for _, r := range found {
		r = strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git")
		ok := false
		for _, allowed := range repos {
			if job.RepoMatch(allowed, r) {
				ok = true
			}
		}
		if !ok {
			return deny("repos", "repo %s is not in policy.repos", r)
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

// searchSensitive reports whether a Grep or Glob pattern targets sensitive files.
func searchSensitive(patterns ...string) string {
	for _, p := range patterns {
		for _, n := range sensitiveNames {
			if strings.Contains(p, n) {
				return p
			}
		}
	}
	return ""
}

// AlwaysDeniedWrites are never writable by a run: files that make other programs run
// code, and cue's and Claude Code's own configuration. The list lives in the job package,
// so that the harness builds the sandbox's denyWrite list from the same entries.
var AlwaysDeniedWrites = job.AlwaysDeniedWrites
