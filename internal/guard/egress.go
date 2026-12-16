package guard

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// flagKind is what a flag of an egress command takes.
type flagKind int

const (
	flagBool   flagKind = iota // no value
	flagValue                  // a value: data, never a file or a destination
	flagFile                   // a file that the command reads: it gets the read check
	flagStdout                 // a file that the command writes: only "-" (standard output)
	flagEqOpt                  // an optional value, only in the --name=value form
)

// egressTables are the only flags that an egress command of these programs may take. A flag
// that is not in its table is refused, so a flag that reads a file, writes a file, runs a
// program, or sends the request elsewhere never passes. The key is the program and, for git
// and gh, the subcommand.
var egressTables = map[string]map[string]flagKind{
	"curl": {
		"-X": flagValue, "--request": flagValue, "-H": flagValue, "--header": flagValue,
		"-d": flagValue, "--data": flagValue, "--data-raw": flagValue, "--data-ascii": flagValue,
		"--json": flagValue, "-m": flagValue, "--max-time": flagValue, "--connect-timeout": flagValue,
		"--retry": flagValue, "-A": flagValue, "--user-agent": flagValue,
		"-s": flagBool, "--silent": flagBool, "-S": flagBool, "--show-error": flagBool,
		"-f": flagBool, "--fail": flagBool, "--fail-with-body": flagBool, "-i": flagBool,
		"--include": flagBool, "-v": flagBool, "--verbose": flagBool, "-G": flagBool, "--get": flagBool,
		"--compressed": flagBool, "-g": flagBool, "--globoff": flagBool,
	},
	"wget": {
		"--header": flagValue, "--post-data": flagValue, "--body-data": flagValue, "--method": flagValue,
		"--timeout": flagValue, "--tries": flagValue, "-U": flagValue, "--user-agent": flagValue,
		"-q": flagBool, "--quiet": flagBool, "-S": flagBool, "--server-response": flagBool,
		"-O": flagStdout, "--output-document": flagStdout,
	},
	"git push": {
		"-u": flagBool, "--set-upstream": flagBool, "-n": flagBool, "--dry-run": flagBool,
		"-q": flagBool, "--quiet": flagBool, "-v": flagBool, "--verbose": flagBool, "--tags": flagBool,
		"--follow-tags": flagBool, "--atomic": flagBool, "-d": flagBool, "--delete": flagBool,
		"--porcelain": flagBool, "-f": flagBool, "--force": flagBool, "--force-if-includes": flagBool,
		"--no-verify": flagBool, "--force-with-lease": flagEqOpt,
	},
	"gh api": {
		"-X": flagValue, "--method": flagValue, "-H": flagValue, "--header": flagValue,
		"-f": flagValue, "--raw-field": flagValue, "-q": flagValue, "--jq": flagValue,
		"-t": flagValue, "--template": flagValue, "--cache": flagValue, "-p": flagValue, "--preview": flagValue,
		"--input":    flagFile,
		"--paginate": flagBool, "--slurp": flagBool, "-i": flagBool, "--include": flagBool,
		"--silent": flagBool, "--verbose": flagBool,
	},
}

// egressTable returns the flag table of a command and the number of words that name the
// program and its subcommand, or nil when the program has no table.
func egressTable(w []string) (map[string]flagKind, int) {
	switch {
	case w[0] == "curl" || w[0] == "wget":
		return egressTables[w[0]], 1
	case len(w) > 1 && (w[0] == "git" && w[1] == "push" || w[0] == "gh" && w[1] == "api"):
		return egressTables[w[0]+" "+w[1]], 2
	}
	return nil, 0
}

// egressWord is one word of an egress command after its flags are read.
type egressWord struct {
	text   string
	kind   flagKind // the kind of the flag that the word is the value of
	flag   string   // the flag, or "" for an operand
	prefix bool     // the word is part of the egress rule
}

// parseEgress reads the words of an egress command with its flag table, from word start on.
// Words before prefixLen belong to the rule, which the policy author wrote. It returns the
// values and operands, or a refusal: a flag that is not in the table, a short flag with more
// letters or an attached value (-d@.env, -sK), and "--".
func parseEgress(w []string, start, prefixLen int, table map[string]flagKind) ([]egressWord, string) {
	var out []egressWord
	for i := start; i < len(w); i++ {
		a, inRule := w[i], i < prefixLen
		switch {
		case a == "--":
			return nil, "an egress command may not hold --"
		case !strings.HasPrefix(a, "-") || a == "-":
			out = append(out, egressWord{text: a, prefix: inRule})
			continue
		}
		name, val, hasVal := strings.Cut(a, "=")
		if !strings.HasPrefix(a, "--") {
			if len(a) != 2 && !inRule {
				return nil, "short flags with more letters or an attached value are refused on an egress command (" + a + "); write each flag and its value as separate words"
			}
			name, hasVal = a, false
		}
		kind, ok := table[name]
		if !ok && inRule {
			// A flag that the policy author wrote in the rule: the rule fixes it.
			continue
		}
		if !ok {
			return nil, "flag " + name + " is refused on " + strings.Join(w[:start], " ") + " (it is not in the list of flags that the guard knows)"
		}
		switch {
		case kind == flagBool && hasVal:
			return nil, "flag " + name + " takes no value"
		case kind == flagEqOpt:
			if hasVal {
				out = append(out, egressWord{text: val, kind: kind, flag: name, prefix: inRule})
			}
		case hasVal:
			out = append(out, egressWord{text: val, kind: kind, flag: name, prefix: inRule})
		case kind != flagBool:
			if i+1 >= len(w) {
				return nil, "flag " + name + " needs a value"
			}
			i++
			out = append(out, egressWord{text: w[i], kind: kind, flag: name, prefix: i < prefixLen})
		}
	}
	return out, ""
}

// gitRemoteName is the form of a configured remote: a name, never a URL or a path.
var gitRemoteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// checkEgressTable checks an egress command of a program with a flag table. A value gets the
// checks of checkArgs: no file through @, and the read check for a path. An operand after the
// rule is refused for curl and wget (it is another URL). git push takes a remote name and
// refspecs, never a URL. The operand of gh api is the endpoint, which checkRepo checks.
func checkEgressTable(w []string, prefixLen int, ctx *Context) Decision {
	table, start := egressTable(w)
	words, why := parseEgress(w, start, prefixLen, table)
	if why != "" {
		return deny("egress", "%s", why)
	}
	operands := 0
	for _, e := range words {
		if e.flag == "" {
			operands++
			if e.prefix {
				continue
			}
			switch {
			case w[0] == "curl" || w[0] == "wget":
				return deny("egress", "an egress command may not take another URL or operand: %s", e.text)
			case w[0] == "git" && operands == 1 && !gitRemoteName.MatchString(e.text):
				return deny("egress", "git push takes the name of a remote, not %s", e.text)
			case w[0] == "git" && (urlRe.MatchString(e.text) || scpLike.MatchString(e.text) && strings.Contains(e.text, "@")):
				return deny("egress", "git push takes refspecs after the remote, not %s", e.text)
			}
			// A refspec names refs, and the endpoint of gh api is checked by checkRepo.
			continue
		}
		if e.prefix {
			continue
		}
		switch e.kind {
		case flagStdout:
			if e.text != "-" {
				return deny("egress", "%s writes only to standard output (-) on an egress command", e.flag)
			}
			continue
		case flagFile:
			if e.text == "-" {
				continue
			}
			if d := decidePath(e.text, readGlobs(ctx), "read", ctx, true); !d.Allow {
				return deny("bash", "%s %s: %s", e.flag, e.text, d.Reason)
			}
			continue
		}
		if strings.HasPrefix(e.text, "@") {
			return deny("egress", "%s reads a local file into an egress call", e.text)
		}
		if pathLike(e.text, ctx) {
			if d := decidePath(e.text, readGlobs(ctx), "read", ctx, true); !d.Allow {
				return deny("bash", "argument %s: %s", e.text, d.Reason)
			}
		}
	}
	return allow("args")
}

var (
	// hostPath is a URL without a scheme: a host name with a dot, or a host and a port, then
	// a slash or the end (hooks.slack.com/services/x, localhost:8080/x).
	hostPath = regexp.MustCompile(`^([A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+(:[0-9]+)?(/|$)|[A-Za-z0-9.-]+:[0-9]+(/|$))`)
	// scpLike is the address form of scp and git: [user@]host:path, with a host that has a
	// dot, or any host after a user.
	scpLike = regexp.MustCompile(`^([^\s/:@]+@[^\s/:]+|([^\s/:@]+@)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+):`)
)

// looksLikeURL reports whether a word names a place on the network: a URL with a scheme, a
// host and a path, or an scp address.
func looksLikeURL(a string) bool {
	return urlRe.MatchString(a) || hostPath.MatchString(a) || scpLike.MatchString(a)
}

// githubRepo returns owner/name of a github.com URL, and false for any URL that the
// pattern does not explain in full: another scheme or host, a user, a port, an escape, a ".."
// part, or a path with fewer than two parts. A word without a scheme is read as https.
func githubRepo(a string) (string, bool) {
	s := a
	if !urlRe.MatchString(s) {
		s = "https://" + s
	}
	head, _, _ := strings.Cut(s, "?")
	head, _, _ = strings.Cut(head, "#")
	if strings.ContainsAny(head, "%\\") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Opaque != "" || u.User != nil || u.Port() != "" {
		return "", false
	}
	if sch := strings.ToLower(u.Scheme); sch != "https" && sch != "http" {
		return "", false
	}
	if h := strings.ToLower(u.Host); h != "github.com" && h != "www.github.com" {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", false
	}
	for _, p := range parts {
		if p == ".." || p == "." {
			return "", false
		}
	}
	return parts[0] + "/" + parts[1], true
}

// ghBoolFlags are long gh flags that take no value in every gh command. A --repo after one
// of them is a flag; after any other flag it can be that flag's value.
var ghBoolFlags = map[string]bool{"--approve": true, "--request-changes": true, "--squash": true,
	"--merge": true, "--rebase": true, "--delete-branch": true, "--auto": true, "--admin": true,
	"--draft": true, "--fill": true, "--web": true, "--yes": true}

// ghRepoFlag returns the repository of a --repo or -R word, and the number of words that it
// takes. It returns 0 words for any other word.
func ghRepoFlag(w []string, i int) (string, int) {
	a := w[i]
	switch {
	case a == "-R" || a == "--repo":
		if i+1 < len(w) {
			return w[i+1], 2
		}
		return "", 1
	case strings.HasPrefix(a, "--repo="):
		return strings.TrimPrefix(a, "--repo="), 1
	case strings.HasPrefix(a, "-R"):
		return strings.TrimPrefix(a[2:], "="), 1
	}
	return "", 0
}

// ghAPIRepo returns the repository of a gh api endpoint. The endpoint must be
// repos/<owner>/<name> or a path below it, with no "..", no escape, and no host.
func ghAPIRepo(w []string, prefixLen int) (string, string) {
	words, why := parseEgress(w, 2, prefixLen, egressTables["gh api"])
	if why != "" {
		return "", why
	}
	var ends []string
	for _, e := range words {
		if e.flag == "" {
			ends = append(ends, e.text)
		}
	}
	if len(ends) != 1 {
		return "", "gh api takes one endpoint"
	}
	path, _, _ := strings.Cut(strings.TrimPrefix(ends[0], "/"), "?")
	parts := strings.Split(path, "/")
	switch {
	case strings.HasPrefix(path, "graphql"):
		return "", "gh api graphql is refused: it can reach any repository"
	case strings.ContainsAny(path, "%\\:#") || strings.Contains(path, "//"):
		return "", "the gh api endpoint " + ends[0] + " holds an escape, a host, or an empty part"
	case len(parts) < 3 || parts[0] != "repos":
		return "", "a gh api endpoint must start with repos/<owner>/<name>; " + ends[0] + " does not"
	}
	for _, p := range parts {
		if p == ".." || p == "." {
			return "", "the gh api endpoint " + ends[0] + " holds a . or .. part"
		}
	}
	return parts[1] + "/" + parts[2], ""
}

// repoAllowed reports whether a repository matches an entry of policy.repos.
func repoAllowed(r string, repos []string) bool {
	r = strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git")
	for _, allowed := range repos {
		if job.RepoMatch(allowed, r) {
			return true
		}
	}
	return false
}
