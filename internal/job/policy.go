package job

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// ParseCron parses a five-field cron expression, a descriptor such as @daily or @every 5m,
// and an optional CRON_TZ=<zone> prefix. It does not check the interval: CheckCron does.
func ParseCron(expr string) (cron.Schedule, error) {
	return cron.ParseStandard(expr)
}

// MinEvery is the shortest interval of a schedule: trigger.every and a cron @every.
const MinEvery = 30 * time.Second

// CheckCron parses a cron expression and refuses one that fires more often than MinEvery
// or never fires.
func CheckCron(expr string) error {
	s, err := ParseCron(expr)
	if err != nil {
		return err
	}
	if c, ok := s.(cron.ConstantDelaySchedule); ok && c.Delay < MinEvery {
		return fmt.Errorf("@every must be at least %s", MinEvery)
	}
	if s.Next(time.Now()).IsZero() {
		return fmt.Errorf("%q never fires", expr)
	}
	return nil
}

// NextTrigger returns the next time a scheduled job fires after t. It is the zero time when
// the job has no schedule or its cron never fires.
func (j *Job) NextTrigger(t time.Time) time.Time {
	if j.Trigger.Cron != "" {
		s, err := ParseCron(j.Trigger.Cron)
		if err == nil {
			return s.Next(t)
		}
	}
	if j.Trigger.Every != 0 {
		return t.Add(j.Trigger.Every.D())
	}
	return time.Time{}
}

// Scheduled reports whether the job has a trigger that fires by itself.
func (j *Job) Scheduled() bool { return j.Trigger.Every != 0 || j.Trigger.Cron != "" }

// AlwaysDeniedPaths are never readable by a run.
var AlwaysDeniedPaths = []string{
	"~/.ssh/**", "~/.aws/**", "~/.config/gcloud/**", "~/.netrc", "~/.docker/config.json",
	"**/.env", "**/.env.*", "~/Library/Keychains/**", "~/.local/state/cue/**",
	// Linux credential stores, other tools' tokens, and the process table.
	"~/.local/share/keyrings/**", "~/.claude/.credentials.json", "~/.config/gh/hosts.yml",
	"~/.password-store/**", "~/.kube/config", "~/.gnupg/**", "~/.config/cue/daemon.env",
	"/proc/*/environ", "/proc/*/task/*/environ", "/proc/*/root/**", "/proc/*/cwd/**", "/proc/*/mem",
	// The transcripts of Claude Code sessions hold file contents and tool results. The folder
	// itself is listed too: "/**" matches only what is below it, and a recursive search of the
	// folder reads every transcript.
	"~/.claude/projects", "~/.claude/projects/**",
}

// AlwaysDeniedWrites are never writable by a run: files that make other programs run
// code, and cue's and Claude Code's own configuration. The guard and the sandbox's
// denyWrite list (SandboxDenyWrites) both use it. The Linux entries match nothing on macOS.
var AlwaysDeniedWrites = []string{
	"**/.git", "**/.git/**", "**/.gitconfig", "**/.gitattributes", "**/.gitmodules",
	"~/.zshrc", "~/.zshenv", "~/.zprofile", "~/.bashrc", "~/.bash_profile", "~/.profile",
	"~/.claude/**", "**/.claude/settings.json", "**/.claude/settings.local.json", "**/.mcp.json",
	"~/.config/cue/**", "~/Library/LaunchAgents/**",
	// Files that start a process outside the sandbox, and cue's own binary.
	"~/.config/systemd/user/**", "~/.local/share/systemd/user/**", "~/.config/environment.d/**",
	"~/.config/autostart/**", "~/.local/share/applications/**", "~/.pam_environment", "~/.xprofile",
	"~/.bash_login", "~/.bash_logout", "~/.config/git/**", "~/.local/share/cue/**", "~/.zlogin", "~/.zlogout",
	// The gate kit of every gate folder: the daemon runs <gate folder>/.cue/run.ts outside the
	// sandbox. The gate files of the loaded jobs are in Context.GateFiles.
	"**/.cue", "**/.cue/**",
}

// InstructionFile is a file or folder that gives an agent its instructions, skills, agents,
// or commands. A run that writes one changes what later runs in that folder do.
type InstructionFile struct {
	// Name is the name that policy.write_instructions uses.
	Name  string
	Globs []string
}

// InstructionFiles are never writable by a run, unless policy.write_instructions names them.
// .claude/settings.json and .claude/settings.local.json stay in AlwaysDeniedWrites.
var InstructionFiles = []InstructionFile{
	{Name: "CLAUDE.md", Globs: []string{"**/CLAUDE.md"}},
	{Name: "CLAUDE.local.md", Globs: []string{"**/CLAUDE.local.md"}},
	{Name: "AGENTS.md", Globs: []string{"**/AGENTS.md"}},
	{Name: ".claude", Globs: []string{"**/.claude", "**/.claude/**"}},
}

// NeverWritable returns the paths that a run of a policy never writes: AlwaysDeniedWrites,
// and the InstructionFiles that policy.write_instructions does not name. The guard and the
// Edit rules of the harness use it.
func NeverWritable(pol Policy) []string {
	out := slices.Clone(AlwaysDeniedWrites)
	for _, f := range InstructionFiles {
		if !slices.Contains(pol.WriteInstructions, f.Name) {
			out = append(out, f.Globs...)
		}
	}
	return out
}

// SandboxDenyWrites returns the paths for the sandbox's filesystem.denyWrite: each entry
// of AlwaysDeniedWrites under the home folder, with a trailing /** removed, and the cue
// config folder. It leaves out ~/.claude, which holds Claude Code's own state; the guard
// and the Edit rules protect it.
func SandboxDenyWrites(home, cueConfig string) []string {
	var out []string
	for _, g := range AlwaysDeniedWrites {
		if !strings.HasPrefix(g, "~/") || strings.HasPrefix(g, "~/.claude/") {
			continue
		}
		p := filepath.Join(home, strings.TrimSuffix(strings.TrimSuffix(g[2:], "/**"), "/"))
		if strings.ContainsAny(p, "*?") || slices.Contains(out, p) {
			continue
		}
		out = append(out, p)
	}
	if cueConfig != "" && !slices.Contains(out, cueConfig) {
		out = append(out, cueConfig)
	}
	return out
}

// Commands that send data off the machine, or run other code, by their first words.
var egressCommands = []string{
	"gh pr comment", "gh pr review", "gh pr merge", "gh pr create", "gh pr edit", "gh pr close",
	"gh issue comment", "gh issue create", "gh issue edit", "gh release", "gh repo",
	"gh api", "git push", "curl", "wget", "nc", "ssh", "scp", "rsync", "sftp", "ftp", "telnet",
}

var refusedCommands = []string{
	"sh", "bash", "zsh", "fish", "python", "python3", "node", "ruby", "perl", "deno", "bun",
	"eval", "exec", "sudo", "osascript", "claude", "codex", "gemini", "aider", "cue",
	// Linux: tools that reach the session bus, the systemd user manager, the keyring, or
	// another namespace, or that start code outside the sandbox.
	"secret-tool", "dbus-send", "gdbus", "busctl", "systemctl", "systemd-run", "loginctl",
	"nsenter", "unshare", "bwrap", "pkexec", "su", "doas", "flatpak-spawn", "xdg-open", "gio",
	"keyctl", "busybox",
}

// refusedPatterns are name patterns of refused commands, matched with path.Match on the
// base name. They cover the dynamic loader, which runs any program: ld.so and
// ld-linux-x86-64.so.2.
var refusedPatterns = []string{"ld.so", "ld-linux*.so*"}

// IsEgressCommand reports whether a command prefix sends data off the machine.
func IsEgressCommand(cmd string) bool {
	c := normalize(cmd)
	for _, e := range egressCommands {
		if c == e || strings.HasPrefix(c, e+" ") || strings.HasPrefix(e, c+" ") {
			return true
		}
	}
	return false
}

// PolicyNotes returns advice on a valid policy: the commands that will fail in the
// sandbox. The notes about TLS depend on the platform (tlsNotes).
func PolicyNotes(pol Policy) []string { return tlsNotes(pol) }

// goTLSNotes returns one note for each command of the policy whose first word is in
// tools. The note comes from format, which takes the tool name.
func goTLSNotes(pol Policy, tools []string, format string) []string {
	cmds := append([]string{}, pol.Commands...)
	for _, e := range pol.Egress {
		if e.Command != "" {
			cmds = append(cmds, e.Command)
		}
	}
	seen := map[string]bool{}
	var notes []string
	for _, c := range cmds {
		w := strings.Fields(normalize(c))
		if len(w) == 0 || seen[w[0]] {
			continue
		}
		for _, t := range tools {
			if w[0] == t {
				seen[t] = true
				notes = append(notes, fmt.Sprintf(format, t))
			}
		}
	}
	return notes
}

// goAllowed are the go subcommands that a run may use. go build and go vet compile code
// but never run it; the guard also checks their arguments (CheckGoArgs). Every other
// subcommand runs code (test, run, generate, tool), installs it, or changes settings.
var goAllowed = map[string]bool{"build": true, "vet": true, "version": true, "env": true}

// RefusedGo returns why a go command is refused, or "" when it is not a go command or its
// subcommand is allowed. words is the command split into words.
func RefusedGo(words []string) string {
	if len(words) < 2 || filepath.Base(words[0]) != "go" {
		return ""
	}
	sub := words[1]
	if !goAllowed[sub] {
		return fmt.Sprintf("go %s can run, generate, or install code; it is refused", sub)
	}
	if sub == "env" {
		for _, a := range words[2:] {
			if a == "-w" || a == "-u" || strings.HasPrefix(a, "-w=") || strings.HasPrefix(a, "-u=") {
				return "go env -w and -u change the go settings; they are refused"
			}
		}
	}
	return ""
}

// CheckGoArgs returns why the arguments of go build or go vet are refused, or "". They take
// no flags, because -toolexec, -vettool, -exec, -overlay, -modfile, and -o run or write
// things outside the rules. Each package pattern is "." or starts with "./", with no "..".
func CheckGoArgs(words []string) string {
	if len(words) < 2 || (words[1] != "build" && words[1] != "vet") {
		return ""
	}
	return checkPackagePatterns(words[1], "", words[2:])
}

// checkPackagePatterns returns why the arguments are not package patterns, or "". Each
// pattern is "." or starts with "./", with no ".." and no flag. sub and flagNote only word
// the reason.
func checkPackagePatterns(sub, flagNote string, args []string) string {
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-"):
			return fmt.Sprintf("go %s takes no flags%s; %s is refused", sub, flagNote, a)
		case a != "." && !strings.HasPrefix(a, "./"):
			return fmt.Sprintf("go %s takes only package patterns that start with ./; %s is refused", sub, a)
		case slices.Contains(strings.Split(a, "/"), ".."):
			return fmt.Sprintf("go %s pattern %s leaves the folder", sub, a)
		}
	}
	return ""
}

// TestFlag is one flag that a go test call may take.
type TestFlag struct {
	// Name is the flag, such as "-count".
	Name string
	// Joined is true when the value follows "=" in the same word (-count=1), and false when
	// it is the next word (-timeout 7m).
	Joined bool
	// Valid checks the value.
	Valid func(string) bool
}

// TestFlags are the only flags that a go test call may take. ValidatePolicy, CheckTestCall,
// and the wrapper (cue exec --test) all read this list, so they cannot differ. Every other
// flag runs other code, writes files, or changes what runs: -exec, -toolexec, -overlay,
// -modfile, -o, -c, -args, -vet, -vettool, -outputdir, -json, -race, -p, -run, -cover*, and
// the profile and trace flags.
var TestFlags = []TestFlag{
	{Name: "-count", Joined: true, Valid: func(v string) bool {
		n, err := strconv.Atoi(v)
		return err == nil && n >= 1 && n <= 1000 && v == strconv.Itoa(n)
	}},
	{Name: "-timeout", Joined: false, Valid: func(v string) bool {
		d, err := time.ParseDuration(v)
		return err == nil && d > 0 && d <= MaxSpikeTimeout
	}},
}

// splitTestArgv reads "go test", then the flags of TestFlags, and returns the number of
// words that these take. The rest of the words are package patterns. It returns a reason
// when the words do not start with go test, or a flag is not in TestFlags or has a bad value.
func splitTestArgv(words []string) (int, string) {
	if len(words) < 2 || words[0] != "go" || words[1] != "test" {
		return 0, "a test call starts with go test"
	}
	i := 2
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		w := words[i]
		name, val, joined := strings.Cut(w, "=")
		var f *TestFlag
		for k := range TestFlags {
			if TestFlags[k].Name == name {
				f = &TestFlags[k]
			}
		}
		switch {
		case f == nil:
			return 0, fmt.Sprintf("go test takes only the flags %s; %s is refused", testFlagList(), w)
		case f.Joined && !joined:
			return 0, fmt.Sprintf("go test %s=<value> needs its value in the same word; %s is refused", f.Name, w)
		case !f.Joined && joined:
			return 0, fmt.Sprintf("go test %s <value> needs its value in the next word; %s is refused", f.Name, w)
		case f.Joined:
			if !f.Valid(val) {
				return 0, fmt.Sprintf("go test %s has a bad value; %s is refused", f.Name, w)
			}
			i++
		default:
			if i+1 >= len(words) || !f.Valid(words[i+1]) {
				return 0, fmt.Sprintf("go test %s needs a valid value in the next word; %s is refused", f.Name, w)
			}
			i += 2
		}
	}
	return i, ""
}

func testFlagList() string {
	var n []string
	for _, f := range TestFlags {
		n = append(n, f.Name)
	}
	return strings.Join(n, " and ")
}

// CheckTestArgv returns why words are not a go test call that a run may make, or "". The
// words are go, test, flags from TestFlags, and package patterns. The wrapper (cue exec
// --test) uses it to check the call again.
func CheckTestArgv(words []string) string {
	n, r := splitTestArgv(words)
	if r != "" {
		return r
	}
	return checkPackagePatterns("test", " other than "+testFlagList(), words[n:])
}

// CheckTestCall returns why words are not a call that policy.test allows, or "". The words
// must be one of the prefixes, word for word, followed by zero or more package patterns.
func CheckTestCall(words []string, prefixes []string) string {
	reason := ""
	for _, p := range prefixes {
		pw := strings.Fields(p)
		if len(pw) == 0 || len(words) < len(pw) || !slices.Equal(words[:len(pw)], pw) {
			continue
		}
		r := checkPackagePatterns("test", " after the prefix", words[len(pw):])
		if r == "" {
			r = CheckTestArgv(words)
		}
		if r == "" {
			return ""
		}
		if reason == "" {
			reason = r
		}
	}
	if reason != "" {
		return reason
	}
	return fmt.Sprintf("%q is not one of the prefixes of policy.test.commands", strings.Join(firstWords(words, 5), " "))
}

func firstWords(w []string, n int) []string {
	if len(w) > n {
		return w[:n]
	}
	return w
}

// RunsCode reports whether a policy lets a run execute code that the model wrote: a spike
// or a test. Such a run gets its own Go cache and the stricter sandbox rules.
func RunsCode(pol Policy) bool { return pol.Spike != nil || pol.Test != nil }

// UsesGo reports whether a policy lets a run compile Go code. Then the run needs a build
// cache that it can write (see the harness). A test rule also needs it.
func UsesGo(pol Policy) bool {
	if pol.Test != nil {
		return true
	}
	for _, c := range pol.Commands {
		w := strings.Fields(normalize(c))
		if len(w) >= 2 && w[0] == "go" && (w[1] == "build" || w[1] == "vet") {
			return true
		}
	}
	return false
}

// IsRefusedCommand reports whether a command is a shell, interpreter, or nested harness.
func IsRefusedCommand(cmd string) bool {
	first := strings.Fields(normalize(cmd))
	if len(first) == 0 {
		return false
	}
	for _, r := range refusedCommands {
		if first[0] == r {
			return true
		}
	}
	base := path.Base(first[0])
	for _, pat := range refusedPatterns {
		if ok, _ := path.Match(pat, base); ok {
			return true
		}
	}
	return false
}

func normalize(s string) string { return strings.Join(strings.Fields(strings.TrimSpace(s)), " ") }

// ValidatePolicy returns the problems in a job's policy.
func ValidatePolicy(j *Job) []string {
	var p []string
	pol := j.Policy
	for _, c := range pol.Commands {
		n := normalize(c)
		switch {
		case n == "":
			p = append(p, "policy.commands has an empty entry")
		case strings.ContainsAny(n, "*?"):
			p = append(p, fmt.Sprintf("policy.commands %q is a wildcard verb; list each verb", c))
		case len(strings.Fields(n)) == 1 && (n == "gh" || n == "git" || n == "docker" || n == "kubectl" || n == "gcloud" || n == "aws" || n == "go"):
			p = append(p, fmt.Sprintf("policy.commands %q is a wildcard verb; list each verb, such as \"gh pr view\"", c))
		case IsEgressCommand(n):
			p = append(p, fmt.Sprintf("policy.commands %q sends data off this machine (move it to policy.egress)", c))
		case IsRefusedCommand(n):
			p = append(p, fmt.Sprintf("policy.commands %q is a shell, interpreter, or agent; it is refused", c))
		case RefusedGo(strings.Fields(n)) != "":
			p = append(p, fmt.Sprintf("policy.commands %q: %s", c, RefusedGo(strings.Fields(n))))
		}
	}
	usesGH := false
	for _, c := range pol.Commands {
		if strings.HasPrefix(normalize(c), "gh ") {
			usesGH = true
		}
	}
	for i, e := range pol.Egress {
		switch {
		case e.Command == "" && e.MCP == "":
			p = append(p, fmt.Sprintf("policy.egress[%d] needs command or mcp", i))
		case e.Command != "" && e.MCP != "":
			p = append(p, fmt.Sprintf("policy.egress[%d] has both command and mcp", i))
		case e.Command != "":
			n := normalize(e.Command)
			if strings.ContainsAny(n, "*?") || len(strings.Fields(n)) < 2 {
				p = append(p, fmt.Sprintf("policy.egress[%d] %q is a wildcard verb", i, e.Command))
			}
			if IsRefusedCommand(n) {
				p = append(p, fmt.Sprintf("policy.egress[%d] %q is refused", i, e.Command))
			}
			if strings.HasPrefix(n, "gh ") {
				usesGH = true
			}
		}
		if e.Secret != "" && !contains(pol.Env, e.Secret) {
			p = append(p, fmt.Sprintf("policy.egress[%d] secret %s is not in policy.env", i, e.Secret))
		}
	}
	for _, n := range pol.WriteInstructions {
		if !slices.ContainsFunc(InstructionFiles, func(f InstructionFile) bool { return f.Name == n }) {
			p = append(p, fmt.Sprintf("policy.write_instructions %q: list CLAUDE.md, CLAUDE.local.md, AGENTS.md, or .claude", n))
		}
	}
	if usesGH && len(pol.Repos) == 0 {
		p = append(p, "a policy with gh commands needs policy.repos")
	}
	for _, r := range pol.Repos {
		if ValidRepoPattern(r) != nil {
			p = append(p, fmt.Sprintf("policy.repos %q: list owner/repo names or owner/*", r))
		}
	}
	if s := pol.Spike; s != nil {
		switch {
		case s.Timeout < 0 || s.Max < 0:
			p = append(p, "policy.spike timeout and max may not be negative")
		case s.Timeout.D() > MaxSpikeTimeout:
			p = append(p, fmt.Sprintf("policy.spike timeout may be at most %s", MaxSpikeTimeout))
		case s.Max > MaxSpikes:
			p = append(p, fmt.Sprintf("policy.spike max may be at most %d", MaxSpikes))
		case j.Limit.Timeout > 0 && time.Duration(s.Max)*s.Timeout.D() > j.Limit.Timeout.D():
			p = append(p, "policy.spike max times timeout is more than limit.timeout")
		}
	}
	if t := pol.Test; t != nil {
		p = append(p, validateTestRule(j, t)...)
	}
	if j.Permission == "auto" && j.Harness == "claude-code" && len(pol.Commands)+len(pol.Egress)+len(pol.Skills)+len(pol.Read)+len(pol.MCP) == 0 {
		p = append(p, "an auto-mode job needs a policy; with an empty policy the guard denies every call")
	}
	return p
}

// validateTestRule returns the problems in policy.test.
func validateTestRule(j *Job, t *TestRule) []string {
	var p []string
	if len(t.Commands) == 0 {
		p = append(p, "policy.test.commands needs at least one prefix, such as \"go test -count=1 -timeout 7m\"")
	}
	for _, c := range t.Commands {
		w := strings.Fields(c)
		n, r := splitTestArgv(w)
		switch {
		case len(w) < 2 || w[0] != "go" || w[1] != "test":
			p = append(p, fmt.Sprintf("policy.test.commands %q must start with go test", c))
		case r != "":
			p = append(p, fmt.Sprintf("policy.test.commands %q: %s", c, r))
		case n != len(w):
			p = append(p, fmt.Sprintf("policy.test.commands %q holds a package pattern; the run adds those", c))
		}
	}
	switch {
	case t.Timeout < 0 || t.Max < 0:
		p = append(p, "policy.test timeout and max may not be negative")
	case t.Timeout.D() > MaxSpikeTimeout:
		p = append(p, fmt.Sprintf("policy.test timeout may be at most %s", MaxSpikeTimeout))
	case t.Max > MaxTests:
		p = append(p, fmt.Sprintf("policy.test max may be at most %d", MaxTests))
	}
	// The per-item Go cache is the run's cache only when the job has one item.
	if j.Limit.MaxItems != 1 {
		p = append(p, "a job with policy.test needs limit.max_items: 1")
	}
	total := time.Duration(t.Max) * t.Timeout.D()
	if s := j.Policy.Spike; s != nil {
		total += time.Duration(s.Max) * s.Timeout.D()
	}
	if j.Limit.Timeout > 0 && total > j.Limit.Timeout.D() {
		p = append(p, "policy.spike and policy.test calls together take more than limit.timeout")
	}
	return p
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
