package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
)

// ClaudeCode runs Claude Code headless, behind the guard.
type ClaudeCode struct{}

func (ClaudeCode) Name() string { return "claude-code" }

func (ClaudeCode) Version(binary string) string {
	out, err := exec.Command(binary, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Health checks the sandbox first, then runs one tiny prompt. It fails on a broken
// sandbox, auth, rate limits, and usage limits.
func (ClaudeCode) Health(ctx context.Context, binary string) error {
	if err := SandboxProbe(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-p", "Reply with the word OK.", "--model", "haiku", "--max-budget-usd", "0.05",
		"--output-format", "json", "--setting-sources", "", "--strict-mcp-config", "--tools", "")
	cmd.Stdin = nil
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, lastLine(string(out)))
	}
	var r struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if json.Unmarshal(out[strings.Index(string(out), "{"):], &r) == nil && r.IsError {
		return fmt.Errorf("%s", r.Result)
	}
	return nil
}

// SystemPrompt tells the agent how to work inside cue.
// fields is the item field table of a protocol 2 gate, or "".
func SystemPrompt(runID, jobName, inputFile string, fields ...string) string {
	return systemPrompt(false, runID, jobName, inputFile, fields...)
}

// SystemPromptContext is SystemPrompt for a run whose first message holds input.json and the
// context files of its items (see Launch.ContextStdin).
func SystemPromptContext(runID, jobName, inputFile string, fields ...string) string {
	return systemPrompt(true, runID, jobName, inputFile, fields...)
}

func systemPrompt(context bool, runID, jobName, inputFile string, fields ...string) string {
	extra := ""
	if len(fields) > 0 && strings.TrimSpace(fields[0]) != "" {
		extra = "\n\n" + strings.TrimSpace(fields[0])
	}
	items := "Read it first, with the Read tool."
	if context {
		items = "The first message has `input.json` as it was at the start, and the context files that the gate marked. " +
			"Read a file with the Read tool only when its block says so. A `cue report` answer lists the items that became gone."
	}
	return strings.TrimSpace(fmt.Sprintf(`
You run inside cue, as run %s of job %s.
Before anything else, run the Bash command: cue report probe
The work items of this run are in the JSON file %s (also in the CUE_INPUT environment variable). %s
For each item, by its ref (such as item:i4k2q):
- Run "cue report started <ref>" before you do anything that has side effects.
- Run "cue report done <ref>" when the item is finished.
- Run "cue report failed <ref> \"<reason>\"" when the item cannot be done.
- Run "cue report needs-input <ref> \"<question>\"" when you need the user, then go on with the next item.
If a cue report command fails, stop working on that item.
A guard checks every tool call against this job's policy and refuses what is not allowed. Do not try to work around a refusal; report the item as failed instead.
Write gh commands with an explicit --repo before the other flags, and give each outbound command as a single command, not chained with others, with each flag and its value as separate words.`, runID, jobName, inputFile, items) + extra)
}

// GuardParagraph lists the Bash forms that the guard refuses and the forms to use instead.
// It leaves out a form whose command the policy allows. Every run gets it in its system prompt.
func GuardParagraph(pol job.Policy) string {
	var names []string
	for _, e := range guard.RefusedExamples {
		if e.Needs != "" && policyAllows(pol, e.Needs) {
			continue
		}
		names = append(names, e.Name)
	}
	return "Give each Bash call as one plain command with literal arguments. The guard refuses: " +
		strings.Join(names, "; ") + ". To search, use `grep -rn` and `ls`. " +
		"To read part of a file, use the Read tool with `offset` and `limit`. " +
		"To work in a checkout in an item's out folder, run `cd <checkout>` as a call of its own first: " +
		"the folder stays for the next calls, and relative paths such as `./pkg/...` resolve there. " +
		"The guard checks a relative path against the folder that the call starts in, not after a `cd` in the same call. " +
		"Do not poll for a file that a subagent writes; wait for the subagent to finish."
}

// policyAllows reports whether policy.commands holds an entry that starts with the command word.
func policyAllows(pol job.Policy, word string) bool {
	for _, c := range pol.Commands {
		if f := strings.Fields(c); len(f) > 0 && f[0] == word {
			return true
		}
	}
	return false
}

// Build writes the run's settings file and returns the command.
func (c ClaudeCode) Build(r Request) (Launch, error) {
	j := r.Job
	dir := j.Cwd
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	settings := c.Settings(j, r.RunDir, r.CueBin, dir, r.ItemDirs...)
	AddGateFiles(settings, r.GateFiles)
	if len(r.Plugins) > 0 {
		// An attach loads the user's plugins too; the run's own copy replaces them.
		off := map[string]bool{}
		for _, p := range r.Plugins {
			off[p.Key] = false
		}
		settings["enabledPlugins"] = off
	}
	b, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return Launch{}, err
	}
	if err := os.WriteFile(protocol.Settings(r.RunDir), b, 0o600); err != nil {
		return Launch{}, err
	}
	mcp, err := mcpArgs(j, r.RunDir)
	if err != nil {
		return Launch{}, err
	}
	for _, p := range r.Plugins {
		mcp = append(mcp, "--plugin-dir", p.Path)
	}
	bin := r.Binary
	if bin == "" {
		bin = "claude"
	}
	env := append(RunEnv(r), "DISABLE_AUTOUPDATER=1")
	if cache := jobGoCache(j.Policy, r.RunDir, j.Name, r.ItemDirs); cache != "" {
		// The sandbox lets the run write in the cache, but not create it in the state folder.
		if err := os.MkdirAll(filepath.Join(cache, "tmp"), 0o700); err != nil {
			return Launch{}, err
		}
		env = append(env, GoEnvAt(cache)...)
	}
	settingsPath := protocol.Settings(r.RunDir)
	mode := "dontAsk"
	if j.Permission == "plan" {
		mode = "plan"
	}
	// Only a run gets its context on stdin. A reply or an attach resumes a session that has it.
	withContext := r.Context && r.Mode != ModeReply && r.Mode != ModeAttach
	sys := SystemPrompt(r.RunID, j.Name, protocol.InputFile(r.RunDir), r.ItemFields)
	if withContext {
		sys = SystemPromptContext(r.RunID, j.Name, protocol.InputFile(r.RunDir), r.ItemFields)
	}
	sys += "\n\n" + GuardParagraph(j.Policy)
	var argv []string
	switch r.Mode {
	case ModeAttach:
		argv = []string{bin, "--resume", r.Session, "--permission-mode", "manual", "--settings", settingsPath, "--append-system-prompt", sys}
		argv = append(argv, mcp...)
		return Launch{Argv: argv, Env: env, Dir: dir, ProbeRequired: false, Guard: true}, nil
	case ModeReply:
		argv = []string{bin, "-p", ReplyPrompt(r.Answers, r.Message), "--resume", r.Session}
	default:
		argv = []string{bin, "-p", r.Prompt}
	}
	argv = append(argv, "--output-format", "stream-json", "--verbose", "--permission-mode", mode,
		"--settings", settingsPath, "--append-system-prompt", sys)
	argv = append(argv, sourceArgs(r.Mode)...)
	argv = append(argv, mcp...)
	if j.Model != "" {
		argv = append(argv, "--model", j.Model)
	}
	if r.MaxCost > 0 {
		argv = append(argv, "--max-budget-usd", fmt.Sprintf("%.2f", r.MaxCost))
	}
	return Launch{Argv: argv, Env: env, Dir: dir, ProbeRequired: true, Guard: true, ContextStdin: withContext}, nil
}

// sourceArgs returns the setting-source flag of a run. A headless run loads the project
// and local sources of its cwd, not the user's ~/.claude (skills, agents, plugins,
// CLAUDE.md, hooks). An attached session keeps all sources.
func sourceArgs(mode Mode) []string {
	if mode == ModeAttach {
		return nil
	}
	return []string{"--setting-sources", "project,local"}
}

// mcpArgs returns the MCP flags of a run:
//   - a job with mcp_servers gets exactly those: --mcp-config <run>/mcp.json --strict-mcp-config;
//   - a job whose policy names no MCP tool gets no MCP server: --strict-mcp-config;
//   - otherwise the run keeps the servers of your Claude Code setup, and the guard decides
//     each call.
func mcpArgs(j *job.Job, runDir string) ([]string, error) {
	if len(j.MCPServers) > 0 {
		path := protocol.MCPConfig(runDir)
		b, err := json.MarshalIndent(j.MCPConfig(), "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return nil, err
		}
		return []string{"--mcp-config", path, "--strict-mcp-config"}, nil
	}
	if !j.UsesMCP() {
		return []string{"--strict-mcp-config"}, nil
	}
	return nil, nil
}

// ReplyPrompt is the message that resumes a session with your answers.
func ReplyPrompt(answers map[string]string, message string) string {
	var b strings.Builder
	b.WriteString("The user answered. The answered items are in CUE_INPUT again with their answer field; report each one as before. First run: cue report probe\n")
	for ref, a := range answers {
		fmt.Fprintf(&b, "\n%s: %s", ref, a)
	}
	if strings.TrimSpace(message) != "" {
		b.WriteString("\n\nMessage from the user: " + message)
	}
	return b.String()
}

// Settings is the Claude Code settings file for a run.
func (ClaudeCode) Settings(j *job.Job, runDir, cueBin, cwd string, itemDirs ...string) map[string]any {
	home, _ := os.UserHomeDir()
	bin := cueBin
	if bin == "" {
		bin = "cue"
	}
	abs := func(p string) string {
		if strings.HasPrefix(p, "~/") {
			return filepath.Join(home, p[2:])
		}
		if strings.HasPrefix(p, "**") || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(cwd, p)
	}
	rule := func(tool, p string) string {
		a := abs(p)
		if strings.HasPrefix(a, "/") {
			return tool + "(/" + a + ")"
		}
		return tool + "(" + a + ")"
	}
	pol := j.Policy
	allow := []string{"Bash(cue report:*)", "Bash(" + bin + " report:*)"}
	for _, c := range pol.Commands {
		allow = append(allow, "Bash("+c+":*)")
	}
	reads := pol.Read
	if len(reads) == 0 {
		reads = []string{"./**"}
	}
	// The Claude Code build of the runs ships neither Grep nor Glob. The rules limit both
	// tools if a build ships them again.
	for _, p := range reads {
		allow = append(allow, rule("Read", p), rule("Grep", p), rule("Glob", p))
	}
	allow = append(allow, rule("Read", runDir+"/**"))
	// Runs use dontAsk, so an item folder needs allow rules as well as the guard.
	for _, d := range itemDirs {
		allow = append(allow, rule("Read", d+"/**"), rule("Grep", d+"/**"), rule("Glob", d+"/**"),
			rule("Write", d+"/out/**"), rule("Edit", d+"/out/**"))
	}
	for _, p := range pol.Write {
		allow = append(allow, rule("Write", p), rule("Edit", p))
	}
	for _, d := range pol.Web {
		if d != "search" {
			allow = append(allow, "WebFetch(domain:"+d+")")
		}
	}
	for _, s := range pol.Skills {
		allow = append(allow, "Skill("+s+")")
	}
	if len(pol.Agents) > 0 {
		allow = append(allow, "Agent")
	}
	for _, m := range pol.MCP {
		if strings.HasPrefix(m, "mcp__") {
			allow = append(allow, m)
		}
	}
	allow = append(allow, "ToolSearch", "TodoWrite")
	var deny []string
	for _, p := range job.AlwaysDeniedPaths {
		if strings.HasPrefix(p, "~/.local/state/cue") {
			continue
		}
		// Claude Code matches Glob calls to Read rules and Write calls to Edit rules, and
		// warns at start about rules for Glob or Write. The guard checks all five tools.
		for _, t := range []string{"Read", "Grep", "Edit"} {
			deny = append(deny, rule(t, p))
		}
	}
	// The permission layer repeats the guard's write list for the file tools. It does not
	// stop Bash; the sandbox's denyWrite and the guard do.
	for _, p := range job.NeverWritable(pol) {
		deny = append(deny, rule("Edit", p))
	}
	state := filepath.Dir(filepath.Dir(runDir))
	for _, f := range []string{"cue.db", "cue.db-wal", "cue.db-shm", "client.token"} {
		for _, t := range []string{"Read", "Grep", "Edit"} {
			deny = append(deny, rule(t, filepath.Join(state, f)))
		}
	}
	configDir := paths.ConfigDir()
	// The file tools run outside the sandbox, so the moved config folder's daemon.env needs
	// its own rules: AlwaysDeniedPaths names only the default one.
	for _, t := range []string{"Read", "Grep", "Edit"} {
		if r := rule(t, filepath.Join(configDir, "daemon.env")); !slices.Contains(deny, r) {
			deny = append(deny, r)
		}
	}
	// denyRead holds each home path of the guard's read list as a folder or a file. The
	// sandbox takes a glob only under a real folder, and none for /proc, so the other
	// entries stay with the guard.
	denyRead := []string{}
	for _, g := range job.AlwaysDeniedPaths {
		if !strings.HasPrefix(g, "~/") || strings.HasPrefix(g, "~/.local/state/cue") {
			continue
		}
		p := filepath.Join(home, strings.TrimSuffix(g[2:], "/**"))
		if strings.ContainsAny(p, "*?") || slices.Contains(denyRead, p) || strings.HasPrefix(g, "~/Library/") {
			continue
		}
		denyRead = append(denyRead, p)
	}
	denyRead = append(denyRead, filepath.Join(state, "cue.db"), filepath.Join(state, "client.token"),
		filepath.Join(configDir, "daemon.env"))
	writes := []string{}
	for _, p := range pol.Write {
		writes = append(writes, strings.TrimSuffix(strings.TrimSuffix(abs(p), "/**"), "**"))
	}
	for _, d := range itemDirs {
		writes = append(writes, filepath.Join(d, "out"))
	}
	// A job that runs spikes or tests uses the cache in its item's out folder, which the
	// writes above already hold; it never gets the shared cache.
	if job.UsesGo(pol) && !job.RunsCode(pol) {
		writes = append(writes, GoCache(runDir, j.Name))
	}
	if t := runTemp(runDir); t != "" {
		writes = append(writes, t)
		allow = append(allow, rule("Write", t+"/**"), rule("Edit", t+"/**"))
	}
	var credEnv []map[string]string
	for _, n := range append([]string{"GH_TOKEN", "GITHUB_TOKEN", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
		"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN",
		"DBUS_SESSION_BUS_ADDRESS", "SSH_AUTH_SOCK", "GNOME_KEYRING_CONTROL", "XDG_RUNTIME_DIR"}, pol.Env...) {
		credEnv = append(credEnv, map[string]string{"name": n, "mode": "deny"})
	}
	denyWrite := job.SandboxDenyWrites(home, configDir)
	filesystem := map[string]any{}
	// Every run: Bash reads nothing in the state folder (forward.secret, other runs, other
	// items) and no .env file in the job's cwd, as the guard says. The sandbox takes a glob
	// only under a real folder, so the .env rules cover the cwd. A recursive grep in the cwd
	// then skips the .env files.
	denyRead = append(denyRead, state)
	if filepath.IsAbs(cwd) {
		denyRead = append(denyRead, filepath.Join(cwd, "**", ".env"), filepath.Join(cwd, "**", ".env.*"))
	}
	// The run still reads its own folder (CUE_INPUT, report.sock, and on Linux its temp
	// folder), its items' folders, and the shared Go cache of a job that builds Go, inside the
	// denied state folder. On Linux a denied folder is hidden, so without these cue report
	// and go build fail.
	allowRead := append([]string{runDir}, itemDirs...)
	if job.UsesGo(pol) && !job.RunsCode(pol) {
		allowRead = append(allowRead, GoCache(runDir, j.Name))
	}
	filesystem["allowRead"] = allowRead
	if job.RunsCode(pol) {
		// A spike script or a test runs in the sandbox, so the sandbox itself must hold what
		// the guard cannot see: the code reads no credential, and does not overwrite the
		// council's own output.
		for _, g := range job.AlwaysDeniedPaths {
			if !strings.HasPrefix(g, "~/") || strings.HasPrefix(g, "~/.local/state/cue") {
				continue
			}
			p := filepath.Join(home, strings.TrimSuffix(g[2:], "/**"))
			if !strings.ContainsAny(p, "*?") && !slices.Contains(denyRead, p) {
				denyRead = append(denyRead, p)
			}
		}
		if p := filepath.Join(home, ".config", "gh"); !slices.Contains(denyRead, p) {
			denyRead = append(denyRead, p)
		}
		for _, d := range itemDirs {
			denyWrite = append(denyWrite, filepath.Join(d, "out", "doc.md"), filepath.Join(d, "out", "summary.md"),
				filepath.Join(d, "out", "council"))
		}
	}
	hosts := pol.Hosts
	if hosts == nil {
		hosts = []string{}
	}
	sandbox := map[string]any{
		"enabled":                  true,
		"failIfUnavailable":        true,
		"autoAllowBashIfSandboxed": false,
		"allowUnsandboxedCommands": false,
		"network":                  map[string]any{"allowedDomains": hosts, "allowUnixSockets": []string{protocol.ReportSock(runDir)}},
		"filesystem":               filesystem,
		"credentials":              map[string]any{"envVars": credEnv},
	}
	filesystem["denyRead"], filesystem["allowWrite"], filesystem["denyWrite"] = denyRead, writes, denyWrite
	platformSandbox(sandbox, pol, runDir)
	return map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "*",
				"hooks":   []any{map[string]any{"type": "command", "command": shellWord(bin) + " hook", "timeout": 30}},
			}},
		},
		"permissions": permissions(allow, deny, itemDirs),
		"sandbox":     sandbox,
	}
}

// AddGateFiles adds the gate files of the loaded jobs (gate.ProtectedFiles) to the settings
// of a run: an Edit deny rule for each file, and for everything below a folder, and an entry
// in the sandbox's denyWrite. The daemon runs these files outside the sandbox.
func AddGateFiles(settings map[string]any, files []string) {
	if len(files) == 0 {
		return
	}
	perms, _ := settings["permissions"].(map[string]any)
	sandbox, _ := settings["sandbox"].(map[string]any)
	fs, _ := sandbox["filesystem"].(map[string]any)
	if perms == nil || fs == nil {
		return
	}
	deny, _ := perms["deny"].([]string)
	denyWrite, _ := fs["denyWrite"].([]string)
	for _, f := range files {
		if !filepath.IsAbs(f) {
			continue
		}
		deny = append(deny, "Edit(/"+f+")")
		if st, err := os.Stat(f); err == nil && st.IsDir() {
			deny = append(deny, "Edit(/"+f+"/**)")
		}
		if !slices.Contains(denyWrite, f) {
			denyWrite = append(denyWrite, f)
		}
	}
	perms["deny"], fs["denyWrite"] = deny, denyWrite
}

// permissions is the permissions block of a run's settings. Each item's out folder is an
// additional directory: Claude Code keeps the Bash working folder after a cd into it, so a
// later call such as go test ./pkg runs there and the guard reads ./pkg in that folder.
// Without it, Claude Code resets the folder to the job's cwd after each call. The folder is
// in allowWrite already, and the guard still decides every call.
func permissions(allow, deny, itemDirs []string) map[string]any {
	p := map[string]any{"allow": allow, "deny": deny}
	var dirs []string
	for _, d := range itemDirs {
		dirs = append(dirs, filepath.Join(d, "out"))
	}
	if len(dirs) > 0 {
		p["additionalDirectories"] = dirs
	}
	return p
}

func shellWord(s string) string {
	if !strings.ContainsAny(s, " '\"\\$") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var harnessFailure = []string{"rate limit", "rate_limit", "429", "usage limit", "hit your", "5-hour limit", "overloaded", "not logged in", "please run /login",
	"invalid api key", "authentication", "credit balance", "api error: 5", "unable to connect", "econnrefused", "network error"}

// modelLimit lists the words of a hold that name the model's usage limit.
var modelLimit = []string{"hit your", "usage limit", "rate limit", "rate_limit", "429"}

// Classify maps the exit record and the result event to an outcome.
func (ClaudeCode) Classify(exit protocol.Entry, result *protocol.Entry) Outcome {
	if o := common(exit); o.Status != "" {
		if result != nil {
			o.Session, o.Cost = result.Session, result.Cost
		}
		return o
	}
	if result == nil {
		if r := sandboxFailure(exit.Stderr); r != "" {
			return Outcome{Status: "canceled", Class: "harness", Reason: r}
		}
		if isHarness(exit.Stderr) || exit.Status != 0 {
			reason := "claude exited without a result"
			if l := lastLine(exit.Stderr); l != "" {
				reason += ": " + l
			}
			return Outcome{Status: "canceled", Class: "harness", Reason: reason}
		}
		return Outcome{Status: "failed", Class: "item", Reason: "claude exited without a result"}
	}
	o := Outcome{Session: result.Session, Cost: result.Cost}
	switch {
	case strings.Contains(result.Subtype, "max_budget"):
		o.Status, o.Class, o.Reason = "canceled", "budget", "max_cost reached"
	case !result.IsError && exit.Status == 0:
		o.Status, o.Class = "done", "item"
	case sandboxFailure(result.Result+"\n"+exit.Stderr) != "":
		o.Status, o.Class, o.Reason = "canceled", "harness", sandboxFailure(result.Result+"\n"+exit.Stderr)
	case isHarness(result.Result) || isHarness(exit.Stderr):
		o.Status, o.Class, o.Reason = "canceled", "harness", lastLine(result.Result+" "+exit.Stderr)
	default:
		o.Status, o.Class, o.Reason = "failed", "item", lastLine(result.Result)
		if o.Reason == "" {
			o.Reason = result.Subtype
		}
	}
	return o
}

// sandboxFailure returns the reason for a run that stopped because the sandbox did not
// start, or "". It matches the text of Claude Code when a sandbox tool is missing
// ("sandbox required but unavailable") and the first line that bubblewrap prints
// ("bwrap: ..."), as saved in docs/specs/cue-7.4/spike.md, Q8.
func sandboxFailure(stderr string) string {
	const marker = "sandbox required but unavailable"
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		var cause string
		switch {
		case strings.Contains(line, marker):
			cause = line[strings.Index(line, marker)+len(marker):]
			cause = strings.TrimLeft(cause, ": ")
			if i := strings.Index(cause, " · "); i >= 0 {
				cause = cause[:i]
			}
			if cause == "" {
				cause = marker
			}
		case strings.HasPrefix(line, "bwrap:"):
			cause = strings.TrimSpace(strings.TrimPrefix(line, "bwrap:"))
		default:
			continue
		}
		if len(cause) > 300 {
			cause = cause[:300]
		}
		return "the sandbox did not start: " + cause + ". Run: cue doctor"
	}
	return ""
}

// IsModelLimit reports whether the text of a harness hold names the model's usage limit.
func IsModelLimit(reason string) bool {
	return isModelLimit(reason)
}

func isModelLimit(reason string) bool {
	l := strings.ToLower(reason)
	for _, k := range modelLimit {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

func isHarness(s string) bool {
	l := strings.ToLower(s)
	for _, k := range harnessFailure {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}
