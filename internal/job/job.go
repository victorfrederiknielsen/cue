// Package job loads, validates, and renders job files.
package job

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Job is one job file.
type Job struct {
	Name    string `yaml:"-" json:"name"`
	File    string `yaml:"-" json:"file"`
	Version int    `yaml:"version" json:"version"`
	// Description says in one sentence what the job does. cue shows it; it has no effect
	// on a run.
	Description string `yaml:"description" json:"description,omitempty"`
	Skill       string `yaml:"skill" json:"skill"`
	Args        string `yaml:"args" json:"args"`
	// Vars holds each var as a string, for templates: a list is its elements joined by ",".
	Vars map[string]string `yaml:"-" json:"vars,omitempty"`
	// RawVars is the vars block as written. A var is a string, a number, a boolean, or a
	// list of them. GateVars gives the values that a protocol 2 gate gets.
	RawVars map[string]any `yaml:"vars" json:"-"`
	varErrs []string
	// The fallback of vars.max_revisions: used it, both keys set, or the var is not a number.
	revisionsFromVar, revisionsBoth bool
	revisionsVarErr                 string
	Params                          map[string]Param `yaml:"params" json:"params,omitempty"`
	ItemID                          string           `yaml:"item_id" json:"item_id,omitempty"`
	Cwd                             string           `yaml:"cwd" json:"cwd"`
	Trigger                         Trigger          `yaml:"trigger" json:"trigger"`
	Gate                            *Gate            `yaml:"gate" json:"gate,omitempty"`
	Harness                         string           `yaml:"harness" json:"harness"`
	Command                         []string         `yaml:"command" json:"command,omitempty"`
	Model                           string           `yaml:"model" json:"model,omitempty"`
	Permission                      string           `yaml:"permission" json:"permission"`
	Policy                          Policy           `yaml:"policy" json:"policy"`
	Limit                           Limit            `yaml:"limit" json:"limit"`
	// MCPServers are the MCP servers a run of this job gets, and the only ones. Without
	// them, a job whose policy names no MCP tool gets no MCP servers at all, and a job
	// whose policy names MCP tools keeps the servers of your Claude Code setup.
	MCPServers map[string]MCPServer `yaml:"mcp_servers" json:"mcp_servers,omitempty"`
	// Plugins are Claude Code plugins that a run loads, by name@marketplace. A value is a
	// version from Claude Code's plugin cache, or "" for the installed version. A plugin
	// that the skill, policy.skills, or policy.agents uses (plugin:name) loads at the
	// installed version without an entry. See ResolvePlugins.
	Plugins map[string]string `yaml:"plugins" json:"plugins,omitempty"`
	// Lifecycle is the name of the lifecycle that lists this job, or "".
	Lifecycle string `yaml:"-" json:"lifecycle,omitempty"`
	// Origin says where a shared value came from: "lifecycle" or "job". Its keys are
	// vars.<key>, cwd, and gate.env.<name>. A key "hides.<key>" holds the lifecycle value
	// that the job's own value hides.
	Origin map[string]string `yaml:"-" json:"origin,omitempty"`
}

// SecretNames returns the unique names of the secrets that a job needs, in a stable order:
// policy.env, the gate's env, then the webhook secret.
func (j *Job) SecretNames() []string {
	var names []string
	seen := map[string]bool{}
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, n := range j.Policy.Env {
		add(n)
	}
	if j.Gate != nil {
		for _, n := range j.Gate.Env {
			add(n)
		}
	}
	if j.Trigger.Webhook != nil {
		add(j.Trigger.Webhook.Secret)
	}
	return names
}

// MCPServer is one stdio MCP server that cue starts for a run.
type MCPServer struct {
	Command string            `yaml:"command" json:"command"`
	Args    []string          `yaml:"args" json:"args,omitempty"`
	Env     map[string]string `yaml:"env" json:"env,omitempty"`
}

// Param is a var that you give when you run a manual job.
type Param struct {
	Required bool   `yaml:"required" json:"required"`
	Pattern  string `yaml:"pattern" json:"pattern,omitempty"`
}

// Trigger says when the gate runs.
type Trigger struct {
	Every   Duration `yaml:"every" json:"every,omitempty"`
	Cron    string   `yaml:"cron" json:"cron,omitempty"`
	Webhook *Webhook `yaml:"webhook" json:"webhook,omitempty"`
}

// Gate finds work items.
type Gate struct {
	// File is a gate written with the TypeScript kit, relative to the job's cwd. It speaks
	// protocol 2 and runs with Runtime.
	File    string `yaml:"file" json:"file,omitempty"`
	Runtime string `yaml:"runtime" json:"runtime,omitempty"`
	// Protocol is the protocol of a command gate: 1 (the default) or 2.
	Protocol int `yaml:"protocol" json:"protocol,omitempty"`
	// Env names the secrets that the hooks get, as policy.env does for a run.
	Env []string `yaml:"env" json:"env,omitempty"`
	// Hosts lists the hosts that the hooks call. It is informational: cue validate prints it,
	// and nothing enforces it.
	Hosts []string `yaml:"hosts" json:"hosts,omitempty"`
	// HookTimeout limits one prepare or ended call.
	HookTimeout Duration `yaml:"hook_timeout" json:"hook_timeout,omitempty"`

	Command  []string `yaml:"command" json:"command,omitempty"`
	Model    string   `yaml:"model" json:"model,omitempty"`
	Prompt   string   `yaml:"prompt" json:"prompt,omitempty"`
	Tools    []string `yaml:"tools" json:"tools,omitempty"`
	MaxTurns int      `yaml:"max_turns" json:"max_turns,omitempty"`
	Timeout  Duration `yaml:"timeout" json:"timeout,omitempty"`
}

// Policy says what a run may do. The guard enforces it.
type Policy struct {
	Read      []string     `yaml:"read" json:"read,omitempty"`
	Write     []string     `yaml:"write" json:"write,omitempty"`
	Commands  []string     `yaml:"commands" json:"commands,omitempty"`
	Skills    []string     `yaml:"skills" json:"skills,omitempty"`
	Agents    []string     `yaml:"agents" json:"agents,omitempty"`
	MCP       []string     `yaml:"mcp" json:"mcp,omitempty"`
	Repos     []string     `yaml:"repos" json:"repos,omitempty"`
	Egress    []EgressRule `yaml:"egress" json:"egress,omitempty"`
	Web       []string     `yaml:"web" json:"web,omitempty"`
	Hosts     []string     `yaml:"hosts" json:"hosts,omitempty"`
	MaxEgress int          `yaml:"max_egress" json:"max_egress,omitempty"`
	Env       []string     `yaml:"env" json:"env,omitempty"`
	// SystemTLS opens the macOS trust service (trustd) to the sandbox. Go tools such as gh
	// verify TLS certificates through it. It weakens network isolation: trustd can reach
	// hosts outside Hosts.
	SystemTLS bool `yaml:"system_tls" json:"system_tls,omitempty"`
	// WriteInstructions names the InstructionFiles (CLAUDE.md, CLAUDE.local.md, AGENTS.md,
	// .claude) that a run may write where policy.write or an item out folder allows it. Empty
	// means none.
	WriteInstructions []string `yaml:"write_instructions" json:"write_instructions,omitempty"`
	// Spike lets a run execute one script, out/spikes/<n>/run.sh, that the model wrote in
	// the item's out folder. Nil means no spikes.
	Spike *SpikeRule `yaml:"spike" json:"spike,omitempty"`
	// Test lets a run execute go test, with one of the listed prefixes, in the sandbox. Nil
	// means no tests.
	Test *TestRule `yaml:"test" json:"test,omitempty"`
}

// TestRule allows go test calls and limits them.
type TestRule struct {
	// Commands are the allowed prefixes, such as "go test -count=1 -timeout 7m". A call is
	// one prefix, word for word, and then package patterns.
	Commands []string `yaml:"commands" json:"commands,omitempty"`
	// Timeout is the time limit of one call. The default is 8m.
	Timeout Duration `yaml:"timeout" json:"timeout,omitempty"`
	// Max is the most calls in one run. The default is 4.
	Max int `yaml:"max" json:"max,omitempty"`
}

// MaxTests is the most test calls that a rule may allow in one run.
const MaxTests = 10

// SpikeRule limits the spikes of a run.
type SpikeRule struct {
	// Timeout is the time limit of one spike. The default is 5m.
	Timeout Duration `yaml:"timeout" json:"timeout,omitempty"`
	// Max is the most spikes in one run. The default is 3.
	Max int `yaml:"max" json:"max,omitempty"`
}

// MaxSpikeTimeout is the longest time limit of one spike. The default call limit of the Bash
// tool in Claude Code is 10 minutes (BASH_MAX_TIMEOUT_MS), and the wrapper needs time after
// the limit to stop the tree and print the log, so a spike gets 30 s less.
const MaxSpikeTimeout = 9*time.Minute + 30*time.Second

// MaxSpikes is the most spikes that a rule may allow in one run.
const MaxSpikes = 10

// EgressRule allows one command or MCP tool that sends data off the machine.
type EgressRule struct {
	Command string `yaml:"command" json:"command,omitempty"`
	MCP     string `yaml:"mcp" json:"mcp,omitempty"`
	Channel string `yaml:"channel" json:"channel,omitempty"`
	Secret  string `yaml:"secret" json:"secret,omitempty"`
}

// Limit holds concurrency, retry, and budget limits.
type Limit struct {
	Key         string   `yaml:"key" json:"key,omitempty"`
	MaxRuns     int      `yaml:"max_runs" json:"max_runs"`
	MaxItems    int      `yaml:"max_items" json:"max_items"`
	MaxAttempts int      `yaml:"max_attempts" json:"max_attempts"`
	MaxRequeues int      `yaml:"max_requeues" json:"max_requeues"`
	Unreported  string   `yaml:"unreported" json:"unreported"`
	WaitingTTL  Duration `yaml:"waiting_ttl" json:"waiting_ttl"`
	Timeout     Duration `yaml:"timeout" json:"timeout"`
	MaxCost     float64  `yaml:"max_cost" json:"max_cost,omitempty"`
	DailyCost   float64  `yaml:"daily_cost" json:"daily_cost,omitempty"`
	// Priority orders the job's runs in the queue: high, normal, or low.
	Priority string `yaml:"priority" json:"priority"`
	// MaxQueue is the most ready items the job keeps. A full queue skips the gate check.
	MaxQueue int `yaml:"max_queue" json:"max_queue"`
	// MaxRevisions is the most requests for a revision that cue starts for one item and
	// scope: 0 to 10, default 3. 0 turns revisions off. A pointer tells 0 from unset. After
	// the defaults it is never nil. It comes only from the job file: a gate cannot set it.
	MaxRevisions *int `yaml:"max_revisions" json:"max_revisions,omitempty"`
	// Counters sets the limit of each named gate counter. A raise past a limit makes the
	// new item stuck.
	Counters map[string]int `yaml:"counters" json:"counters,omitempty"`
}

// revisionsVar is the var that stood in for limit.max_revisions before the setting existed.
const revisionsVar = "max_revisions"

// Limits of max_revisions.
const (
	DefaultMaxRevisions = 3
	MaxMaxRevisions     = 10
)

// Revisions returns max_revisions, or the default when the job has none.
func (l Limit) Revisions() int {
	if l.MaxRevisions == nil {
		return DefaultMaxRevisions
	}
	return *l.MaxRevisions
}

// counterName is the form of a gate counter name.
var counterName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Priorities, highest first.
var Priorities = []string{"high", "normal", "low"}

// PriorityRank returns 0 for high, 1 for normal, and 2 for low.
func (l Limit) PriorityRank() int {
	for i, p := range Priorities {
		if l.Priority == p {
			return i
		}
	}
	return 1
}

// Duration reads "3m", "7d", or "20m" from YAML.
type Duration time.Duration

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

var validJobName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidName reports whether name can be a job name: it starts with a letter or digit,
// holds only letters, digits, ".", "_", and "-", and has no "..".
func ValidName(name string) bool {
	return validJobName.MatchString(name) && !strings.Contains(name, "..")
}

// ValidDollars reports whether v can be an amount of dollars: a finite number, 0 or more.
func ValidDollars(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }

// days is a whole number of days, such as 7d.
var days = regexp.MustCompile(`^[0-9]{1,5}d$`)

// ParseDuration accepts Go durations plus a whole number of days with a "d" suffix, such as
// 7d. It refuses "5dd" and "1.5d".
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		if !days.MatchString(s) {
			return 0, fmt.Errorf("duration %q: give whole days, such as 7d, or a duration such as 36h", s)
		}
		n, _ := strconv.Atoi(strings.TrimSuffix(s, "d"))
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// Load reads every *.yaml file in dir. A file that does not parse is returned in
// errs, keyed by job name.
//
// A lifecycle file (*.lifecycle.yaml) is not a job. A job that a lifecycle lists gets the
// shared values of the lifecycle. A job that a broken lifecycle lists does not load.
func Load(dir string) (jobs map[string]*Job, errs map[string]error) {
	jobs, errs = map[string]*Job{}, map[string]error{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return jobs, errs
	}
	lcs := LoadLifecycles(dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") || IsLifecycleFile(e.Name()) {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".yaml")
		if lc, cause := lcs.Broken(name); cause != nil {
			errs[name] = fmt.Errorf("%s: lifecycle:%s is broken: %v", e.Name(), lc, cause)
			continue
		}
		j, err := LoadFileIn(filepath.Join(dir, e.Name()), lcs.For(name))
		if err != nil {
			errs[name] = err
			continue
		}
		jobs[name] = j
	}
	return jobs, errs
}

// LoadFile reads, defaults, and validates one job file, with no lifecycle.
func LoadFile(path string) (*Job, error) { return LoadFileIn(path, nil) }

// LoadFileIn is LoadFile for a job that the lifecycle l lists. It merges the shared values
// before the defaults and the checks, so the merged job passes the checks of any job. A nil
// l means no lifecycle.
func LoadFileIn(path string, l *Lifecycle) (*Job, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	j, err := LoadBytesIn(filepath.Base(path), raw, l)
	if err != nil {
		return nil, err
	}
	j.File = path
	return j, nil
}

// LoadBytesIn is LoadFileIn for the bytes of a file called name (such as "x.yaml"). It
// checks the same things; it reads no file, and j.File stays empty.
func LoadBytesIn(name string, raw []byte, l *Lifecycle) (*Job, error) {
	j := &Job{}
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(j); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	j.Name = strings.TrimSuffix(name, ".yaml")
	if l != nil {
		j.merge(l)
	}
	j.Vars, j.varErrs = varStrings(j.RawVars)
	j.applyDefaults()
	if problems := j.Validate(); len(problems) > 0 {
		return nil, fmt.Errorf("%s: %s", name, strings.Join(problems, "; "))
	}
	return j, nil
}

func (j *Job) applyDefaults() {
	j.Description = strings.TrimSpace(j.Description)
	if j.Harness == "" {
		j.Harness = "claude-code"
	}
	if j.Permission == "" {
		j.Permission = "auto"
	}
	if j.Cwd != "" {
		j.Cwd = expandHome(j.Cwd)
	}
	l := &j.Limit
	if l.MaxRuns == 0 {
		l.MaxRuns = 1
	}
	if l.MaxItems == 0 {
		l.MaxItems = 20
	}
	if l.MaxAttempts == 0 {
		l.MaxAttempts = 3
	}
	if l.MaxRequeues == 0 {
		l.MaxRequeues = 5
	}
	if l.Unreported == "" {
		l.Unreported = "ready"
	}
	if l.WaitingTTL == 0 {
		l.WaitingTTL = Duration(7 * 24 * time.Hour)
	}
	if l.Timeout == 0 {
		l.Timeout = Duration(20 * time.Minute)
	}
	if l.Priority == "" {
		l.Priority = "normal"
	}
	if l.MaxQueue == 0 {
		l.MaxQueue = 50
	}
	// For one release, vars.max_revisions stands in for limit.max_revisions.
	j.revisionsVarErr, j.revisionsFromVar, j.revisionsBoth = "", false, false
	v, hasVar := j.Vars[revisionsVar]
	switch {
	case l.MaxRevisions != nil:
		j.revisionsBoth = hasVar
	case hasVar:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			j.revisionsVarErr = fmt.Sprintf("vars.%s must be a whole number from 0 to %d, not %q", revisionsVar, MaxMaxRevisions, v)
			n = DefaultMaxRevisions
		} else {
			j.revisionsFromVar = true
		}
		l.MaxRevisions = &n
	default:
		n := DefaultMaxRevisions
		l.MaxRevisions = &n
	}
	if j.Gate != nil && j.Gate.Timeout == 0 {
		j.Gate.Timeout = Duration(2 * time.Minute)
	}
	if j.Gate != nil && j.Gate.File != "" && j.Gate.Runtime == "" {
		j.Gate.Runtime = "node"
	}
	if j.Gate != nil && j.Gate.HookTimeout == 0 {
		j.Gate.HookTimeout = Duration(10 * time.Minute)
	}
	if j.Policy.MaxEgress == 0 {
		j.Policy.MaxEgress = 3
	}
	if s := j.Policy.Spike; s != nil {
		if s.Timeout == 0 {
			s.Timeout = Duration(5 * time.Minute)
		}
		if s.Max == 0 {
			s.Max = 3
		}
	}
	if t := j.Policy.Test; t != nil {
		if t.Timeout == 0 {
			t.Timeout = Duration(8 * time.Minute)
		}
		if t.Max == 0 {
			t.Max = 4
		}
	}
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]*$`)

// CheckModelName returns an error when s is not a model name: letters, digits, and
// ".-_:[]", with no leading "-". An empty name is allowed (the harness default).
func CheckModelName(s string) error {
	if s == "" || modelName.MatchString(s) {
		return nil
	}
	return fmt.Errorf("%q is not a model name: use letters, digits, and . - _ : [ ], and do not start with -", s)
}

// MaxDescription is the most characters (runes) that a job's description may have.
const MaxDescription = 200

var tmplName = regexp.MustCompile(`\{([a-zA-Z0-9_.]+)\}`)

// Validate returns the problems in a job, or nil.
func (j *Job) Validate() []string {
	var p []string
	if j.Version != 1 {
		p = append(p, "version must be 1")
	}
	if utf8.RuneCountInString(j.Description) > MaxDescription {
		p = append(p, fmt.Sprintf("description must be at most %d characters", MaxDescription))
	}
	if strings.IndexFunc(j.Description, unicode.IsControl) >= 0 {
		p = append(p, "description must be one line of plain text")
	}
	if j.Skill == "" && j.Harness != "exec" {
		p = append(p, "skill is required")
	}
	if j.Harness == "exec" && len(j.Command) == 0 {
		p = append(p, "harness exec needs command")
	}
	if len(j.Command) > 0 && strings.TrimSpace(j.Command[0]) == "" {
		p = append(p, "command[0] must name a program")
	}
	switch j.Harness {
	case "claude-code", "exec":
	default:
		p = append(p, fmt.Sprintf("harness %q is not supported", j.Harness))
	}
	if err := CheckModelName(j.Model); err != nil {
		p = append(p, "model: "+err.Error())
	}
	if j.Gate != nil {
		if err := CheckModelName(j.Gate.Model); err != nil {
			p = append(p, "gate.model: "+err.Error())
		}
	}
	switch j.Permission {
	case "auto", "ask", "plan", "dontAsk":
	case "bypassPermissions":
		p = append(p, "permission bypassPermissions is refused")
	default:
		p = append(p, fmt.Sprintf("permission %q is not known", j.Permission))
	}
	if j.Trigger.Every == 0 && j.Trigger.Cron == "" && j.Trigger.Webhook == nil && len(j.Params) == 0 {
		p = append(p, "a job needs trigger.every, trigger.cron, trigger.webhook, or params (a manual job)")
	}
	p = append(p, j.validateWebhook()...)
	p = append(p, j.validateMCPServers()...)
	p = append(p, j.validatePlugins()...)
	if j.Trigger.Every != 0 && j.Trigger.Every.D() < MinEvery {
		p = append(p, fmt.Sprintf("trigger.every must be at least %s", MinEvery))
	}
	if j.Trigger.Cron != "" {
		if err := CheckCron(j.Trigger.Cron); err != nil {
			p = append(p, "trigger.cron: "+err.Error())
		}
	}
	p = append(p, j.varErrs...)
	if j.Gate != nil {
		p = append(p, j.Gate.validate()...)
		if j.Trigger.Every != 0 && j.Gate.Timeout >= j.Trigger.Every {
			p = append(p, "gate.timeout must be shorter than trigger.every")
		}
	}
	if len(j.Params) > 0 && j.ItemID == "" {
		p = append(p, "a job with params needs item_id")
	}
	for name, pr := range j.Params {
		if pr.Pattern != "" {
			if _, err := ParamPattern(pr.Pattern); err != nil {
				p = append(p, fmt.Sprintf("params.%s.pattern: %v", name, err))
			}
		}
	}
	if j.Limit.Unreported != "ready" && j.Limit.Unreported != "done" {
		p = append(p, "limit.unreported must be ready or done")
	}
	switch j.Limit.Priority {
	case "high", "normal", "low":
	default:
		p = append(p, fmt.Sprintf("limit.priority must be high, normal, or low, not %q", j.Limit.Priority))
	}
	if j.Limit.MaxQueue < 0 {
		p = append(p, "limit.max_queue must be at least 1")
	}
	if j.Limit.MaxRuns < 0 {
		p = append(p, "limit.max_runs must be at least 1")
	}
	for _, n := range []struct {
		key string
		v   int
	}{{"max_items", j.Limit.MaxItems}, {"max_attempts", j.Limit.MaxAttempts}, {"max_requeues", j.Limit.MaxRequeues}} {
		if n.v < 0 {
			p = append(p, fmt.Sprintf("limit.%s must be at least 1", n.key))
		}
	}
	for _, c := range []struct {
		key string
		v   float64
	}{{"max_cost", j.Limit.MaxCost}, {"daily_cost", j.Limit.DailyCost}} {
		if !ValidDollars(c.v) {
			p = append(p, fmt.Sprintf("limit.%s must be a number of dollars, 0 or more", c.key))
		}
	}
	durs := map[string]Duration{"limit.timeout": j.Limit.Timeout, "limit.waiting_ttl": j.Limit.WaitingTTL}
	if j.Gate != nil {
		durs["gate.timeout"], durs["gate.hook_timeout"] = j.Gate.Timeout, j.Gate.HookTimeout
	}
	for key, d := range durs {
		if d < 0 {
			p = append(p, key+" must be more than 0")
		}
	}
	if n := j.Limit.Revisions(); n < 0 || n > MaxMaxRevisions {
		p = append(p, fmt.Sprintf("limit.max_revisions must be from 0 to %d, not %d", MaxMaxRevisions, n))
	}
	if j.revisionsBoth {
		p = append(p, "limit.max_revisions and vars.max_revisions are both set; remove vars.max_revisions")
	}
	if j.revisionsVarErr != "" {
		p = append(p, j.revisionsVarErr)
	}
	counters := make([]string, 0, len(j.Limit.Counters))
	for name := range j.Limit.Counters {
		counters = append(counters, name)
	}
	sort.Strings(counters)
	for _, name := range counters {
		if !counterName.MatchString(name) {
			p = append(p, fmt.Sprintf("limit.counters: %q is not a counter name (a-z, 0-9, _; starts with a letter; at most 32)", name))
		}
		if j.Limit.Counters[name] < 1 {
			p = append(p, fmt.Sprintf("limit.counters.%s must be at least 1", name))
		}
	}
	for _, t := range []struct{ field, s string }{{"args", j.Args}, {"item_id", j.ItemID}, {"limit.key", j.Limit.Key}} {
		for _, m := range tmplName.FindAllStringSubmatch(t.s, -1) {
			n := m[1]
			if _, ok := j.Vars[n]; ok {
				continue
			}
			if _, ok := j.Params[n]; ok {
				continue
			}
			p = append(p, fmt.Sprintf("%s names {%s}, which is not a var or a param", t.field, n))
		}
	}
	p = append(p, ValidatePolicy(j)...)
	sort.Strings(p)
	return p
}

// Render fills {name} templates from vars and params.
func Render(s string, vars map[string]string, params map[string]string) (string, error) {
	var missing []string
	out := tmplName.ReplaceAllStringFunc(s, func(m string) string {
		n := m[1 : len(m)-1]
		if v, ok := params[n]; ok {
			return v
		}
		if v, ok := vars[n]; ok {
			return v
		}
		missing = append(missing, n)
		return m
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("no value for %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// ParamPattern compiles a param pattern so that it must match the whole value: the
// pattern p matches as ^(?:p)$. A pattern that has its own anchors matches the same values.
func ParamPattern(p string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(p); err != nil {
		return nil, err
	}
	return regexp.Compile(`^(?:` + p + `)$`)
}

// paramValueProblem says why v cannot be a param value: it is not valid UTF-8, or it holds
// a control character (Unicode class Cc, or a line or paragraph separator). It returns ""
// for a good value.
func paramValueProblem(v string) string {
	if !utf8.ValidString(v) {
		return "is not valid UTF-8"
	}
	for _, r := range v {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return fmt.Sprintf("has the control character %U", r)
		}
	}
	return ""
}

// CheckParams checks given params against the job's param rules. Every value must be
// valid UTF-8 with no control character, and a pattern must match the whole value.
func (j *Job) CheckParams(given map[string]string) error {
	for name, pr := range j.Params {
		v, ok := given[name]
		if !ok || v == "" {
			if pr.Required {
				return fmt.Errorf("param %s is required", name)
			}
			continue
		}
		if why := paramValueProblem(v); why != "" {
			return fmt.Errorf("param %s %s", name, why)
		}
		if pr.Pattern == "" {
			continue
		}
		re, err := ParamPattern(pr.Pattern)
		if err != nil {
			return fmt.Errorf("params.%s.pattern: %v", name, err)
		}
		if !re.MatchString(v) {
			return fmt.Errorf("param %s does not match %s", name, pr.Pattern)
		}
	}
	for name := range given {
		if _, ok := j.Params[name]; !ok {
			return fmt.Errorf("param %s is not declared", name)
		}
	}
	return nil
}

// Prompt is the prompt that a run of this job starts with.
func (j *Job) Prompt(params map[string]string) (string, error) {
	args, err := Render(j.Args, j.Vars, params)
	if err != nil {
		return "", err
	}
	if j.Skill == "" {
		return strings.TrimSpace(args), nil
	}
	return strings.TrimSpace("/" + j.Skill + " " + args), nil
}

// KeyFor returns the run key for an item without its own key.
func (j *Job) KeyFor(params map[string]string) string {
	if j.Limit.Key == "" {
		return j.Name
	}
	k, err := Render(j.Limit.Key, j.Vars, params)
	if err != nil {
		return j.Name
	}
	return k
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

var mcpServerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// validateMCPServers checks the declared servers, and that every MCP tool in the policy
// belongs to one of them: a run gets no other server.
func (j *Job) validateMCPServers() []string {
	if len(j.MCPServers) == 0 {
		return nil
	}
	var p []string
	names := make([]string, 0, len(j.MCPServers))
	for name := range j.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		s := j.MCPServers[name]
		if !mcpServerName.MatchString(name) {
			p = append(p, fmt.Sprintf("mcp_servers.%s: a name has only letters, digits, - and _", name))
		}
		if s.Command == "" {
			p = append(p, fmt.Sprintf("mcp_servers.%s needs command", name))
		}
	}
	tools := append([]string{}, j.Policy.MCP...)
	for _, e := range j.Policy.Egress {
		if e.MCP != "" {
			tools = append(tools, e.MCP)
		}
	}
	for _, t := range tools {
		server := MCPServerOf(t)
		if _, ok := j.MCPServers[server]; !ok {
			p = append(p, fmt.Sprintf("policy allows %s, but mcp_servers has no server %q: the run gets only the servers in mcp_servers", t, server))
		}
	}
	return p
}

// MCPServerOf returns the server of an MCP tool written mcp__server__tool or server.tool.
func MCPServerOf(tool string) string {
	if rest, ok := strings.CutPrefix(tool, "mcp__"); ok {
		server, _, _ := strings.Cut(rest, "__")
		return server
	}
	server, _, _ := strings.Cut(tool, ".")
	return server
}

// MCPConfig is the --mcp-config file for a run: the declared servers, with ~ expanded.
func (j *Job) MCPConfig() map[string]any {
	servers := map[string]any{}
	for name, s := range j.MCPServers {
		args := make([]string, len(s.Args))
		for i, a := range s.Args {
			args[i] = expandHome(a)
		}
		srv := map[string]any{"type": "stdio", "command": expandHome(s.Command), "args": args}
		if len(s.Env) > 0 {
			env := map[string]string{}
			for k, v := range s.Env {
				env[k] = expandHome(v)
			}
			srv["env"] = env
		}
		servers[name] = srv
	}
	return map[string]any{"mcpServers": servers}
}

// UsesMCP reports whether the policy allows any MCP tool.
func (j *Job) UsesMCP() bool {
	if len(j.Policy.MCP) > 0 {
		return true
	}
	for _, e := range j.Policy.Egress {
		if e.MCP != "" {
			return true
		}
	}
	return false
}

// ProtocolVersion returns the gate protocol: 2 for a kit gate (file) and for a command gate that
// declares it, else 1.
func (g *Gate) ProtocolVersion() int {
	if g == nil {
		return 1
	}
	if g.File != "" {
		return 2
	}
	if g.Protocol == 0 {
		return 1
	}
	return g.Protocol
}

var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func (g *Gate) validate() []string {
	var p []string
	n := 0
	for _, set := range []bool{g.File != "", len(g.Command) > 0, g.Model != ""} {
		if set {
			n++
		}
	}
	switch {
	case n == 0:
		p = append(p, "gate needs file, command, or model")
	case n > 1:
		p = append(p, "gate takes one of file, command, and model")
	}
	if len(g.Command) > 0 && strings.TrimSpace(g.Command[0]) == "" {
		p = append(p, "gate.command[0] must name a program")
	}
	if g.File != "" && !strings.HasSuffix(g.File, ".ts") {
		p = append(p, "gate.file must be a .ts file written with the cue gate kit")
	}
	if g.Runtime != "" && g.Runtime != "node" {
		p = append(p, fmt.Sprintf("gate.runtime %q is not supported; use node", g.Runtime))
	}
	if g.Runtime != "" && g.File == "" {
		p = append(p, "gate.runtime needs gate.file")
	}
	switch {
	case g.Protocol != 0 && len(g.Command) == 0:
		p = append(p, "gate.protocol is for a command gate; a file gate always speaks protocol 2")
	case g.Protocol != 0 && g.Protocol != 1 && g.Protocol != 2:
		p = append(p, "gate.protocol must be 1 or 2")
	}
	if g.ProtocolVersion() == 1 && (len(g.Env) > 0 || g.HookTimeout != 0 && g.HookTimeout != Duration(10*time.Minute)) {
		p = append(p, "gate.env and gate.hook_timeout need protocol 2")
	}
	for _, e := range g.Env {
		if !envName.MatchString(e) {
			p = append(p, fmt.Sprintf("gate.env: %q is not an environment variable name", e))
		}
	}
	for _, t := range g.Tools {
		if !isGateTool(t) {
			p = append(p, fmt.Sprintf("gate.tools: %q is not a read-only tool; a model gate takes %s", t, strings.Join(GateTools, ", ")))
		}
	}
	if len(g.Tools) > 0 && g.Model == "" {
		p = append(p, "gate.tools is for a model gate")
	}
	return p
}

// GateTools are the Claude Code tools that a model gate can use. Each one reads files and
// changes nothing.
var GateTools = []string{"Read", "Grep", "Glob"}

func isGateTool(t string) bool {
	for _, g := range GateTools {
		if t == g {
			return true
		}
	}
	return false
}

// varStrings turns the vars block into template strings, and lists the vars that are not
// a string, a number, a boolean, or a list of them.
func varStrings(raw map[string]any) (map[string]string, []string) {
	if raw == nil {
		return nil, nil
	}
	out := map[string]string{}
	var errs []string
	for k, v := range raw {
		if list, ok := v.([]any); ok {
			parts := make([]string, 0, len(list))
			for _, e := range list {
				s, ok := scalar(e)
				if !ok {
					errs = append(errs, fmt.Sprintf("vars.%s: a list holds only strings, numbers, and booleans", k))
					break
				}
				parts = append(parts, s)
			}
			out[k] = strings.Join(parts, ",")
			continue
		}
		s, ok := scalar(v)
		if !ok {
			errs = append(errs, fmt.Sprintf("vars.%s: a var is a string, a number, a boolean, or a list of them", k))
			continue
		}
		out[k] = s
	}
	sort.Strings(errs)
	return out, errs
}

func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case nil:
		return "", true
	}
	return "", false
}

// GateVars returns the vars that a protocol 2 gate gets: lists stay lists, numbers and
// booleans keep their type, and a leading ~/ in a string becomes the home folder.
func (j *Job) GateVars() map[string]any {
	out := map[string]any{}
	if j.RawVars == nil {
		for k, v := range j.Vars {
			out[k] = expandHome(v)
		}
		return out
	}
	for k, v := range j.RawVars {
		switch x := v.(type) {
		case string:
			out[k] = expandHome(x)
		case []any:
			list := make([]any, len(x))
			for i, e := range x {
				if s, ok := e.(string); ok {
					list[i] = expandHome(s)
				} else {
					list[i] = e
				}
			}
			out[k] = list
		default:
			out[k] = x
		}
	}
	return out
}
