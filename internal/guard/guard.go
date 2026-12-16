// Package guard decides each tool call of a run before it runs.
package guard

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// Call is one tool call, as the harness's pre-call hook reports it.
type Call struct {
	Tool      string         `json:"tool_name"`
	Input     map[string]any `json:"tool_input"`
	AgentID   string         `json:"agent_id,omitempty"`
	AgentType string         `json:"agent_type,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Cwd       string         `json:"cwd,omitempty"`
}

// Decision is the guard's answer.
type Decision struct {
	Allow   bool           `json:"allow"`
	Rule    string         `json:"rule"`
	Reason  string         `json:"reason"`
	Egress  bool           `json:"egress"`
	Probe   bool           `json:"probe,omitempty"`
	Rewrite map[string]any `json:"rewrite,omitempty"`
	Grant   *Grant         `json:"-"`
}

// Grant lets one approved command get one secret through cue exec.
type Grant struct {
	ID      string
	Secret  string
	Command string
}

// Context is what the guard knows about the run.
type Context struct {
	Policy job.Policy
	Cwd    string
	RunDir string
	// CueHome is cue's state folder. A run reads only its run folder and the folders of
	// its items there, and writes only to <item folder>/out.
	CueHome string
	// CueConfig is cue's config folder, which CUE_CONFIG can move. A run never writes
	// there and never reads its daemon.env. Empty means no check.
	CueConfig string
	ItemDirs  []string
	// GateFiles are the gate files of the loaded jobs and the files and folders that they
	// load (gate.ProtectedFiles). A run never writes them, or anything below them.
	GateFiles    []string
	CueBin       string
	Home         string
	Secrets      map[string]string // name to value, for the scan
	Items        int               // items in the run
	CurrentItem  string            // the item the skill last reported started
	EgressByItem map[string]int
	NewGrantID   func() string
}

// callCwd gives the context of one call. The hook reports the folder that the call starts
// in, and a cd in an earlier Bash call moves it, so the guard resolves relative paths, and
// finds the item of a go test call, from that folder. A folder other than the run's start
// folder must be one that the run may read. The globs of policy.read and policy.write keep
// the start folder as their base, so a cd never moves what the policy allows. With no
// folder in the call, the context keeps the start folder. A folder that is not absolute is
// refused.
func callCwd(c Call, ctx *Context) (*Context, *Decision) {
	if c.Cwd == "" {
		return ctx, nil
	}
	if !filepath.IsAbs(c.Cwd) {
		d := deny("cwd", "the working folder %q is not an absolute path", c.Cwd)
		return ctx, &d
	}
	cwd := filepath.Clean(c.Cwd)
	if ctx.Cwd != "" && canon(cwd) == canon(ctx.Cwd) {
		return ctx, nil
	}
	if d := decidePath(cwd, readGlobs(ctx), "read", ctx, true); !d.Allow {
		d = deny("cwd", "the working folder %s: %s", cwd, d.Reason)
		return ctx, &d
	}
	cc := *ctx
	cc.Policy.Read = pinGlobs(readGlobs(ctx), ctx)
	cc.Policy.Write = pinGlobs(ctx.Policy.Write, ctx)
	cc.Cwd = cwd
	return &cc, nil
}

// pinGlobs gives each glob as an absolute glob, with the working folder of ctx as the base
// of a relative one.
func pinGlobs(globs []string, ctx *Context) []string {
	if globs == nil {
		return nil
	}
	out := make([]string, len(globs))
	for i, g := range globs {
		out[i] = resolve(g, ctx.Cwd, ctx.Home)
	}
	return out
}

func deny(rule, reason string, a ...any) Decision {
	return Decision{Allow: false, Rule: rule, Reason: fmt.Sprintf(reason, a...)}
}

func allow(rule string) Decision { return Decision{Allow: true, Rule: rule} }

// Internal tools that read or change nothing outside the session.
var internalTools = map[string]bool{"ToolSearch": true, "TodoWrite": true}

// Decide decides one call. It never panics: a panic becomes a deny.
func Decide(c Call, ctx *Context) (d Decision) {
	defer func() {
		if r := recover(); r != nil {
			d = deny("guard-error", "guard error: %v", r)
		}
	}()
	if ctx.Home == "" {
		ctx.Home, _ = os.UserHomeDir()
	}
	if ctx.EgressByItem == nil {
		ctx.EgressByItem = map[string]int{}
	}
	if v := secretIn(c.Input, ctx.Secrets); v != "" {
		return deny("secret-scan", "the call contains the value of secret %s", v)
	}
	ctx, refused := callCwd(c, ctx)
	if refused != nil {
		return *refused
	}
	tool := c.Tool
	switch {
	case internalTools[tool]:
		return allow("internal")
	case tool == "Bash":
		return decideBash(str(c.Input, "command"), ctx)
	case tool == "Read" || tool == "NotebookRead":
		return decidePath(firstStr(c.Input, "file_path", "notebook_path"), readGlobs(ctx), "read", ctx, true)
	case tool == "Grep" || tool == "Glob":
		patterns := []string{str(c.Input, "glob")}
		if tool == "Glob" {
			patterns = append(patterns, str(c.Input, "pattern"))
		}
		if s := searchSensitive(patterns...); s != "" {
			return deny("read", "the search pattern %q targets sensitive files", s)
		}
		// The path is what the guard checks, so a pattern may not leave it.
		for _, pat := range patterns {
			if filepath.IsAbs(pat) || strings.HasPrefix(pat, "~") || slices.Contains(strings.Split(filepath.ToSlash(pat), "/"), "..") {
				return deny("read", "the search pattern %q leaves the search path; give the folder as path", pat)
			}
		}
		p := str(c.Input, "path")
		if p == "" {
			p = ctx.Cwd
		}
		return decidePath(p, readGlobs(ctx), "read", ctx, true)
	case tool == "Write" || tool == "Edit" || tool == "MultiEdit" || tool == "NotebookEdit":
		return decidePath(firstStr(c.Input, "file_path", "notebook_path"), ctx.Policy.Write, "write", ctx, false)
	case tool == "WebFetch":
		return decideWeb(str(c.Input, "url"), ctx)
	case tool == "WebSearch":
		if contains(ctx.Policy.Web, "search") {
			return countEgress(allow("web: search"), ctx)
		}
		return deny("web", "WebSearch is not in policy.web")
	case tool == "Skill":
		s := str(c.Input, "skill")
		if skillAllowed(s, ctx.Policy.Skills) {
			return allow("skills: " + s)
		}
		return deny("skills", "skill %q is not in policy.skills", s)
	case tool == "Agent" || tool == "Task":
		t := str(c.Input, "subagent_type")
		if t == "" {
			t = "general-purpose"
		}
		if contains(ctx.Policy.Agents, t) {
			return allow("agents: " + t)
		}
		return deny("agents", "subagent type %q is not in policy.agents", t)
	case strings.HasPrefix(tool, "mcp__"):
		return decideMCP(tool, c.Input, ctx)
	}
	return deny("default", "tool %s has no rule in the policy", tool)
}

func countEgress(d Decision, ctx *Context) Decision {
	max := ctx.Policy.MaxEgress
	if max <= 0 {
		max = 3
	}
	items := ctx.Items
	if items < 1 {
		items = 1
	}
	total := 0
	for _, n := range ctx.EgressByItem {
		total += n
	}
	if total >= max*items {
		return deny("max_egress", "the run used its %d outbound calls", max*items)
	}
	if ctx.CurrentItem != "" && ctx.EgressByItem[ctx.CurrentItem] >= max {
		return deny("max_egress", "item %s used its %d outbound calls", ctx.CurrentItem, max)
	}
	ctx.EgressByItem[ctx.CurrentItem]++
	d.Egress = true
	return d
}

func decideWeb(raw string, ctx *Context) Decision {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return deny("web", "not a URL: %q", raw)
	}
	h := strings.ToLower(u.Hostname())
	for _, d := range ctx.Policy.Web {
		d = strings.ToLower(d)
		if h == d || strings.HasSuffix(h, "."+d) {
			return countEgress(allow("web: "+d), ctx)
		}
	}
	return deny("web", "domain %s is not in policy.web", h)
}

// decidePath checks a path against allowed globs and the always-denied list.
func decidePath(p string, globs []string, what string, ctx *Context, isRead bool) Decision {
	if p == "" {
		return deny(what, "no path")
	}
	raw := resolve(p, ctx.Cwd, ctx.Home)
	abs := canon(raw)
	runDir := ""
	if ctx.RunDir != "" {
		runDir = canon(ctx.RunDir)
	}
	inRunDir := runDir != "" && within(abs, runDir)
	if ctx.CueConfig != "" {
		cfg := canon(ctx.CueConfig)
		if !isRead && withinFold(abs, cfg) {
			return deny(what, "%s is in cue's config folder", p)
		}
		if isRead && foldPath(abs) == foldPath(filepath.Join(cfg, "daemon.env")) {
			return deny(what, "%s is an always-denied path", p)
		}
	}
	if d, decided := decideCueHome(p, abs, what, ctx, isRead, inRunDir); decided {
		return d
	}
	for _, g := range job.AlwaysDeniedPaths {
		if deniedMatch(resolve(g, ctx.Cwd, ctx.Home), raw, abs) {
			if isRead && inRunDir {
				return allow("run dir")
			}
			return deny(what, "%s is an always-denied path", p)
		}
	}
	if !isRead {
		if why := neverWritable(raw, abs, ctx); why != "" {
			return deny(what, "%s %s", p, why)
		}
	}
	if isRead && inRunDir {
		return allow("run dir")
	}
	if !isRead {
		for _, t := range sharedTempAllowed() {
			if within(abs, canon(t)) {
				return allow("temp dir")
			}
		}
	}
	for _, g := range globs {
		ga := canonGlob(resolve(g, ctx.Cwd, ctx.Home))
		if globMatch(ga, abs) || within(abs, strings.TrimSuffix(strings.TrimSuffix(ga, "/**"), "**")) && strings.HasSuffix(g, "**") {
			return allow(what + ": " + g)
		}
	}
	return deny(what, "%s is not in policy.%s", p, what)
}

// PolicyWrites returns the entry of policy.write that matches an absolute path, or "". It
// reads the globs as the guard does, from the job's cwd and the home folder, and ignores the
// never-writable lists.
func PolicyWrites(pol job.Policy, cwd, home, p string) string {
	abs := canon(p)
	for _, g := range pol.Write {
		ga := canonGlob(resolve(g, cwd, home))
		if globMatch(ga, abs) || within(abs, strings.TrimSuffix(strings.TrimSuffix(ga, "/**"), "**")) && strings.HasSuffix(g, "**") {
			return g
		}
	}
	return ""
}

// decideCueHome decides a path in cue's state folder. A run may read its run folder and
// its item folders, and write only to <item folder>/out. The path is canonical, so a
// symlink is judged by its target, and an out folder that is a symlink does not count:
// the rule compares with canon(item folder)+"/out". A file with more than one link in an
// item folder is refused, because a hard link hides its other name from canon.
func decideCueHome(p, abs, what string, ctx *Context, isRead, inRunDir bool) (Decision, bool) {
	if ctx.CueHome == "" || !withinFold(abs, canon(ctx.CueHome)) {
		return Decision{}, false
	}
	for _, d := range ctx.ItemDirs {
		dc := canon(d)
		if !within(abs, dc) {
			continue
		}
		if st, err := os.Stat(abs); err == nil && st.Mode().IsRegular() && linkCount(st) > 1 {
			return deny(what, "%s has more than one link", p), true
		}
		for _, g := range job.AlwaysDeniedPaths {
			if strings.HasPrefix(g, "~/.local/state/cue") {
				continue
			}
			if deniedMatch(resolve(g, ctx.Cwd, ctx.Home), abs, abs) {
				return deny(what, "%s is an always-denied path", p), true
			}
		}
		if isRead {
			return allow("item dir"), true
		}
		if within(abs, filepath.Join(dc, "out")) {
			if why := neverWritable(abs, abs, ctx); why != "" {
				return deny(what, "%s %s", p, why), true
			}
			return allow("item out"), true
		}
		return deny(what, "%s: a run writes only to the out folder of its item", p), true
	}
	if isRead && inRunDir {
		return allow("run dir"), true
	}
	// A write in the run's own temp folder (Linux sets TMPDIR there). The path is
	// canonical, and the same checks as for an item out folder apply.
	if !isRead && ctx.RunDir != "" && within(abs, filepath.Join(canon(ctx.RunDir), "tmp")) {
		if st, err := os.Stat(abs); err == nil && st.Mode().IsRegular() && linkCount(st) > 1 {
			return deny(what, "%s has more than one link", p), true
		}
		for _, g := range job.AlwaysDeniedPaths {
			if strings.HasPrefix(g, "~/.local/state/cue") {
				continue
			}
			if deniedMatch(resolve(g, ctx.Cwd, ctx.Home), abs, abs) {
				return deny(what, "%s is an always-denied path", p), true
			}
		}
		if why := neverWritable(abs, abs, ctx); why != "" {
			return deny(what, "%s %s", p, why), true
		}
		return allow("run tmp"), true
	}
	return deny(what, "%s is in cue's state folder", p), true
}

// canon resolves symlinks in the longest existing prefix of an absolute path, so that
// /tmp/x and /private/tmp/x compare equal.
func canon(p string) string {
	if !filepath.IsAbs(p) {
		return p
	}
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// canonGlob resolves symlinks in the part of a glob before its first wildcard.
func canonGlob(g string) string {
	if !filepath.IsAbs(g) {
		return g
	}
	parts := strings.Split(g, "/")
	for i, part := range parts {
		if strings.ContainsAny(part, "*?") {
			prefix := strings.Join(parts[:i], "/")
			if prefix == "" {
				return g
			}
			return canon(prefix) + "/" + strings.Join(parts[i:], "/")
		}
	}
	return canon(g)
}

func resolve(p, cwd, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, p[2:])
	}
	if strings.HasPrefix(p, "**") {
		return p
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

func within(p, dir string) bool {
	dir = filepath.Clean(dir)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// neverWritable returns why a run may never write a path, or "": the path matches
// job.NeverWritable for the policy, or it is a gate file of a loaded job, or below one
// (Context.GateFiles). raw is the path as given and abs is its canonical form.
func neverWritable(raw, abs string, ctx *Context) string {
	for _, g := range job.NeverWritable(ctx.Policy) {
		if deniedMatch(resolve(g, ctx.Cwd, ctx.Home), raw, abs) {
			return "is never writable by a run"
		}
	}
	for _, f := range ctx.GateFiles {
		if withinFold(abs, canon(f)) || withinFold(raw, f) {
			return "is a gate file of a job; the daemon runs it outside the sandbox"
		}
	}
	return ""
}

// withinFold is within with the letter case folded where the file system folds it
// (foldPath).
func withinFold(p, dir string) bool { return within(foldPath(p), foldPath(dir)) }

// deniedMatch reports whether the glob of a deny list matches a path, as given (raw) or
// canonical (abs). It folds the letter case where the file system folds it (foldPath), so
// .ENV matches **/.env on macOS.
func deniedMatch(glob, raw, abs string) bool {
	return globMatch(foldPath(glob), foldPath(raw)) || globMatch(foldPath(canonGlob(glob)), foldPath(abs))
}

// GlobMatch matches a path against a glob with *, ?, and **, by the guard's rules.
func GlobMatch(glob, p string) bool { return globMatch(glob, p) }

// globMatch matches a path against a glob with *, ?, and **.
func globMatch(glob, p string) bool {
	var b strings.Builder
	b.WriteString("^")
	if strings.HasPrefix(glob, "**/") {
		b.WriteString("(?:.*/)?")
		glob = glob[3:]
	}
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch {
		case c == '*' && i+1 < len(glob) && glob[i+1] == '*':
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	return err == nil && re.MatchString(p)
}

func secretIn(in map[string]any, secrets map[string]string) string {
	if len(secrets) == 0 {
		return ""
	}
	b, _ := json.Marshal(in)
	s := string(b)
	for name, v := range secrets {
		if len(v) >= 6 && strings.Contains(s, v) {
			return name
		}
	}
	return ""
}

func str(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func firstStr(m map[string]any, ks ...string) string {
	for _, k := range ks {
		if v := str(m, k); v != "" {
			return v
		}
	}
	return ""
}

func firstN(w []string, n int) []string {
	if len(w) < n {
		return w
	}
	return w[:n]
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"\\$`!*?;&|<>()[]{}") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
